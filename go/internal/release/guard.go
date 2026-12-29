package release

import (
	"context"
	"crypto/ed25519"
	"errors"
	"math/big"
	"sort"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/execution"
)

// Verifier is the independent qualification boundary. Implementations must
// authenticate gate evidence, canonical ancestry, code and signer identity,
// pool/asset permissions, ordering, nonce health and conservative USD values.
// Settlement verification must prove finality or a terminal, impossible-to-send
// outcome. No implementation is installed by the daemon.
type Verifier interface {
	VerifyPlan(context.Context, Policy, execution.PlanSpec, string) (Proof, error)
	VerifySettlement(context.Context, common.Hash, common.Hash) (SettlementProof, error)
}

type Proof struct {
	PolicyHash, PlanID, Block, Head, Deployment                                                     common.Hash
	BuildSHA                                                                                        string
	Chain                                                                                           int64
	HeadNumber                                                                                      uint64
	BlockConfirmations                                                                              uint64
	VerifiedAt                                                                                      time.Time
	Canonical, ScopeVerified, SignerReady, NonceReady, OrderingReady, ReceiptsReady, EmergencyClear bool
	Gates                                                                                           map[string]bool
	LossUSDUpper                                                                                    string
	ConservativeNetUSDMicros, NotionalUSDMicros                                                     string
}

type SettlementProof struct {
	PolicyHash, PlanID, ReceiptHash, BlockHash common.Hash
	Chain                                      int64
	Final, NoSend, Success                     bool
	At                                         time.Time
	LossWei, LossUSDMicros, NetUSDMicros       string
}

type reservation struct {
	Day, Wei, USD                     string
	CreatedAt, CheckedAt              time.Time
	Submissions                       uint64
	Settled, NoSend, Success          bool
	LossDay, LossWei, LossUSD, NetUSD string
	Receipt, Block                    common.Hash
}

type Guard struct {
	mu                      sync.Mutex
	policy                  Policy
	approval                Approval
	hash, approvalHash      common.Hash
	verify                  Verifier
	journal                 *journal
	entries                 map[common.Hash]reservation
	stopped, closed, failed bool
	now                     func() time.Time
}

// Create initializes a new owner-approved budget journal. Open never creates a
// missing journal, preventing accidental budget resets on restart.
func Create(path string, owner ed25519.PublicKey, p Policy, psig []byte, a Approval, asig []byte, build string, v Verifier) (*Guard, error) {
	return open(path, owner, p, psig, a, asig, build, v, true)
}
func Open(path string, owner ed25519.PublicKey, p Policy, psig []byte, a Approval, asig []byte, build string, v Verifier) (*Guard, error) {
	return open(path, owner, p, psig, a, asig, build, v, false)
}

var requiredGates = []string{"AC00", "AC01", "AC02", "AC03", "AC04", "AC05", "AC06", "AC07", "AC08", "AC09", "AC10", "CP07", "AM01", "AM02", "AM03", "AM04", "M05"}

func (g *Guard) Validate(ctx context.Context, s execution.PlanSpec, stage string) error {
	if stage == "preflight" {
		return errors.New("preflight is read-only")
	}
	err := g.validate(ctx, s, stage)
	// Once execution has begun, loss of a required safety assertion must
	// latch the release stop. Preflight and rejected new admissions remain
	// side-effect free.
	if err != nil && stage != "prepare" {
		return errors.Join(err, g.Stop())
	}
	return err
}

// Preflight checks the same policy and evidence without reserving or sending.
func (g *Guard) Preflight(ctx context.Context, s execution.PlanSpec) error {
	return g.validate(ctx, s, "preflight")
}

func (g *Guard) validate(ctx context.Context, s execution.PlanSpec, stage string) error {
	switch stage {
	case "preflight", "prepare", "before_simulation", "after_simulation", "before_signing", "before_submission", "submit", "rebroadcast":
	default:
		return errors.New("unknown release stage")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if stage == "rebroadcast" && !g.policy.AllowRebroadcast {
		return errors.New("release rebroadcast not authorized")
	}
	g.mu.Lock()
	unavailable := g.closed || g.failed || g.stopped
	g.mu.Unlock()
	if unavailable {
		return errors.New("release stopped or unavailable")
	}
	plan, err := execution.NewPlan(s)
	if err != nil {
		return err
	}
	s = plan.Spec()
	p := g.policy
	if s.Chain != p.Chain || s.Signer != p.Signer || s.Destination != p.Executor || s.Deployment != p.Deployment ||
		s.RoutingPolicy != p.Routing || s.RiskVersion != p.Risk || s.GasVersion != p.Gas || s.Gas > p.MaxGas ||
		s.FeeCap == nil || s.TipCap == nil || s.MaxLoss == nil || s.Request.Amount == nil {
		return errors.New("release plan identity or limits mismatch")
	}
	for _, pair := range []struct {
		value *big.Int
		limit string
	}{{s.FeeCap, p.MaxFeeWei}, {s.TipCap, p.MaxTipWei}, {s.MaxLoss, p.TxLossWei}, {s.Request.Amount, p.MaxBorrowRaw[s.Funding]}} {
		limit, ok := nonnegative(pair.limit)
		if !ok || pair.value.Sign() < 0 || pair.value.Cmp(limit) > 0 {
			return errors.New("release transaction cap exceeded")
		}
	}
	assets := make(map[common.Address]bool, len(p.Assets))
	for _, a := range p.Assets {
		assets[a] = true
	}
	funding, ok := p.Funding[s.FundingProvider]
	if !ok || funding.Deployment != s.FundingDeployment || funding.Revision != s.FundingRevision || funding.Adapter != s.FundingAdapter {
		return errors.New("release funding not allowlisted")
	}
	for _, step := range s.Request.Steps {
		if !assets[step.TokenIn] || !assets[step.TokenOut] || p.Adapters[step.Adapter] == (common.Hash{}) {
			return errors.New("release route not allowlisted")
		}
	}
	proof, err := g.verify.VerifyPlan(ctx, clonePolicy(p), plan.Spec(), stage)
	if err != nil {
		return errors.New("release evidence unavailable")
	}
	now := g.now().UTC()
	if proof.PolicyHash != g.hash || proof.PlanID != plan.ID() || proof.Block != s.Block || proof.Deployment != p.Deployment ||
		proof.BuildSHA != p.BuildSHA || proof.Chain != p.Chain || !proof.Canonical || !proof.ScopeVerified || !proof.SignerReady ||
		!proof.NonceReady || !proof.OrderingReady || !proof.ReceiptsReady || !proof.EmergencyClear || proof.Head == (common.Hash{}) || proof.HeadNumber < s.BlockNumber ||
		proof.HeadNumber-s.BlockNumber > p.MaxBlockLag || proof.BlockConfirmations < p.Confirmations || (proof.HeadNumber == s.BlockNumber && proof.Head != s.Block) ||
		proof.VerifiedAt.IsZero() || proof.VerifiedAt.After(now) || now.Sub(proof.VerifiedAt) > p.MaxEvidenceAge ||
		now.Before(g.approval.Start) || !now.Before(g.approval.End) || s.Expires.After(g.approval.End) || !now.Before(s.Expires) {
		return errors.New("release evidence or window invalid")
	}
	for _, gate := range requiredGates {
		if !proof.Gates[gate] && !(gate == "AC03" && proof.Gates["AC03_EQUIVALENT"]) {
			return errors.New("release qualification incomplete")
		}
	}
	usd, ok := number(proof.LossUSDUpper)
	maxUSD, _ := number(p.TxLossUSDMicros)
	if !ok || usd.Cmp(maxUSD) > 0 {
		return errors.New("release USD cap exceeded or unknown")
	}
	net, nok := number(proof.ConservativeNetUSDMicros)
	notional, vok := number(proof.NotionalUSDMicros)
	floor, _ := number(p.MinNetUSDMicros)
	if !nok || !vok {
		return errors.New("release profitability unknown")
	}
	minimum := new(big.Int).Mul(notional, new(big.Int).SetUint64(p.MinReturnBPS))
	minimum.Add(minimum, big.NewInt(9999)).Quo(minimum, big.NewInt(10000))
	if minimum.Cmp(floor) > 0 {
		floor = minimum
	}
	if net.Cmp(floor) < 0 {
		return errors.New("release profitability below policy")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.failed || g.stopped || ctx.Err() != nil {
		return errors.New("release stopped or unavailable")
	}
	// Recheck the window after acquiring the budget lock.
	now = g.now().UTC()
	if now.Before(g.approval.Start) || !now.Before(g.approval.End) || proof.VerifiedAt.After(now) || now.Sub(proof.VerifiedAt) > p.MaxEvidenceAge || !now.Before(s.Expires) {
		return errors.New("release evidence expired")
	}
	for _, e := range g.entries {
		if e.Settled && !e.NoSend && (e.CheckedAt.IsZero() || e.CheckedAt.After(now) || now.Sub(e.CheckedAt) > p.MaxEvidenceAge) {
			return errors.New("settlement reconciliation is stale")
		}
	}
	id := plan.ID()
	entry, exists := g.entries[id]
	if exists {
		reservedUSD, _ := number(entry.USD)
		if entry.Settled || reservedUSD == nil || usd.Cmp(reservedUSD) > 0 {
			return errors.New("release reservation no longer valid")
		}
	} else {
		if stage != "prepare" && stage != "preflight" {
			return errors.New("release reservation missing")
		}
		entry = reservation{Day: now.Format(time.DateOnly), CreatedAt: now, Wei: s.MaxLoss.String(), USD: usd.String()}
		if err := g.capacity(now, entry); err != nil {
			return err
		}
	}
	if stage == "preflight" {
		return nil
	}
	if stage == "submit" {
		var count uint64
		for _, v := range g.entries {
			if v.Submissions > p.MaxSubmissions-count {
				return errors.New("invalid submission accounting")
			}
			count += v.Submissions
		}
		if count >= p.MaxSubmissions {
			return errors.New("release submission cap exceeded")
		}
		entry.Submissions++
	}
	if !exists || stage == "submit" {
		g.entries[id] = entry
		if err := g.persist(); err != nil {
			return err
		}
	}
	return nil
}

func (g *Guard) capacity(now time.Time, next reservation) error {
	if uint64(len(g.entries)) >= g.policy.MaxCanaryPlans {
		return errors.New("canary plan cap exceeded")
	}
	dw, du, cw, cu := new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	add := func(dst *big.Int, raw string) error {
		if raw == "0" {
			return nil
		}
		n, ok := number(raw)
		if !ok {
			return errors.New("invalid budget journal amount")
		}
		dst.Add(dst, n)
		return nil
	}
	active := uint64(0)
	day := now.Format(time.DateOnly)
	for _, e := range g.entries {
		w, u := e.Wei, e.USD
		if e.Settled {
			w, u = e.LossWei, e.LossUSD
		} else {
			active++
		}
		if err := add(cw, w); err != nil {
			return err
		}
		if err := add(cu, u); err != nil {
			return err
		}
		if !e.Settled || e.LossDay == day {
			if err := add(dw, w); err != nil {
				return err
			}
			if err := add(du, u); err != nil {
				return err
			}
		}
	}
	if active >= g.policy.MaxInflight {
		return errors.New("canary inflight cap exceeded")
	}
	for _, pair := range []struct {
		sum      *big.Int
		add, cap string
	}{{dw, next.Wei, g.policy.DailyLossWei}, {du, next.USD, g.policy.DailyLossUSDMicros}, {cw, next.Wei, g.policy.CanaryLossWei}, {cu, next.USD, g.policy.CanaryLossUSDMicros}} {
		n, _ := number(pair.add)
		cap, _ := number(pair.cap)
		if n == nil || cap == nil || new(big.Int).Add(pair.sum, n).Cmp(cap) > 0 {
			return errors.New("canary loss budget exceeded")
		}
	}
	return nil
}

// Reconcile only releases a reservation on independently verified terminal
// evidence. Pending and ambiguous submissions remain charged across UTC days.
func (g *Guard) Reconcile(ctx context.Context, id, receipt common.Hash) error {
	p, err := g.verify.VerifySettlement(ctx, id, receipt)
	if err != nil {
		return errors.New("release settlement unverified")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.failed || ctx.Err() != nil {
		return errors.New("release journal unavailable")
	}
	e, ok := g.entries[id]
	if !ok || p.PlanID != id || p.PolicyHash != g.hash || p.Chain != g.policy.Chain || !p.Final || p.At.IsZero() || p.At.Before(e.CreatedAt) || p.At.After(g.now()) ||
		(p.NoSend && (receipt != (common.Hash{}) || p.ReceiptHash != (common.Hash{}) || p.BlockHash != (common.Hash{}))) ||
		(!p.NoSend && (p.ReceiptHash == (common.Hash{}) || (receipt != (common.Hash{}) && p.ReceiptHash != receipt) || p.BlockHash == (common.Hash{}))) {
		return errors.New("invalid release settlement")
	}
	validLoss := func(s string) (*big.Int, bool) {
		if s == "0" {
			return new(big.Int), true
		}
		return number(s)
	}
	w, wok := validLoss(p.LossWei)
	u, uok := validLoss(p.LossUSDMicros)
	net, nok := signedNumber(p.NetUSDMicros)
	if !wok || !uok || !nok || (p.NoSend && (p.Success || w.Sign() != 0 || u.Sign() != 0 || net.Sign() != 0)) ||
		(!p.NoSend && !p.Success && net.Sign() > 0) || (net.Sign() < 0 && new(big.Int).Neg(net).Cmp(u) > 0) {
		return errors.New("invalid settlement loss")
	}
	if e.Settled {
		if e.Receipt == p.ReceiptHash && e.Block == p.BlockHash && e.NoSend == p.NoSend && e.Success == p.Success && e.NetUSD == p.NetUSDMicros && e.LossWei == p.LossWei && e.LossUSD == p.LossUSDMicros && e.LossDay == p.At.UTC().Format(time.DateOnly) {
			e.CheckedAt = g.now().UTC()
			g.entries[id] = e
			return g.persist()
		}
		g.stopped = true
		_ = g.persist()
		return errors.New("settlement changed; release stopped")
	}
	rw, _ := number(e.Wei)
	ru, _ := number(e.USD)
	e.Settled, e.NoSend, e.LossDay, e.LossWei, e.LossUSD, e.Receipt, e.Block = true, p.NoSend, p.At.UTC().Format(time.DateOnly), p.LossWei, p.LossUSDMicros, p.ReceiptHash, p.BlockHash
	e.Success, e.NetUSD = p.Success, p.NetUSDMicros
	e.CheckedAt = g.now().UTC()
	g.entries[id] = e
	over := w.Cmp(rw) > 0 || u.Cmp(ru) > 0
	if over {
		g.stopped = true
	}
	if err := g.persist(); err != nil {
		return err
	}
	if over {
		return errors.New("settlement exceeded reservation; release stopped")
	}
	return nil
}

func (g *Guard) Stop() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.failed {
		return errors.New("release journal unavailable")
	}
	g.stopped = true
	return g.persist()
}

func (g *Guard) Pending() []common.Hash {
	g.mu.Lock()
	defer g.mu.Unlock()
	var ids []common.Hash
	for id, e := range g.entries {
		if !e.Settled {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].Hex() < ids[j].Hex() })
	return ids
}

// BudgetSnapshot is a read-only, secret-free operator view. Pending exposure is
// charged in full, including reservations from previous UTC days.
type BudgetSnapshot struct {
	Policy, Approval                                                     common.Hash
	Day                                                                  string
	Stopped, JournalFailed                                               bool
	Plans, Pending, Submissions                                          uint64
	Successes, Reverts, NoSends                                          uint64
	PendingWei, PendingUSDMicros                                         string
	DailyLossWei, DailyLossUSDMicros, CanaryLossWei, CanaryLossUSDMicros string
	RealizedNetUSDMicros                                                 string
}

func (g *Guard) Snapshot() (BudgetSnapshot, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	day := g.now().UTC().Format(time.DateOnly)
	s := BudgetSnapshot{Policy: g.hash, Approval: g.approvalHash, Day: day, Stopped: g.stopped, JournalFailed: g.failed, Plans: uint64(len(g.entries))}
	pw, pu, dw, du, cw, cu := new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int), new(big.Int)
	net := new(big.Int)
	for _, e := range g.entries {
		if e.Submissions > g.policy.MaxSubmissions-s.Submissions {
			return s, errors.New("invalid submission accounting")
		}
		s.Submissions += e.Submissions
		w, u := e.Wei, e.USD
		if e.Settled {
			w, u = e.LossWei, e.LossUSD
			n, ok := signedNumber(e.NetUSD)
			if !ok {
				return s, errors.New("invalid realized PnL")
			}
			net.Add(net, n)
			if e.NoSend {
				s.NoSends++
			} else if e.Success {
				s.Successes++
			} else {
				s.Reverts++
			}
		} else {
			s.Pending++
		}
		wn, wok := nonnegative(w)
		un, uok := nonnegative(u)
		if !wok || !uok {
			return s, errors.New("invalid budget accounting")
		}
		cw.Add(cw, wn)
		cu.Add(cu, un)
		if !e.Settled {
			pw.Add(pw, wn)
			pu.Add(pu, un)
		}
		if !e.Settled || e.LossDay == day {
			dw.Add(dw, wn)
			du.Add(du, un)
		}
	}
	s.PendingWei, s.PendingUSDMicros = pw.String(), pu.String()
	s.DailyLossWei, s.DailyLossUSDMicros = dw.String(), du.String()
	s.CanaryLossWei, s.CanaryLossUSDMicros = cw.String(), cu.String()
	s.RealizedNetUSDMicros = net.String()
	return s, nil
}

// Review rechecks confirmed receipts in bounded batches. Missing or changed
// evidence stops the release. Terminal no-send outcomes need no repeat check.
func (g *Guard) Review(ctx context.Context, limit int) error {
	if limit < 1 || limit > 256 {
		return errors.New("invalid release review bound")
	}
	type item struct {
		id, receipt common.Hash
		checked     time.Time
	}
	g.mu.Lock()
	now := g.now().UTC()
	var due []item
	for id, e := range g.entries {
		if e.Settled && !e.NoSend && (e.CheckedAt.IsZero() || now.Sub(e.CheckedAt) >= g.policy.MaxEvidenceAge/2) {
			due = append(due, item{id, e.Receipt, e.CheckedAt})
		}
	}
	g.mu.Unlock()
	sort.Slice(due, func(i, j int) bool {
		if due[i].checked.Equal(due[j].checked) {
			return due[i].id.Hex() < due[j].id.Hex()
		}
		return due[i].checked.Before(due[j].checked)
	})
	for _, x := range due[:min(limit, len(due))] {
		if err := g.Reconcile(ctx, x.id, x.receipt); err != nil {
			_ = g.Stop()
			return err
		}
	}
	return nil
}
