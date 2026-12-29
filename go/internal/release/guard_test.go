package release

import (
	"context"
	"crypto/ed25519"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/funding"
)

type testVerifier struct {
	now                       time.Time
	hash                      common.Hash
	policy                    Policy
	missing, emergency, stale bool
	settlements               map[common.Hash]SettlementProof
}

func (v *testVerifier) VerifyPlan(_ context.Context, p Policy, s execution.PlanSpec, _ string) (Proof, error) {
	plan, err := execution.NewPlan(s)
	if err != nil {
		return Proof{}, err
	}
	gates := map[string]bool{}
	for _, g := range requiredGates {
		gates[g] = true
	}
	if v.missing {
		gates["AC10"] = false
	}
	at := v.now
	if v.stale {
		at = at.Add(-time.Hour)
	}
	return Proof{PolicyHash: v.hash, PlanID: plan.ID(), Block: s.Block, Head: s.Block, Deployment: p.Deployment,
		BuildSHA: p.BuildSHA, Chain: p.Chain, HeadNumber: s.BlockNumber, BlockConfirmations: 1, VerifiedAt: at,
		Canonical: true, ScopeVerified: true, SignerReady: true, NonceReady: true, OrderingReady: true, ReceiptsReady: true,
		EmergencyClear: !v.emergency, Gates: gates, LossUSDUpper: "100", ConservativeNetUSDMicros: "100", NotionalUSDMicros: "1000"}, nil
}
func (v *testVerifier) VerifySettlement(_ context.Context, id, _ common.Hash) (SettlementProof, error) {
	p, ok := v.settlements[id]
	if !ok {
		return p, errors.New("unverified")
	}
	return p, nil
}

type fixture struct {
	p      Policy
	a      Approval
	pub    ed25519.PublicKey
	ps, as []byte
	v      *testVerifier
	spec   execution.PlanSpec
	path   string
}

func setup(t *testing.T) fixture {
	t.Helper()
	addr := func(n byte) common.Address { return common.Address{n} }
	h := func(n byte) common.Hash { return common.Hash{n} }
	now := time.Now().UTC().Truncate(time.Second)
	end := now.Add(time.Hour)
	s := execution.PlanSpec{Chain: 998, Signer: addr(4), Destination: addr(5), Funding: addr(1), Candidate: h(1), Route: h(2), Block: h(3),
		Deployment: h(4), EconomicFrame: h(5), RiskVersion: h(6), GasVersion: h(7), FundingProof: h(8), QuoteProof: h(9),
		BlockNumber: 10, Generation: 1, Created: now, Expires: end.Add(-time.Minute), Trace: "fixture", Gas: 100,
		FeeCap: big.NewInt(10), TipCap: big.NewInt(1), MaxLoss: big.NewInt(1000), Expected: big.NewInt(100), Conservative: big.NewInt(90), Required: big.NewInt(10),
		Request: execution.Request{Asset: addr(1), Amount: big.NewInt(100), Deadline: big.NewInt(end.Add(-time.Minute).Unix()), MinProfit: big.NewInt(20),
			Steps: []execution.SwapStep{{Adapter: addr(3), TokenIn: addr(1), TokenOut: addr(2), AmountOutMinimum: big.NewInt(1)},
				{Adapter: addr(3), TokenIn: addr(2), TokenOut: addr(1), AmountOutMinimum: big.NewInt(1)}}}}
	source := funding.LegacySource(998, addr(6), addr(1))
	if err := execution.BindFunding(&s, source, h(10), h(11), big.NewInt(101)); err != nil {
		t.Fatal(err)
	}
	p := Policy{Version: 1, Chain: 998, BuildSHA: "2818273804e674bbdd4cd9dfe927ab6bb5c92c54", Routing: h(11), Risk: h(6), Gas: h(7), Deployment: h(4),
		Executor: addr(5), Signer: addr(4), Assets: []common.Address{addr(1), addr(2)}, Adapters: map[common.Address]common.Hash{addr(3): h(20)},
		PoolLiquidityBPS: map[common.Address]uint64{addr(7): 500}, Funding: map[common.Hash]FundingRule{source.ID: {addr(6), h(10), source.Adapter}},
		MaxBorrowRaw: map[common.Address]string{addr(1): "1000"}, MaxGas: 200, MaxFeeWei: "10", MaxTipWei: "1", TxLossWei: "1000", TxLossUSDMicros: "100",
		MinNetUSDMicros: "10", MinReturnBPS: 10, DailyLossWei: "2000", DailyLossUSDMicros: "200", CanaryLossWei: "3000", CanaryLossUSDMicros: "300",
		MaxInflight: 2, MaxCanaryPlans: 4, MaxSubmissions: 2, MaxBlockLag: 2, Confirmations: 1, MaxEvidenceAge: time.Minute,
		OnCall: "fixture-operator", RollbackReference: "fixture-runbook"}
	ph, err := PolicyHash(p)
	if err != nil {
		t.Fatal(err)
	}
	a := Approval{PolicyHash: ph, BuildSHA: p.BuildSHA, Start: now.Add(-time.Minute), End: end, DecisionID: "fixture-approval"}
	key := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	pub := key.Public().(ed25519.PublicKey)
	pm, _ := PolicyMessage(p)
	am, _ := ApprovalMessage(a)
	v := &testVerifier{now: now, hash: ph, policy: p, settlements: make(map[common.Hash]SettlementProof)}
	return fixture{p, a, pub, ed25519.Sign(key, pm), ed25519.Sign(key, am), v, s, filepath.Join(t.TempDir(), "release.json")}
}
func (f fixture) open(t *testing.T, create bool) *Guard {
	t.Helper()
	fn := Open
	if create {
		fn = Create
	}
	g, err := fn(f.path, f.pub, f.p, f.ps, f.a, f.as, f.p.BuildSHA, f.v)
	if err != nil {
		t.Fatal(err)
	}
	g.now = func() time.Time { return f.v.now }
	return g
}
func TestPolicyAndPreflightFailClosed(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	if _, err := Open(f.path, f.pub, f.p, f.ps, f.a, f.as, f.p.BuildSHA, f.v); err == nil {
		t.Fatal("missing journal opened")
	}
	bad := append([]byte(nil), f.ps...)
	bad[0] ^= 1
	if _, err := Create(f.path, f.pub, f.p, bad, f.a, f.as, f.p.BuildSHA, f.v); err == nil {
		t.Fatal("invalid signature accepted")
	}
	if _, err := Create(f.path, f.pub, f.p, f.ps, f.a, f.as, "bad-build", f.v); err == nil {
		t.Fatal("wrong build accepted")
	}
	g := f.open(t, true)
	defer g.Close()
	if err := g.Preflight(ctx, f.spec); err != nil || len(g.Pending()) != 0 {
		t.Fatal(err)
	}
	for _, fault := range []string{"gate", "stop", "stale"} {
		f.v.missing, f.v.emergency, f.v.stale = fault == "gate", fault == "stop", fault == "stale"
		if err := g.Preflight(ctx, f.spec); err == nil {
			t.Fatal("accepted", fault)
		}
	}
	f.v.missing, f.v.emergency, f.v.stale = false, false, false
	s := f.spec
	s.FeeCap = big.NewInt(11)
	if err := g.Preflight(ctx, s); err == nil {
		t.Fatal("fee cap accepted")
	}
	s = f.spec
	s.Request.Steps = append([]execution.SwapStep(nil), s.Request.Steps...)
	s.Request.Steps[0].Adapter = common.Address{99}
	if err := g.Preflight(ctx, s); err == nil {
		t.Fatal("unknown adapter accepted")
	}
	if err := g.Validate(ctx, f.spec, "preflight"); err == nil {
		t.Fatal("read-only stage accepted for execution")
	}
}

func TestDurableBudgetAndReconciliation(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	g := f.open(t, true)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := f.spec
			s.Candidate = common.Hash{byte(40 + i)}
			if g.Validate(ctx, s, "prepare") == nil {
				accepted.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if accepted.Load() != 2 || len(g.Pending()) != 2 {
		t.Fatal(accepted.Load(), g.Pending())
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	g = f.open(t, false)
	ids := g.Pending()
	if len(ids) != 2 {
		t.Fatal(ids)
	}
	if err := g.Reconcile(ctx, ids[0], common.Hash{}); err == nil || len(g.Pending()) != 2 {
		t.Fatal("unverified release", err)
	}
	f.v.settlements[ids[0]] = SettlementProof{PolicyHash: f.v.hash, PlanID: ids[0], Chain: 998, Final: true, NoSend: true,
		At: f.v.now, LossWei: "0", LossUSDMicros: "0", NetUSDMicros: "0"}
	if err := g.Reconcile(ctx, ids[0], common.Hash{}); err != nil || len(g.Pending()) != 1 {
		t.Fatal(err)
	}
	if err := g.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	g = f.open(t, false)
	defer g.Close()
	if err := g.Preflight(ctx, f.spec); err == nil {
		t.Fatal("stop lost on restart")
	}
}

func TestSubmissionCapsAndReceiptReorg(t *testing.T) {
	f := setup(t)
	ctx := context.Background()
	g := f.open(t, true)
	defer g.Close()
	plan, err := execution.NewPlan(f.spec)
	if err != nil {
		t.Fatal(err)
	}
	if err = g.Validate(ctx, f.spec, "prepare"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err = g.Validate(ctx, f.spec, "submit"); err != nil {
			t.Fatal(err)
		}
	}
	if err = g.Validate(ctx, f.spec, "submit"); err == nil {
		t.Fatal("submission cap exceeded")
	}
	id := plan.ID()
	tx, block := common.Hash{70}, common.Hash{71}
	f.v.settlements[id] = SettlementProof{PolicyHash: f.v.hash, PlanID: id, Chain: 998, Final: true, At: f.v.now,
		ReceiptHash: tx, BlockHash: block, LossWei: "100", LossUSDMicros: "10", NetUSDMicros: "-10"}
	if err = g.Reconcile(ctx, id, tx); err != nil {
		t.Fatal(err)
	}
	f.v.now = f.v.now.Add(31 * time.Second)
	f.v.settlements[id] = SettlementProof{PolicyHash: f.v.hash, PlanID: id, Chain: 998, Final: true, At: f.v.now.Add(-31 * time.Second),
		ReceiptHash: tx, BlockHash: common.Hash{72}, LossWei: "100", LossUSDMicros: "10", NetUSDMicros: "-10"}
	if err = g.Review(ctx, 1); err == nil {
		t.Fatal("changed receipt accepted")
	}
	s := f.spec
	s.Candidate = common.Hash{90}
	if err = g.Preflight(ctx, s); err == nil {
		t.Fatal("reorg did not stop admission")
	}
}

func TestPendingBudgetCarriesAcrossDays(t *testing.T) {
	f := setup(t)
	g := f.open(t, true)
	defer g.Close()
	ctx := context.Background()
	if err := g.Validate(ctx, f.spec, "prepare"); err != nil {
		t.Fatal(err)
	}
	f.v.now = f.v.now.Add(24 * time.Hour)
	// The pending reservation still counts toward the next day's budget.
	g.mu.Lock()
	err := g.capacity(f.v.now, reservation{Wei: "1001", USD: "101"})
	g.mu.Unlock()
	if err == nil {
		t.Fatal("pending budget forgotten at day rollover")
	}
}

func TestBudgetSnapshotAndLossBreach(t *testing.T) {
	f := setup(t)
	g := f.open(t, true)
	ctx := context.Background()
	if err := g.Validate(ctx, f.spec, "prepare"); err != nil {
		t.Fatal(err)
	}
	if err := g.Validate(ctx, f.spec, "rebroadcast"); err == nil {
		t.Fatal("unsigned rebroadcast permission")
	}
	s, err := g.Snapshot()
	if err != nil || s.Pending != 1 || s.PendingWei != "1000" || s.PendingUSDMicros != "100" || s.CanaryLossWei != "1000" {
		t.Fatal(s, err)
	}
	id := g.Pending()[0]
	f.v.settlements[id] = SettlementProof{PolicyHash: f.v.hash, PlanID: id, Chain: 998, Final: true, At: f.v.now,
		ReceiptHash: common.Hash{70}, BlockHash: common.Hash{71}, LossWei: "1001", LossUSDMicros: "101", NetUSDMicros: "-101"}
	if err := g.Reconcile(ctx, id, common.Hash{}); err == nil {
		t.Fatal("loss breach did not stop release")
	}
	s, err = g.Snapshot()
	if err != nil || !s.Stopped || s.Pending != 0 || s.DailyLossWei != "1001" || s.CanaryLossUSDMicros != "101" || s.Reverts != 1 || s.RealizedNetUSDMicros != "-101" {
		t.Fatal(s, err)
	}
	if err = g.Close(); err != nil {
		t.Fatal(err)
	}
	g = f.open(t, false)
	defer g.Close()
	if err = g.Preflight(ctx, f.spec); err == nil {
		t.Fatal("loss breach stop lost on restart")
	}
}

func TestJournalRejectsTrailingData(t *testing.T) {
	f := setup(t)
	g := f.open(t, true)
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.OpenFile(f.path, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = file.WriteString("{}")
	if err = errors.Join(err, file.Close()); err != nil {
		t.Fatal(err)
	}
	if g, err = Open(f.path, f.pub, f.p, f.ps, f.a, f.as, f.p.BuildSHA, f.v); err == nil {
		_ = g.Close()
		t.Fatal("trailing data accepted")
	}
}

func TestExecutionEvidenceLossLatchesStop(t *testing.T) {
	f := setup(t)
	g := f.open(t, true)
	ctx := context.Background()
	if err := g.Validate(ctx, f.spec, "prepare"); err != nil {
		t.Fatal(err)
	}
	f.v.emergency = true
	if err := g.Validate(ctx, f.spec, "before_signing"); err == nil {
		t.Fatal("emergency accepted")
	}
	f.v.emergency = false
	if err := g.Close(); err != nil {
		t.Fatal(err)
	}
	g = f.open(t, false)
	defer g.Close()
	if err := g.Preflight(ctx, f.spec); err == nil {
		t.Fatal("evidence loss stop not preserved")
	}
}

func TestRealizedPnLRequiresConsistentReceipt(t *testing.T) {
	f := setup(t)
	g := f.open(t, true)
	defer g.Close()
	ctx := context.Background()
	if err := g.Validate(ctx, f.spec, "prepare"); err != nil {
		t.Fatal(err)
	}
	id := g.Pending()[0]
	p := SettlementProof{PolicyHash: f.v.hash, PlanID: id, Chain: 998, Final: true, At: f.v.now,
		ReceiptHash: common.Hash{70}, BlockHash: common.Hash{71}, LossWei: "100", LossUSDMicros: "10", NetUSDMicros: "20"}
	f.v.settlements[id] = p
	if err := g.Reconcile(ctx, id, p.ReceiptHash); err == nil {
		t.Fatal("profitable revert accepted")
	}
	p.Success = true
	f.v.settlements[id] = p
	if err := g.Reconcile(ctx, id, p.ReceiptHash); err != nil {
		t.Fatal(err)
	}
	s, err := g.Snapshot()
	if err != nil || s.Successes != 1 || s.RealizedNetUSDMicros != "20" {
		t.Fatal(s, err)
	}
}
