package market

import (
	"context"
	"math/big"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/registry"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func TestRegisteredDeploymentsQuoteAndRoute(t *testing.T) {
	ps := discoveryPools()[:2]
	catalog := map[common.Address]routes.Deployment{}
	for i := range ps {
		id := []string{"alpha", "beta"}[i]
		ps[i].DeploymentID, ps[i].Protocol, ps[i].Factory = id, registry.UniswapV3, discoveryAddress(900+i).Hex()
		catalog[common.HexToAddress(ps[i].Address)] = routes.Deployment{ID: id, Factory: discoveryAddress(900 + i),
			Venue: ps[i].DEX, Protocol: registry.UniswapV3, Reference: quotes.UniswapV3ReferenceHash()}
	}
	f := discoverySource{newStateFixture(), map[common.Hash]map[string]int{}, map[common.Hash]string{}}
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	policy := discoveryPolicy()
	policy.MaxWork, policy.MaxCandidates = 10000, 100
	policy.PriceSources = map[common.Address]string{discoveryAddress(1): "feed-a"}
	policy.AssetDecimals = map[common.Address]uint8{discoveryAddress(1): 6}
	policy.ExecutionTokens = map[common.Address]bool{discoveryAddress(1): true}
	g, err := NewRouteDiscovery(998, "fixture-deployment", catalog, routes.GraphLimits{MaxVertices: 10, MaxEdges: 20, ByteBudget: 1 << 20}, policy)
	if err != nil {
		t.Fatal(err)
	}
	d, err := NewIncrementalDiscovery(s, g, discoveryLimits())
	if err != nil {
		t.Fatal(err)
	}
	advanceDiscovery(t, d, f, ps, 10, 10, 9, map[string]int{}, false)
	v, err := g.Publish(context.Background(), s.Snapshot(), common.Hash{1})
	if err != nil {
		t.Fatal(err)
	}
	scan, err := v.Scan(context.Background())
	if err != nil || !scan.Complete() || len(scan.Candidates) != 2 {
		t.Fatal(scan, err)
	}
	if v.Conditions(scan.Candidates[0])&DiscoveryAssetExecutionRestricted == 0 {
		t.Fatal("restricted asset admitted for execution")
	}
	if v.registeredPrice(discoveryAddress(1), pricing.Rate{Source: "other", Asset: pricing.Asset{Decimals: 6}}) ||
		!v.registeredPrice(discoveryAddress(1), pricing.Rate{Source: "feed-a", Asset: pricing.Asset{Decimals: 6}}) {
		t.Fatal("price provenance not bound")
	}
	for _, p := range s.Snapshot().Pools {
		q, err := s.Snapshot().BoundedOfflineV3Quote(p.Address, quotes.UniswapV3CoreV100, quotes.UniswapV3ReferenceHash())
		if err != nil {
			t.Fatal(err)
		}
		out, err := q.QuoteExactInput(context.Background(), quotes.LocalRequest{TokenIn: p.Token0, TokenOut: p.Token1, AmountIn: big.NewInt(1000)})
		if err != nil || out.AmountOut.Sign() <= 0 {
			t.Fatal(out, err)
		}
	}
	s.Retire()
	if s.RouteDiscoveryCurrent(v) || s.Observe(HeadObservation{Number: 11, Hash: common.Hash{11}}) {
		t.Fatal("retired registry remained current")
	}
	if _, err := s.Advance(context.Background(), ps); err == nil {
		t.Fatal("retired state advanced")
	}
}
