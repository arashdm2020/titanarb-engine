package runtimev2

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"math/big"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/registry"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func addr(n int) common.Address { return common.BigToAddress(big.NewInt(int64(n))) }
func hash(n int) common.Hash    { return common.BigToHash(big.NewInt(int64(n))) }

type source struct{}

func (source) Header(_ context.Context, h common.Hash) (market.StateHeader, error) {
	return market.StateHeader{StateAnchor: market.StateAnchor{Number: 10, Hash: h, Parent: hash(9)}}, nil
}
func (source) Verify(context.Context, market.StateHeader) error { return nil }
func (source) Logs(context.Context, market.StateHeader) ([]types.Log, error) {
	return []types.Log{}, nil
}
func (source) Pool(_ context.Context, _ market.StateAnchor, p pools.Pool, _ bool) (pools.Pool, error) {
	tick := int32(1000)
	if p.Address == addr(101).Hex() {
		tick = -1000
	}
	p.CurrentTick = &tick
	p.SqrtPriceX96, _ = dex.SqrtRatioAtTick(int(tick))
	p.Liquidity = big.NewInt(1000000000000)
	return p, nil
}
func (source) Ticks(_ context.Context, h market.StateAnchor, _ pools.Pool) (*pools.TickState, error) {
	s := &pools.TickState{Hash: h.Hash, Spacing: 200, FirstWord: -18, Words: make([]common.Hash, 36)}
	for _, i := range []int{-20000, 20000} {
		n := i / 200
		word, bit := n>>8, n&255
		s.Words[word-s.FirstWord][31-bit/8] |= 1 << uint(bit%8)
		net := big.NewInt(1000000000000)
		if i > 0 {
			net.Neg(net)
		}
		s.Ticks = append(s.Ticks, pools.InitializedTick{Index: i, LiquidityGross: big.NewInt(1000000000000), LiquidityNet: net})
	}
	return s, nil
}

type evidence struct {
	unavailable bool
	signer      common.Address
	stages      []string
	funds       map[common.Hash]market.SizingFunding
}

func (f *evidence) Sizing(_ context.Context, id market.RouteEvaluationID, s funding.Source) (market.SizingOptions, error) {
	if f.funds != nil {
		w, ok := f.funds[s.ID]
		if !ok {
			return market.SizingOptions{}, errors.New("missing source")
		}
		return market.SizingOptions{Min: big.NewInt(10000), Max: big.NewInt(10006), MaxEvaluations: 8, Funding: w}, nil
	}
	return market.SizingOptions{Min: big.NewInt(10000), Max: big.NewInt(10006), MaxEvaluations: 8,
		Funding: market.SizingFunding{Chain: 998, Provider: s.Deployment, Asset: s.Asset, Block: id.Snapshot.Block, Policy: hash(1), Provenance: hash(9),
			Expires: time.Now().Add(time.Hour), Verified: true, Active: true, FlashEnabled: true, Allowed: true, Available: big.NewInt(1000000), PolicyCap: big.NewInt(1000000), RiskCap: big.NewInt(1000000), PremiumBPS: 5}}, nil
}
func (f *evidence) Qualify(_ context.Context, q market.ExecutionQuote, _ market.SizingFunding) (Terms, error) {
	if f.unavailable {
		return Terms{}, errors.New("uncalibrated")
	}
	return Terms{Signer: f.signer, Destination: addr(700), Deployment: hash(3), RiskVersion: hash(1), GasVersion: hash(2), Gas: 100,
		FundingProvider: q.FundingSource.ID, FundingDeployment: q.FundingSource.Deployment, FundingAdapter: q.FundingSource.Adapter,
		FeeCap: big.NewInt(10), TipCap: big.NewInt(1), MaxLoss: big.NewInt(1000), Expires: time.Now().Add(time.Minute),
		Ordering: fees.OrderingPolicy{Chain: 998, Regime: "pga", MaxPriority: big.NewInt(2)}, BaseFee: big.NewInt(5)}, nil
}
func (f *evidence) Revalidate(_ context.Context, _ execution.PlanSpec, s string) error {
	f.stages = append(f.stages, s)
	return nil
}

type mockExecution struct{ key *ecdsa.PrivateKey }

// Test-only release authority for the existing simulated lifecycle fixture.
type fixtureRelease struct{}

func (fixtureRelease) Validate(context.Context, execution.PlanSpec, string) error { return nil }
func (fixtureRelease) Pending() []common.Hash                                     { return nil }
func (fixtureRelease) Reconcile(context.Context, common.Hash, common.Hash) error  { return nil }
func (fixtureRelease) Review(context.Context, int) error                          { return nil }
func (fixtureRelease) Stop() error                                                { return nil }
func (fixtureRelease) Close() error                                               { return nil }

func (m mockExecution) Sign(_ context.Context, tx *types.Transaction) (*types.Transaction, error) {
	return types.SignTx(tx, types.LatestSignerForChainID(tx.ChainId()), m.key)
}
func (mockExecution) Simulate(_ context.Context, _ execution.PlanSpec, _ *types.Transaction) error {
	return nil
}
func (mockExecution) PendingNonce(context.Context, int64, common.Address) (uint64, error) {
	return 7, nil
}
func (mockExecution) Submit(_ context.Context, b []byte) (common.Hash, error) {
	var tx types.Transaction
	if err := tx.UnmarshalBinary(b); err != nil {
		return common.Hash{}, err
	}
	return tx.Hash(), nil
}

type receipt struct{}

func (receipt) VerifyReceipt(_ context.Context, i execution.Intent) (execution.Settlement, error) {
	return execution.Settlement{Hash: i.Hash, Block: hash(11), Candidate: i.Candidate, Chain: i.Spec.Chain, Nonce: i.Nonce,
		Number: 11, Destination: i.Spec.Destination, Canonical: true, Confirmed: true, Success: true, ExecutionEvent: true,
		NativeCost: big.NewInt(100), RealizedProfit: big.NewInt(50), LossWei: big.NewInt(100), Repaid: i.Spec.Repayment}, nil
}

func fixture(t testing.TB, config ...registry.FundingConfig) (*Engine, *evidence, Publication, mockExecution) {
	t.Helper()
	key, err := crypto.HexToECDSA("0000000000000000000000000000000000000000000000000000000000000001")
	if err != nil {
		t.Fatal(err)
	}
	ps := []pools.Pool{
		{Address: addr(100).Hex(), Token0: addr(1).Hex(), Token1: addr(2).Hex(), DEX: pools.UniswapV3, Fee: 10000},
		{Address: addr(101).Hex(), Token0: addr(1).Hex(), Token1: addr(2).Hex(), DEX: pools.UniswapV3, Fee: 10000},
	}
	deployment := routes.Deployment{Factory: addr(900), Venue: pools.UniswapV3, Protocol: quotes.UniswapV3CoreV100, Reference: quotes.UniswapV3ReferenceHash()}
	catalog := map[common.Address]routes.Deployment{}
	var topology []routes.PoolTopology
	for _, p := range ps {
		a := common.HexToAddress(p.Address)
		catalog[a] = deployment
		topology = append(topology, routes.PoolTopology{Address: a, Token0: addr(1), Token1: addr(2), Deployment: deployment, FixedFee: 10000})
	}
	gl := routes.GraphLimits{MaxVertices: 1024, MaxEdges: 4096, ByteBudget: 32 << 20}
	policy := routes.RoutePolicy{AavePool: addr(501), Funding: []common.Address{addr(1)}, AllowedTokens: []common.Address{addr(1), addr(2)},
		MinHops: 2, MaxHops: 2, MaxCandidates: 100, MaxWork: 1000, ByteBudget: 16 << 20}
	if len(config) > 0 {
		policy.Sources = funding.Sources(config[0])
	}
	graph, err := routes.BuildTopology(context.Background(), 998, topology, gl)
	if err != nil {
		t.Fatal(err)
	}
	scan, err := graph.Enumerate(context.Background(), policy)
	if err != nil || !scan.Complete() {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	economics := market.OfflineEconomics{Now: now, MaxPriceAge: time.Hour, Floor: 10, SlippageBPS: 50, RiskVersion: hash(1), GasVersion: hash(2),
		Prices: map[common.Address]pricing.Rate{}, Funding: map[common.Address]market.OfflineFunding{}, Costs: map[common.Hash]market.OfflineCost{}}
	for _, a := range []common.Address{{}, addr(1)} {
		dec := uint8(6)
		if a == (common.Address{}) {
			dec = 18
		}
		economics.Prices[a] = pricing.Rate{Asset: pricing.Asset{ChainID: 998, Address: a, Decimals: dec}, USDBound: big.NewRat(1, 1), UpdatedAt: now}
		economics.Funding[a] = market.OfflineFunding{Amount: big.NewInt(10000), Available: big.NewInt(1000000), RiskCap: big.NewInt(1000000), PremiumBPS: 5}
	}
	for _, c := range scan.Candidates {
		economics.Costs[c.ID] = market.OfflineCost{L1: big.NewInt(1000000000000), L2: big.NewInt(2000000000000), Calibration: hash(1), Block: hash(10)}
	}
	var funds map[common.Hash]market.SizingFunding
	if len(config) > 0 {
		funds = make(map[common.Hash]market.SizingFunding)
		economics.FundingQuotes = make(map[common.Hash]funding.Evidence)
		for i, s := range policy.Sources {
			w := funding.Evidence{Chain: 998, Provider: s.Deployment, Asset: s.Asset, Source: s.ID, Revision: s.Revision,
				Block: hash(10), Policy: hash(1), Provenance: hash(9), Expires: now.Add(time.Hour), Verified: true,
				DependenciesVerified: true, Active: true, FlashEnabled: true, Allowed: true, Amount: big.NewInt(10000), Available: big.NewInt(1000000),
				PolicyCap: big.NewInt(1000000), RiskCap: big.NewInt(1000000), PremiumBPS: uint16(5 + i*100)}
			if s.Adapter == registry.FixtureCredit {
				w.FlashEnabled, w.CreditEnabled, w.FlatFee = false, true, big.NewInt(2)
			}
			funds[s.ID], economics.FundingQuotes[s.ID] = w, w
		}
	}
	state, err := market.OpenCanonicalState(filepath.Join(t.TempDir(), "state.json"), 998, "fixture-deployment", source{})
	if err != nil {
		t.Fatal(err)
	}
	pub, err := market.NewRouteDiscovery(998, "fixture-deployment", catalog, gl, policy)
	if err != nil {
		t.Fatal(err)
	}
	d, err := market.NewIncrementalDiscovery(state, pub, market.IncrementalLimits{MaxCandidates: 128, MaxPostings: 1024, MaxInputs: 256, Batch: 2, BurstBatch: 3, PriorityBurst: 2, FullCutoffPercent: 100, ByteBudget: 64 << 20, EvaluationTimeout: time.Second, TraceEntries: 2})
	if err != nil {
		t.Fatal(err)
	}
	ev := &evidence{signer: crypto.PubkeyToAddress(key.PublicKey), funds: funds}
	e, err := New(state, d, ev, map[string]common.Address{string(pools.UniswapV3): addr(600)}, 16)
	if err != nil {
		t.Fatal(err)
	}
	return e, ev, Publication{Head: market.HeadObservation{Number: 10, Hash: hash(10)}, Pools: ps, Policy: hash(1), Economics: economics}, mockExecution{key}
}

func TestFundingSelectionAndRevision(t *testing.T) {
	cfg := registry.FundingConfig{Version: 1, Chain: 998, Providers: []registry.FundingProvider{
		{ID: "one", Deployment: addr(501).Hex(), Adapter: registry.AaveV3, Enabled: true, ExecutionEnabled: true, Assets: []registry.FundingAsset{{Address: addr(1).Hex()}}},
		{ID: "two", Deployment: addr(502).Hex(), Adapter: registry.AaveV3, Enabled: true, ExecutionEnabled: true, Assets: []registry.FundingAsset{{Address: addr(1).Hex()}}},
		{ID: "credit", Deployment: addr(503).Hex(), Adapter: registry.FixtureCredit, Enabled: true, Assets: []registry.FundingAsset{{Address: addr(1).Hex()}}},
	}}
	e, ev, p, _ := fixture(t, cfg)
	ctx := context.Background()
	if err := e.Ingest(ctx, p.Head, p.Pools, p.Policy, p.Economics); err != nil {
		t.Fatal(err)
	}
	choose := func(want common.Address) {
		t.Helper()
		for i := 0; i < 20; i++ {
			c, err := e.PlanCycle(ctx, 16, optimizer.NewSizeBudget(256))
			if err != nil {
				t.Fatal(err)
			}
			for _, plan := range c.Plans {
				s := plan.Spec()
				if s.FundingDeployment != want || s.Aave != want || s.FundingProvider == (common.Hash{}) ||
					s.Repayment == nil || s.FundingRevision == (common.Hash{}) {
					t.Fatalf("wrong funding: %+v", s)
				}
			}
			if len(c.Plans) > 0 {
				return
			}
		}
		t.Fatal("no qualified plan")
	}
	choose(addr(501))
	results, _ := e.discovery.Results()
	routesSeen := make(map[common.Hash]map[common.Hash]bool)
	for _, r := range results {
		route, src, ok := e.discovery.CandidateIdentity(r.Current)
		if !ok {
			t.Fatal("missing source")
		}
		if routesSeen[route] == nil {
			routesSeen[route] = map[common.Hash]bool{}
		}
		routesSeen[route][src.ID] = true
	}
	for _, sources := range routesSeen {
		if len(sources) != 3 {
			t.Fatal("route/source separation", sources)
		}
	}
	analysisWinner := func() common.Address {
		t.Helper()
		for i := 0; i < 100; i++ {
			p, err := e.discovery.Run(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if p.Pending == 0 && p.EnumerationComplete {
				break
			}
		}
		rs, _ := e.discovery.Results()
		byRoute := make(map[common.Hash][]market.RouteEvaluationID)
		for _, r := range rs {
			route, _, ok := e.discovery.CandidateIdentity(r.Current)
			if ok {
				byRoute[route] = append(byRoute[route], r.Current)
			}
		}
		for _, ids := range byRoute {
			if len(ids) != 3 {
				continue
			}
			var best *big.Int
			var bestID common.Hash
			var winner common.Address
			for _, id := range ids {
				src, _ := e.discovery.CandidateFundingSource(id)
				w := ev.funds[src.ID]
				s, err := e.discovery.SizeCandidate(ctx, id.Candidate, market.SizingOptions{
					Min: big.NewInt(10000), Max: big.NewInt(10006), MaxEvaluations: 32, Cycle: optimizer.NewSizeBudget(32), Funding: w})
				if err != nil {
					t.Fatal(err)
				}
				if s.Search.Best != nil && funding.Prefer(s.Search.Best.Conservative, id.Candidate, best, bestID) {
					best, bestID, winner = s.Search.Best.Conservative, id.Candidate, src.Deployment
				}
			}
			if best != nil {
				return winner
			}
		}
		t.Fatal("no complete profitable comparison")
		return common.Address{}
	}
	if got := analysisWinner(); got != addr(501) {
		t.Fatal("initial economic winner", got)
	}
	for id, w := range ev.funds {
		if w.Provider == addr(501) {
			w.PremiumBPS = 205
		}
		if w.Provider == addr(502) {
			w.PremiumBPS = 5
		}
		if w.Provider == addr(503) {
			w.PremiumBPS = 0
			w.FlatFee = big.NewInt(0)
		}
		ev.funds[id], p.Economics.FundingQuotes[id] = w, w
	}
	if err := e.PublishEconomics(ctx, p.Policy, p.Economics); err != nil {
		t.Fatal(err)
	}
	if got := analysisWinner(); got != addr(503) {
		t.Fatal("credit should win analysis", got)
	}
	choose(addr(502))
}
func TestP09OfflineLifecycle(t *testing.T) {
	e, ev, p, m := fixture(t)
	ctx := context.Background()
	if err := e.Ingest(ctx, p.Head, p.Pools, p.Policy, p.Economics); err != nil {
		t.Fatal(err)
	}
	var plan *execution.Plan
	for i := 0; i < 20 && plan == nil; i++ {
		c, err := e.PlanCycle(ctx, 16, optimizer.NewSizeBudget(128))
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Plans) > 0 {
			plan = c.Plans[0]
		}
	}
	if plan == nil {
		t.Fatal("no profitable qualified plan")
	}
	l, err := execution.OpenLifecycle(filepath.Join(t.TempDir(), "intent.json"), 998, ev.signer, execution.RiskLimits{Version: hash(1), MaxBorrow: map[common.Address]*big.Int{addr(1): big.NewInt(1000000)}, MaxGas: big.NewInt(1000), MaxLoss: big.NewInt(5000), MaxInflight: 2, MaxFailures: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	session := &ExecutionSession{Lifecycle: l, Authority: e, Simulator: m, Signer: m, Submitter: m, Receipts: receipt{}, Release: fixtureRelease{}}
	if _, err := session.Execute(ctx, plan); err == nil {
		t.Fatal("disabled session executed")
	}
	session.Enabled = true
	i, err := session.Execute(ctx, plan)
	if err != nil || i.State != execution.Submitted {
		t.Fatal(i.State, err)
	}
	if err = session.Stop("test"); err != nil {
		t.Fatal(err)
	}
	_, unresolved, err := session.Recover(ctx, common.Hash{}, 16)
	i, _ = l.Intent(plan.ID())
	if unresolved != 0 {
		t.Fatal("unresolved receipt", unresolved)
	}
	if err != nil || i.State != execution.Reconciled {
		t.Fatal(i.State, err)
	}
	p.Economics.RiskVersion = hash(4)
	if err = e.PublishEconomics(ctx, hash(4), p.Economics); err != nil {
		t.Fatal(err)
	}
	if err = e.Validate(ctx, plan.Spec(), "test"); err == nil {
		t.Fatal("obsolete plan accepted")
	}
}
func TestP09UnqualifiedReadOnly(t *testing.T) {
	e, ev, p, _ := fixture(t)
	ev.unavailable = true
	if err := e.Ingest(context.Background(), p.Head, p.Pools, p.Policy, p.Economics); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		c, err := e.PlanCycle(context.Background(), 16, optimizer.NewSizeBudget(128))
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Plans) != 0 {
			t.Fatal("uncalibrated plan admitted")
		}
	}
}

func TestP09SameHeightReplacementInvalidates(t *testing.T) {
	e, _, p, _ := fixture(t)
	ctx := context.Background()
	if err := e.Ingest(ctx, p.Head, p.Pools, p.Policy, p.Economics); err != nil {
		t.Fatal(err)
	}
	var plan *execution.Plan
	for range 20 {
		c, err := e.PlanCycle(ctx, 16, optimizer.NewSizeBudget(128))
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Plans) != 0 {
			plan = c.Plans[0]
			break
		}
	}
	if plan == nil {
		t.Fatal("no plan")
	}
	p.Head.Hash = hash(11)
	for id, cost := range p.Economics.Costs {
		cost.Block = p.Head.Hash
		p.Economics.Costs[id] = cost
	}
	if err := e.Ingest(ctx, p.Head, p.Pools, p.Policy, p.Economics); err != nil {
		t.Fatal(err)
	}
	if err := e.Validate(ctx, plan.Spec(), "before_signing"); err == nil {
		t.Fatal("replaced block accepted")
	}
}

// Each iteration uses a fresh two-pool fixture. Setup is excluded; ingestion,
// publication and planning are timed together. Run with a fixed -benchtime=20x.
func BenchmarkP09IntegratedPlanning(b *testing.B) {
	b.ReportAllocs()
	samples := make([]time.Duration, 0, min(b.N, 10000))
	for range b.N {
		b.StopTimer()
		e, _, p, _ := fixture(b)
		b.StartTimer()
		start := time.Now()
		if err := e.Ingest(context.Background(), p.Head, p.Pools, p.Policy, p.Economics); err != nil {
			b.Fatal(err)
		}
		found := false
		for range 20 {
			c, err := e.PlanCycle(context.Background(), 16, optimizer.NewSizeBudget(128))
			if err != nil {
				b.Fatal(err)
			}
			if len(c.Plans) > 0 {
				found = true
				break
			}
		}
		elapsed := time.Since(start)
		if !found {
			b.Fatal("no qualified plan")
		}
		if len(samples) < cap(samples) {
			samples = append(samples, elapsed)
		}
	}
	b.StopTimer()
	if len(samples) > 0 {
		slices.Sort(samples)
		for _, q := range []struct {
			p    int
			name string
		}{{50, "p50-ns"}, {95, "p95-ns"}, {99, "p99-ns"}} {
			b.ReportMetric(float64(samples[(len(samples)-1)*q.p/100].Nanoseconds()), q.name)
		}
	}
}

func TestDaemonObservedHeadSupersedesPendingIngestion(t *testing.T) {
	e, _, p, _ := fixture(t)
	ctx := context.Background()
	if !e.state.Observe(p.Head) {
		t.Fatal("initial observation rejected")
	}
	newer := p.Head
	newer.Hash = hash(99)
	if !e.state.Observe(newer) {
		t.Fatal("same-height replacement rejected")
	}
	if err := e.IngestObserved(ctx, p.Head, p.Pools, p.Policy, p.Economics); err == nil {
		t.Fatal("superseded head accepted")
	}
	if _, err := e.state.AdvanceAt(ctx, p.Pools, p.Head); err == nil {
		t.Fatal("old head consumed newer observation")
	}
	if s := e.state.Status(); s.Observed.Hash != newer.Hash || s.QueueDepth != 1 || s.Verified {
		t.Fatal("new observation lost", s)
	}
}

func TestExecutionSessionMissingServicesFailsClosed(t *testing.T) {
	var session *ExecutionSession
	if _, err := session.Execute(context.Background(), nil); err == nil {
		t.Fatal("missing session executed")
	}
	if _, _, err := session.Recover(context.Background(), common.Hash{}, 16); err == nil {
		t.Fatal("missing recovery accepted")
	}
}

func TestEnabledSessionRequiresReleaseAuthority(t *testing.T) {
	m := &mockExecution{}
	session := &ExecutionSession{Enabled: true, Lifecycle: &execution.Lifecycle{}, Authority: &Engine{},
		Simulator: m, Signer: m, Submitter: m, Receipts: receipt{}}
	if _, err := session.Execute(context.Background(), nil); err == nil {
		t.Fatal("enabled session accepted without release authority")
	}
}
