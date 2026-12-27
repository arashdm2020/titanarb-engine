package execution

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"fmt"
	"io"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

type lifecycleFixture struct {
	key                       *ecdsa.PrivateKey
	mu                        sync.Mutex
	sends, signs, simulations int
	failSend                  bool
	failStage                 string
}

func fixtureLifecycle(t *testing.T) (*Lifecycle, *lifecycleFixture, func(int) *Plan, string, RiskLimits) {
	t.Helper()
	key, err := crypto.HexToECDSA(fmt.Sprintf("%064x", 1))
	if err != nil {
		t.Fatal(err)
	}
	f := &lifecycleFixture{key: key}
	signer := crypto.PubkeyToAddress(key.PublicKey)
	asset := common.Address{1}
	other := common.Address{2}
	adapter := common.Address{3}
	limits := RiskLimits{Version: common.Hash{1}, MaxBorrow: map[common.Address]*big.Int{asset: big.NewInt(1000)},
		MaxGas: big.NewInt(2000), MaxLoss: big.NewInt(5000), MaxInflight: 3, MaxFailures: 2, MaxRebroadcasts: 1}
	path := filepath.Join(t.TempDir(), "private", "intent.json")
	l, err := OpenLifecycle(path, 998, signer, limits)
	if err != nil {
		t.Fatal(err)
	}
	makePlan := func(n int) *Plan {
		now := time.Now().UTC()
		expiry := now.Add(time.Hour)
		s := PlanSpec{Chain: 998, Signer: signer, Destination: common.Address{4}, Funding: asset, Aave: common.Address{5},
			Candidate: common.BigToHash(big.NewInt(int64(n))), Route: common.Hash{2}, Block: common.Hash{3},
			Deployment: common.Hash{4}, EconomicFrame: common.Hash{5}, RiskVersion: limits.Version, GasVersion: common.Hash{6},
			FundingProof: common.Hash{7}, QuoteProof: common.Hash{8}, BlockNumber: 10, Generation: 1, Created: now, Expires: expiry,
			Trace: "fixture", Gas: 100, FeeCap: big.NewInt(10), TipCap: big.NewInt(1), MaxLoss: big.NewInt(1000),
			Expected: big.NewInt(100), Conservative: big.NewInt(90), Required: big.NewInt(10),
			Request: Request{Asset: asset, Amount: big.NewInt(100), Deadline: big.NewInt(expiry.Unix()), MinProfit: big.NewInt(20),
				Steps: []SwapStep{{Adapter: adapter, TokenIn: asset, TokenOut: other, AmountOutMinimum: big.NewInt(1)},
					{Adapter: adapter, TokenIn: other, TokenOut: asset, AmountOutMinimum: big.NewInt(1)}}}}
		p, err := NewPlan(s)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	return l, f, makePlan, path, limits
}
func (f *lifecycleFixture) Validate(_ context.Context, _ PlanSpec, stage string) error {
	if stage == f.failStage {
		return errors.New("superseded")
	}
	return nil
}
func (f *lifecycleFixture) Simulate(_ context.Context, p PlanSpec, tx *types.Transaction) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.simulations++
	if tx.To() == nil || *tx.To() != p.Destination || tx.Gas() != p.Gas {
		return errors.New("wrong simulation")
	}
	return nil
}
func (f *lifecycleFixture) Sign(_ context.Context, tx *types.Transaction) (*types.Transaction, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.signs++
	return types.SignTx(tx, types.LatestSignerForChainID(tx.ChainId()), f.key)
}
func (*lifecycleFixture) PendingNonce(context.Context, int64, common.Address) (uint64, error) {
	return 7, nil
}
func (f *lifecycleFixture) Submit(_ context.Context, raw []byte) (common.Hash, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends++
	if f.failSend {
		return common.Hash{}, context.DeadlineExceeded
	}
	var tx types.Transaction
	if err := tx.UnmarshalBinary(raw); err != nil {
		return common.Hash{}, err
	}
	return tx.Hash(), nil
}

type receiptFixture struct{ canonical, confirmed, success bool }

func (r receiptFixture) VerifyReceipt(_ context.Context, i Intent) (Settlement, error) {
	profit := new(big.Int)
	if r.success {
		profit.SetInt64(50)
	}
	return Settlement{Hash: i.Hash, Block: common.Hash{9}, Candidate: i.Candidate, Chain: i.Spec.Chain, Nonce: i.Nonce,
		Number: 11, Destination: i.Spec.Destination, Canonical: r.canonical, Confirmed: r.confirmed, Success: r.success,
		ExecutionEvent: r.success, NativeCost: big.NewInt(100), RealizedProfit: profit, LossWei: big.NewInt(100)}, nil
}
func TestLifecycleUnknownRestartAndReorg(t *testing.T) {
	l, f, plan, path, limits := fixtureLifecycle(t)
	ctx := context.Background()
	p := plan(1)
	f.failSend = true
	i, err := l.Execute(ctx, p, f, f, f, f)
	if err == nil || i.State != SubmissionUnknown || i.Nonce != 7 || i.Hash == (common.Hash{}) {
		t.Fatal(i.State, err)
	}
	if _, err = OpenLifecycle(path, 998, p.Spec().Signer, limits); err == nil {
		t.Fatal("second writer acquired lock")
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = OpenLifecycle(path, 998, p.Spec().Signer, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	recovered, err := l.RecoverPlan(p.ID())
	if err != nil || recovered.ID() != p.ID() {
		t.Fatal(err)
	}
	if _, err = l.Execute(ctx, recovered, f, f, f, f); err == nil {
		t.Fatal("duplicate intent accepted")
	}
	f.failSend = false
	second, err := l.Execute(ctx, plan(2), f, f, f, f)
	if err != nil || second.Nonce != 8 || second.State != Submitted {
		t.Fatal(second.State, second.Nonce, err)
	}
	if err = l.Stop("test emergency"); err != nil {
		t.Fatal(err)
	}
	if _, err = l.Execute(ctx, plan(3), f, f, f, f); err == nil {
		t.Fatal("stop bypassed")
	}
	included, err := l.Reconcile(ctx, recovered, receiptFixture{true, false, true})
	if err != nil || included.State != IncludedSuccess {
		t.Fatal(included.State, err)
	}
	settled, err := l.Reconcile(ctx, recovered, receiptFixture{true, true, true})
	if err != nil || settled.State != Reconciled {
		t.Fatal(settled.State, err)
	}
	orphan, err := l.Reconcile(ctx, recovered, receiptFixture{false, false, false})
	if err != nil || orphan.State != Reorged {
		t.Fatal(orphan.State, err)
	}
	if f.sends != 2 || f.signs != 2 {
		t.Fatal("unexpected mock transitions")
	}
}
func TestLifecycleFreshnessAndRisk(t *testing.T) {
	l, f, plan, _, _ := fixtureLifecycle(t)
	defer l.Close()
	f.failStage = "after_simulation"
	i, err := l.Execute(context.Background(), plan(1), f, f, f, f)
	if err == nil || !i.NoSend || f.signs != 0 || f.sends != 0 {
		t.Fatal(i.State, err)
	}
	f.failStage = ""
	var wg sync.WaitGroup
	var mu sync.Mutex
	nonces := map[uint64]bool{}
	for n := 2; n < 10; n++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			r, err := l.Execute(context.Background(), plan(n), f, f, f, f)
			if err == nil {
				mu.Lock()
				if nonces[r.Nonce] {
					t.Error("duplicate nonce")
				}
				nonces[r.Nonce] = true
				mu.Unlock()
			}
		}(n)
	}
	wg.Wait()
	if len(nonces) != 3 {
		t.Fatalf("inflight cap: %d", len(nonces))
	}
}

func TestLifecycleExplicitSameHashRebroadcast(t *testing.T) {
	l, f, makePlan, _, _ := fixtureLifecycle(t)
	defer l.Close()
	ctx := context.Background()
	p := makePlan(1)
	f.failSend = true
	initial, err := l.Execute(ctx, p, f, f, f, f)
	if err == nil || initial.State != SubmissionUnknown {
		t.Fatal(initial.State, err)
	}
	f.failSend = false
	retried, err := l.Rebroadcast(ctx, p, f, f)
	if err != nil || retried.Hash != initial.Hash || retried.Nonce != initial.Nonce || retried.State != Submitted || retried.SubmissionAttempts != 2 {
		t.Fatal(retried.State, err)
	}
	if _, err = l.Rebroadcast(ctx, p, f, f); err == nil {
		t.Fatal("duplicate rebroadcast")
	}
	if f.signs != 1 || f.sends != 2 {
		t.Fatal("unexpected signing or submissions")
	}
}

type pinnedFixture struct {
	calls  int
	block  common.Hash
	fields map[string]string
	err    error
}

func (f *pinnedFixture) EthCallPinned(_ context.Context, _ int64, b common.Hash, m map[string]string) (string, error) {
	f.calls++
	f.block = b
	f.fields = m
	return "0x", f.err
}
func TestP09PinnedSimulationExactSemantics(t *testing.T) {
	l, _, makePlan, _, _ := fixtureLifecycle(t)
	defer l.Close()
	p := makePlan(1)
	caller := &pinnedFixture{}
	sim := PinnedSimulator{Caller: caller}
	tx := p.unsigned(7)
	if err := sim.Simulate(context.Background(), p.Spec(), tx); err != nil {
		t.Fatal(err)
	}
	if caller.calls != 1 || caller.block != p.Spec().Block || caller.fields["from"] != p.Spec().Signer.Hex() ||
		caller.fields["nonce"] != "0x7" || caller.fields["gas"] != "0x64" || caller.fields["maxFeePerGas"] != "0xa" {
		t.Fatal("incorrect pinned call")
	}
	altered := p.Spec()
	altered.Request.Amount = big.NewInt(101)
	if err := sim.Simulate(context.Background(), altered, tx); err == nil || caller.calls != 1 {
		t.Fatal("changed calldata accepted")
	}
	caller.err = errors.New("execution reverted")
	if err := sim.Simulate(context.Background(), p.Spec(), tx); !errors.Is(err, caller.err) {
		t.Fatal("lost revert", err)
	}
}

func TestAuditHAmbiguousSubmissionRetainsNonce(t *testing.T) {
	l, f, makePlan, path, limits := fixtureLifecycle(t)
	p := makePlan(1)
	f.failSend = true
	first, err := l.Execute(context.Background(), p, f, f, f, f)
	if err == nil || first.State != SubmissionUnknown {
		t.Fatal(first.State, err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = OpenLifecycle(path, 998, p.Spec().Signer, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	f.failSend = false
	next, err := l.Execute(context.Background(), makePlan(2), f, f, f, f)
	if err != nil || next.Nonce <= first.Nonce {
		t.Fatal("nonce reused", next.Nonce, err)
	}
}

func TestAuditIInterruptedPendingIsUnknown(t *testing.T) {
	l, f, makePlan, path, limits := fixtureLifecycle(t)
	p := makePlan(1)
	f.failSend = true
	i, err := l.Execute(context.Background(), p, f, f, f, f)
	if err == nil {
		t.Fatal("expected ambiguous send")
	}
	l.mu.Lock()
	n := l.copyData()
	v := n.Intents[i.ID]
	v.State = SubmissionPending
	n.Intents[i.ID] = v
	err = l.save(n)
	l.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Close(); err != nil {
		t.Fatal(err)
	}
	l, err = OpenLifecycle(path, 998, p.Spec().Signer, limits)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	got, ok := l.Intent(i.ID)
	if !ok || got.State != SubmissionUnknown || got.Hash != i.Hash || got.Reserved == "0" {
		t.Fatal("lost pending reservation", got.State)
	}
}

func TestAuditJStopDuringValidation(t *testing.T) {
	l, f, makePlan, _, _ := fixtureLifecycle(t)
	defer l.Close()
	a := stopAuthority{l: l}
	_, err := l.Execute(context.Background(), makePlan(1), a, f, f, f)
	if err == nil || f.signs != 0 || f.sends != 0 {
		t.Fatal("stop bypass", err)
	}
}

type stopAuthority struct{ l *Lifecycle }

func (a stopAuthority) Validate(context.Context, PlanSpec, string) error {
	return a.l.Stop("injected during validation")
}

func TestAuditGZeroHopMinimumRejected(t *testing.T) {
	l, _, makePlan, _, _ := fixtureLifecycle(t)
	defer l.Close()
	s := makePlan(1).Spec()
	for _, n := range []*big.Int{nil, big.NewInt(0), big.NewInt(-1)} {
		s.Request.Steps[0].AmountOutMinimum = n
		if _, err := NewPlan(s); err == nil {
			t.Fatal("invalid hop minimum accepted", n)
		}
	}
}

type failedReceipt struct{}

func (failedReceipt) VerifyReceipt(context.Context, Intent) (Settlement, error) {
	return Settlement{}, context.DeadlineExceeded
}
func TestAuditReceiptFailureRetainsReservation(t *testing.T) {
	l, f, makePlan, _, _ := fixtureLifecycle(t)
	defer l.Close()
	p := makePlan(1)
	i, err := l.Execute(context.Background(), p, f, f, f, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = l.Reconcile(context.Background(), p, failedReceipt{}); err == nil {
		t.Fatal("expected transient failure")
	}
	got, _ := l.Intent(i.ID)
	if got.State != Submitted || got.Reserved != i.Reserved {
		t.Fatal("premature settlement")
	}
}
func TestAuditJournalCorruptionRejected(t *testing.T) {
	l, f, makePlan, path, limits := fixtureLifecycle(t)
	p := makePlan(1)
	f.failSend = true
	if _, err := l.Execute(context.Background(), p, f, f, f, f); err == nil {
		t.Fatal("expected unknown")
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if reopened, err := OpenLifecycle(path, 998, p.Spec().Signer, limits); err == nil {
		reopened.Close()
		t.Fatal("corrupt journal accepted")
	}
}

type ambiguousSubmitter struct {
	*lifecycleFixture
	mode string
}

func (a ambiguousSubmitter) Submit(ctx context.Context, raw []byte) (common.Hash, error) {
	switch a.mode {
	case "timeout":
		return common.Hash{}, context.DeadlineExceeded
	case "disconnect":
		return common.Hash{}, io.ErrUnexpectedEOF
	default:
		return common.Hash{99}, nil
	}
}
func TestAuditAmbiguousOutcomesNeverRecycle(t *testing.T) {
	for _, mode := range []string{"timeout", "disconnect", "hash_mismatch"} {
		t.Run(mode, func(t *testing.T) {
			l, f, makePlan, _, _ := fixtureLifecycle(t)
			defer l.Close()
			first, err := l.Execute(context.Background(), makePlan(1), f, f, f, ambiguousSubmitter{f, mode})
			if err == nil || first.State != SubmissionUnknown {
				t.Fatal(first.State, err)
			}
			second, err := l.Execute(context.Background(), makePlan(2), f, f, f, f)
			if err != nil || second.Nonce <= first.Nonce {
				t.Fatal("nonce reused", err)
			}
		})
	}
}
