package market

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func TestRouteDiscoveryCanonicalPublication(t *testing.T) {
	ctx := context.Background()
	f := newStateFixture()
	first := f.add(4996, 10, 9, 20, false)
	second := f.add(4997, 11, 10, 30, true)
	replacement := f.add(4997, 12, 10, 40, true)
	f.ticks = 19
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	parallel := fixturePool
	parallel.Address = "0x0000000000000000000000000000000000000004"
	parallel.Fee = 500
	a, b := common.HexToAddress(fixturePool.Token0), common.HexToAddress(fixturePool.Token1)
	catalog := map[common.Address]routes.Deployment{
		common.HexToAddress(fixturePool.Address): {Factory: common.Address{1}, Venue: pools.UniswapV3, Protocol: quotes.UniswapV3CoreV100, Reference: quotes.UniswapV3ReferenceHash()},
		common.HexToAddress(parallel.Address):    {Factory: common.Address{2}, Venue: pools.UniswapV3, Protocol: "unknown-fixture-version"},
	}
	d, err := NewRouteDiscovery(998, "fixture-deployment", catalog, routes.GraphLimits{MaxVertices: 4, MaxEdges: 8, ByteBudget: 1 << 20},
		routes.RoutePolicy{AavePool: common.Address{3}, Funding: []common.Address{a}, AllowedTokens: []common.Address{a, b},
			MinHops: 2, MaxHops: 4, MaxCandidates: 100, MaxWork: 100, ByteBudget: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	advance := func(h HeadObservation) {
		t.Helper()
		if !s.Observe(h) {
			t.Fatal("head not observed")
		}
		if _, err := s.Advance(ctx, []pools.Pool{fixturePool, parallel}); err != nil {
			t.Fatal(err)
		}
	}
	publish := func(snap MarketSnapshot, policy byte) *DiscoveryView {
		t.Helper()
		v, err := d.Publish(ctx, snap, common.Hash{policy})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	advance(first)
	old := s.Snapshot()
	v := publish(old, 1)
	scan, err := v.Scan(ctx)
	if err != nil || !scan.Complete() || len(scan.Candidates) != 2 {
		t.Fatalf("structural scan %+v %v", scan, err)
	}
	c := scan.Candidates[0]
	conditions := DiscoveryTicksIncomplete | DiscoveryMathUnsupported |
		DiscoveryDeploymentUnqualified | DiscoveryEconomicsUnevaluated | DiscoveryExecutionUnauthorized
	if !d.IsCurrent(v) || !s.RouteDiscoveryCurrent(v) || v.Conditions(c)&conditions != conditions {
		t.Fatal("incomplete or unsupported metadata promoted")
	}
	if v.Conditions(c)&DiscoverySnapshotNotReady != 0 {
		t.Fatal("route-specific incomplete ticks should not invalidate canonical ingestion")
	}
	advance(second)
	next := publish(s.Snapshot(), 1)
	if next.Graph() != v.Graph() || next.EvaluationID(c) == v.EvaluationID(c) || d.IsCurrent(v) || s.RouteDiscoveryCurrent(v) {
		t.Fatal("snapshot change reused evaluation identity or rebuilt stable topology")
	}
	policy := publish(s.Snapshot(), 2)
	if policy.Graph() != next.Graph() || policy.EvaluationID(c) == next.EvaluationID(c) {
		t.Fatal("policy version missing")
	}
	incompatible := s.Snapshot()
	incompatible.Pools[0].Fee++
	if _, err := d.Publish(ctx, incompatible, common.Hash{2}); !errors.Is(err, ErrDiscoverySnapshot) || d.IsCurrent(policy) {
		t.Fatal("same-generation topology replacement was accepted")
	}
	policy = publish(s.Snapshot(), 2)
	concurrent := make(chan error, 8)
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result, err := v.Scan(ctx)
			if err == nil && (len(result.Candidates) != 2 || result.Candidates[0].ID != c.ID) {
				err = ErrDiscoverySnapshot
			}
			concurrent <- err
		}()
	}
	if !s.Observe(replacement) || s.RouteDiscoveryCurrent(policy) {
		t.Fatal("observed reorg did not invalidate earlier view")
	}
	pending := publish(s.Snapshot(), 2)
	if pending.Conditions(c)&DiscoverySnapshotNotReady == 0 {
		t.Fatal("pending canonical replacement was marked ready")
	}
	if _, err = s.Advance(ctx, []pools.Pool{fixturePool, parallel}); err != nil {
		t.Fatal(err)
	}
	rolled := publish(s.Snapshot(), 2)
	wg.Wait()
	close(concurrent)
	for err := range concurrent {
		if err != nil {
			t.Fatal(err)
		}
	}
	if !s.RouteDiscoveryCurrent(rolled) || rolled.Graph() != v.Graph() || rolled.Reference().Block == next.Reference().Block {
		t.Fatal("reorg reference or topology mismatch")
	}
	if _, err := d.Publish(ctx, old, common.Hash{2}); !errors.Is(err, ErrDiscoverySnapshot) {
		t.Fatal(err)
	}
	bad := s.Snapshot()
	bad.ObservationRevision++
	bad.Status.Quarantined = true
	bad.Pools[0].Liquidity = nil
	quarantined := publish(bad, 2)
	if quarantined.Conditions(c)&(DiscoveryPoolStateMissing|DiscoverySnapshotNotReady) != (DiscoveryPoolStateMissing | DiscoverySnapshotNotReady) {
		t.Fatal("quarantine or missing state omitted")
	}
	bad.Pools[0].Address = "0x0000000000000000000000000000000000000009"
	bad.ObservationRevision++
	if _, err := d.Publish(ctx, bad, common.Hash{2}); !errors.Is(err, ErrDiscoverySnapshot) || d.IsCurrent(quarantined) {
		t.Fatal("unresolved deployment kept a previous publication current")
	}
}
