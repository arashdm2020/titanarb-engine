package market

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
)

var ErrDiscoverySnapshot = errors.New("incompatible route discovery snapshot")

// DiscoveryRef identifies a graph evaluation against a particular canonical
// view and policy. Structural route IDs do not change with these versions.
type DiscoveryRef struct {
	Chain                   int64
	Deployment              string
	Block, Topology, Policy common.Hash
	Generation, Observation uint64
}

type RouteEvaluationID struct {
	Candidate common.Hash
	Snapshot  DiscoveryRef
	// EconomicFrame distinguishes offline publications within one scheduler
	// lifetime, including multiple economics frames at the same block.
	EconomicFrame uint64
}

type DiscoveryConditions uint16

const (
	DiscoverySnapshotNotReady DiscoveryConditions = 1 << iota
	DiscoveryPoolStateMissing
	DiscoveryTicksIncomplete
	DiscoveryMathUnsupported
	DiscoveryDeploymentUnqualified
	DiscoveryEconomicsUnevaluated
	DiscoveryExecutionUnauthorized
)

// RouteDiscovery publishes read-only structural views. Its pool catalog
// resolves exact pool addresses to venue deployment and protocol references.
// The catalog is metadata and confers no deployment qualification.
type RouteDiscovery struct {
	mu           sync.Mutex
	chain        int64
	deployment   string
	graphLimits  routes.GraphLimits
	policy       routes.RoutePolicy
	catalog      map[common.Address]routes.Deployment
	topology     *routes.Topology
	current      *DiscoveryView
	last         DiscoveryRef
	lastObserved common.Hash
	lastBlocked  bool
}

type DiscoveryView struct {
	ref       DiscoveryRef
	topology  *routes.Topology
	policy    routes.RoutePolicy
	poolFlags map[common.Address]DiscoveryConditions
	flags     DiscoveryConditions
	observed  common.Hash
}

func NewRouteDiscovery(chain int64, deployment string, catalog map[common.Address]routes.Deployment, limits routes.GraphLimits, policy routes.RoutePolicy) (*RouteDiscovery, error) {
	if chain <= 0 || deployment == "" || len(deployment) > 96 || len(policy.Funding) > 65536 || len(policy.AllowedTokens) > 65536 {
		return nil, ErrDiscoverySnapshot
	}
	if err := limits.CheckPoolCount(len(catalog)); err != nil {
		return nil, err
	}
	owned := make(map[common.Address]routes.Deployment, len(catalog))
	for a, d := range catalog {
		if a == (common.Address{}) || len(d.Protocol) == 0 || len(d.Protocol) > 96 {
			return nil, ErrDiscoverySnapshot
		}
		d.Protocol = strings.Clone(d.Protocol)
		owned[a] = d
	}
	policy.Funding = slices.Clone(policy.Funding)
	policy.AllowedTokens = slices.Clone(policy.AllowedTokens)
	return &RouteDiscovery{chain: chain, deployment: strings.Clone(deployment), catalog: owned, graphLimits: limits, policy: policy}, nil
}

func (d *RouteDiscovery) Publish(ctx context.Context, s MarketSnapshot, policyVersion common.Hash) (*DiscoveryView, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	prior := d.last
	blocked := !s.Status.Verified || s.Status.Quarantined || s.Status.Observed.Hash != s.Status.Applied.Hash ||
		s.Status.Observed.Number != s.Status.Applied.Number
	if s.ChainID != d.chain || s.Deployment != d.deployment || policyVersion == (common.Hash{}) ||
		s.Status.Applied.Hash == (common.Hash{}) || s.Generation < prior.Generation || s.ObservationRevision < prior.Observation ||
		(prior.Block != (common.Hash{}) && s.Generation == prior.Generation && prior.Block != s.Status.Applied.Hash) ||
		(prior.Block != (common.Hash{}) && s.ObservationRevision == prior.Observation &&
			d.lastObserved != s.Status.Observed.Hash) ||
		(prior.Block != (common.Hash{}) && s.Generation == prior.Generation && s.ObservationRevision == prior.Observation &&
			d.lastBlocked && !blocked) {
		return nil, ErrDiscoverySnapshot
	}
	ref := DiscoveryRef{d.chain, d.deployment, s.Status.Applied.Hash, common.Hash{}, policyVersion, s.Generation, s.ObservationRevision}
	// A newer accepted version invalidates the previous view even if building
	// its replacement fails. The cached immutable topology is reusable.
	d.last, d.lastObserved, d.lastBlocked, d.current = ref, s.Status.Observed.Hash, blocked, nil
	if prior.Generation == s.Generation && prior.Block == ref.Block {
		d.last.Topology = prior.Topology
	}
	if err := d.graphLimits.CheckPoolCount(len(s.Pools)); err != nil {
		return nil, err
	}
	input := make([]routes.PoolTopology, 0, len(s.Pools))
	flags := make(map[common.Address]DiscoveryConditions, len(s.Pools))
	for _, p := range s.Pools {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.ChainID != s.ChainID || !common.IsHexAddress(p.Address) ||
			!common.IsHexAddress(p.Token0) || !common.IsHexAddress(p.Token1) {
			return nil, ErrDiscoverySnapshot
		}
		a := common.HexToAddress(p.Address)
		venue, ok := d.catalog[a]
		if !ok || venue.Venue != p.DEX {
			return nil, fmt.Errorf("%w: unresolved deployment for %s", ErrDiscoverySnapshot, a)
		}
		if _, ok := flags[a]; ok {
			return nil, fmt.Errorf("%w: duplicate snapshot pool %s", ErrDiscoverySnapshot, a)
		}
		fee := p.Fee
		if p.DEX == pools.CamelotV3 {
			fee = 0
		}
		input = append(input, routes.PoolTopology{Address: a, Token0: common.HexToAddress(p.Token0),
			Token1: common.HexToAddress(p.Token1), Deployment: venue, FixedFee: fee})
		var f DiscoveryConditions
		if p.LastVerifiedBlock != s.Status.Applied.Number || p.VerifiedHash != ref.Block || p.VerifiedAt.IsZero() ||
			p.Liquidity == nil || p.Liquidity.Sign() < 0 || p.Liquidity.BitLen() > 128 || p.SqrtPriceX96 == nil ||
			p.SqrtPriceX96.Sign() <= 0 || p.SqrtPriceX96.BitLen() > 160 || p.CurrentTick == nil {
			f |= DiscoveryPoolStateMissing
		}
		if p.TickState == nil || p.TickState.Hash != ref.Block || !p.TickState.CompleteDomain() {
			f |= DiscoveryTicksIncomplete
		}
		if !(venue.Venue == pools.UniswapV3 && venue.Protocol == quotes.UniswapV3CoreV100 && venue.Reference == quotes.UniswapV3ReferenceHash()) &&
			!(venue.Venue == pools.CamelotV3 && venue.Protocol == quotes.AlgebraV19Directional && venue.Reference == quotes.AlgebraV19ReferenceHash()) {
			f |= DiscoveryMathUnsupported
		}
		flags[a] = f
	}
	if !d.topology.MatchesSorted(s.ChainID, input) {
		g, err := routes.BuildTopology(ctx, s.ChainID, input, d.graphLimits)
		if err != nil {
			return nil, err
		}
		if d.last.Topology != (common.Hash{}) && d.last.Topology != g.ID() {
			return nil, ErrDiscoverySnapshot
		}
		d.topology = g
	}
	ref.Topology = d.topology.ID()
	d.last = ref
	conditions := DiscoveryDeploymentUnqualified | DiscoveryEconomicsUnevaluated | DiscoveryExecutionUnauthorized
	if blocked {
		conditions |= DiscoverySnapshotNotReady
	}
	v := &DiscoveryView{ref: ref, topology: d.topology, policy: d.policy, poolFlags: flags, flags: conditions, observed: s.Status.Observed.Hash}
	d.current = v
	return v, nil
}

func (v *DiscoveryView) Reference() DiscoveryRef { return v.ref }
func (v *DiscoveryView) Graph() *routes.Topology { return v.topology }
func (v *DiscoveryView) Scan(ctx context.Context) (routes.Scan, error) {
	return v.topology.Enumerate(ctx, v.policy)
}
func (v *DiscoveryView) EvaluationID(c routes.Candidate) RouteEvaluationID {
	return RouteEvaluationID{Candidate: c.ID, Snapshot: v.ref}
}
func (v *DiscoveryView) Conditions(c routes.Candidate) DiscoveryConditions {
	flags := v.flags
	if c.Hops < 2 || c.Hops > 4 {
		return flags | DiscoveryPoolStateMissing
	}
	for _, id := range c.Edges[:c.Hops] {
		edge, found := v.topology.Edge(id)
		if !found {
			flags |= DiscoveryPoolStateMissing
			continue
		}
		flags |= v.poolFlags[edge.Pool.Address]
	}
	return flags
}

func (d *RouteDiscovery) IsCurrent(v *DiscoveryView) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return v != nil && d.current == v
}

// RouteDiscoveryCurrent lets a consumer detect supersession by P05 even
// before the discovery publisher has consumed a replacement snapshot.
func (s *CanonicalState) RouteDiscoveryCurrent(v *DiscoveryView) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.routeDiscoveryCurrentLocked(v)
}

func (s *CanonicalState) routeDiscoveryCurrentLocked(v *DiscoveryView) bool {
	return v != nil && v.ref.Chain == s.chainID && v.ref.Deployment == s.deployment &&
		v.ref.Generation == s.generation && v.ref.Observation == s.observation &&
		v.ref.Block == s.status.Applied.Hash && v.observed == s.status.Observed.Hash &&
		s.status.Verified && !s.status.Quarantined
}
