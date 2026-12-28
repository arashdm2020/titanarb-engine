// Package runtimev2 connects canonical publication, local discovery, sizing and
// execution planning. It has no signer, network submitter or legacy quote path.
package runtimev2

import (
	"context"
	"errors"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/quotes"
)

// EvidenceSource is the qualification boundary. No default implementation
// grants execution. Implementations must verify deployment, funding, price,
// fee calibration, risk, ordering policy and current canonical identity.
type EvidenceSource interface {
	Sizing(context.Context, market.RouteEvaluationID, funding.Source) (market.SizingOptions, error)
	Qualify(context.Context, market.ExecutionQuote, market.SizingFunding) (Terms, error)
	Revalidate(context.Context, execution.PlanSpec, string) error
}
type Terms struct {
	Signer, Destination                 common.Address
	Deployment, RiskVersion, GasVersion common.Hash
	FundingProvider                     common.Hash
	FundingDeployment                   common.Address
	FundingAdapter                      string
	Gas                                 uint64
	FeeCap, TipCap, MaxLoss             *big.Int
	Ordering                            fees.OrderingPolicy
	BaseFee                             *big.Int
	Expires                             time.Time
}
type Engine struct {
	work             sync.Mutex
	ingest           sync.Mutex
	mu               sync.Mutex
	state            *market.CanonicalState
	discovery        *market.IncrementalDiscovery
	evidence         EvidenceSource
	adapters         map[string]common.Address
	plans            map[common.Hash]market.RouteEvaluationID
	issued           map[market.RouteEvaluationID]common.Hash
	frame            uint64
	cursor, maxPlans int
}

func New(state *market.CanonicalState, d *market.IncrementalDiscovery, e EvidenceSource, adapters map[string]common.Address, maxPlans int) (*Engine, error) {
	if state == nil || d == nil || e == nil || maxPlans < 1 || maxPlans > 256 {
		return nil, errors.New("invalid V2 runtime limits")
	}
	a := make(map[string]common.Address, len(adapters))
	for k, v := range adapters {
		if v == (common.Address{}) {
			return nil, errors.New("invalid adapter")
		}
		a[k] = v
	}
	return &Engine{state: state, discovery: d, evidence: e, adapters: a, plans: make(map[common.Hash]market.RouteEvaluationID), issued: make(map[market.RouteEvaluationID]common.Hash), maxPlans: maxPlans}, nil
}

// Ingest never uses a legacy quote or treats a gap as continuity. Publication
// invalidates all previously issued planning authority, including same-height reorgs.
func (e *Engine) Ingest(ctx context.Context, h market.HeadObservation, universe []pools.Pool, policy common.Hash, economics market.OfflineEconomics) error {
	e.ingest.Lock()
	defer e.ingest.Unlock()
	if !e.state.Observe(h) {
		return errors.New("duplicate or obsolete head")
	}
	return e.advanceObserved(ctx, h, universe, policy, economics)
}

// IngestObserved processes a head already observed by the daemon. Observation
// can continue while bounded canonical acquisition is in progress.
func (e *Engine) IngestObserved(ctx context.Context, h market.HeadObservation, universe []pools.Pool, policy common.Hash, economics market.OfflineEconomics) error {
	e.ingest.Lock()
	defer e.ingest.Unlock()
	return e.advanceObserved(ctx, h, universe, policy, economics)
}

func (e *Engine) advanceObserved(ctx context.Context, h market.HeadObservation, universe []pools.Pool, policy common.Hash, economics market.OfflineEconomics) error {
	observed := e.state.Status().Observed
	if observed.Number != h.Number || observed.Hash != h.Hash {
		return errors.New("observed head superseded")
	}
	e.mu.Lock()
	clear(e.plans)
	clear(e.issued)
	e.mu.Unlock()
	endState := decisiontrace.Start(ctx, "canonical_state", "local")
	head, err := e.state.AdvanceAt(ctx, universe, h)
	if errors.Is(err, market.ErrStateGap) {
		err = e.state.Resynchronize(ctx, head, universe)
	}
	endState()
	if err != nil {
		return err
	}
	status := e.state.Status()
	if !status.Verified || status.Applied.Hash != h.Hash || status.Observed.Hash != h.Hash {
		return errors.New("canonical publication superseded")
	}
	endIndex := decisiontrace.Start(ctx, "discovery_publication", "local")
	_, err = e.discovery.Publish(ctx, policy, economics)
	endIndex()
	return err
}

// PublishEconomics invalidates plans on price or policy changes at the same head.
func (e *Engine) PublishEconomics(ctx context.Context, policy common.Hash, economics market.OfflineEconomics) error {
	e.ingest.Lock()
	defer e.ingest.Unlock()
	e.mu.Lock()
	clear(e.plans)
	clear(e.issued)
	e.mu.Unlock()
	_, err := e.discovery.Publish(ctx, policy, economics)
	return err
}

type Cycle struct {
	Plans              []*execution.Plan
	Deferred, Rejected int
	Discovery          market.DiscoveryProgress
}
type Publication struct {
	Head      market.HeadObservation
	Pools     []pools.Pool
	Policy    common.Hash
	Economics market.OfflineEconomics
}
type Event struct {
	Cycle Cycle
	Err   error
}

// Run is a signer-free headless orchestration loop. One planning worker
// coalesces wakeups while ingestion continues independently. Consumers must
// revalidate a plan at execution time; a new publication invalidates old plans.
func (e *Engine) Run(ctx context.Context, input <-chan Publication, output chan<- Event, maxCandidates, evaluations int) error {
	if maxCandidates < 1 || maxCandidates > e.maxPlans || evaluations < 2 {
		return errors.New("invalid runtime budgets")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
				c, err := e.PlanCycle(ctx, maxCandidates, optimizer.NewSizeBudget(int64(evaluations)))
				select {
				case output <- Event{c, err}:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	defer func() { cancel(); <-done }()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case p, ok := <-input:
			if !ok {
				return nil
			}
			if err := e.Ingest(ctx, p.Head, p.Pools, p.Policy, p.Economics); err != nil {
				return err
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}
}

// PlanCycle bounds both candidate count and exact sizing evaluations. A
// budget-exhausted candidate remains deferred. No signing or submission occurs.
func (e *Engine) PlanCycle(ctx context.Context, maxCandidates int, cycle *optimizer.SizeBudget) (Cycle, error) {
	e.work.Lock()
	defer e.work.Unlock()
	var out Cycle
	if maxCandidates < 1 || maxCandidates > e.maxPlans || cycle == nil {
		return out, errors.New("invalid planning budget")
	}
	endDiscovery := decisiontrace.Start(ctx, "discovery_evaluation", "local")
	p, err := e.discovery.Run(ctx)
	endDiscovery()
	out.Discovery = p
	if err != nil {
		return out, err
	}
	results, err := e.discovery.Results()
	if err != nil && !errors.Is(err, market.ErrDiscoveryIncomplete) {
		return out, err
	}
	if len(results) == 0 {
		if err != nil {
			out.Deferred = p.Pending + p.Unresolved
		}
		return out, err
	}
	if e.frame != p.EconomicFrame {
		e.frame = p.EconomicFrame
		e.cursor = 0
	}
	// Compare sources on the same route and immutable frame. An incomplete
	// comparison cannot authorize a plan. Group order follows discovery order.
	type alternative struct {
		result market.DiscoveryResult
		source funding.Source
	}
	var groups [][]alternative
	byRoute := make(map[common.Hash]int)
	for _, r := range results {
		route, source, ok := e.discovery.CandidateIdentity(r.Current)
		if !ok {
			out.Deferred++
			continue
		}
		i, found := byRoute[route]
		if !found {
			i = len(groups)
			byRoute[route] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], alternative{r, source})
	}
	if len(groups) == 0 {
		return out, nil
	}
	if e.cursor >= len(groups) {
		e.cursor = 0
	}
	work := 0
	for range len(groups) {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		if cycle.Used() >= cycle.Limit() {
			break
		}
		group := groups[e.cursor]
		if len(group) > maxCandidates-work {
			if work != 0 {
				break
			}
			out.Deferred += len(group)
			e.cursor = (e.cursor + 1) % len(groups)
			continue
		}
		e.cursor = (e.cursor + 1) % len(groups)
		work += len(group)
		if len(group) != e.discovery.FundingAlternatives(group[0].result.Current) {
			out.Deferred += len(group)
			continue
		}
		e.mu.Lock()
		issued := false
		for _, a := range group {
			_, exists := e.issued[a.result.Current]
			issued = issued || exists
		}
		e.mu.Unlock()
		if issued {
			continue
		}
		var plan *execution.Plan
		var best *big.Int
		var bestID common.Hash
		var current market.RouteEvaluationID
		complete := true
		for _, a := range group {
			model, supported := funding.Model(a.source.Adapter)
			// Analysis-only mechanisms cannot produce execution plans.
			if !supported || !a.source.Execution || !model.Capabilities().Execution {
				continue
			}
			r := a.result
			if r.Sample.Expected == "" {
				complete = false
				break
			}
			opts, err := e.evidence.Sizing(ctx, r.Current, a.source)
			if err != nil {
				complete = false
				break
			}
			opts.Cycle = cycle
			endSizing := decisiontrace.Start(ctx, "local_sizing", "local")
			sized, err := e.discovery.SizeCandidate(ctx, r.Current.Candidate, opts)
			endSizing()
			if err != nil || sized.Reason == decisiontrace.OptimizationBudget {
				complete = false
				break
			}
			if sized.Reason == decisiontrace.NoFeasibleSize {
				continue
			}
			if sized.Reason != decisiontrace.AnalysisOnly || sized.Search.Best == nil {
				complete = false
				break
			}
			endQuote := decisiontrace.Start(ctx, "execution_quote", "local")
			q, err := e.discovery.QuoteForExecution(ctx, sized, opts.Funding)
			endQuote()
			if err != nil {
				complete = false
				break
			}
			terms, err := e.evidence.Qualify(ctx, q, opts.Funding)
			if err != nil {
				complete = false
				break
			}
			p, err := e.makePlan(q, opts.Funding, terms)
			if err != nil {
				complete = false
				break
			}
			if funding.Prefer(q.Conservative, q.ID.Candidate, best, bestID) {
				plan, best, bestID, current = p, q.Conservative, q.ID.Candidate, q.ID
			}
		}
		if !complete || (plan != nil && !e.discovery.SizingCurrent(current)) {
			out.Deferred += len(group)
			continue
		}
		if plan == nil {
			continue
		}
		e.mu.Lock()
		if len(e.plans) >= e.maxPlans {
			e.mu.Unlock()
			out.Deferred++
			continue
		}
		e.plans[plan.ID()] = current
		e.issued[current] = plan.ID()
		e.mu.Unlock()
		out.Plans = append(out.Plans, plan)
	}
	out.Deferred += len(results) - work + p.Pending + p.Unresolved
	return out, nil
}
func (e *Engine) makePlan(q market.ExecutionQuote, f market.SizingFunding, t Terms) (*execution.Plan, error) {
	if err := funding.Validate(q.FundingSource, f, q.ID.Snapshot.Chain, q.ID.Snapshot.Block, q.RiskVersion, time.Now()); err != nil {
		return nil, err
	}
	if t.Expires.IsZero() || !time.Now().Before(t.Expires) || t.RiskVersion != f.Policy ||
		t.RiskVersion != q.RiskVersion || t.GasVersion != q.GasVersion ||
		t.Deployment == (common.Hash{}) || t.GasVersion == (common.Hash{}) ||
		t.FundingProvider != q.FundingSource.ID || t.FundingDeployment != q.FundingSource.Deployment ||
		t.FundingAdapter != q.FundingSource.Adapter || f.Provider != t.FundingDeployment {
		return nil, errors.New("unqualified execution terms")
	}
	bid, err := t.Ordering.Bid(q.ID.Snapshot.Chain, t.BaseFee, t.FeeCap, t.TipCap)
	if err != nil || bid.Cmp(t.TipCap) != 0 {
		return nil, errors.New("unqualified ordering bid")
	}
	expires := t.Expires
	if f.Expires.Before(expires) {
		expires = f.Expires
	}
	req := execution.Request{Asset: q.Asset, Amount: q.Amount, Deadline: big.NewInt(expires.Unix()), MinProfit: q.ContractFloor}
	for _, h := range q.Hops {
		key := h.Deployment
		if key == "" {
			key = h.Venue
		}
		a := e.adapters[key]
		if a == (common.Address{}) {
			return nil, errors.New("unsupported adapter")
		}
		step := execution.SwapStep{Adapter: a, TokenIn: h.From, TokenOut: h.To, AmountOutMinimum: h.Minimum}
		if h.Protocol == quotes.UniswapV3CoreV100 {
			var err error
			step.Data, err = execution.EncodeUniswapFee(h.Fee)
			if err != nil {
				return nil, err
			}
		} else if h.Protocol != quotes.AlgebraV19Directional {
			return nil, errors.New("unsupported venue")
		}
		req.Steps = append(req.Steps, step)
	}
	revision := q.FundingSource.Revision
	if revision == (common.Hash{}) {
		revision = q.ID.Snapshot.Policy
	}
	s := execution.PlanSpec{Chain: q.ID.Snapshot.Chain, Signer: t.Signer, Destination: t.Destination, Funding: q.Asset,
		Candidate: q.ID.Candidate, Route: q.Route, Block: q.ID.Snapshot.Block, BlockNumber: e.state.Status().Applied.Number,
		Generation: q.ID.Snapshot.Generation, Deployment: t.Deployment, EconomicFrame: q.FrameProof,
		RiskVersion: t.RiskVersion, GasVersion: t.GasVersion, FundingProof: f.Provenance, QuoteProof: q.Proof,
		Created: time.Now().UTC(), Expires: expires, Trace: q.Proof.Hex(), Request: req, Gas: t.Gas,
		FeeCap: t.FeeCap, TipCap: t.TipCap, MaxLoss: t.MaxLoss, Expected: q.Expected, Conservative: q.Conservative, Required: q.Required}
	if err := execution.BindFunding(&s, q.FundingSource, revision, q.ID.Snapshot.Policy, q.Repayment); err != nil {
		return nil, err
	}
	return execution.NewPlan(s)
}

// Validate is required at every lifecycle transition. A plan not issued by
// this engine, or from any superseded publication, cannot be authorized.
func (e *Engine) Validate(ctx context.Context, s execution.PlanSpec, stage string) error {
	p, err := execution.NewPlan(s)
	if err != nil {
		return err
	}
	e.mu.Lock()
	id, ok := e.plans[p.ID()]
	e.mu.Unlock()
	if !ok || !e.discovery.SizingCurrent(id) {
		return errors.New("execution plan superseded or not issued")
	}
	if err := e.evidence.Revalidate(ctx, s, stage); err != nil {
		return err
	}
	e.mu.Lock()
	_, stillIssued := e.plans[p.ID()]
	e.mu.Unlock()
	if !stillIssued || !e.discovery.SizingCurrent(id) {
		return errors.New("execution plan superseded during validation")
	}
	return nil
}
