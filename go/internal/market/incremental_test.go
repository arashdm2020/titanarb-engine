package market

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/cache"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/nearmiss"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func TestUniverseFeedbackUsesDynamicMarketAssetsOnly(t *testing.T) {
	engine := &Engine{market: config.MarketConfig{ExecutionAssetNames: []string{"USDC"}, Tokens: map[string]config.Token{"USDC": {Symbol: "USDC"}, "DYN": {Symbol: "DYN"}}}}
	var asset string
	var evaluations, useful uint64
	engine.SetUniverseFeedback(func(a string, e, u uint64) { asset, evaluations, useful = a, e, u })
	engine.publishUniverseFeedback([]evaluatedRoute{{route: routes.Route{Symbols: []string{"USDC", "DYN", "USDC"}}, quoteSuccessful: true, nearMiss: &nearmiss.Record{Score: 3000}}})
	if asset != "DYN" || evaluations != 1 || useful != 1 {
		t.Fatalf("feedback=%s %d %d", asset, evaluations, useful)
	}
}

func TestQueuedMarketConfigAppliesAtomicallyWithoutExecutionExpansion(t *testing.T) {
	base := config.MarketConfig{ExecutionAssetNames: []string{"USDC"}, Tokens: map[string]config.Token{"USDC": {Symbol: "USDC"}}}
	e := &Engine{market: base, executionAssets: []string{"USDC"}}
	next := base
	next.Tokens = map[string]config.Token{"USDC": {Symbol: "USDC"}, "DYN": {Symbol: "DYN"}}
	next.MarketAssetNames = []string{"USDC", "DYN"}
	e.QueueMarketConfig(next)
	if e.market.Tokens["DYN"].Symbol != "" {
		t.Fatal("pending config leaked before cycle boundary")
	}
	if !e.applyPendingMarket() {
		t.Fatal("pending config not applied")
	}
	if got := strings.Join(e.market.ExecutionAssets(), ","); got != "USDC" {
		t.Fatalf("execution assets changed: %s", got)
	}
	if got := strings.Join(e.market.MarketAssets(), ","); got != "DYN,USDC" {
		t.Fatalf("market assets=%s", got)
	}
}

func TestLiveMarketAllowsOnlyAdmittedDynamicPairEdges(t *testing.T) {
	base := config.MarketConfig{
		ExecutionAssetNames: []string{"USDC"},
		Tokens: map[string]config.Token{
			"USDC": {Symbol: "USDC", Address: "0x0000000000000000000000000000000000000001"},
		},
	}
	e := &Engine{market: base, executionAssets: []string{"USDC"}}
	next := cloneTestMarket(base)
	next.Tokens["DYN_A"] = config.Token{Symbol: "DYN_A", Address: "0x0000000000000000000000000000000000000002"}
	next.Tokens["DYN_B"] = config.Token{Symbol: "DYN_B", Address: "0x0000000000000000000000000000000000000003"}
	next.MarketAssetNames = []string{"USDC", "DYN_A", "DYN_B"}
	e.QueueLiveMarket(next, []string{"0x0000000000000000000000000000000000000001:0x0000000000000000000000000000000000000002"}, []string{"DYN_A", "DYN_B"})
	if !e.applyPendingMarket() {
		t.Fatal("pending live graph not applied")
	}
	if !e.marketPairAllowed("USDC", "DYN_A") {
		t.Fatal("admitted edge rejected")
	}
	if e.marketPairAllowed("USDC", "DYN_B") || e.marketPairAllowed("DYN_A", "DYN_B") {
		t.Fatal("unadmitted dynamic edge accepted")
	}
}

func TestRepeatedLiveMarketSnapshotIsNoop(t *testing.T) {
	base := config.MarketConfig{
		ExecutionAssetNames: []string{"USDC"},
		MarketAssetNames:    []string{"USDC", "DYN"},
		Tokens: map[string]config.Token{
			"USDC": {Symbol: "USDC", Address: "0x0000000000000000000000000000000000000001"},
			"DYN":  {Symbol: "DYN", Address: "0x0000000000000000000000000000000000000002"},
		},
	}
	pairKeys := []string{"0x0000000000000000000000000000000000000001:0x0000000000000000000000000000000000000002"}
	e := &Engine{market: base, executionAssets: []string{"USDC"}, livePairKeys: map[string]struct{}{pairKeys[0]: {}}, liveDynamic: map[string]struct{}{"DYN": {}}}
	e.QueueLiveMarket(cloneTestMarket(base), pairKeys, []string{"DYN"})
	if e.applyPendingMarket() {
		t.Fatal("identical live market snapshot triggered reconciliation")
	}
	if e.forceFull {
		t.Fatal("noop snapshot set forceFull")
	}
}

func TestRoutePairQualityPenalizesWeakestEdge(t *testing.T) {
	e := &Engine{market: config.MarketConfig{Tokens: map[string]config.Token{
		"A": {Address: "a"}, "B": {Address: "b"}, "C": {Address: "c"},
	}}}
	e.pairScore = func(a, b string) (float64, bool) {
		key := a + b
		if key == "ca" || key == "ac" {
			return 10, true
		}
		return 90, true
	}
	weak := e.routePairQuality(routes.Route{Symbols: []string{"A", "B", "C", "A"}})
	strong := e.routePairQuality(routes.Route{Symbols: []string{"A", "B", "A"}})
	if weak >= strong || weak >= 50 {
		t.Fatalf("weak edge was hidden: weak=%f strong=%f", weak, strong)
	}
}

func cloneTestMarket(in config.MarketConfig) config.MarketConfig {
	out := in
	out.Tokens = make(map[string]config.Token, len(in.Tokens))
	for key, token := range in.Tokens {
		out.Tokens[key] = token
	}
	return out
}

func TestRoutesAffectedByDirtyPool(t *testing.T) {
	p1 := pools.Pool{Address: "0x0000000000000000000000000000000000000001"}
	p2 := pools.Pool{Address: "0x0000000000000000000000000000000000000002"}
	all := []routes.Route{
		{Symbols: []string{"A", "B", "A"}, Hops: []pools.Pool{p1, p1}},
		{Symbols: []string{"C", "D", "C"}, Hops: []pools.Pool{p2, p2}},
	}
	affected := routesAffectedBy(all, map[string]struct{}{p1.Address: {}}, false)
	if len(affected) != 1 || affected[0].Symbols[0] != "A" {
		t.Fatalf("dirty routing mismatch: %#v", affected)
	}
	if got := routesAffectedBy(all, nil, true); len(got) != 2 {
		t.Fatalf("full reconciliation returned %d routes", len(got))
	}
}

func TestPoolChangedUsesMutableState(t *testing.T) {
	before := pools.Pool{Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20)}
	if poolChanged(before, before) {
		t.Fatal("identical state marked dirty")
	}
	after := before
	after.SqrtPriceX96 = big.NewInt(21)
	if !poolChanged(before, after) {
		t.Fatal("price change not marked dirty")
	}
}

func TestChangedPoolAddressesOnlyInvalidatesChangedState(t *testing.T) {
	unchanged := pools.Pool{Address: "0x1", Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20)}
	changedBefore := pools.Pool{Address: "0x2", Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20)}
	changedAfter := changedBefore
	changedAfter.SqrtPriceX96 = big.NewInt(21)
	added := pools.Pool{Address: "0x3", Liquidity: big.NewInt(1), SqrtPriceX96: big.NewInt(1)}
	removed := pools.Pool{Address: "0x4", Liquidity: big.NewInt(1), SqrtPriceX96: big.NewInt(1)}
	dirty := changedPoolAddresses([]pools.Pool{unchanged, changedBefore, removed}, []pools.Pool{unchanged, changedAfter, added})
	if len(dirty) != 3 {
		t.Fatalf("unexpected dirty set: %+v", dirty)
	}
	if _, ok := dirty["0x1"]; ok {
		t.Fatal("unchanged pool was invalidated")
	}
	for _, address := range []string{"0x2", "0x3", "0x4"} {
		if _, ok := dirty[address]; !ok {
			t.Fatalf("missing dirty pool %s", address)
		}
	}
}

func TestUnchangedLoggedPoolCanBeRemovedFromDirtySet(t *testing.T) {
	p := pools.Pool{Address: "0x0000000000000000000000000000000000000001", Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20)}
	dirty := map[string]struct{}{p.Address: {}}
	if !poolChanged(p, p) {
		delete(dirty, p.Address)
	}
	if len(dirty) != 0 {
		t.Fatalf("unchanged logged pool remained dirty: %+v", dirty)
	}
}

func TestIdleCycleDoesNotAdvanceFullReconcileCounter(t *testing.T) {
	if shouldAdvanceFullReconcileCounter(nil) {
		t.Fatal("nil dirty set advanced full reconcile counter")
	}
	if shouldAdvanceFullReconcileCounter(map[string]struct{}{}) {
		t.Fatal("empty dirty set advanced full reconcile counter")
	}
	if !shouldAdvanceFullReconcileCounter(map[string]struct{}{"0x1": {}}) {
		t.Fatal("dirty set did not advance full reconcile counter")
	}
}

func TestPeriodicFullReconcileNeverDisablesStaleWorkCancellation(t *testing.T) {
	engine := &Engine{routeCache: []routes.Route{{Symbols: []string{"USDC", "WETH", "USDC"}}}, lastMaxHops: 4, lastMaxRoutes: 256, cyclesSinceFull: 2_399}
	options := DefaultSearchOptions()
	if engine.RequiresFullReconcile(4, 256, options) {
		t.Fatal("checkpointed reconciliation must remain cancellable")
	}
	engine.cyclesSinceFull = 2_400
	if engine.RequiresFullReconcile(4, 256, options) {
		t.Fatal("periodic reconciliation disabled stale-work cancellation")
	}
}

func TestReconciliationCheckpointBuildsBoundedCanonicalJobs(t *testing.T) {
	engine := &Engine{market: config.MarketConfig{Tokens: map[string]config.Token{
		"A": {Symbol: "A", Address: "0x1"}, "B": {Symbol: "B", Address: "0x2"}, "C": {Symbol: "C", Address: "0x3"},
	}, MarketAssetNames: []string{"A", "B", "C"}}, discoverer: pools.NewDiscoverer(nil, "", "", []uint32{100, 500})}
	engine.startReconciliation(4, 256)
	// Three canonical pairs, each split into two Uniswap fee units plus one
	// Camelot unit.
	if engine.reconciliation == nil || len(engine.reconciliation.jobs) != 9 || engine.reconciliation.next != 0 {
		t.Fatalf("unexpected reconciliation checkpoint: %+v", engine.reconciliation)
	}
	if got := DefaultSearchOptions().Normalized().ReconcileBatchPairs; got != 4 {
		t.Fatalf("default reconciliation batch=%d want 4", got)
	}
}

func TestDefaultReconciliationBatchIsBounded(t *testing.T) {
	if got := DefaultSearchOptions().Normalized().ReconcileBatchPairs; got != 4 {
		t.Fatalf("default reconciliation batch=%d want 4", got)
	}
	options := DefaultSearchOptions()
	options.ReconcileBatchPairs = 99
	if got := options.Normalized().ReconcileBatchPairs; got != 8 {
		t.Fatalf("bounded reconciliation batch=%d want 8", got)
	}
}

func TestIncrementalRefreshBatchesSmallBlockDeltas(t *testing.T) {
	if !shouldDeferIncrementalRefresh(100, 107, 8) {
		t.Fatal("small block delta should be batched")
	}
	if shouldDeferIncrementalRefresh(100, 108, 8) {
		t.Fatal("batch boundary should refresh")
	}
	if shouldDeferIncrementalRefresh(0, 1, 8) {
		t.Fatal("first observed block must not be deferred")
	}
}

func TestRefreshRoutesDropsInactivePool(t *testing.T) {
	p := pools.Pool{Address: "0x0000000000000000000000000000000000000001", Liquidity: big.NewInt(10)}
	route := routes.Route{Symbols: []string{"A", "B", "A"}, Hops: []pools.Pool{p, p}}
	if got := refreshRoutes([]routes.Route{route}, nil); len(got) != 0 {
		t.Fatalf("route using inactive pool remained executable: %#v", got)
	}
	if got := refreshRoutes([]routes.Route{route}, []pools.Pool{p}); len(got) != 1 {
		t.Fatalf("active route was removed: %#v", got)
	}
}

type incrementalFakeCaller struct {
	logDirty     map[string]struct{}
	failRefresh  map[string]struct{}
	liquidity    *big.Int
	sqrtPriceX96 *big.Int
}

func (f *incrementalFakeCaller) BlockNumber(context.Context) (uint64, error) { return 1, nil }

func (f *incrementalFakeCaller) EthCall(_ context.Context, call map[string]string) (string, error) {
	address := strings.ToLower(call["to"])
	if _, fail := f.failRefresh[address]; fail {
		return "", errors.New("pool refresh failed")
	}
	switch call["data"] {
	case dex.StaticCall("liquidity()"):
		return testResponse(testWord(f.liquidity)), nil
	case dex.StaticCall("slot0()"):
		return testResponse(testWord(f.sqrtPriceX96)), nil
	case dex.StaticCall("globalState()"):
		return testResponse(testWord(f.sqrtPriceX96)), nil
	default:
		return "", errors.New("unexpected eth_call")
	}
}

func (f *incrementalFakeCaller) Call(_ context.Context, method string, _ any, out any) error {
	if method != "eth_getLogs" {
		return errors.New("unexpected method")
	}
	logs := make([]struct {
		Address     string   `json:"address"`
		Data        string   `json:"data"`
		Topics      []string `json:"topics"`
		BlockNumber string   `json:"blockNumber"`
	}, 0, len(f.logDirty))
	for address := range f.logDirty {
		logs = append(logs, struct {
			Address     string   `json:"address"`
			Data        string   `json:"data"`
			Topics      []string `json:"topics"`
			BlockNumber string   `json:"blockNumber"`
		}{Address: address})
	}
	target := out.(*[]struct {
		Address     string   `json:"address"`
		Data        string   `json:"data"`
		Topics      []string `json:"topics"`
		BlockNumber string   `json:"blockNumber"`
	})
	*target = logs
	return nil
}

func testWord(v *big.Int) string {
	if v == nil {
		v = big.NewInt(0)
	}
	return fmt.Sprintf("%064x", v)
}

func testResponse(words ...string) string {
	return "0x" + strings.Join(words, "")
}

func TestIncrementalRefreshIsolatesFailedPoolRefresh(t *testing.T) {
	p1 := pools.Pool{Address: "0x0000000000000000000000000000000000000001", DEX: pools.UniswapV3, Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20), LastUpdatedBlock: 10}
	p2 := pools.Pool{Address: "0x0000000000000000000000000000000000000002", DEX: pools.UniswapV3, Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20), LastUpdatedBlock: 10}
	c := cache.NewPoolCache(nil)
	c.Put(p1)
	c.Put(p2)
	caller := &incrementalFakeCaller{
		logDirty:     map[string]struct{}{strings.ToLower(p1.Address): {}, strings.ToLower(p2.Address): {}},
		failRefresh:  map[string]struct{}{strings.ToLower(p2.Address): {}},
		liquidity:    big.NewInt(10),
		sqrtPriceX96: big.NewInt(21),
	}
	d := pools.NewDiscoverer(caller, "", "", nil)
	engine := &Engine{discoverer: d, cache: c, discoveryWorkers: 1}
	dirty, stats, err := engine.incrementalRefresh(context.Background(), 11, 12, nil)
	if err != nil {
		t.Fatal(err)
	}
	if stats.PoolsAttempted != 2 || stats.PoolsSucceeded != 1 || stats.PoolsFailed != 1 || !stats.MarketStateIncomplete {
		t.Fatalf("stats=%+v", stats)
	}
	if _, ok := stats.UnresolvedDirty[strings.ToLower(p2.Address)]; !ok {
		t.Fatalf("failed pool not unresolved: %+v", stats.UnresolvedDirty)
	}
	if _, ok := dirty[strings.ToLower(p1.Address)]; !ok {
		t.Fatalf("successful changed pool not dirty: %+v", dirty)
	}
}

func TestRoutesWithoutUnresolvedPools(t *testing.T) {
	p1 := pools.Pool{Address: "0x0000000000000000000000000000000000000001"}
	p2 := pools.Pool{Address: "0x0000000000000000000000000000000000000002"}
	all := []routes.Route{
		{Symbols: []string{"A", "B", "A"}, Hops: []pools.Pool{p1}},
		{Symbols: []string{"A", "C", "A"}, Hops: []pools.Pool{p2}},
	}
	filtered := routesWithoutPools(all, map[string]struct{}{strings.ToLower(p2.Address): {}})
	if len(filtered) != 1 || filtered[0].Symbols[1] != "B" {
		t.Fatalf("filtered routes=%+v", filtered)
	}
}

func TestMarketStateSyncCheckpointsContiguousChunks(t *testing.T) {
	p := pools.Pool{Address: "0x0000000000000000000000000000000000000001", DEX: pools.UniswapV3, Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20), LastUpdatedBlock: 100}
	c := cache.NewPoolCache(nil)
	c.Put(p)
	caller := &syncFakeCaller{failOnCall: 2, dirtyAddress: strings.ToLower(p.Address)}
	engine := &Engine{discoverer: pools.NewDiscoverer(caller, "", "", nil), cache: c, discoveryWorkers: 1, pendingDirty: make(map[string]struct{})}
	engine.setLastStateBlock(100)
	options := DefaultSearchOptions()
	options.SyncMaxChunksPerIteration = 2
	snapshot := engine.advanceMarketStateSync(context.Background(), 121, options)
	if snapshot.CheckpointBlock != 105 || engine.currentDirtyScanBlock() != 105 {
		t.Fatalf("checkpoint=%d scan=%d snapshot=%+v", snapshot.CheckpointBlock, engine.currentDirtyScanBlock(), snapshot)
	}
	if snapshot.ChunksAttempted != 2 || snapshot.ChunksSucceeded != 1 || snapshot.ChunksFailed != 1 {
		t.Fatalf("unexpected chunk stats: %+v", snapshot)
	}
	if _, ok := engine.pendingDirtySnapshot()[strings.ToLower(p.Address)]; !ok {
		t.Fatal("dirty address from successful chunk was not preserved")
	}
}

func TestMarketStateSyncResumesAtCheckpointPlusOne(t *testing.T) {
	p := pools.Pool{Address: "0x0000000000000000000000000000000000000001", DEX: pools.UniswapV3, Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20), LastUpdatedBlock: 100}
	c := cache.NewPoolCache(nil)
	c.Put(p)
	caller := &syncFakeCaller{failOnCall: 2, dirtyAddress: strings.ToLower(p.Address)}
	engine := &Engine{discoverer: pools.NewDiscoverer(caller, "", "", nil), cache: c, discoveryWorkers: 1, pendingDirty: make(map[string]struct{})}
	engine.setLastStateBlock(100)
	options := DefaultSearchOptions()
	options.SyncMaxChunksPerIteration = 2
	engine.advanceMarketStateSync(context.Background(), 121, options)
	caller.failOnCall = 0
	engine.advanceMarketStateSync(context.Background(), 121, options)
	if len(caller.ranges) < 3 {
		t.Fatalf("ranges=%+v", caller.ranges)
	}
	if caller.ranges[2] != [2]uint64{106, 110} {
		t.Fatalf("did not resume at checkpoint+1: %+v", caller.ranges)
	}
}

func TestAckPendingDirtyKeepsUnresolvedAndDedupes(t *testing.T) {
	engine := &Engine{pendingDirty: map[string]struct{}{"0x1": {}, "0x2": {}}}
	engine.ackPendingDirty(map[string]struct{}{"0x1": {}, "0x2": {}}, map[string]struct{}{"0x2": {}})
	pending := engine.pendingDirtySnapshot()
	if _, ok := pending["0x1"]; ok {
		t.Fatalf("resolved dirty remained pending: %+v", pending)
	}
	if _, ok := pending["0x2"]; !ok {
		t.Fatalf("unresolved dirty was removed: %+v", pending)
	}
}

func TestDecisionCycleWithSyncDoesNotTriggerHistoricalGetLogs(t *testing.T) {
	p := pools.Pool{Address: "0x0000000000000000000000000000000000000001", DEX: pools.UniswapV3, Liquidity: big.NewInt(10), SqrtPriceX96: big.NewInt(20), LastUpdatedBlock: 100}
	c := cache.NewPoolCache(nil)
	c.Put(p)
	caller := &syncFakeCaller{dirtyAddress: strings.ToLower(p.Address)}
	engine := &Engine{
		discoverer:       pools.NewDiscoverer(caller, "", "", nil),
		cache:            c,
		discoveryWorkers: 1,
		pendingDirty:     map[string]struct{}{},
		routeCache:       []routes.Route{{Symbols: []string{"A", "B", "A"}, Hops: []pools.Pool{p}}},
		lastMaxHops:      4,
		lastMaxRoutes:    256,
	}
	engine.setLastStateBlock(100)
	engine.syncMu.Lock()
	engine.syncRunning = true
	engine.dirtyScanBlock = 100
	engine.syncMu.Unlock()
	report, err := engine.CycleAtWithSearchOptions(context.Background(), 1000, 2, 1, 0, DefaultSearchOptions())
	if err != nil {
		t.Fatal(err)
	}
	if len(caller.ranges) != 0 {
		t.Fatalf("decision cycle performed getLogs despite sync worker: %+v", caller.ranges)
	}
	if report.NoQuoteReason != "market_state_sync_lagging" {
		t.Fatalf("no_quote_reason=%s", report.NoQuoteReason)
	}
	if report.Decisions.Active || report.Decisions.AppliedState != 100 || report.Decisions.ObservedHead != 1000 || report.Decisions.StateReady {
		t.Fatalf("empty cycle confused observed and applied state: %+v", report.Decisions)
	}
}

type syncFakeCaller struct {
	failOnCall   int
	calls        int
	dirtyAddress string
	ranges       [][2]uint64
}

func (f *syncFakeCaller) BlockNumber(context.Context) (uint64, error) { return 1, nil }

func (f *syncFakeCaller) EthCall(_ context.Context, _ map[string]string) (string, error) {
	return testResponse(testWord(big.NewInt(10))), nil
}

func (f *syncFakeCaller) Call(_ context.Context, method string, params any, out any) error {
	if method != "eth_getLogs" {
		return errors.New("unexpected method")
	}
	f.calls++
	if list, ok := params.([]any); ok && len(list) == 1 {
		if filter, ok := list[0].(map[string]any); ok {
			from, _ := strconv.ParseUint(strings.TrimPrefix(filter["fromBlock"].(string), "0x"), 16, 64)
			to, _ := strconv.ParseUint(strings.TrimPrefix(filter["toBlock"].(string), "0x"), 16, 64)
			f.ranges = append(f.ranges, [2]uint64{from, to})
		}
	}
	if f.failOnCall > 0 && f.calls == f.failOnCall {
		return errors.New("provider range limit")
	}
	target := out.(*[]struct {
		Address     string   `json:"address"`
		Data        string   `json:"data"`
		Topics      []string `json:"topics"`
		BlockNumber string   `json:"blockNumber"`
	})
	*target = append(*target, struct {
		Address     string   `json:"address"`
		Data        string   `json:"data"`
		Topics      []string `json:"topics"`
		BlockNumber string   `json:"blockNumber"`
	}{Address: f.dirtyAddress})
	return nil
}

func TestCapLoanMaxUsesAaveLiquidityAsUpperBound(t *testing.T) {
	configured := big.NewInt(1_000)
	if got := capLoanMax(configured, big.NewInt(250)); got.Cmp(big.NewInt(250)) != 0 {
		t.Fatalf("available liquidity did not cap max: %s", got)
	}
	if got := capLoanMax(configured, big.NewInt(2_000)); got.Cmp(configured) != 0 {
		t.Fatalf("larger liquidity expanded max: %s", got)
	}
	if got := capLoanMax(configured, nil); got.Cmp(configured) != 0 {
		t.Fatalf("nil liquidity changed max: %s", got)
	}
}

func TestBoundedRoutesCapsHotPathWork(t *testing.T) {
	var candidates []routes.Route
	for i := 0; i < maxEvaluationRoutesPerAsset+5; i++ {
		candidates = append(candidates, routes.Route{Symbols: []string{"A", "B", "A"}})
	}
	if got := boundedRoutes(candidates, maxEvaluationRoutesPerAsset); len(got) != maxEvaluationRoutesPerAsset {
		t.Fatalf("evaluation candidates were not capped: %d", len(got))
	}
	if got := boundedRoutes(candidates, maxOptimizerRoutesPerAsset); len(got) != maxOptimizerRoutesPerAsset {
		t.Fatalf("optimizer candidates were not capped: %d", len(got))
	}
}

func TestSelectOptimizerCandidatesPrefersBestNearMisses(t *testing.T) {
	closeMiss := &nearmiss.Record{GapToProfit: big.NewInt(1), MinProfit: big.NewInt(10), NetProfit: big.NewInt(-9)}
	evaluated := []evaluatedRoute{
		{route: routes.Route{Symbols: []string{"ARB", "USDC", "ARB"}}, score: big.NewInt(-50), nearMiss: closeMiss},
		{route: routes.Route{Symbols: []string{"WETH", "ARB", "WETH"}}, score: big.NewInt(10), nearMiss: closeMiss},
		{route: routes.Route{Symbols: []string{"USDC", "WETH", "USDC"}}, score: big.NewInt(10), nearMiss: closeMiss},
		{route: routes.Route{Symbols: []string{"USDT", "ARB", "USDT"}}, score: big.NewInt(-5), nearMiss: closeMiss},
	}

	selected := selectOptimizerCandidates(evaluated, 2)
	if len(selected) != 2 {
		t.Fatalf("selected %d optimizer candidates", len(selected))
	}

	got := []string{selected[0].route.String(), selected[1].route.String()}
	want := []string{"USDC -> WETH -> USDC", "WETH -> ARB -> WETH"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("candidate %d mismatch: got %q want %q", i, got[i], want[i])
		}
	}
}

func TestSelectOptimizerCandidatesUsesRouteScoreBeforeRawProfit(t *testing.T) {
	closeMiss := &nearmiss.Record{GapToProfit: big.NewInt(1), MinProfit: big.NewInt(10), NetProfit: big.NewInt(-9)}
	evaluated := []evaluatedRoute{
		{route: routes.Route{Symbols: []string{"USDC", "WETH", "USDC"}}, score: big.NewInt(100), routeScore: 1_000, nearMiss: closeMiss},
		{route: routes.Route{Symbols: []string{"ARB", "WETH", "ARB"}}, score: big.NewInt(50), routeScore: 5_000, nearMiss: closeMiss},
	}
	selected := selectOptimizerCandidates(evaluated, 1)
	if len(selected) != 1 || selected[0].route.String() != "ARB -> WETH -> ARB" {
		t.Fatalf("route score did not drive optimizer priority: %+v", selected)
	}
}

func TestSamplesForScoreAllocatesMoreBudgetToHighScoreRoutes(t *testing.T) {
	base := 8
	high := samplesForScore(4_500, base, 3)
	low := samplesForScore(1_000, base, 3)
	if high != base || low != 2 {
		t.Fatalf("unexpected sample allocation high=%d base=%d low=%d", high, base, low)
	}
}

func TestBoundRoutesByQuoteCostEnforcesHopQuoteBudget(t *testing.T) {
	twoHop := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, "1", "2")
	threeHop := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3, pools.UniswapV3}, "3", "4", "5")
	selected, used := boundRoutesByQuoteCost([]routes.Route{threeHop, twoHop, twoHop}, 5)
	if used != 5 || len(selected) != 2 {
		t.Fatalf("quote budget mismatch used=%d selected=%d", used, len(selected))
	}
}

func TestMergeNearMissesRetainsLatestEconomicsAcrossIdleCycle(t *testing.T) {
	old := nearmiss.Record{Route: "USDC -> WETH -> USDC", DEXPath: "uniswap_v3 -> camelot_v3", AmountIn: big.NewInt(1), GapToProfit: big.NewInt(10), Timestamp: time.Now().Add(-time.Minute)}
	newer := old
	newer.GapToProfit = big.NewInt(5)
	newer.Timestamp = time.Now()
	merged := mergeNearMisses([]nearmiss.Record{old}, []nearmiss.Record{newer}, 10)
	if len(merged) != 1 || merged[0].GapToProfit.Cmp(big.NewInt(5)) != 0 {
		t.Fatalf("rolling near miss mismatch: %+v", merged)
	}
	if idle := mergeNearMisses(merged, nil, 10); len(idle) != 1 {
		t.Fatalf("idle cycle erased near miss: %+v", idle)
	}
}

func TestOptimizerProbeStopsStructurallyBadRoute(t *testing.T) {
	candidate := optimizerCandidate{score: 1_000, minProfit: big.NewInt(1_000_000)}
	best := optimizer.OptimalLoan{NetProfit: big.NewInt(-1)}
	if !shouldStopOptimizerAfterProbe(candidate, best, big.NewInt(1_000_000_000)) {
		t.Fatal("low-score losing route should stop after probe")
	}
	best.NetProfit = big.NewInt(1)
	if shouldStopOptimizerAfterProbe(candidate, best, big.NewInt(1_000_000_000)) {
		t.Fatal("positive probe result must remain eligible")
	}
}

func TestSelectOptimizerCandidatesSkipsFarBelowThreshold(t *testing.T) {
	route := routes.Route{Symbols: []string{"USDC", "ARB", "USDC"}}
	far := &nearmiss.Record{GapToProfit: big.NewInt(100), MinProfit: big.NewInt(10), NetProfit: big.NewInt(-90)}
	if got := selectOptimizerCandidates([]evaluatedRoute{{route: route, score: big.NewInt(-90), routeScore: 6_000, nearMiss: far}}, 1); len(got) != 0 {
		t.Fatalf("far-below route received optimizer budget: %+v", got)
	}
	close := &nearmiss.Record{GapToProfit: big.NewInt(20), MinProfit: big.NewInt(10), NetProfit: big.NewInt(-10)}
	if got := selectOptimizerCandidates([]evaluatedRoute{{route: route, score: big.NewInt(-10), routeScore: 6_000, nearMiss: close}}, 1); len(got) != 1 {
		t.Fatalf("near-threshold route did not receive optimizer budget: %+v", got)
	}
}

func TestSearchOptionsNormalizeToSafeDefaults(t *testing.T) {
	got := (SearchOptions{}).Normalized()
	defaults := DefaultSearchOptions()
	if got != defaults {
		t.Fatalf("zero search options did not normalize to defaults: got %#v want %#v", got, defaults)
	}
}

func TestSearchOptionsPreserveExplicitRollbackFlags(t *testing.T) {
	got := (SearchOptions{OptimizationFlagsSet: true, PersistentQuoteCache: false, AdaptiveOptimizer: false, EarlyStop: false}).Normalized()
	if got.PersistentQuoteCache || got.AdaptiveOptimizer || got.EarlyStop {
		t.Fatalf("rollback flags were overwritten: %#v", got)
	}
}

func TestRefineOptimizerRangeNarrowsAroundProbeWinner(t *testing.T) {
	minimum, maximum := refineOptimizerRange(big.NewInt(100), big.NewInt(900), big.NewInt(500))
	if minimum.Cmp(big.NewInt(300)) != 0 || maximum.Cmp(big.NewInt(700)) != 0 {
		t.Fatalf("unexpected refined range: %s..%s", minimum, maximum)
	}
}

func TestScoreDecilesRelatePreQuoteScoreToGap(t *testing.T) {
	input := []evaluatedRoute{
		{route: routes.Route{Symbols: []string{"A", "B", "A"}}, preQuoteScore: 9_000, quoteSuccessful: true, nearMiss: &nearmiss.Record{GapToProfit: big.NewInt(1), MinProfit: big.NewInt(10)}},
		{route: routes.Route{Symbols: []string{"C", "D", "C"}}, preQuoteScore: 1_000, quoteSuccessful: true, nearMiss: &nearmiss.Record{GapToProfit: big.NewInt(9), MinProfit: big.NewInt(10)}},
	}
	quality := scoreDecileQuality(input)
	if quality["d1"]["best_gap_to_threshold_bps"].(float64) >= quality["d6"]["best_gap_to_threshold_bps"].(float64) {
		t.Fatalf("score deciles did not preserve economic ordering: %+v", quality)
	}
}

func TestSelectEvaluationCandidatesCrossVenueRanksHigherWhenSignalsEqual(t *testing.T) {
	engine := &Engine{routeMemory: nearmiss.NewRouteMemory(16)}
	same := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.UniswapV3}, "1", "2")
	cross := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, "3", "4")
	selected, stats := engine.selectEvaluationCandidates([]routes.Route{same, cross}, SearchOptions{EvaluationRoutesPerAsset: 1, ExploreRatioBPS: 0}.Normalized(), nil, 1, 100)
	if len(selected) != 1 || routeKey(selected[0]) != routeKey(cross) {
		t.Fatalf("cross-venue route was not selected first: %+v", selected)
	}
	if stats.CrossVenue != 1 || stats.SameDEX != 0 || stats.Exploit != 1 {
		t.Fatalf("selection telemetry mismatch: %+v", stats)
	}
}

func TestSelectEvaluationCandidatesSameDEXRemainsEligible(t *testing.T) {
	engine := &Engine{routeMemory: nearmiss.NewRouteMemory(16)}
	same := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.UniswapV3}, "1", "2")
	selected, stats := engine.selectEvaluationCandidates([]routes.Route{same}, SearchOptions{EvaluationRoutesPerAsset: 4, ExploreRatioBPS: 0}.Normalized(), nil, 1, 100)
	if len(selected) != 1 || routeKey(selected[0]) != routeKey(same) {
		t.Fatalf("same-DEX route was incorrectly excluded: %+v", selected)
	}
	if stats.SameDEX != 1 {
		t.Fatalf("same-DEX telemetry mismatch: %+v", stats)
	}
}

func TestSelectEvaluationCandidatesHistoricalNearMissImprovesPriority(t *testing.T) {
	engine := &Engine{routeMemory: nearmiss.NewRouteMemory(16)}
	near := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, "1", "2")
	unknown := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, "3", "4")
	engine.routeMemory.Observe(routeKey(near), nearmiss.Record{CrossVenue: true, QuoteSuccessful: true, SufficientLiquidity: true, HopCount: 2, GapToProfit: big.NewInt(1_000), Score: 5_000}, 90)
	selected, _ := engine.selectEvaluationCandidates([]routes.Route{unknown, near}, SearchOptions{EvaluationRoutesPerAsset: 1, ExploreRatioBPS: 0}.Normalized(), nil, 1, 100)
	if len(selected) != 1 || routeKey(selected[0]) != routeKey(near) {
		t.Fatalf("near-miss history did not drive pre-quote priority: %+v", selected)
	}
}

func TestSelectEvaluationCandidatesExploresUnseenRoutes(t *testing.T) {
	engine := &Engine{routeMemory: nearmiss.NewRouteMemory(16)}
	known := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, "1", "2")
	unseen := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.UniswapV3}, "3", "4")
	engine.routeMemory.Observe(routeKey(known), nearmiss.Record{CrossVenue: true, QuoteSuccessful: true, SufficientLiquidity: true, HopCount: 2, GapToProfit: big.NewInt(1_000), Score: 6_000}, 90)
	selected, stats := engine.selectEvaluationCandidates([]routes.Route{known, unseen}, SearchOptions{EvaluationRoutesPerAsset: 2, ExploreRatioBPS: 5_000}.Normalized(), nil, 1, 100)
	if len(selected) != 2 {
		t.Fatalf("selection did not fill budget: %+v", selected)
	}
	if stats.Explore != 1 || routeKey(selected[1]) != routeKey(unseen) {
		t.Fatalf("unseen route did not receive exploration slot: selected=%+v stats=%+v", selected, stats)
	}
}

func TestSelectEvaluationCandidatesNoDuplicateRoutes(t *testing.T) {
	engine := &Engine{routeMemory: nearmiss.NewRouteMemory(16)}
	route := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, "1", "2")
	selected, _ := engine.selectEvaluationCandidates([]routes.Route{route, route, route}, SearchOptions{EvaluationRoutesPerAsset: 3, ExploreRatioBPS: 5_000}.Normalized(), nil, 1, 100)
	if len(selected) != 1 {
		t.Fatalf("duplicate route admitted: %d", len(selected))
	}
}

func TestSelectEvaluationCandidatesDisabledUsesLegacyOrder(t *testing.T) {
	engine := &Engine{routeMemory: nearmiss.NewRouteMemory(16)}
	same := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.UniswapV3}, "1", "2")
	cross := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, "3", "4")
	selected, _ := engine.selectEvaluationCandidates([]routes.Route{same, cross}, SearchOptions{EvaluationRoutesPerAsset: 1, DisablePreQuoteRanking: true, ExploreRatioBPS: 5_000}.Normalized(), nil, 1, 100)
	if len(selected) != 1 || routeKey(selected[0]) != routeKey(same) {
		t.Fatalf("disabled scorer did not preserve legacy first route: %+v", selected)
	}
}

func TestPreQuoteSelectionImprovesCandidateClassWithoutIncreasingBudget(t *testing.T) {
	engine := &Engine{routeMemory: nearmiss.NewRouteMemory(128)}
	var candidates []routes.Route
	for i := 0; i < 12; i++ {
		candidates = append(candidates, testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.UniswapV3}, string(rune('a'+i)), string(rune('m'+i))))
	}
	for i := 0; i < 12; i++ {
		route := testRoute("USDC", []pools.DEX{pools.UniswapV3, pools.CamelotV3}, string(rune('A'+i)), string(rune('M'+i)))
		engine.routeMemory.Observe(routeKey(route), nearmiss.Record{CrossVenue: true, QuoteSuccessful: true, SufficientLiquidity: true, HopCount: 2, GapToProfit: big.NewInt(1_000), Score: 5_000}, 90)
		candidates = append(candidates, route)
	}
	legacy, legacyStats := engine.selectEvaluationCandidates(candidates, SearchOptions{EvaluationRoutesPerAsset: 8, DisablePreQuoteRanking: true, ExploreRatioBPS: 2_000}.Normalized(), nil, 1, 100)
	updated, updatedStats := engine.selectEvaluationCandidates(candidates, SearchOptions{EvaluationRoutesPerAsset: 8, ExploreRatioBPS: 2_000}.Normalized(), nil, 1, 100)
	if len(legacy) != len(updated) || len(updated) != 8 {
		t.Fatalf("selection changed quote budget: legacy=%d updated=%d", len(legacy), len(updated))
	}
	if updatedStats.CrossVenue <= legacyStats.CrossVenue {
		t.Fatalf("pre-quote selection did not improve cross-venue share: legacy=%+v updated=%+v", legacyStats, updatedStats)
	}
	if updatedStats.Explore == 0 {
		t.Fatalf("exploration slots were not used: %+v", updatedStats)
	}
}

func testRoute(start string, dexes []pools.DEX, suffixes ...string) routes.Route {
	symbols := []string{start}
	for i := range dexes {
		symbols = append(symbols, string(rune('A'+i)))
	}
	symbols[len(symbols)-1] = start
	hops := make([]pools.Pool, len(dexes))
	for i, dexName := range dexes {
		suffix := "0"
		if i < len(suffixes) {
			suffix = suffixes[i]
		}
		hops[i] = pools.Pool{Address: "0x000000000000000000000000000000000000000" + suffix, DEX: dexName, Liquidity: big.NewInt(1)}
	}
	return routes.Route{Symbols: symbols, Hops: hops}
}
