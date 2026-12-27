package market

import (
	"context"
	"errors"
	"github.com/titanarb/titanarb-go/internal/cache"
	"github.com/titanarb/titanarb-go/internal/pools"
	"math/big"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
)

type auditDustQuote struct{}

func (auditDustQuote) QuoteExactInput(_ context.Context, r quotes.LocalRequest) (quotes.LocalResult, error) {
	return quotes.LocalResult{InputConsumed: new(big.Int).Set(r.AmountIn), AmountOut: new(big.Int).Set(r.AmountIn)}, nil
}
func TestAuditReconstructedZeroHopMinimum(t *testing.T) {
	f := sizeFrame{slip: 50, hops: []sizingHop{{q: auditDustQuote{}}}}
	_, err := f.EvaluateSize(context.Background(), big.NewInt(1))
	var failure *optimizer.AmountFailure
	if !errors.As(err, &failure) || failure.Reason != "zero_hop_minimum" {
		t.Fatal(err)
	}
}
func TestAuditReconstructedUnknownResults(t *testing.T) {
	ps := discoveryPools()[:2]
	d, src := discoverySetup(t, ps, discoveryPolicy(), discoveryLimits())
	advanceDiscovery(t, d, src, ps, 10, 10, 9, nil, true)
	e, _ := fixtureEconomics(t, d, 80)
	if _, err := d.Publish(context.Background(), common.Hash{1}, e); err != nil {
		t.Fatal(err)
	}
	var p DiscoveryProgress
	for i := 0; i < 1000; i++ {
		var err error
		p, err = d.run(context.Background(), func(*offlineFrame, context.Context, routes.Candidate) DiscoverySample {
			return DiscoverySample{Reason: decisiontrace.Incomplete}
		})
		if err != nil {
			t.Fatal(err)
		}
		if p.Pending == 0 && p.EnumerationComplete {
			break
		}
	}
	results, err := d.Results()
	if p.Unresolved == 0 || !errors.Is(err, ErrDiscoveryIncomplete) || len(results) != p.Unresolved {
		t.Fatal(p.Unresolved, len(results), err)
	}
	if d.state.Status().DirtyBacklog == 0 {
		t.Fatal("unknown work acknowledged")
	}
}

func TestAuditBudgetCannotAcknowledgeUnevaluated(t *testing.T) {
	f := newStateFixture()
	f.ticks = 36
	h := f.add(1, 1, 999, 10, false)
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), f)
	applyFixture(t, s, h)
	c := cache.NewPoolCache()
	c.Put(fixturePool)
	route := routes.Route{Symbols: []string{"A", "B", "A"}, Hops: []pools.Pool{fixturePool, fixturePool}}
	e := &Engine{cache: c, routeCache: []routes.Route{route}, lastMaxHops: 2, lastMaxRoutes: 1, amounts: map[string]*big.Int{"A": big.NewInt(10)}, discoveryWorkers: 1}
	e.SetCanonicalState(s)
	opts := DefaultSearchOptions()
	opts.MaxQuotesPerCycle = 1
	r, err := e.CycleAtWithSearchOptions(WithStateAnchor(context.Background(), h.Hash), h.Number, 2, 1, 0, opts)
	if err != nil || r.RoutesEvaluated != 0 || r.RoutesSkippedByPreQuote != 1 || s.Status().DirtyBacklog == 0 {
		t.Fatal("unevaluated route acknowledged", r.RoutesEvaluated, r.RoutesSkippedByPreQuote, s.Status().DirtyBacklog, err)
	}
}
