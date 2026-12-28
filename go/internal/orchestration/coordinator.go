// Package orchestration coordinates independent chain-local work. It never signs
// transactions or confers execution authority.
package orchestration

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math/big"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pricing"
)

var ErrCapacity = errors.New("orchestration capacity exhausted")
var ErrInactive = errors.New("chain inactive")
var ErrStale = errors.New("superseded evidence")

// Policy limits are operational bounds, not economic policy or signing authority.
type Policy struct {
	Reporting              *ReportingPolicy `json:"reporting,omitempty"`
	Version                int              `json:"version"`
	MaxOpportunities       int              `json:"max_opportunities"`
	PlanningSlots          int              `json:"planning_slots"`
	PerChainSlots          int              `json:"per_chain_slots"`
	RPCPerSecond           int              `json:"rpc_per_second"`
	ChainRPCPerSecond      int              `json:"chain_rpc_per_second"`
	GroupRPCPerSecond      map[string]int   `json:"group_rpc_per_second"`
	AllocationUnits        int              `json:"allocation_units"`
	ChainAllocationUnits   int              `json:"chain_allocation_units"`
	MemoryBudgetBytes      int64            `json:"memory_budget_bytes"`
	ChainMemoryBudgetBytes int64            `json:"chain_memory_budget_bytes"`
	PlanningBytesPerSlot   int64            `json:"planning_bytes_per_slot"`
	PriorityBurst          int              `json:"priority_burst"`
}

// ReportingPolicy is presentation-only. USDPerUnit is an exact rational
// expressed as a decimal or fraction, with an independently supplied revision.
type ReportingPolicy struct {
	Currency      string      `json:"currency"`
	Precision     int         `json:"precision"`
	USDPerUnit    string      `json:"usd_per_unit"`
	Source        string      `json:"source"`
	Revision      common.Hash `json:"revision"`
	ObservedAt    time.Time   `json:"observed_at"`
	MaxAgeSeconds int64       `json:"max_age_seconds"`
}

func (r *ReportingPolicy) rate(now time.Time) (*big.Rat, bool) {
	if r == nil || len(r.Currency) != 3 || strings.ToUpper(r.Currency) != r.Currency ||
		r.Precision < 0 || r.Precision > 18 || len(r.USDPerUnit) > 160 ||
		r.Source == "" || len(r.Source) > 128 || r.Revision == (common.Hash{}) ||
		r.ObservedAt.IsZero() || r.MaxAgeSeconds < 1 || r.MaxAgeSeconds > 86400*30 {
		return nil, false
	}
	for _, c := range r.Currency {
		if c < 'A' || c > 'Z' {
			return nil, false
		}
	}
	// Restrict the grammar before big.Rat parsing. In particular, scientific
	// notation can request an arbitrarily large exponent in a short string.
	digits, separators := 0, 0
	for _, c := range r.USDPerUnit {
		switch {
		case c >= '0' && c <= '9':
			digits++
		case c == '/' || c == '.':
			separators++
		default:
			return nil, false
		}
	}
	if digits == 0 || digits > 78 || separators > 1 {
		return nil, false
	}
	v, ok := new(big.Rat).SetString(r.USDPerUnit)
	if !ok || v.Sign() <= 0 || v.Num().BitLen() > 256 || v.Denom().BitLen() > 256 ||
		now.Before(r.ObservedAt) || now.Sub(r.ObservedAt) > time.Duration(r.MaxAgeSeconds)*time.Second {
		return nil, false
	}
	return v, true
}

func (r *ReportingPolicy) validConfig() bool {
	if r == nil {
		return true
	}
	_, ok := r.rate(r.ObservedAt)
	return ok
}

func DefaultPolicy() Policy {
	return Policy{Version: 1, MaxOpportunities: 4096, PlanningSlots: 2, PerChainSlots: 1, RPCPerSecond: 100, ChainRPCPerSecond: 20, GroupRPCPerSecond: map[string]int{}, AllocationUnits: 30000000, ChainAllocationUnits: 15000000, MemoryBudgetBytes: 256 << 20, ChainMemoryBudgetBytes: 128 << 20, PlanningBytesPerSlot: 64 << 20, PriorityBurst: 2}
}
func (p Policy) valid() bool {
	if !p.Reporting.validConfig() {
		return false
	}
	if p.AllocationUnits > 1<<40 {
		return false
	}
	if p.PriorityBurst < 0 || p.PriorityBurst > 8 {
		return false
	}
	if p.PlanningBytesPerSlot < 1 || p.MemoryBudgetBytes < p.PlanningBytesPerSlot || p.ChainMemoryBudgetBytes < p.PlanningBytesPerSlot || p.ChainMemoryBudgetBytes > p.MemoryBudgetBytes || p.MemoryBudgetBytes > 1<<40 {
		return false
	}
	if p.Version != 1 || p.MaxOpportunities < 1 || p.MaxOpportunities > 65536 || p.PlanningSlots < 1 || p.PlanningSlots > 8 || p.PerChainSlots < 1 || p.PerChainSlots > p.PlanningSlots || p.RPCPerSecond < 1 || p.RPCPerSecond > 10000 || p.ChainRPCPerSecond < 1 || p.ChainRPCPerSecond > 10000 || len(p.GroupRPCPerSecond) > 64 || p.AllocationUnits < 1 || p.ChainAllocationUnits < 1 || p.ChainAllocationUnits > p.AllocationUnits {
		return false
	}
	for k, v := range p.GroupRPCPerSecond {
		if k == "" || len(k) > 128 || v < 1 || v > 10000 {
			return false
		}
	}
	return true
}
func ownPolicy(p Policy) Policy {
	q := p
	if p.Reporting != nil {
		r := *p.Reporting
		q.Reporting = &r
	}
	q.GroupRPCPerSecond = make(map[string]int, len(p.GroupRPCPerSecond))
	for k, v := range p.GroupRPCPerSecond {
		q.GroupRPCPerSecond[k] = v
	}
	return q
}

// A reporting revision must never invalidate or alter execution evidence.
func sameOperationalPolicy(a, b Policy) bool {
	a.Reporting, b.Reporting = nil, nil
	return reflect.DeepEqual(a, b)
}

type ReportedSelection struct {
	ID        common.Hash `json:"id"`
	Chain     int64       `json:"chain"`
	Currency  string      `json:"currency"`
	Amount    string      `json:"amount,omitempty"`
	Precision int         `json:"precision"`
	Revision  common.Hash `json:"revision"`
	Available bool        `json:"available"`
}

// ReportSelections converts already-ranked USD values for display. An expired
// rate leaves the report unavailable and has no effect on allocation.
func (c *Coordinator) ReportSelections(items []Selection, now time.Time) []ReportedSelection {
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.policy.Reporting
	if r == nil {
		return nil
	}
	rate, valid := r.rate(now)
	out := make([]ReportedSelection, 0, len(items))
	for _, item := range items {
		v := ReportedSelection{ID: item.ID, Chain: item.Chain, Currency: r.Currency, Precision: r.Precision, Revision: r.Revision}
		if usd, ok := new(big.Rat).SetString(item.USD); ok && valid {
			amount, _ := Report(usd, rate)
			v.Amount, v.Available = amount.FloatString(r.Precision), true
		}
		out = append(out, v)
	}
	return out
}

// Evidence describes a conservative USD valuation of already net-of-cost
// settlement amounts. Costs are never deducted again by the allocator.
type Evidence struct {
	ID, Route, Funding, Block, Revision                  common.Hash
	EconomicFrame, FundingProof, RiskVersion, GasVersion common.Hash
	Chain                                                int64
	Asset                                                pricing.Asset
	Rate                                                 pricing.Rate
	Expected, Conservative, Required                     *big.Int
	L1Cost, L2Cost, Repayment                            *big.Int
	Expires                                              time.Time
	MaxPriceAge                                          time.Duration
	Qualified                                            bool
	Resource                                             int
	FundingAdapter                                       string
}
type record struct {
	evidence Evidence
	value    *big.Rat
}
type Epoch struct {
	Chain  int64
	serial uint64
}
type chain struct {
	serial          uint64
	block, revision common.Hash
	paused          bool
	running         int
	waiting         int
	work            context.Context
	cancel          context.CancelFunc
	best            *big.Rat
	bestUntil       time.Time
	changes         chan struct{}
}

func notify(s *chain) {
	select {
	case s.changes <- struct{}{}:
	default:
	}
}

func resetWork(s *chain) {
	if s.cancel != nil {
		s.cancel()
	}
	s.work, s.cancel = context.WithCancel(context.Background())
}

type waiter struct {
	chain   int64
	ready   chan struct{}
	granted bool
}
type Coordinator struct {
	mu              sync.Mutex
	policy          Policy
	previous        *Policy
	revision        uint64
	chains          map[int64]*chain
	records         map[common.Hash]record
	reservations    map[common.Hash]Reservation
	exposure        map[int64][]Reservation
	unknownExposure map[int64]bool
	queue           []*waiter
	last            int64
	priorityRun     int
	running         int
	stopped         bool
	second          int64
	total           int
	perChain        map[int64]int
	groups          map[string]int
	now             func() time.Time
	audit           []Change
}
type Change struct {
	Revision  uint64
	Operation string
	Digest    common.Hash
	At        time.Time
}

func (c *Coordinator) record(operation string) {
	raw, _ := json.Marshal(c.policy)
	c.audit = append(c.audit, Change{c.revision, operation, common.Hash(sha256.Sum256(raw)), c.now().UTC()})
	if len(c.audit) > 128 {
		c.audit = append([]Change(nil), c.audit[len(c.audit)-128:]...)
	}
}

func New(p Policy) (*Coordinator, error) {
	if !p.valid() {
		return nil, errors.New("invalid orchestration policy")
	}
	c := &Coordinator{policy: ownPolicy(p), revision: 1, chains: map[int64]*chain{}, records: map[common.Hash]record{}, reservations: map[common.Hash]Reservation{}, exposure: map[int64][]Reservation{}, unknownExposure: map[int64]bool{}, perChain: map[int64]int{}, groups: map[string]int{}, now: time.Now}
	c.record("initialize")
	return c, nil
}
func (c *Coordinator) Register(id int64) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id <= 0 || c.chains[id] != nil || len(c.chains) >= 8 || len(c.chains) >= c.policy.RPCPerSecond {
		return ErrCapacity
	}
	s := &chain{changes: make(chan struct{}, 1)}
	resetWork(s)
	c.chains[id] = s
	return nil
}

// Changes wakes the scoped worker after a policy or control change. The
// worker must confirm the head again before publishing a new evaluation.
func (c *Coordinator) Changes(id int64) <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.chains[id]; s != nil {
		return s.changes
	}
	return nil
}

func (c *Coordinator) Notify(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.chains[id]; s != nil {
		notify(s)
	}
}
func (c *Coordinator) retire(id int64) {
	if s := c.chains[id]; s != nil {
		s.best = nil
		s.bestUntil = time.Time{}
	}
	for k, r := range c.records {
		if r.evidence.Chain == id {
			delete(c.records, k)
		}
	}
}

// Observe invalidates all prior publications on a canonical or config change.
func (c *Coordinator) Observe(id int64, block, revision common.Hash) Epoch {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.chains[id]
	if s == nil || s.paused || c.stopped || block == (common.Hash{}) || revision == (common.Hash{}) {
		return Epoch{}
	}
	if s.block != block || s.revision != revision {
		s.serial++
		s.block = block
		s.revision = revision
		c.retire(id)
	}
	return Epoch{id, s.serial}
}

// WorkContext is cancelled on policy or scope changes. Head changes invalidate
// publication immediately without interrupting canonical acquisition.
func (c *Coordinator) WorkContext(parent context.Context, epoch Epoch) (context.Context, func(), error) {
	c.mu.Lock()
	s := c.chains[epoch.Chain]
	if s == nil || c.stopped || s.paused || s.serial != epoch.serial {
		c.mu.Unlock()
		return nil, nil, ErrStale
	}
	work := s.work
	c.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	stop := context.AfterFunc(work, cancel)
	return ctx, func() { stop(); cancel() }, nil
}
func (c *Coordinator) Current(id int64, block, revision common.Hash) Epoch {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.chains[id]
	if s == nil || c.stopped || s.paused || s.block != block || s.revision != revision {
		return Epoch{}
	}
	return Epoch{id, s.serial}
}
func (c *Coordinator) Invalidate(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.chains[id]; s != nil {
		resetWork(s)
		s.serial++
		s.block = common.Hash{}
		c.retire(id)
	}
}
func (c *Coordinator) ClearPublication(epoch Epoch) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.chains[epoch.Chain]
	if s == nil || c.stopped || s.paused || s.serial != epoch.serial {
		return false
	}
	c.retire(epoch.Chain)
	return true
}
func (c *Coordinator) InvalidateEpoch(epoch Epoch) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s := c.chains[epoch.Chain]; s != nil && s.serial == epoch.serial {
		resetWork(s)
		s.serial++
		s.block = common.Hash{}
		c.retire(epoch.Chain)
	}
}
func (c *Coordinator) Pause(id int64, pause bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.chains[id]
	if s == nil {
		return ErrInactive
	}
	s.paused = pause
	resetWork(s)
	s.serial++
	s.block = common.Hash{}
	c.retire(id)
	notify(s)
	c.dispatch()
	return nil
}
func (c *Coordinator) Stop(stop bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.stopped = stop
	for id, s := range c.chains {
		resetWork(s)
		s.serial++
		s.block = common.Hash{}
		c.retire(id)
		notify(s)
	}
	c.dispatch()
}
func (c *Coordinator) Publish(epoch Epoch, e Evidence, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.chains[e.Chain]
	if s == nil || c.stopped || s.paused || epoch.Chain != e.Chain || epoch.serial != s.serial || e.Block != s.block || e.Revision != s.revision {
		return ErrStale
	}
	if e.ID == (common.Hash{}) || e.Route == (common.Hash{}) || e.Funding == (common.Hash{}) ||
		e.EconomicFrame == (common.Hash{}) || e.FundingProof == (common.Hash{}) || e.RiskVersion == (common.Hash{}) || e.GasVersion == (common.Hash{}) || !e.Qualified || e.Resource < 1 || e.FundingAdapter == "" || len(e.FundingAdapter) > 64 ||
		e.Asset.ChainID != e.Chain || e.Rate.Asset != e.Asset || e.Asset.Decimals > 77 || e.Rate.Source == "" || len(e.Rate.Source) > 256 ||
		!e.Rate.Valid(now, e.MaxPriceAge) || !now.Before(e.Expires) || e.Expected == nil || e.Conservative == nil || e.Required == nil ||
		e.L1Cost == nil || e.L2Cost == nil || e.Repayment == nil || e.L1Cost.Sign() < 0 || e.L2Cost.Sign() < 0 || e.Repayment.Sign() <= 0 ||
		e.L1Cost.BitLen() > 256 || e.L2Cost.BitLen() > 256 || e.Repayment.BitLen() > 256 ||
		e.Conservative.Sign() <= 0 || e.Required.Sign() <= 0 || e.Conservative.Cmp(e.Required) < 0 ||
		e.Expected.Sign() < 0 || e.Expected.BitLen() > 256 || e.Conservative.BitLen() > 256 || e.Required.BitLen() > 256 ||
		e.Rate.USDBound.Num().BitLen() > 256 || e.Rate.USDBound.Denom().BitLen() > 256 {
		return errors.New("unqualified economic evidence")
	}
	if _, ok := c.records[e.ID]; ok {
		return errors.New("duplicate immutable opportunity")
	}
	if _, ok := c.records[e.ID]; !ok && len(c.records) >= c.policy.MaxOpportunities {
		return ErrCapacity
	}
	e.Expected = new(big.Int).Set(e.Expected)
	e.Conservative = new(big.Int).Set(e.Conservative)
	e.Required = new(big.Int).Set(e.Required)
	e.L1Cost = new(big.Int).Set(e.L1Cost)
	e.L2Cost = new(big.Int).Set(e.L2Cost)
	e.Repayment = new(big.Int).Set(e.Repayment)
	e.Rate.USDBound = new(big.Rat).Set(e.Rate.USDBound)
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(e.Asset.Decimals)), nil)
	value := new(big.Rat).Mul(new(big.Rat).SetFrac(e.Conservative, scale), e.Rate.USDBound)
	c.records[e.ID] = record{e, value}
	if s.best == nil || value.Cmp(s.best) > 0 {
		s.best = new(big.Rat).Set(value)
		s.bestUntil = e.Expires
		if expiry := e.Rate.UpdatedAt.Add(e.MaxPriceAge); expiry.Before(s.bestUntil) {
			s.bestUntil = expiry
		}
	}
	return nil
}

// Report converts a value for presentation only. The caller supplies a
// separately qualified USD price for the reporting unit; no policy reads it.
func Report(usd, unitUSD *big.Rat) (*big.Rat, error) {
	if usd == nil || unitUSD == nil || unitUSD.Sign() <= 0 {
		return nil, errors.New("unknown reporting rate")
	}
	return new(big.Rat).Quo(usd, unitUSD), nil
}

// Selection is a recommendation only. The caller must independently satisfy
// all execution gates. Reservation capacity is measured in configured units.
type Selection struct {
	ID             common.Hash
	Chain          int64
	USD            string
	Resource       int
	FundingAdapter string
}

// Reservations are orchestration budget holds, never nonce or fund authority.
// They survive invalidation and suspension until explicitly released.
type Reservation struct {
	ID, Route common.Hash
	Chain     int64
	Units     int
}

// SetExposure replaces a chain's journal-derived exposure. An absent entry
// remains unknown and consumes its full chain allocation until verified.
func (c *Coordinator) SetExposure(id int64, items []Reservation) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.chains[id] == nil || len(items) > 4096 {
		return ErrCapacity
	}
	seen := map[common.Hash]bool{}
	for _, v := range items {
		if v.Chain != id || v.ID == (common.Hash{}) || v.Route == (common.Hash{}) || v.Units < 1 || int64(v.Units) > 1<<40 || seen[v.ID] {
			return errors.New("invalid journal exposure")
		}
		seen[v.ID] = true
	}
	c.exposure[id] = append([]Reservation(nil), items...)
	c.unknownExposure[id] = false
	return nil
}
func (c *Coordinator) UnknownExposure(id int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.chains[id] != nil {
		c.unknownExposure[id] = true
	}
}
func (c *Coordinator) exposureUsage() (int, map[int64]int, map[common.Hash]bool) {
	total := 0
	local := map[int64]int{}
	routes := map[common.Hash]bool{}
	for id := range c.chains {
		items := c.exposure[id]
		for _, v := range items {
			total += v.Units
			local[id] += v.Units
			routes[v.Route] = true
		}
		if c.unknownExposure[id] || items == nil {
			// A verified empty slice may be nil; presence is tracked separately.
			if _, known := c.exposure[id]; !known || c.unknownExposure[id] {
				if local[id] < c.policy.ChainAllocationUnits {
					total += c.policy.ChainAllocationUnits - local[id]
					local[id] = c.policy.ChainAllocationUnits
				}
			}
		}
	}
	return total, local, routes
}

func (c *Coordinator) Reserve(id common.Hash, now time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	r, ok := c.records[id]
	if !ok || c.stopped {
		return ErrStale
	}
	s := c.chains[r.evidence.Chain]
	if s == nil || s.paused || !now.Before(r.evidence.Expires) || !r.evidence.Rate.Valid(now, r.evidence.MaxPriceAge) {
		return ErrStale
	}
	if _, exists := c.reservations[id]; exists {
		return ErrCapacity
	}
	total, usage, routes := c.exposureUsage()
	local := usage[r.evidence.Chain]
	if _, known := c.exposure[r.evidence.Chain]; !known || c.unknownExposure[r.evidence.Chain] || routes[r.evidence.Route] {
		return ErrCapacity
	}
	for _, v := range c.reservations {
		if v.Route == r.evidence.Route {
			return ErrCapacity
		}
		total += v.Units
		if v.Chain == r.evidence.Chain {
			local += v.Units
		}
	}
	if r.evidence.Resource > c.policy.AllocationUnits-total || r.evidence.Resource > c.policy.ChainAllocationUnits-local || len(c.reservations) >= c.policy.MaxOpportunities {
		return ErrCapacity
	}
	c.reservations[id] = Reservation{id, r.evidence.Route, r.evidence.Chain, r.evidence.Resource}
	return nil
}
func (c *Coordinator) Release(id common.Hash) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.reservations, id)
}

func (c *Coordinator) Rank(now time.Time, capacity int) []Selection {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.stopped || capacity <= 0 {
		return nil
	}
	rs := make([]record, 0, len(c.records))
	for id, r := range c.records {
		s := c.chains[r.evidence.Chain]
		if s == nil || s.paused || !now.Before(r.evidence.Expires) || !r.evidence.Rate.Valid(now, r.evidence.MaxPriceAge) {
			delete(c.records, id)
			continue
		}
		rs = append(rs, r)
	}
	sort.Slice(rs, func(i, j int) bool {
		n := rs[i].value.Cmp(rs[j].value)
		if n != 0 {
			return n > 0
		}
		return bytes.Compare(rs[i].evidence.ID[:], rs[j].evidence.ID[:]) < 0
	})
	if capacity > c.policy.AllocationUnits {
		capacity = c.policy.AllocationUnits
	}
	out := make([]Selection, 0, len(rs))
	total, perChain, used := c.exposureUsage()
	capacity -= total
	for _, v := range c.reservations {
		capacity -= v.Units
		used[v.Route] = true
		perChain[v.Chain] += v.Units
	}
	for _, r := range rs {
		e := r.evidence
		if _, known := c.exposure[e.Chain]; !known || c.unknownExposure[e.Chain] {
			continue
		}
		if e.Resource > capacity || used[e.Route] || e.Resource > c.policy.ChainAllocationUnits-perChain[e.Chain] {
			continue
		}
		capacity -= e.Resource
		perChain[e.Chain] += e.Resource
		used[e.Route] = true
		out = append(out, Selection{e.ID, e.Chain, r.value.RatString(), e.Resource, e.FundingAdapter})
	}
	return out
}
func (c *Coordinator) Allocate(now time.Time) []Selection {
	return c.Rank(now, int(^uint(0)>>1))
}

// Acquire uses a bounded round-robin queue. A chain may have at most one
// waiting worker; fairness assumes active workers eventually release slots.
func (c *Coordinator) Acquire(ctx context.Context, id int64) (func(), error) {
	c.mu.Lock()
	s := c.chains[id]
	if ctx.Err() != nil {
		c.mu.Unlock()
		return nil, ctx.Err()
	}
	if s == nil || s.paused || c.stopped {
		c.mu.Unlock()
		return nil, ErrInactive
	}
	if s.waiting != 0 {
		c.mu.Unlock()
		return nil, ErrCapacity
	}
	w := &waiter{chain: id, ready: make(chan struct{})}
	s.waiting++
	c.queue = append(c.queue, w)
	c.dispatch()
	c.mu.Unlock()
	select {
	case <-w.ready:
	case <-ctx.Done():
	}
	c.mu.Lock()
	if !w.granted {
		for i, q := range c.queue {
			if q == w {
				c.queue = append(c.queue[:i], c.queue[i+1:]...)
				s.waiting--
				break
			}
		}
		c.dispatch()
		c.mu.Unlock()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrInactive
	}
	if ctx.Err() != nil || s.paused || c.stopped {
		s.running--
		c.running--
		c.dispatch()
		c.mu.Unlock()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, ErrInactive
	}
	c.mu.Unlock()
	var once sync.Once
	return func() { once.Do(func() { c.mu.Lock(); s.running--; c.running--; c.dispatch(); c.mu.Unlock() }) }, nil
}
func (c *Coordinator) dispatch() {
	if c.stopped {
		for _, w := range c.queue {
			c.chains[w.chain].waiting--
			close(w.ready)
		}
		c.queue = nil
		return
	}
	for i := 0; i < len(c.queue); {
		w := c.queue[i]
		if c.chains[w.chain].paused {
			c.chains[w.chain].waiting--
			close(w.ready)
			c.queue = append(c.queue[:i], c.queue[i+1:]...)
			continue
		}
		i++
	}
	for c.running < c.policy.PlanningSlots && int64(c.running+1)*c.policy.PlanningBytesPerSlot <= c.policy.MemoryBudgetBytes {
		best := -1
		for i, w := range c.queue {
			s := c.chains[w.chain]
			if s.running >= c.policy.PerChainSlots || int64(s.running+1)*c.policy.PlanningBytesPerSlot > c.policy.ChainMemoryBudgetBytes {
				continue
			}
			if best < 0 || (w.chain > c.last && (c.queue[best].chain <= c.last || w.chain < c.queue[best].chain)) || (w.chain <= c.last && c.queue[best].chain <= c.last && w.chain < c.queue[best].chain) {
				best = i
			}
		}
		if best < 0 {
			return
		}
		// Prefer recent qualified value for a bounded burst. The next grant
		// follows round robin, so persistent high value cannot monopolize slots.
		normal := best
		if c.priorityRun < c.policy.PriorityBurst && len(c.queue) > 1 {
			now := c.now()
			score := func(i int) *big.Rat {
				s := c.chains[c.queue[i].chain]
				if s.best != nil && now.Before(s.bestUntil) {
					return s.best
				}
				return nil
			}
			for i, w := range c.queue {
				s := c.chains[w.chain]
				if s.running >= c.policy.PerChainSlots || int64(s.running+1)*c.policy.PlanningBytesPerSlot > c.policy.ChainMemoryBudgetBytes {
					continue
				}
				if v := score(i); v != nil && (score(best) == nil || v.Cmp(score(best)) > 0) {
					best = i
				}
			}
		}
		if best != normal {
			c.priorityRun++
		} else {
			c.priorityRun = 0
		}
		w := c.queue[best]
		c.queue = append(c.queue[:best], c.queue[best+1:]...)
		s := c.chains[w.chain]
		s.waiting--
		s.running++
		c.running++
		c.last = w.chain
		w.granted = true
		close(w.ready)
	}
}

// AllowRPC accounts each actual HTTP dispatch, including retries, against
// global, chain and shared account-group limits. Rejection never sends a request.
func (c *Coordinator) AllowRPC(id int64, group string) error {
	return c.AllowRPCFor(id, group, false)
}
func (c *Coordinator) AllowRPCFor(id int64, group string, recovery bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := c.chains[id]
	if s == nil || ((s.paused || c.stopped) && !recovery) {
		return ErrInactive
	}
	sec := c.now().Unix()
	if sec != c.second {
		c.second = sec
		c.total = 0
		clear(c.perChain)
		clear(c.groups)
	}
	// Reserve a share for each configured chain, including temporarily
	// unavailable chains. A noisy chain cannot monopolize the global budget.
	share := c.policy.RPCPerSecond / len(c.chains)
	if c.total >= c.policy.RPCPerSecond || c.perChain[id] >= min(c.policy.ChainRPCPerSecond, share) {
		return ErrCapacity
	}
	if limit, ok := c.policy.GroupRPCPerSecond[group]; ok && c.groups[group] >= limit {
		return ErrCapacity
	}
	c.total++
	c.perChain[id]++
	if _, ok := c.policy.GroupRPCPerSecond[group]; ok {
		c.groups[group]++
	}
	return nil
}
func (c *Coordinator) Update(p Policy) error {
	if !p.valid() {
		return errors.New("invalid orchestration policy")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if p.RPCPerSecond < len(c.chains) {
		return errors.New("RPC budget smaller than configured chain count")
	}
	old := c.policy
	operationalChange := !sameOperationalPolicy(old, p)
	c.previous = &old
	c.policy = ownPolicy(p)
	c.revision++
	c.record("update")
	if !operationalChange {
		return nil
	}
	for id, s := range c.chains {
		resetWork(s)
		s.serial++
		s.block = common.Hash{}
		c.retire(id)
		notify(s)
	}
	c.dispatch()
	return nil
}

// ValidateUpdate permits the control plane to persist a validated revision
// before activation. Chain membership is fixed after daemon initialization.
func (c *Coordinator) ValidateUpdate(p Policy) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !p.valid() || p.RPCPerSecond < len(c.chains) {
		return errors.New("invalid orchestration policy")
	}
	return nil
}

// RestorePrevious is used during startup before controls or workers start.
func (c *Coordinator) RestorePrevious(p Policy) error {
	if !p.valid() {
		return errors.New("invalid previous policy")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	q := ownPolicy(p)
	c.previous = &q
	return nil
}
func (c *Coordinator) Rollback() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.previous == nil {
		return errors.New("no previous policy")
	}
	old := c.policy
	c.policy = *c.previous
	c.previous = &old
	c.revision++
	c.record("rollback")
	if sameOperationalPolicy(old, c.policy) {
		return nil
	}
	for id, s := range c.chains {
		resetWork(s)
		s.serial++
		s.block = common.Hash{}
		c.retire(id)
		notify(s)
	}
	c.dispatch()
	return nil
}

type Status struct {
	Revision                               uint64
	Stopped                                bool
	Active, Opportunities, Running, Queued int
}
type Inspection struct {
	Status                Status
	Policy                Policy
	Audit                 []Change
	Chains                map[int64]ChainStatus
	RPCItemsThisSecond    int
	Reservations          int
	PlanningReservedBytes int64
}
type ChainStatus struct {
	Paused                                             bool
	Block, Revision                                    common.Hash
	Running, Queued, Opportunities, RPCItemsThisSecond int
}

func (c *Coordinator) Inspect() Inspection {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := Inspection{Policy: ownPolicy(c.policy), Audit: append([]Change(nil), c.audit...), Chains: map[int64]ChainStatus{}, Reservations: len(c.reservations)}
	active := 0
	for id, s := range c.chains {
		if !s.paused {
			active++
		}
		n := 0
		for _, r := range c.records {
			if r.evidence.Chain == id {
				n++
			}
		}
		out.Chains[id] = ChainStatus{s.paused, s.block, s.revision, s.running, s.waiting, n, c.perChain[id]}
	}
	out.PlanningReservedBytes = int64(c.running) * c.policy.PlanningBytesPerSlot
	out.Status = Status{c.revision, c.stopped, active, len(c.records), c.running, len(c.queue)}
	if c.now().Unix() == c.second {
		out.RPCItemsThisSecond = c.total
	}
	return out
}

func (c *Coordinator) Status() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, s := range c.chains {
		if !s.paused {
			n++
		}
	}
	return Status{c.revision, c.stopped, n, len(c.records), c.running, len(c.queue)}
}
