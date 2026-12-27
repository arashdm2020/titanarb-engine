package market

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/cache"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/routes"
)

var fixturePool = pools.Pool{
	Address: "0x0000000000000000000000000000000000000001",
	Token0:  "0x0000000000000000000000000000000000000002",
	Token1:  "0x0000000000000000000000000000000000000003",
	DEX:     pools.UniswapV3, Fee: 3000,
}

func fixtureHash(n uint64) common.Hash { return common.BigToHash(new(big.Int).SetUint64(n)) }

type stateFixture struct {
	headers         map[common.Hash]StateHeader
	prices          map[common.Hash]int64
	logs            map[common.Hash][]types.Log
	reject          common.Hash
	ticks           int
	entered, resume chan struct{}
}

func newStateFixture() *stateFixture {
	return &stateFixture{headers: make(map[common.Hash]StateHeader), prices: make(map[common.Hash]int64), logs: make(map[common.Hash][]types.Log)}
}

func (f *stateFixture) add(number, hash, parent uint64, price int64, touched bool) HeadObservation {
	h := StateAnchor{number, fixtureHash(hash), fixtureHash(parent)}
	f.headers[h.Hash] = StateHeader{StateAnchor: h}
	f.prices[h.Hash] = price
	f.logs[h.Hash] = []types.Log{}
	if touched {
		f.logs[h.Hash] = []types.Log{{BlockHash: h.Hash, BlockNumber: number, TxHash: fixtureHash(888), Address: common.HexToAddress(fixturePool.Address)}}
	}
	return HeadObservation{Number: number, Hash: h.Hash}
}

func (f *stateFixture) Header(ctx context.Context, hash common.Hash) (StateHeader, error) {
	h, ok := f.headers[hash]
	if !ok {
		return StateHeader{}, ErrStateGap
	}
	return h, ctx.Err()
}

func (f *stateFixture) Verify(ctx context.Context, h StateHeader) error {
	if h.Hash == f.reject {
		return ErrStateInconsistent
	}
	return ctx.Err()
}

func (f *stateFixture) Logs(ctx context.Context, h StateHeader) ([]types.Log, error) {
	if f.entered != nil {
		close(f.entered)
		select {
		case <-f.resume:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return f.logs[h.Hash], ctx.Err()
}

func (f *stateFixture) Pool(ctx context.Context, at StateAnchor, p pools.Pool, _ bool) (pools.Pool, error) {
	p.SqrtPriceX96 = big.NewInt(f.prices[at.Hash])
	p.Liquidity = big.NewInt(20)
	tick := int32(0)
	p.CurrentTick = &tick
	return p, ctx.Err()
}

func (f *stateFixture) Ticks(_ context.Context, at StateAnchor, _ pools.Pool) (*pools.TickState, error) {
	if f.ticks == 0 {
		return nil, nil
	}
	s := &pools.TickState{Hash: at.Hash, Spacing: 200, FirstWord: -18, Words: make([]common.Hash, f.ticks)}
	if f.ticks >= 19 {
		s.Words[17][0] = 0x80
		s.Words[18] = fixtureHash(2)
		s.Ticks = []pools.InitializedTick{
			{Index: -200, LiquidityGross: big.NewInt(20), LiquidityNet: big.NewInt(20)},
			{Index: 200, LiquidityGross: big.NewInt(20), LiquidityNet: big.NewInt(-20)},
		}
	}
	return s, nil
}

func openFixtureState(t testing.TB, path string, f StateSource) *CanonicalState {
	t.Helper()
	s, err := OpenCanonicalState(path, 998, "fixture-deployment", f)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func applyFixture(t testing.TB, s *CanonicalState, h HeadObservation) MarketSnapshot {
	t.Helper()
	if !s.Observe(h) {
		t.Fatal("head not accepted")
	}
	if _, err := s.Advance(context.Background(), []pools.Pool{fixturePool}); err != nil {
		t.Fatal(err)
	}
	return s.Snapshot()
}

func TestP05UnchangedStateAndCanonicalFreshness(t *testing.T) {
	f := newStateFixture()
	first := f.add(4996, 10, 9, 20, false)
	changed := f.add(4997, 11, 10, 30, true)
	unchanged := f.add(4998, 12, 11, 30, true)
	f.add(4999, 13, 12, 30, false)
	last := f.add(5000, 14, 13, 30, false)
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	applyFixture(t, s, first)
	applyFixture(t, s, changed)
	applyFixture(t, s, unchanged)
	view := applyFixture(t, s, last)
	p := view.Pools[0]
	if !view.Status.Verified || view.Status.ExecutableReady() || p.LastChangedBlock != 4997 ||
		p.LastVerifiedBlock != 5000 || p.VerifiedHash != last.Hash || p.VerifiedAt.IsZero() || p.SqrtPriceX96.Int64() != 30 ||
		forcedRouteSourceBlock(routes.Route{Hops: []pools.Pool{p}}) != 5000 {
		t.Fatalf("unexpected reconstructed freshness: %+v %+v", view.Status, p)
	}
	future := f.add(5001, 15, 14, 50, true)
	s.Observe(future)
	stale := s.Snapshot()
	if stale.Status.Verified || stale.Pools[0].FreshnessBlock() != 0 || stale.Status.LagBlocks != 1 ||
		stale.Status.Applied.Hash != last.Hash {
		t.Fatalf("unapplied head changed published freshness: %+v", stale.Status)
	}
}

func TestP05CoalescedHeadsBackfillAndGenerationAck(t *testing.T) {
	f := newStateFixture()
	base := f.add(1, 1, 100, 10, false)
	second := f.add(2, 2, 1, 20, true)
	third := f.add(3, 3, 2, 30, true)
	last := f.add(4, 4, 3, 30, false)
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	old := applyFixture(t, s, base)
	if !s.Observe(second) || !s.Observe(third) || !s.Observe(last) || s.Observe(last) {
		t.Fatal("head ordering")
	}
	if _, err := s.Advance(context.Background(), []pools.Pool{fixturePool}); err != nil {
		t.Fatal(err)
	}
	s.Ack(old.Dirty)
	next := s.Snapshot()
	if next.Pools[0].SqrtPriceX96.Int64() != 30 || next.Pools[0].LastChangedBlock != 3 || next.Status.Applied.Hash != last.Hash ||
		next.Status.Superseded < 2 || next.Status.Duplicates != 1 || next.Status.QueueDepth != 0 || len(next.Dirty) != 1 {
		t.Fatalf("backfill or ack mismatch: %+v %+v", next.Status, next.Dirty)
	}
	s.Ack(next.Dirty)
	if s.Status().DirtyBacklog != 0 {
		t.Fatal("current ack failed")
	}
}

func TestP05SameHeightAndDeepReorgRestart(t *testing.T) {
	f := newStateFixture()
	base := f.add(1, 1, 100, 10, false)
	f.add(2, 2, 1, 20, true)
	a := f.add(3, 3, 2, 30, true)
	same := f.add(3, 4, 2, 40, true)
	f.add(2, 5, 1, 50, true)
	deep := f.add(3, 6, 5, 50, false)
	path := filepath.Join(t.TempDir(), "state.json")
	s := openFixtureState(t, path, f)
	applyFixture(t, s, base)
	applyFixture(t, s, a)
	view := applyFixture(t, s, same)
	if view.Pools[0].SqrtPriceX96.Int64() != 40 || view.Status.Reorgs != 1 {
		t.Fatal(view.Status)
	}
	view = applyFixture(t, s, deep)
	if view.Pools[0].SqrtPriceX96.Int64() != 50 || view.Pools[0].LastChangedBlock != 2 || view.Status.Reorgs != 2 {
		t.Fatal(view.Status)
	}
	resumed := openFixtureState(t, path, f)
	if resumed.Status().Verified || resumed.Status().Applied.Hash != deep.Hash {
		t.Fatal(resumed.Status())
	}
	replay := applyFixture(t, resumed, deep)
	if replay.Pools[0].SqrtPriceX96.Cmp(view.Pools[0].SqrtPriceX96) != 0 || replay.Pools[0].LastChangedBlock != view.Pools[0].LastChangedBlock ||
		replay.Status.Applied != view.Status.Applied {
		t.Fatal("recovered state differs from independent expected state")
	}
}

func TestP05FaultsQuarantineWithoutCheckpointAdvance(t *testing.T) {
	for _, name := range []string{"missing block", "missing logs", "duplicate log", "out of order", "provider disagreement", "scope capacity", "older than retained"} {
		t.Run(name, func(t *testing.T) {
			f := newStateFixture()
			base := f.add(10, 10, 9, 10, false)
			next := f.add(11, 11, 10, 20, true)
			path := filepath.Join(t.TempDir(), "state.json")
			s := openFixtureState(t, path, f)
			applyFixture(t, s, base)
			universe := []pools.Pool{fixturePool}
			switch name {
			case "missing block":
				next = f.add(12, 12, 99, 20, true)
			case "missing logs":
				delete(f.logs, next.Hash)
			case "duplicate log":
				f.logs[next.Hash] = append(f.logs[next.Hash], f.logs[next.Hash][0])
			case "out of order":
				f.logs[next.Hash][0].Index = 1
			case "provider disagreement":
				f.reject = next.Hash
			case "scope capacity":
				universe = make([]pools.Pool, statePoolLimit+1)
			case "older than retained":
				next = f.add(10, 90, 9, 20, false)
			}
			s.Observe(next)
			if _, err := s.Advance(context.Background(), universe); err == nil {
				t.Fatal("invalid evidence committed")
			}
			if got := s.Status(); got.Applied.Hash != base.Hash || got.Verified || !got.Quarantined {
				t.Fatal(got)
			}
			if got := openFixtureState(t, path, f).Status().Applied.Hash; got != base.Hash {
				t.Fatalf("journal moved to %s", got)
			}
			if name == "missing logs" {
				f.logs[next.Hash] = []types.Log{}
				if got := applyFixture(t, s, next); !got.Status.Verified || got.Status.Quarantined {
					t.Fatal(got.Status)
				}
			}
		})
	}
}

func TestP05CancellationBeforeCommitAndCorruptJournal(t *testing.T) {
	f := newStateFixture()
	base := f.add(1, 1, 100, 10, false)
	next := f.add(2, 2, 1, 20, true)
	path := filepath.Join(t.TempDir(), "state.json")
	s := openFixtureState(t, path, f)
	applyFixture(t, s, base)
	f.entered, f.resume = make(chan struct{}), make(chan struct{})
	s.Observe(next)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := s.Advance(ctx, []pools.Pool{fixturePool}); done <- err }()
	<-f.entered
	if !s.Observe(f.add(3, 3, 2, 20, false)) {
		t.Fatal("ingestion stalled while verification in progress")
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if got := openFixtureState(t, path, f).Status().Applied.Hash; got != base.Hash {
		t.Fatal(got)
	}
	f.entered = nil
	if _, err := s.Advance(context.Background(), []pools.Pool{fixturePool}); err != nil {
		t.Fatal(err)
	}
	if s.Status().Applied.Number != 3 {
		t.Fatal(s.Status())
	}
	if err := os.WriteFile(path, []byte(`{"Payload":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenCanonicalState(path, 998, "fixture-deployment", f); !errors.Is(err, ErrStateInconsistent) {
		t.Fatal(err)
	}
}

func TestP05TickCoverageAndConcurrentSnapshotOwnership(t *testing.T) {
	f := newStateFixture()
	f.ticks = 1
	first := f.add(1, 1, 100, 10, false)
	second := f.add(2, 2, 1, 20, true)
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	partial := applyFixture(t, s, first)
	if partial.Status.ExecutableReady() || !partial.Status.Verified {
		t.Fatal(partial.Status)
	}
	f.ticks = 36
	var readers sync.WaitGroup
	for i := 0; i < 8; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for j := 0; j < 20; j++ {
				view := s.Snapshot()
				p := view.Pools[0]
				if p.LastVerifiedBlock != view.Status.Applied.Number {
					t.Error("mixed snapshot")
				}
				p.SqrtPriceX96.SetInt64(999)
				if p.TickState != nil {
					p.TickState.Words[0] = fixtureHash(999)
				}
			}
		}()
	}
	full := applyFixture(t, s, second)
	readers.Wait()
	tick, ok := full.Pools[0].TickState.TickAt(200)
	if !full.Status.ExecutableReady() || full.Pools[0].SqrtPriceX96.Int64() != 20 || !ok || tick.LiquidityNet.Int64() != -20 ||
		full.Pools[0].TickState.Words[0] != (common.Hash{}) {
		t.Fatal(full.Status)
	}
	if err := full.Pools[0].TickState.CheckLiquidity(0, big.NewInt(19)); err == nil {
		t.Fatal("inconsistent active liquidity accepted")
	}
}

func TestP05ConcurrentHeadSubmissionsBounded(t *testing.T) {
	f := newStateFixture()
	base := f.add(1, 1, 100, 10, false)
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	applyFixture(t, s, base)
	var inputs []HeadObservation
	for i := uint64(2); i <= 16; i++ {
		inputs = append(inputs, f.add(i, i, i-1, int64(i), true))
	}
	var wg sync.WaitGroup
	for _, head := range inputs {
		wg.Add(1)
		go func() { defer wg.Done(); s.Observe(head) }()
	}
	wg.Wait()
	if got := s.Status(); got.QueueDepth != 1 || got.Observed.Number != 16 || got.Duplicates+got.Superseded != 14 {
		t.Fatal(got)
	}
	if _, err := s.Advance(context.Background(), []pools.Pool{fixturePool}); err != nil {
		t.Fatal(err)
	}
	got := s.Snapshot()
	if got.Status.Applied.Number != 16 || got.Pools[0].SqrtPriceX96.Int64() != 16 || got.Status.ObservedToApplied < 0 {
		t.Fatal(got.Status)
	}
}

func TestP05CheckpointIdentityAndRetention(t *testing.T) {
	f := newStateFixture()
	path := filepath.Join(t.TempDir(), "state.json")
	s := openFixtureState(t, path, f)
	first := f.add(1, 1, 100, 10, false)
	applyFixture(t, s, first)
	for number := uint64(2); number <= stateRetention+2; number++ {
		applyFixture(t, s, f.add(number, number, number-1, int64(number), true))
	}
	if len(s.history.Frames) != stateRetention || s.history.Frames[0].Anchor.Number != 3 {
		t.Fatal("unbounded retained checkpoints")
	}
	if _, err := OpenCanonicalState(path, 999, "fixture-deployment", f); !errors.Is(err, ErrStateInconsistent) {
		t.Fatal(err)
	}
	if _, err := OpenCanonicalState(path, 998, "other-deployment", f); !errors.Is(err, ErrStateInconsistent) {
		t.Fatal(err)
	}
	if got := openFixtureState(t, path, f).Snapshot().Pools[0].SqrtPriceX96.Int64(); got != stateRetention+2 {
		t.Fatal(fmt.Sprint(got))
	}
}

func TestP05RecoveryDoesNotAdvanceOnFailedJournalInstall(t *testing.T) {
	f := newStateFixture()
	h := f.add(1, 1, 100, 10, false)
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	s := openFixtureState(t, path, f)
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	s.Observe(h)
	if _, err := s.Advance(context.Background(), []pools.Pool{fixturePool}); err == nil {
		t.Fatal("blocked checkpoint published")
	}
	if got := s.Status(); got.Applied.Number != 0 || !got.Quarantined {
		t.Fatal(got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	// A temporary file standing in for a process interrupted before rename
	// does not enter the recovered committed prefix.
	if err := os.WriteFile(filepath.Join(dir, ".market-state-interrupted"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := openFixtureState(t, path, f).Status(); got.Applied.Number != 0 {
		t.Fatal(got)
	}
	observe := h
	observe.At = time.Now()
	applyFixture(t, s, observe)
}

func TestP05EngineRequiresCanonicalTickCoverage(t *testing.T) {
	f := newStateFixture()
	first := f.add(1, 1, 100, 10, false)
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	applyFixture(t, s, first)
	c := cache.NewPoolCache()
	c.Put(fixturePool)
	e := &Engine{cache: c, lastMaxHops: 2, lastMaxRoutes: 1, routeCache: []routes.Route{{Hops: []pools.Pool{fixturePool}}}}
	e.SetCanonicalState(s)
	e.setLastStateBlock(123)
	ctx := WithStateAnchor(context.Background(), first.Hash)
	report, err := e.CycleAtWithSearchOptions(ctx, first.Number, 2, 1, 0, DefaultSearchOptions())
	if err != nil || report.NoQuoteReason != "canonical_state_not_ready" || report.Decisions.AppliedState != 1 ||
		report.Decisions.StateReady || report.Decisions.Total.Attempted != 0 {
		t.Fatalf("report=%+v err=%v", report.Decisions, err)
	}
	if _, err := e.ForcedOpportunity(ctx, first.Number, []string{"A", "B", "A"}, big.NewInt(1)); err == nil {
		t.Fatal("forced evaluation accepted incomplete ticks")
	}
}

func TestP09GapResynchronizationIsExplicit(t *testing.T) {
	f := newStateFixture()
	base := f.add(1, 1, 100, 10, false)
	// The missing ancestry cannot be reconstructed within the backfill limit.
	head := f.add(200, 200, 199, 50, false)
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	old := applyFixture(t, s, base)
	if !s.Observe(head) {
		t.Fatal("head")
	}
	h, err := s.Advance(context.Background(), []pools.Pool{fixturePool})
	if err == nil || !s.Status().Quarantined {
		t.Fatal("gap not quarantined", err)
	}
	if err = s.Resynchronize(context.Background(), h, []pools.Pool{fixturePool}); err != nil {
		t.Fatal(err)
	}
	s.Ack(old.Dirty)
	if st := s.Status(); !st.Verified || st.Quarantined || st.Resynchronized != 1 || st.Applied.Hash != head.Hash || st.DirtyBacklog == 0 {
		t.Fatalf("unsafe resync %+v", st)
	}
	reopened := openFixtureState(t, filepath.Join(filepath.Dir(s.path), "state.json"), f)
	if reopened.Status().Verified || reopened.Status().Applied.Hash != head.Hash {
		t.Fatal("restart granted freshness")
	}
}

func TestAuditWitnessContinuityAndGapBoundaries(t *testing.T) {
	for _, gap := range []uint64{127, 128, 129, 130} {
		t.Run(fmt.Sprint(gap), func(t *testing.T) {
			f := newStateFixture()
			f.ticks = 36
			first := f.add(1, 1, 999, 10, false)
			var head HeadObservation
			for n := uint64(2); n <= gap+1; n++ {
				head = f.add(n, n, n-1, 10, false)
			}
			s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
			applyFixture(t, s, first)
			s.Observe(head)
			h, err := s.Advance(context.Background(), []pools.Pool{fixturePool})
			if gap <= 128 && err != nil {
				t.Fatal(err)
			}
			if gap > 128 {
				if !errors.Is(err, ErrStateGap) || !s.Status().Quarantined {
					t.Fatal("gap not quarantined", err)
				}
				if err = s.Resynchronize(context.Background(), h, []pools.Pool{fixturePool}); err != nil {
					t.Fatal(err)
				}
			}
			v := s.Snapshot()
			if v.Pools[0].TickState == nil || v.Pools[0].TickState.Hash != v.Status.Applied.Hash {
				t.Fatal("stale tick witness")
			}
		})
	}
}
