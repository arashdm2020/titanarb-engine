package market

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
)

var ErrDiscoveryCapacity = errors.New("incremental discovery capacity exhausted")
var ErrDiscoveryBusy = errors.New("offline discovery evaluator busy")
var ErrDiscoveryIncomplete = errors.New("offline discovery coverage incomplete")

type IncrementalLimits struct {
	MaxCandidates, MaxPostings, MaxInputs               int
	Batch, BurstBatch, PriorityBurst, FullCutoffPercent int
	ByteBudget                                          int64
	EvaluationTimeout                                   time.Duration
	TraceEntries                                        int
}

type DependencyCategory uint8

const (
	PoolDependency DependencyCategory = iota
	ObservationDependency
	PriceDependency
	FundingDependency
	CostDependency
	PolicyDependency
	CanonicalDependency
	TopologyDependency
	UnknownDependency
	dependencyCount
)

type DiscoveryProgress struct {
	EconomicFrame                                                                          uint64
	Ref                                                                                    DiscoveryRef
	Indexed, Pending, Reused, Unresolved, Obsoleted, OldestAge                             int
	Invalidations                                                                          [dependencyCount]int // event fan-outs, before dirty union
	Enumeration                                                                            routes.StopReason
	EnumerationComplete, CapacityBlocked, Overloaded, StarvationRisk, StateBlocked         bool
	EnumerationWork                                                                        int
	Evaluated, Exploration, Cancelled, Superseded, Unsupported, Unqualified, QuoteFailures int
	LocalRPC                                                                               int
	EvaluationTime, PublicationTime, OldestWait                                            time.Duration
	Trace                                                                                  decisiontrace.Snapshot
}

type DiscoveryResult struct {
	Current RouteEvaluationID
	Sample  DiscoverySample
}

type discoverySlot struct {
	c           routes.Candidate
	sample      DiscoverySample
	since       uint64
	enqueuedAt  time.Time
	queued, hot bool
	prev, next  [2]int // queue links use index+1
}
type discoveryQueue struct{ first, last int }

// IncrementalDiscovery is the explicit offline integration boundary. It owns
// the graph publication and a single synchronous evaluator. Callers advance
// P05 independently. Legacy engine scheduling is outside this path.
type IncrementalDiscovery struct {
	mu                      sync.Mutex
	state                   *CanonicalState
	publisher               *RouteDiscovery
	limits                  IncrementalLimits
	frame                   *offlineFrame
	slots                   []discoverySlot
	byID                    map[common.Hash]int
	pools, tokens, funding  map[common.Address][]int
	unknown                 map[int]bool
	postings                int
	queues                  [2]discoveryQueue
	pending, priority       int
	tick                    uint64
	active                  bool
	cursor                  *routes.RouteCursor
	indexDone, indexBlocked bool
	last                    DiscoveryProgress
}

func NewIncrementalDiscovery(state *CanonicalState, publisher *RouteDiscovery, l IncrementalLimits) (*IncrementalDiscovery, error) {
	if state == nil || publisher == nil || state.chainID != publisher.chain || state.deployment != publisher.deployment ||
		l.MaxCandidates < 1 || l.MaxCandidates > 524288 || l.MaxPostings < 1 || l.MaxPostings > 5242880 ||
		l.MaxInputs < 1 || l.MaxInputs > 524288 || l.Batch < 1 || l.BurstBatch < l.Batch || l.BurstBatch > l.MaxCandidates ||
		l.PriorityBurst < 1 || l.PriorityBurst > 1024 || l.FullCutoffPercent < 1 || l.FullCutoffPercent > 100 ||
		l.ByteBudget < 1 || l.TraceEntries < 0 || l.TraceEntries > 4096 || l.EvaluationTimeout <= 0 {
		return nil, ErrDiscoveryCapacity
	}
	return &IncrementalDiscovery{state: state, publisher: publisher, limits: l}, nil
}

// current also serializes the final publication/read with Observe/Advance.
// Lock order is scheduler, graph publisher, canonical state.
func (d *IncrementalDiscovery) current(v *DiscoveryView, commit func()) bool {
	d.publisher.mu.Lock()
	defer d.publisher.mu.Unlock()
	s := d.state
	s.mu.Lock()
	defer s.mu.Unlock()
	if d.publisher.current != v || !s.routeDiscoveryCurrentLocked(v) {
		return false
	}
	if commit != nil {
		commit()
	}
	return true
}

func (d *IncrementalDiscovery) reset() {
	d.slots = nil
	d.byID = make(map[common.Hash]int)
	d.pools = make(map[common.Address][]int)
	d.tokens = make(map[common.Address][]int)
	d.funding = make(map[common.Address][]int)
	d.unknown = make(map[int]bool)
	d.postings, d.pending, d.priority = 0, 0, 0
	d.queues = [2]discoveryQueue{}
	d.cursor, d.indexDone, d.indexBlocked = nil, false, false
}

func (d *IncrementalDiscovery) abandon() int {
	obsolete := d.pending
	d.frame = nil
	if d.byID != nil {
		d.reset()
	}
	return obsolete
}

func (d *IncrementalDiscovery) link(q, id int, front bool) {
	s := &d.slots[id-1]
	list := &d.queues[q]
	if front {
		s.next[q] = list.first
		if list.first != 0 {
			d.slots[list.first-1].prev[q] = id
		} else {
			list.last = id
		}
		list.first = id
	} else {
		s.prev[q] = list.last
		if list.last != 0 {
			d.slots[list.last-1].next[q] = id
		} else {
			list.first = id
		}
		list.last = id
	}
}
func (d *IncrementalDiscovery) unlink(q, id int) {
	s := &d.slots[id-1]
	list := &d.queues[q]
	if s.prev[q] != 0 {
		d.slots[s.prev[q]-1].next[q] = s.next[q]
	} else {
		list.first = s.next[q]
	}
	if s.next[q] != 0 {
		d.slots[s.next[q]-1].prev[q] = s.prev[q]
	} else {
		list.last = s.prev[q]
	}
	s.prev[q], s.next[q] = 0, 0
}
func (d *IncrementalDiscovery) dirty(i int, priority bool) {
	s := &d.slots[i]
	if !s.queued {
		s.since, s.queued = d.tick, true
		s.enqueuedAt = time.Now()
		d.pending++
		d.link(0, i+1, false)
	}
	if priority {
		if s.hot {
			d.unlink(1, i+1)
		}
		s.hot = true
		d.link(1, i+1, true)
	}
}
func (d *IncrementalDiscovery) settle(i int, sample DiscoverySample) {
	s := &d.slots[i]
	d.unlink(0, i+1)
	if s.hot {
		d.unlink(1, i+1)
	}
	d.pending--
	s.queued, s.hot, s.sample = false, false, sample
	if sample.Expected == "" {
		d.unknown[i] = true
	} else {
		delete(d.unknown, i)
	}
}

func (d *IncrementalDiscovery) add(c routes.Candidate) bool {
	if _, ok := d.byID[c.ID]; ok {
		return false
	}
	var keys [routes.MaxRouteHops]common.Address
	var addresses [routes.MaxRouteHops]common.Address
	n := 0
	for j, edgeID := range c.Edges[:c.Hops] {
		e, _ := d.frame.view.topology.Edge(edgeID)
		keys[j] = e.Pool.Address
		if !containsAddress(addresses[:n], e.From) {
			addresses[n] = e.From
			n++
		}
	}
	postings := int(c.Hops) + n + 1
	if len(d.slots) == d.limits.MaxCandidates || d.postings+postings > d.limits.MaxPostings {
		return false
	}
	id := len(d.slots)
	d.slots = append(d.slots, discoverySlot{c: c})
	d.byID[c.ID] = id
	for _, key := range keys[:c.Hops] {
		d.pools[key] = append(d.pools[key], id)
	}
	for _, key := range addresses[:n] {
		d.tokens[key] = append(d.tokens[key], id)
	}
	d.funding[c.Funding] = append(d.funding[c.Funding], id)
	d.postings += postings
	d.dirty(id, false)
	return true
}

func containsAddress(list []common.Address, value common.Address) bool {
	for _, a := range list {
		if a == value {
			return true
		}
	}
	return false
}

func (d *IncrementalDiscovery) enumerate(ctx context.Context) error {
	if d.indexDone || d.indexBlocked {
		return nil
	}
	v := d.frame.view
	p := v.policy
	// Page size bounds temporary candidate slices and ensures a full batch
	// can always make progress even with a small structural work allowance.
	p.MaxCandidates = min(p.MaxCandidates, d.limits.Batch)
	page, err := v.topology.EnumeratePage(ctx, p, d.cursor)
	d.last.Enumeration, d.last.EnumerationWork = page.Stop, d.last.EnumerationWork+page.Work
	for _, c := range page.Candidates {
		if !d.add(c) {
			d.indexBlocked = true
			return ErrDiscoveryCapacity
		}
	}
	if page.Complete() && err == nil {
		d.indexDone = true
		d.cursor = nil
	}
	if page.Next != nil {
		d.cursor = page.Next
	}
	if page.Stop == routes.ScanMemoryLimit && len(page.Candidates) == 0 {
		d.indexBlocked = true
		return ErrDiscoveryCapacity
	}
	return err
}

func (d *IncrementalDiscovery) Publish(ctx context.Context, policy common.Hash, e OfflineEconomics) (DiscoveryProgress, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tick++
	s := d.state.Snapshot()
	n := len(s.Pools)
	inputs := len(e.Prices) + len(e.Funding) + len(e.FundingQuotes) + len(e.Costs) + len(e.Algebra)
	if inputs > d.limits.MaxInputs || !d.fitsMemory(n, e) {
		return DiscoveryProgress{CapacityBlocked: true, Obsoleted: d.abandon()}, ErrDiscoveryCapacity
	}
	started := time.Now()
	v, err := d.publisher.Publish(ctx, s, policy)
	if err != nil {
		return DiscoveryProgress{Obsoleted: d.abandon()}, err
	}
	f := &offlineFrame{view: v, sequence: d.tick, snapshot: s, economics: ownEconomics(e), pools: make(map[common.Address]int, n), local: make(map[common.Address]localDiscoveryQuoter), localMu: &sync.Mutex{}}
	frameBytes, err := json.Marshal(struct {
		Ref       DiscoveryRef
		Sequence  uint64
		Economics OfflineEconomics
	}{v.ref, f.sequence, f.economics})
	if err != nil {
		return DiscoveryProgress{Obsoleted: d.abandon()}, err
	}
	frameHash := sha256.Sum256(frameBytes)
	f.proof = common.BytesToHash(frameHash[:])
	for i, p := range s.Pools {
		f.pools[common.HexToAddress(p.Address)] = i
	}
	for a, w := range e.Algebra {
		if i, ok := f.pools[a]; ok && s.Pools[i].ProtocolVersion() == quotes.AlgebraV19Directional {
			q, err := s.BoundedOfflineAlgebraQuote(a.Hex(), w)
			if err == nil {
				f.local[a] = q
			}
		}
	}
	old := d.frame
	d.frame = f
	d.last = DiscoveryProgress{Ref: v.ref, EconomicFrame: f.sequence, Enumeration: d.last.Enumeration}
	if old == nil || old.view.topology.ID() != v.topology.ID() {
		d.last.Obsoleted = d.pending
		d.reset()
		d.last.Enumeration = ""
		if err = d.enumerate(ctx); err != nil {
			d.last.PublicationTime = time.Since(started)
			return d.progress(), err
		}
		d.last.Invalidations[TopologyDependency] = len(d.slots)
	} else {
		d.invalidate(old, f)
	}
	d.last.Reused = len(d.slots) - d.pending
	d.last.PublicationTime = time.Since(started)
	return d.progress(), nil
}

func (d *IncrementalDiscovery) fitsMemory(n int, e OfflineEconomics) bool {
	// Two live frames, worst-case P05 tick ceilings, bounded P06 cache per
	// pool, growth slack for slots/postings and temporary proof replay.
	bound := int64(n)*512*1024 + (16 << 20)
	bound += int64(d.limits.MaxCandidates)*1800 + int64(d.limits.MaxPostings)*32 + int64(d.limits.MaxInputs)*2048
	for _, w := range e.FundingQuotes {
		if len(w.DependentPools) > 64 {
			return false
		}
	}
	for _, w := range e.Algebra {
		if w.History != nil {
			bound += int64(len(w.History.Ring.Points)) * 512
		}
	}
	return bound <= d.limits.ByteBudget
}

func (d *IncrementalDiscovery) invalidate(old, next *offlineFrame) {
	a, b := old.economics, next.economics
	global := func(k DependencyCategory) { d.last.Invalidations[k] = len(d.slots) }
	var changed []int
	mark := func(k DependencyCategory, ids []int) {
		d.last.Invalidations[k] += len(ids)
		changed = append(changed, ids...)
	}
	full := false
	x, y := old.snapshot.Status, next.snapshot.Status
	if x.Reorgs != y.Reorgs || x.Verified != y.Verified || x.Quarantined != y.Quarantined || old.view.flags != next.view.flags ||
		(x.Applied.Hash != y.Applied.Hash && (y.Applied.Parent != x.Applied.Hash || y.Applied.Number != x.Applied.Number+1)) {
		global(CanonicalDependency)
		full = true
	}
	if old.view.ref.Policy != next.view.ref.Policy || a.RiskVersion != b.RiskVersion || a.Floor != b.Floor ||
		a.SlippageBPS != b.SlippageBPS || a.MaxPriceAge != b.MaxPriceAge {
		global(PolicyDependency)
		full = true
	}
	if a.GasVersion != b.GasVersion {
		global(CostDependency)
		full = true
	}
	if !reflect.DeepEqual(a.FundingQuotes, b.FundingQuotes) {
		global(FundingDependency)
		full = true
	}
	if rateChanged(a, b, common.Address{}) {
		global(PriceDependency)
		full = true
	}
	for _, p := range next.snapshot.Pools {
		key := common.HexToAddress(p.Address)
		i, ok := old.pools[key]
		if !ok || !sameOfflinePool(old.snapshot.Pools[i], p) || old.view.poolFlags[key] != next.view.poolFlags[key] {
			mark(PoolDependency, d.pools[key])
		}
		// Prepared dynamic fee evidence is opaque and can incorporate older
		// observations. A fresh publication always invalidates its fan-out.
		if p.ProtocolVersion() == quotes.AlgebraV19Directional {
			mark(ObservationDependency, d.pools[key])
		}
	}
	for key, ids := range d.tokens {
		if rateChanged(a, b, key) {
			mark(PriceDependency, ids)
		}
	}
	for key, ids := range d.funding {
		if !reflect.DeepEqual(a.Funding[key], b.Funding[key]) {
			mark(FundingDependency, ids)
		}
	}
	markCost := func(id common.Hash) {
		i, ok := d.byID[id]
		if !ok {
			return
		}
		x, y := a.Costs[id], b.Costs[id]
		xValid, yValid := x.Block == old.view.ref.Block, y.Block == next.view.ref.Block
		x.Block, y.Block = common.Hash{}, common.Hash{}
		if xValid != yValid || !reflect.DeepEqual(x, y) {
			d.last.Invalidations[CostDependency]++
			changed = append(changed, i)
		}
	}
	for key := range a.Costs {
		markCost(key)
	}
	for key := range b.Costs {
		if _, seen := a.Costs[key]; !seen {
			markCost(key)
		}
	}
	slices.Sort(changed)
	for _, i := range slices.Compact(changed) {
		d.dirty(i, true)
	}
	changed = changed[:0]
	for i := range d.unknown {
		changed = append(changed, i)
	}
	d.last.Invalidations[UnknownDependency] = len(changed)
	slices.Sort(changed)
	for _, i := range changed {
		d.dirty(i, false)
	}
	if full || (len(d.slots) > 0 && d.pending*100 >= len(d.slots)*d.limits.FullCutoffPercent) {
		for i := range d.slots {
			d.dirty(i, false)
		}
	}
}

func (d *IncrementalDiscovery) progress() DiscoveryProgress {
	p := d.last
	p.Indexed, p.Pending = len(d.slots), d.pending
	p.Unresolved = len(d.unknown)
	p.EnumerationComplete, p.CapacityBlocked = d.indexDone, d.indexBlocked
	p.Overloaded = d.pending > d.limits.BurstBatch || !d.indexDone || d.indexBlocked
	if id := d.queues[0].first; id != 0 {
		p.OldestAge = int(d.tick - d.slots[id-1].since)
		p.OldestWait = time.Since(d.slots[id-1].enqueuedAt)
	}
	p.StarvationRisk = p.Overloaded || p.OldestAge > (len(d.slots)+1)*(d.limits.PriorityBurst+1)
	return p
}

// Run advances one bounded page and batch. A timeout or superseded item
// remains dirty unless a newer topology superseded its entire index.
func (d *IncrementalDiscovery) Run(ctx context.Context) (DiscoveryProgress, error) {
	return d.run(ctx, (*offlineFrame).evaluate)
}

func (d *IncrementalDiscovery) run(ctx context.Context, evaluate func(*offlineFrame, context.Context, routes.Candidate) DiscoverySample) (DiscoveryProgress, error) {
	d.mu.Lock()
	if d.active {
		d.mu.Unlock()
		return DiscoveryProgress{}, ErrDiscoveryBusy
	}
	if d.frame == nil {
		d.mu.Unlock()
		return DiscoveryProgress{}, errOfflineSuperseded
	}
	d.active = true
	f := d.frame
	d.last.Evaluated, d.last.Exploration, d.last.Cancelled, d.last.Superseded = 0, 0, 0, 0
	d.last.Unsupported, d.last.Unqualified, d.last.QuoteFailures, d.last.EvaluationTime = 0, 0, 0, 0
	trace := decisiontrace.NewAt(time.Now(), f.snapshot.Status.Observed.Number, "offline_discovery", d.limits.TraceEntries)
	ctx = decisiontrace.WithTrace(ctx, trace)
	finish := func(err error) (DiscoveryProgress, error) {
		d.active = false
		trace.End()
		if d.frame != f {
			// Attribute this batch to its original view without writing any
			// counters, results or trace into the newer publication.
			out := DiscoveryProgress{Ref: f.view.ref, EconomicFrame: f.sequence, Superseded: 1, Trace: trace.Snapshot(f.snapshot.Status.Applied.Number)}
			d.mu.Unlock()
			return out, errOfflineSuperseded
		}
		d.last.Trace = trace.Snapshot(f.snapshot.Status.Applied.Number)
		// Acknowledge only after the entire indexed generation has been
		// evaluated. Ack itself compares generations, so a newer mutation
		// arriving during this batch remains dirty.
		if err == nil && d.indexDone && d.pending == 0 && len(d.unknown) == 0 && d.current(f.view, nil) {
			d.state.Ack(f.snapshot.Dirty)
		}
		d.last.LocalRPC = 0
		for _, count := range d.last.Trace.RPCRequests {
			d.last.LocalRPC += int(count)
		}
		p := d.progress()
		d.mu.Unlock()
		return p, err
	}
	if err := d.enumerate(ctx); err != nil {
		// Indexed work is still runnable after an index capacity stop.
		if !errors.Is(err, ErrDiscoveryCapacity) {
			return finish(err)
		}
	}
	if !d.current(f.view, nil) {
		d.last.StateBlocked = true
		return finish(errOfflineSuperseded)
	}
	d.last.StateBlocked = false
	batch := d.limits.Batch
	if d.pending > batch {
		batch = d.limits.BurstBatch
	}
	for range batch {
		if err := ctx.Err(); err != nil {
			return finish(err)
		}
		if d.pending == 0 {
			break
		}
		if !d.current(f.view, nil) {
			return finish(errOfflineSuperseded)
		}
		d.tick++
		explore := d.priority >= d.limits.PriorityBurst || d.queues[1].first == 0
		id := d.queues[1].first
		if explore {
			id = d.queues[0].first
			d.priority = 0
			d.last.Exploration++
		} else {
			d.priority++
		}
		c := d.slots[id-1].c
		d.mu.Unlock()
		timed, cancel := context.WithTimeout(ctx, d.limits.EvaluationTimeout)
		timed, attempt := decisiontrace.Begin(timed, "offline_discovery", c.ID.Hex(), "", 0, true)
		started := time.Now()
		result := evaluate(f, timed, c)
		elapsed := time.Since(started)
		evalErr := timed.Err()
		cancel()
		result.Trace, result.Attempt = trace.ID(), attempt.ID()
		d.mu.Lock()
		if d.frame != f || !d.current(f.view, func() {
			if evalErr == nil {
				d.settle(id-1, result)
			}
		}) {
			attempt.Finish(decisiontrace.Cancelled, decisiontrace.Superseded, false)
			if d.frame == f {
				d.last.Superseded++
			}
			return finish(errOfflineSuperseded)
		}
		d.last.EvaluationTime += elapsed
		if evalErr != nil {
			d.last.Cancelled++
			attempt.Finish(decisiontrace.Cancelled, decisiontrace.ErrorReason(evalErr, decisiontrace.ContextCancelled), false)
			return finish(evalErr)
		}
		d.last.Evaluated++
		if result.Conditions&DiscoveryDeploymentUnqualified != 0 {
			d.last.Unqualified++
		}
		if result.Reason == decisiontrace.UnsupportedMath {
			d.last.Unsupported++
		}
		if result.Reason == decisiontrace.LocalQuoteFailure {
			d.last.QuoteFailures++
		}
		attempt.Slack(result.SlackMicros)
		if result.Expected != "" {
			reason := result.Reason
			if reason == decisiontrace.OK {
				reason = decisiontrace.AnalysisOnly
			}
			attempt.Finish(decisiontrace.Rejected, reason, true)
		} else {
			attempt.Finish(decisiontrace.Deferred, result.Reason, false)
		}
	}
	if d.indexBlocked {
		return finish(ErrDiscoveryCapacity)
	}
	return finish(nil)
}

func (d *IncrementalDiscovery) Results() ([]DiscoveryResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	f := d.frame
	if f == nil || !d.current(f.view, nil) {
		return nil, errOfflineSuperseded
	}
	out := make([]DiscoveryResult, 0, len(d.slots)-d.pending)
	for i := range d.slots {
		s := &d.slots[i]
		if !s.queued {
			out = append(out, DiscoveryResult{f.evaluationID(s.c), s.sample})
		}
	}
	if !d.current(f.view, nil) {
		return nil, errOfflineSuperseded
	}
	if !d.indexDone || d.pending != 0 || len(d.unknown) != 0 {
		return out, ErrDiscoveryIncomplete
	}
	return out, nil
}
