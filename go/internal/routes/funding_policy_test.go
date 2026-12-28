package routes

import (
	"context"
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/registry"
)

func TestFundingIndependentRoutesAndBoundedPolicy(t *testing.T) {
	pools := []PoolTopology{routePool(0, 1, 2), routePool(1, 2, 3), routePool(2, 3, 4), routePool(3, 4, 5), routePool(4, 1, 5)}
	g, err := BuildTopology(context.Background(), 77, pools, routeGraphLimits)
	if err != nil {
		t.Fatal(err)
	}
	cfg := registry.FundingConfig{Version: 1, Chain: 77, Providers: []registry.FundingProvider{
		{ID: "one", Deployment: routeAddr(700).Hex(), Adapter: registry.AaveV3, Enabled: true, Assets: []registry.FundingAsset{{Address: routeAddr(1).Hex()}}},
		{ID: "two", Deployment: routeAddr(701).Hex(), Adapter: registry.FixtureCredit, Enabled: true, Assets: []registry.FundingAsset{{Address: routeAddr(1).Hex()}}},
	}}
	p := routePolicy(5)
	p.Sources, p.MaxHops = funding.Sources(cfg), 5
	if _, err := g.Enumerate(context.Background(), p); !errors.Is(err, ErrTopologyInput) {
		t.Fatal("unqualified executor length accepted", err)
	}
	p.ExecutorMaxHops = 5 // synthetic executor capability
	full, err := g.Enumerate(context.Background(), p)
	if err != nil || !full.Complete() {
		t.Fatal(full.Stop, err)
	}
	routes := map[common.Hash]map[common.Hash]bool{}
	for _, c := range full.Candidates {
		if c.Hops != 5 {
			t.Fatal("unexpected closed walk", c.Hops)
		}
		if int(c.SourceIndex) >= len(p.Sources) || c.ID != FundingCandidateID(c.RouteID, p.Sources[c.SourceIndex].ID) {
			t.Fatal("source index not bound to candidate identity")
		}
		if routes[c.RouteID] == nil {
			routes[c.RouteID] = map[common.Hash]bool{}
		}
		routes[c.RouteID][c.ID] = true
	}
	if len(routes) != 2 {
		t.Fatal("directions", len(routes))
	}
	for _, ids := range routes {
		if len(ids) != 2 {
			t.Fatal("funding identity collapsed")
		}
	}
	paged := p
	paged.MaxCandidates, paged.MaxWork = 1, 3
	var cursor *RouteCursor
	count := 0
	for i := 0; i < 1000; i++ {
		page, err := g.EnumeratePage(context.Background(), paged, cursor)
		if err != nil {
			t.Fatal(err)
		}
		count += len(page.Candidates)
		cursor = page.Next
		if page.Complete() {
			break
		}
	}
	if cursor != nil || count != len(full.Candidates) {
		t.Fatal("resume", count, len(full.Candidates))
	}
	p.Intermediates = []common.Address{routeAddr(2), routeAddr(3), routeAddr(4)}
	filtered, err := g.Enumerate(context.Background(), p)
	if err != nil || !filtered.Complete() || len(filtered.Candidates) != 0 {
		t.Fatal("intermediate policy", err)
	}
	cfg.Providers[1].Enabled = false
	p.Intermediates = nil
	p.Sources = funding.Sources(cfg)
	if _, err := g.EnumeratePage(context.Background(), p, &RouteCursor{graph: g.id, policy: common.Hash{1}}); err == nil {
		t.Fatal("foreign cursor accepted")
	}
}
