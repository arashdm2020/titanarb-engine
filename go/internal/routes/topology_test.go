package routes

import (
	"context"
	"errors"
	"math/rand"
	"slices"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/pools"
)

func routeAddr(n int) common.Address {
	var a common.Address
	a[18], a[19] = byte(n>>8), byte(n)
	return a
}

func routePool(index, a, b int) PoolTopology {
	if a > b {
		a, b = b, a
	}
	venue := Deployment{Factory: routeAddr(900 + index%4), Venue: pools.UniswapV3, Protocol: "v3", Reference: common.Hash{1}}
	fee := uint32(100 + index)
	if index%2 != 0 {
		venue.Venue, venue.Protocol, fee = pools.CamelotV3, "algebra", 0
	}
	return PoolTopology{routeAddr(1000 + index), routeAddr(a), routeAddr(b), venue, fee}
}

var routeGraphLimits = GraphLimits{MaxVertices: 1024, MaxEdges: 4096, ByteBudget: 32 << 20}

func routePolicy(vertices int) RoutePolicy {
	p := RoutePolicy{AavePool: routeAddr(888), Funding: []common.Address{routeAddr(1), routeAddr(2)}, MinHops: 2, MaxHops: 4,
		MaxCandidates: 200000, MaxWork: 4000000, ByteBudget: 96 << 20}
	for i := 1; i <= vertices; i++ {
		p.AllowedTokens = append(p.AllowedTokens, routeAddr(i))
	}
	return p
}

type oracleEdge struct{ pool, from, to common.Address }
type oracleRoute struct {
	funding common.Address
	length  int
	legs    [4]oracleEdge
}

// The reference forms products of the entire directed edge list. It checks
// continuity, funding, membership and pool reuse on completed tuples.
func exhaustiveRouteOracle(input []PoolTopology, p RoutePolicy) map[oracleRoute]bool {
	unique := map[oracleEdge]bool{}
	for _, s := range input {
		unique[oracleEdge{s.Address, s.Token0, s.Token1}] = true
		unique[oracleEdge{s.Address, s.Token1, s.Token0}] = true
	}
	var edges []oracleEdge
	for e := range unique {
		edges = append(edges, e)
	}
	if len(edges) == 0 {
		return map[oracleRoute]bool{}
	}
	out := make(map[oracleRoute]bool)
	for hops := p.MinHops; hops <= p.MaxHops; hops++ {
		var digits [4]int
		for {
			r := oracleRoute{funding: edges[digits[0]].from, length: hops}
			valid := slices.Contains(p.Funding, r.funding)
			for i := 0; i < hops && valid; i++ {
				e := edges[digits[i]]
				r.legs[i] = e
				valid = slices.Contains(p.AllowedTokens, e.from) && (i == 0 || e.from == r.legs[i-1].to)
				for j := 0; j < i; j++ {
					if r.legs[j].pool == e.pool {
						valid = false
					}
				}
			}
			if valid && r.legs[hops-1].to == r.funding {
				out[r] = true
			}
			i := hops - 1
			for i >= 0 {
				digits[i]++
				if digits[i] < len(edges) {
					break
				}
				digits[i] = 0
				i--
			}
			if i < 0 {
				break
			}
		}
	}
	return out
}

func compareRouteOracle(t *testing.T, input []PoolTopology, p RoutePolicy) (int, int, int, int) {
	t.Helper()
	g, err := BuildTopology(context.Background(), 42161, input, routeGraphLimits)
	if err != nil {
		t.Fatal(err)
	}
	scan, err := g.Enumerate(context.Background(), p)
	if err != nil || !scan.Complete() {
		t.Fatalf("incomplete oracle input: %v %v", scan.Stop, err)
	}
	want := exhaustiveRouteOracle(input, p)
	got := make(map[oracleRoute]bool, len(scan.Candidates))
	ids := make(map[common.Hash]bool)
	var fp, duplicates int
	for _, c := range scan.Candidates {
		k := oracleRoute{funding: c.Funding, length: int(c.Hops)}
		for i, idx := range c.Edges[:c.Hops] {
			e, ok := g.Edge(idx)
			if !ok {
				t.Fatal("invalid edge index")
			}
			k.legs[i] = oracleEdge{e.Pool.Address, e.From, e.To}
		}
		if got[k] || ids[c.ID] {
			duplicates++
		}
		got[k], ids[c.ID] = true, true
		if !want[k] {
			fp++
		}
	}
	fn := 0
	for k := range want {
		if !got[k] {
			fn++
		}
	}
	return len(want), fp, fn, duplicates
}

func TestTopologyExhaustiveReference(t *testing.T) {
	base := []PoolTopology{routePool(1, 1, 2), routePool(2, 1, 2), routePool(3, 2, 3), routePool(4, 1, 3),
		routePool(5, 3, 4), routePool(6, 1, 4), routePool(7, 1, 2), routePool(8, 1, 2), routePool(9, 5, 6)}
	var comparisons, fp, fn, duplicates int
	run := func(input []PoolTopology, p RoutePolicy) {
		n, a, b, c := compareRouteOracle(t, input, p)
		comparisons += n
		fp += a
		fn += b
		duplicates += c
	}
	for _, hops := range [][2]int{{2, 2}, {3, 3}, {4, 4}, {2, 4}} {
		p := routePolicy(6)
		p.MinHops, p.MaxHops = hops[0], hops[1]
		run(append(slices.Clone(base), base[0]), p)
	}
	p := routePolicy(3)
	run(base, p)     // Market-only and disconnected tokens.
	run(base[:1], p) // The only closed paths require pool reuse.
	run(nil, p)
	rng := rand.New(rand.NewSource(70701))
	for range 128 {
		input := make([]PoolTopology, 0, 9)
		for i, n := 0, rng.Intn(8)+1; i < n; i++ {
			from, to := rng.Intn(5)+1, rng.Intn(5)+1
			if from != to {
				input = append(input, routePool(i, from, to))
			}
		}
		p := routePolicy(5)
		p.Funding = []common.Address{routeAddr(rng.Intn(5) + 1), routeAddr(rng.Intn(5) + 1)}
		p.MinHops = 2 + rng.Intn(3)
		run(input, p)
	}
	t.Logf("7 deterministic, 128 randomized seed 70701: %d routes, %d false positives, %d false negatives, %d duplicates", comparisons, fp, fn, duplicates)
	if fp+fn+duplicates != 0 {
		t.Fatal("structural oracle mismatch")
	}
}

func TestTopologyIdentityAndLimits(t *testing.T) {
	ctx := context.Background()
	p := routePolicy(4)
	input := []PoolTopology{routePool(0, 1, 2), routePool(1, 1, 2), routePool(2, 1, 2), routePool(3, 1, 2)}
	build := func(chain int64, input []PoolTopology) *Topology {
		g, err := BuildTopology(ctx, chain, input, routeGraphLimits)
		if err != nil {
			t.Fatal(err)
		}
		return g
	}
	g := build(42161, input)
	permuted := slices.Clone(input)
	slices.Reverse(permuted)
	other := build(42161, append(permuted, input[0]))
	baseline, _ := g.Enumerate(ctx, p)
	same, _ := other.Enumerate(ctx, p)
	if len(baseline.Candidates) == 0 || g.ID() != other.ID() || !slices.Equal(baseline.Candidates, same.Candidates) || baseline.RepeatedPool == 0 {
		t.Fatal("unstable topology or missing routes")
	}
	if _, _, duplicates := other.Counts(); duplicates != 1 {
		t.Fatal("duplicate not accounted")
	}
	alternate := build(10, input)
	b, _ := alternate.Enumerate(ctx, p)
	if b.Candidates[0].RouteID == baseline.Candidates[0].RouteID {
		t.Fatal("chain alias")
	}
	p.AavePool = routeAddr(889)
	b, _ = g.Enumerate(ctx, p)
	if b.Candidates[0].ID == baseline.Candidates[0].ID || b.Candidates[0].RouteID != baseline.Candidates[0].RouteID {
		t.Fatal("funding provider identity")
	}
	withProvider := b.Candidates
	added := build(42161, append(slices.Clone(input), routePool(100, 3, 4)))
	b, _ = added.Enumerate(ctx, p)
	if added.ID() == g.ID() || !slices.Equal(b.Candidates, withProvider) {
		t.Fatal("unrelated topology changed structural output")
	}
	p.MaxWork = 1
	partial, err := g.Enumerate(ctx, p)
	if err != nil || partial.Stop != ScanWorkLimit || partial.Work != 1 || partial.Depth == 0 {
		t.Fatal(partial, err)
	}
	p.MaxWork = 100000
	p.MaxCandidates = 1
	partial, err = g.Enumerate(ctx, p)
	if err != nil || partial.Stop != ScanCandidateLimit || len(partial.Candidates) != 1 {
		t.Fatal(partial, err)
	}
	p.MaxCandidates = 64
	p.ByteBudget = g.ByteEstimate() + 1024 + int64(len(p.AllowedTokens)+len(p.Funding))*128 + 2*candidateBudgetBytes
	partial, err = g.Enumerate(ctx, p)
	if err != nil || partial.Stop != ScanMemoryLimit || len(partial.Candidates) != 1 || partial.Depth == 0 {
		t.Fatal(partial, err)
	}
	limited := routeGraphLimits
	limited.MaxVertices = 1
	if _, err := BuildTopology(ctx, 42161, input, limited); !errors.Is(err, ErrTopologyLimit) {
		t.Fatal(err)
	}
	conflict := input[0]
	conflict.Deployment.Factory = routeAddr(500)
	if _, err := BuildTopology(ctx, 42161, append(input, conflict), routeGraphLimits); !errors.Is(err, ErrTopologyInput) {
		t.Fatal(err)
	}
	invalid := input[0]
	invalid.Token1 = invalid.Token0
	if _, err := BuildTopology(ctx, 42161, []PoolTopology{invalid}, routeGraphLimits); !errors.Is(err, ErrTopologyInput) {
		t.Fatal(err)
	}
}

type stopAfterChecks struct {
	context.Context
	calls int
}

func (c *stopAfterChecks) Err() error {
	c.calls++
	if c.calls >= 10 {
		return context.Canceled
	}
	return nil
}

func TestTopologyCancellationAndDeadline(t *testing.T) {
	g, err := BuildTopology(context.Background(), 42161, []PoolTopology{routePool(0, 1, 2), routePool(1, 1, 2), routePool(2, 1, 2)}, routeGraphLimits)
	if err != nil {
		t.Fatal(err)
	}
	s, err := g.Enumerate(&stopAfterChecks{Context: context.Background()}, routePolicy(3))
	if !errors.Is(err, context.Canceled) || s.Stop != ScanCancelled || s.Work == 0 || s.Depth == 0 {
		t.Fatal(s, err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Unix(1, 0))
	defer cancel()
	if s, err := g.Enumerate(ctx, routePolicy(3)); !errors.Is(err, context.DeadlineExceeded) || s.Complete() {
		t.Fatal(s, err)
	}
	if _, err := BuildTopology(ctx, 1, nil, routeGraphLimits); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestTopologySameSymbolDistinctVertices(t *testing.T) {
	a, b := config.Token{Symbol: "SAME", Address: routeAddr(1).Hex()}, config.Token{Symbol: "SAME", Address: routeAddr(2).Hex()}
	input := []PoolTopology{routePool(0, 1, 2), routePool(1, 1, 2)}
	g, err := BuildTopology(context.Background(), 42161, input, routeGraphLimits)
	if err != nil {
		t.Fatal(err)
	}
	va, okA := g.Vertex(common.HexToAddress(a.Address))
	vb, okB := g.Vertex(common.HexToAddress(b.Address))
	if !okA || !okB || va == vb {
		t.Fatal("symbol alias collapsed addresses")
	}
	scan, err := g.Enumerate(context.Background(), routePolicy(2))
	if err != nil || len(scan.Candidates) != 4 {
		t.Fatalf("expected both directions and both fundings: %v %v", scan, err)
	}
}

func TestTopologyPagesResumeWithoutDuplicateOrLoss(t *testing.T) {
	ctx := context.Background()
	input := []PoolTopology{routePool(0, 1, 2), routePool(1, 1, 2), routePool(2, 1, 2), routePool(3, 1, 2),
		routePool(4, 2, 3), routePool(5, 1, 3)}
	g, err := BuildTopology(ctx, 42161, input, routeGraphLimits)
	if err != nil {
		t.Fatal(err)
	}
	p := routePolicy(3)
	full, err := g.Enumerate(ctx, p)
	if err != nil || !full.Complete() {
		t.Fatal("fixture setup", err)
	}
	for _, limits := range [][2]int{{1, 100000}, {1000, 1}, {5, 2}} {
		p.MaxWork, p.MaxCandidates = limits[0], limits[1]
		var cursor *RouteCursor
		var all []Candidate
		for i := 0; i <= full.Work+len(full.Candidates); i++ {
			got, err := g.EnumeratePage(ctx, p, cursor)
			if err != nil {
				t.Fatal(err)
			}
			all = append(all, got.Candidates...)
			if got.Complete() {
				break
			}
			if got.Next == nil {
				t.Fatal("missing continuation")
			}
			cursor = got.Next
		}
		if !slices.Equal(all, full.Candidates) {
			t.Fatal("pagination changed the route set or order")
		}
	}
	p.MaxWork = 1
	first, _ := g.Enumerate(ctx, p)
	p.MaxHops--
	if _, err := g.EnumeratePage(ctx, p, first.Next); !errors.Is(err, ErrTopologyInput) {
		t.Fatal("foreign policy accepted")
	}
}
