package routes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/registry"
)

var (
	ErrTopologyInput = errors.New("invalid or conflicting route topology input")
	ErrTopologyLimit = errors.New("route topology resource limit")
)

type Deployment struct {
	ID        string `json:",omitempty"`
	Factory   common.Address
	Venue     pools.DEX
	Protocol  string
	Reference common.Hash
}

type PoolTopology struct {
	Address, Token0, Token1 common.Address
	Deployment              Deployment
	// FixedFee identifies a fixed tier. Dynamic fees are snapshot state.
	FixedFee uint32
}

type VertexID struct {
	Chain int64
	Token common.Address
}

type EdgeID struct {
	Chain    int64
	Pool     PoolTopology
	From, To common.Address
}

type GraphLimits struct {
	MaxVertices, MaxEdges int
	// ByteBudget is a conservative structural working-set estimate.
	ByteBudget int64
}

type topologyEdge struct {
	pool     uint32
	from, to common.Address
	key      common.Hash
}

type Topology struct {
	chain      int64
	id         common.Hash
	pools      []PoolTopology
	edges      []topologyEdge
	offsets    map[common.Address][2]int
	bytes      int64
	duplicates int
}

func (g *Topology) ID() common.Hash { return g.id }
func (g *Topology) Chain() int64    { return g.chain }
func (g *Topology) Counts() (vertices, edges, duplicateInputs int) {
	return len(g.offsets), len(g.edges), g.duplicates
}
func (g *Topology) ByteEstimate() int64 { return g.bytes }
func (g *Topology) Vertex(token common.Address) (VertexID, bool) {
	_, found := g.offsets[token]
	return VertexID{g.chain, token}, found
}
func (g *Topology) Edge(index uint32) (EdgeID, bool) {
	if uint64(index) >= uint64(len(g.edges)) {
		return EdgeID{}, false
	}
	e := g.edges[index]
	return EdgeID{g.chain, g.pools[e.pool], e.from, e.to}, true
}

// MatchesSorted compares the complete, unique address-ordered topology. It
// excludes snapshot prices, verification state and liquidity.
func (g *Topology) MatchesSorted(chain int64, source []PoolTopology) bool {
	return g != nil && g.chain == chain && slices.Equal(g.pools, source)
}

const (
	maxTopologyEdges = 1 << 16
	maxCandidates    = 1 << 19
	// Includes descriptors, adjacency, map slack and construction scratch.
	topologyPoolBytes    = 1024
	topologyVertexBytes  = 128
	candidateBudgetBytes = 160
)

func (l GraphLimits) CheckPoolCount(n int) error {
	if l.MaxVertices < 1 || l.MaxEdges < 1 || l.MaxEdges > maxTopologyEdges ||
		l.MaxVertices > maxTopologyEdges || l.ByteBudget < 1024 || n < 0 {
		return ErrTopologyInput
	}
	// Edge and vertex limits apply to unique output. Duplicate input still
	// consumes scratch and has its own hard and estimated memory bounds.
	if n > maxTopologyEdges || 1024+int64(n)*topologyPoolBytes > l.ByteBudget {
		return ErrTopologyLimit
	}
	return nil
}

func BuildTopology(ctx context.Context, chain int64, source []PoolTopology, limit GraphLimits) (*Topology, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if chain <= 0 {
		return nil, ErrTopologyInput
	}
	if err := limit.CheckPoolCount(len(source)); err != nil {
		return nil, err
	}
	ordered := slices.Clone(source)
	slices.SortFunc(ordered, func(a, b PoolTopology) int { return bytes.Compare(a.Address[:], b.Address[:]) })
	g := &Topology{chain: chain, offsets: make(map[common.Address][2]int)}
	h := sha256.New()
	h.Write([]byte("titanarb/topology/1"))
	writeUint(h, uint64(chain))
	for i, p := range ordered {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.Address == (common.Address{}) || p.Token0 == (common.Address{}) || bytes.Compare(p.Token0[:], p.Token1[:]) >= 0 ||
			p.Deployment.Factory == (common.Address{}) || len(p.Deployment.Protocol) == 0 || len(p.Deployment.Protocol) > 96 ||
			(p.Deployment.ID != "" && !registry.Supported(p.Deployment.Protocol)) ||
			(p.Deployment.Venue != pools.ProtocolFamily(p.Deployment.Protocol) && registry.Supported(p.Deployment.Protocol)) ||
			(p.Deployment.Venue != pools.UniswapV3 && p.Deployment.Venue != pools.CamelotV3) ||
			(p.Deployment.Protocol == registry.AlgebraV19 && p.FixedFee != 0) || p.FixedFee >= 1_000_000 {
			return nil, fmt.Errorf("%w: pool %s", ErrTopologyInput, p.Address)
		}
		if i > 0 && ordered[i-1].Address == p.Address {
			if ordered[i-1] != p {
				return nil, fmt.Errorf("%w: duplicate pool %s", ErrTopologyInput, p.Address)
			}
			g.duplicates++
			continue
		}
		vertices := len(g.offsets)
		if _, ok := g.offsets[p.Token0]; !ok {
			vertices++
		}
		if _, ok := g.offsets[p.Token1]; !ok {
			vertices++
		}
		g.bytes = 1024 + int64(len(source))*topologyPoolBytes + int64(vertices)*topologyVertexBytes
		if len(g.edges)+2 > limit.MaxEdges || vertices > limit.MaxVertices || g.bytes > limit.ByteBudget {
			return nil, fmt.Errorf("%w at pool %s", ErrTopologyLimit, p.Address)
		}
		p.Deployment.Protocol = strings.Clone(p.Deployment.Protocol)
		index := uint32(len(g.pools))
		g.pools = append(g.pools, p)
		g.edges = append(g.edges, newTopologyEdge(index, p, p.Token0, p.Token1), newTopologyEdge(index, p, p.Token1, p.Token0))
		g.offsets[p.Token0], g.offsets[p.Token1] = [2]int{}, [2]int{}
		hashPool(h, p)
	}
	if g.bytes == 0 {
		g.bytes = 1024
	}
	slices.SortFunc(g.edges, func(a, b topologyEdge) int {
		if x := bytes.Compare(a.from[:], b.from[:]); x != 0 {
			return x
		}
		if x := bytes.Compare(a.to[:], b.to[:]); x != 0 {
			return x
		}
		return int(a.pool) - int(b.pool)
	})
	for i, e := range g.edges {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		r := g.offsets[e.from]
		if r[1] == 0 {
			r[0] = i
		}
		r[1] = i + 1
		g.offsets[e.from] = r
	}
	h.Sum(g.id[:0])
	return g, nil
}

func writeUint(h hash.Hash, n uint64) {
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], n)
	h.Write(b[:])
}

func hashPool(h hash.Hash, p PoolTopology) {
	h.Write(p.Address[:])
	h.Write(p.Token0[:])
	h.Write(p.Token1[:])
	h.Write(p.Deployment.Factory[:])
	if p.Deployment.ID != "" {
		writeUint(h, uint64(len(p.Deployment.ID)))
		h.Write([]byte(p.Deployment.ID))
	}
	writeUint(h, uint64(len(p.Deployment.Venue)))
	h.Write([]byte(p.Deployment.Venue))
	writeUint(h, uint64(len(p.Deployment.Protocol)))
	h.Write([]byte(p.Deployment.Protocol))
	h.Write(p.Deployment.Reference[:])
	writeUint(h, uint64(p.FixedFee))
}

func newTopologyEdge(index uint32, p PoolTopology, from, to common.Address) topologyEdge {
	e := topologyEdge{pool: index, from: from, to: to}
	h := sha256.New()
	h.Write([]byte("titanarb/edge/1"))
	hashPool(h, p)
	h.Write(from[:])
	h.Write(to[:])
	h.Sum(e.key[:0])
	return e
}

type Candidate struct {
	RouteID, ID common.Hash
	Funding     common.Address
	Hops        uint8
	Edges       [4]uint32
}

type RoutePolicy struct {
	AavePool               common.Address
	Funding, AllowedTokens []common.Address
	FundingCaps            map[common.Address]string
	PriceSources           map[common.Address]string
	AssetDecimals          map[common.Address]uint8
	ExecutionTokens        map[common.Address]bool
	MinHops, MaxHops       int
	MaxCandidates, MaxWork int
	ByteBudget             int64
}

type StopReason string

const (
	ScanComplete       StopReason = ""
	ScanCancelled      StopReason = "cancelled"
	ScanWorkLimit      StopReason = "work_limit"
	ScanCandidateLimit StopReason = "candidate_limit"
	ScanMemoryLimit    StopReason = "memory_limit"
)

type Scan struct {
	Candidates                           []Candidate
	Stop                                 StopReason
	Work, RepeatedPool, OutsideAllowlist int
	// The unfinished prefix diagnoses the first deferred subtree. A later
	// scheduler can rerun the scan or account for that subtree.
	Funding common.Address
	Prefix  [4]uint32
	Depth   int
	Next    *RouteCursor
}

func (s Scan) Complete() bool { return s.Stop == ScanComplete }

// RouteCursor binds the first unprocessed edge to the graph and route policy.
// The scan may resume with different resource budgets.
type RouteCursor struct {
	graph, policy common.Hash
	start         common.Address
	path          [4]uint32
	depth         int
}

// Enumerate walks adjacency lists with at most four frames. All closed walks
// in the configured range are considered, including paths that close early
// and then revisit the funding token. Reused pools are explicitly unsupported.
func (g *Topology) Enumerate(ctx context.Context, p RoutePolicy) (Scan, error) {
	return g.EnumeratePage(ctx, p, nil)
}

func (g *Topology) EnumeratePage(ctx context.Context, p RoutePolicy, cursor *RouteCursor) (Scan, error) {
	var out Scan
	if p.AavePool == (common.Address{}) || p.MinHops < 2 || p.MaxHops > 4 || p.MinHops > p.MaxHops ||
		p.MaxCandidates < 1 || p.MaxCandidates > maxCandidates || p.MaxWork < 1 ||
		len(p.AllowedTokens) > maxTopologyEdges || len(p.Funding) > maxTopologyEdges || len(p.Funding) == 0 {
		return out, ErrTopologyInput
	}
	required := g.bytes + 1024 + int64(len(p.AllowedTokens)+len(p.Funding))*128
	if p.ByteBudget < required {
		out.Stop = ScanMemoryLimit
		return out, nil
	}
	if err := ctx.Err(); err != nil {
		out.Stop = ScanCancelled
		return out, err
	}
	allowed := make(map[common.Address]bool, len(p.AllowedTokens))
	for _, a := range p.AllowedTokens {
		if a == (common.Address{}) {
			return out, ErrTopologyInput
		}
		allowed[a] = true
	}
	starts := slices.Clone(p.Funding)
	slices.SortFunc(starts, func(a, b common.Address) int { return bytes.Compare(a[:], b[:]) })
	starts = slices.Compact(starts)
	for _, a := range starts {
		if !allowed[a] {
			return out, ErrTopologyInput
		}
	}
	h := sha256.New()
	h.Write(p.AavePool[:])
	writeUint(h, uint64(p.MinHops))
	writeUint(h, uint64(p.MaxHops))
	for _, list := range [][]common.Address{p.Funding, p.AllowedTokens} {
		writeUint(h, uint64(len(list)))
		for _, a := range list {
			h.Write(a[:])
		}
	}
	var policy common.Hash
	h.Sum(policy[:0])
	if cursor != nil && (cursor.graph != g.id || cursor.policy != policy) {
		return out, ErrTopologyInput
	}
	resuming := cursor != nil
	// Reserve growth headroom for both the old and new backing arrays.
	capacity := min(int64(p.MaxCandidates), (p.ByteBudget-required)/(2*candidateBudgetBytes))
	var path [4]uint32
	var visit func(common.Address, common.Address, int, bool, bool) bool
	visit = func(start, token common.Address, depth int, repeated, eligible bool) bool {
		r := g.offsets[token]
		if resuming {
			r[0] = int(cursor.path[depth])
		}
		for i := r[0]; i < r[1]; i++ {
			path[depth] = uint32(i)
			stop := func(reason StopReason) bool {
				out.Stop, out.Funding, out.Depth = reason, start, depth+1
				copy(out.Prefix[:depth+1], path[:depth+1])
				out.Next = &RouteCursor{g.id, policy, start, out.Prefix, depth + 1}
				return false
			}
			ancestor := resuming && depth+1 < cursor.depth
			if resuming && !ancestor {
				resuming = false
			}
			if ctx.Err() != nil {
				if ancestor {
					out.Stop, out.Funding, out.Prefix, out.Depth, out.Next = ScanCancelled, start, cursor.path, cursor.depth, cursor
					return false
				}
				return stop(ScanCancelled)
			}
			if !ancestor && out.Work == p.MaxWork {
				return stop(ScanWorkLimit)
			}
			if !ancestor {
				out.Work++
			}
			e := g.edges[i]
			reuses := repeated
			for j := 0; j < depth; j++ {
				if g.edges[path[j]].pool == e.pool {
					reuses = true
					break
				}
			}
			hops := depth + 1
			membership := eligible && allowed[e.to]
			if !ancestor && e.to == start && hops >= p.MinHops {
				switch {
				case reuses:
					out.RepeatedPool++
				case !membership:
					out.OutsideAllowlist++
				default:
					if len(out.Candidates) == p.MaxCandidates {
						return stop(ScanCandidateLimit)
					}
					if int64(len(out.Candidates)) == capacity {
						return stop(ScanMemoryLimit)
					}
					if len(out.Candidates) == cap(out.Candidates) {
						next := int(min(capacity, int64(max(16, cap(out.Candidates)*2))))
						grown := make([]Candidate, len(out.Candidates), next)
						copy(grown, out.Candidates)
						out.Candidates = grown
					}
					out.Candidates = append(out.Candidates, g.candidate(start, p.AavePool, path, hops))
				}
			}
			if hops < p.MaxHops && !visit(start, e.to, hops, reuses, membership) {
				return false
			}
		}
		return true
	}
	for _, a := range starts {
		if resuming && a != cursor.start {
			continue
		}
		rangeForStart := g.offsets[a]
		if rangeForStart[0] == rangeForStart[1] {
			continue
		}
		if ctx.Err() != nil {
			out.Stop, out.Funding = ScanCancelled, a
			if resuming {
				out.Next = cursor
			} else {
				out.Next = &RouteCursor{g.id, policy, a, [4]uint32{uint32(rangeForStart[0])}, 1}
			}
			break
		}
		if !visit(a, a, 0, false, true) {
			break
		}
	}
	if out.Stop == ScanCancelled {
		return out, ctx.Err()
	}
	return out, nil
}

func (g *Topology) candidate(start, provider common.Address, path [4]uint32, n int) Candidate {
	const routeDomain = "titanarb/route/1"
	const candidateDomain = "titanarb/aave-v3-candidate/1"
	var route [len(routeDomain) + 8 + 20 + 1 + 4*32]byte
	offset := copy(route[:], routeDomain)
	binary.BigEndian.PutUint64(route[offset:], uint64(g.chain))
	offset += 8
	offset += copy(route[offset:], start[:])
	route[offset] = byte(n)
	offset++
	c := Candidate{Funding: start, Hops: uint8(n)}
	for i, index := range path[:n] {
		c.Edges[i] = index
		offset += copy(route[offset:], g.edges[index].key[:])
	}
	c.RouteID = sha256.Sum256(route[:offset])
	var candidate [len(candidateDomain) + 32 + 20]byte
	offset = copy(candidate[:], candidateDomain)
	offset += copy(candidate[offset:], c.RouteID[:])
	copy(candidate[offset:], provider[:])
	c.ID = sha256.Sum256(candidate[:])
	return c
}
