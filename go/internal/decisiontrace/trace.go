// Package decisiontrace records bounded, credential-free decision evidence.
package decisiontrace

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Reason string

const (
	OK                 Reason = "OK"
	Stale              Reason = "STALE_STATE"
	Incomplete         Reason = "INCOMPLETE_STATE"
	RPCFailure         Reason = "RPC_FAILURE"
	RPCApplication     Reason = "RPC_APPLICATION"
	RPCUnsupported     Reason = "RPC_UNSUPPORTED"
	RPCInconsistent    Reason = "RPC_INCONSISTENT"
	SimulationRevert   Reason = "SIM_REVERT"
	Timeout            Reason = "TIMEOUT"
	Quota              Reason = "RPC_QUOTA"
	QuoteBudget        Reason = "QUOTE_BUDGET"
	SelectionBudget    Reason = "SELECTION_BUDGET"
	OptimizationBudget Reason = "OPTIMIZATION_BUDGET"
	UnknownPrice       Reason = "UNKNOWN_PRICE"
	UnknownGas         Reason = "UNKNOWN_GAS"
	UnknownEconomics   Reason = "UNKNOWN_ECONOMICS"
	LocalQuoteFailure  Reason = "LOCAL_QUOTE_FAILURE"
	UnsupportedMath    Reason = "UNSUPPORTED_MATH"
	AnalysisOnly       Reason = "ANALYSIS_ONLY"
	Funding            Reason = "INSUFFICIENT_FUNDING"
	Threshold          Reason = "PRELIMINARY_THRESHOLD"
	NoFeasibleSize     Reason = "NO_FEASIBLE_SIZE"
	NetProfit          Reason = "INSUFFICIENT_NET_PROFIT"
	SimulationFailure  Reason = "SIMULATION_FAILURE"
	Policy             Reason = "EXECUTION_POLICY"
	ContextCancelled   Reason = "CONTEXT_CANCELLED"
	Superseded         Reason = "SUPERSEDED_HEAD"
	EventOverflow      Reason = "EVENT_OVERFLOW"
)

type Outcome string

const (
	Rejected  Outcome = "rejected"
	Deferred  Outcome = "deferred"
	Eligible  Outcome = "eligible"
	Simulated Outcome = "simulated"
	Cancelled Outcome = "cancelled"
	Dropped   Outcome = "dropped"
)

type failure struct {
	reason Reason
	cause  error
}

func (f failure) Error() string { return f.cause.Error() }
func (f failure) Unwrap() error { return f.cause }

func WithReason(reason Reason, cause error) error {
	return failure{reason: reason, cause: cause}
}

func ErrorReason(err error, fallback Reason) Reason {
	switch {
	case errors.Is(err, context.Canceled):
		return ContextCancelled
	case errors.Is(err, context.DeadlineExceeded):
		return Timeout
	}
	var f failure
	if errors.As(err, &f) {
		return f.reason
	}
	return fallback
}

type Entry struct {
	Sizing           *SizingEvidence `json:"sizing,omitempty"`
	ID               uint64          `json:"id"`
	Parent           uint64          `json:"parent,omitempty"`
	ParentTrace      string          `json:"parent_trace,omitempty"`
	Kind             string          `json:"kind"`
	Route            string          `json:"route,omitempty"`
	Amount           string          `json:"amount_raw,omitempty"`
	Steps            []string        `json:"steps,omitempty"`
	Outcome          Outcome         `json:"outcome"`
	Reason           Reason          `json:"reason"`
	ProfitSlackMicro string          `json:"profit_slack_usd_micros,omitempty"`
	StartedNS        time.Duration   `json:"started_ns"`
	ElapsedNS        time.Duration   `json:"elapsed_ns"`
}

// SizingEvidence is one bounded summary per candidate, never one per quote.
type SizingEvidence struct {
	Block, Policy, Funding, Minimum, Maximum                          string
	Strategy, Qualification, Status, Selected, Expected, Conservative string
	Generation, EconomicFrame                                         uint64
	Evaluations                                                       int
	CycleLimit                                                        int64
}

func (a *Attempt) Sizing(s SizingEvidence) {
	if a == nil {
		return
	}
	// All fields are fixed-width identities or integer strings from the sizing
	// boundary. Bound arbitrary callers too.
	for _, p := range []*string{&s.Block, &s.Policy, &s.Funding, &s.Minimum, &s.Maximum,
		&s.Strategy, &s.Qualification, &s.Status, &s.Selected, &s.Expected, &s.Conservative} {
		if len(*p) > 96 {
			*p = (*p)[:96]
		}
	}
	a.entry.Sizing = &s
}

type Span struct {
	Decision uint64        `json:"decision,omitempty"`
	Stage    string        `json:"stage"`
	Source   string        `json:"source,omitempty"`
	StartNS  time.Duration `json:"start_ns"`
	EndNS    time.Duration `json:"end_ns"`
}

type Totals struct {
	Started      uint64             `json:"started"`
	Terminal     uint64             `json:"terminal"`
	Attempted    uint64             `json:"attempted_evaluations"`
	Completed    uint64             `json:"completed_economics"`
	DetailsLost  uint64             `json:"detail_overflow"`
	SpanOverflow uint64             `json:"span_overflow"`
	Outcomes     map[Outcome]uint64 `json:"outcomes"`
	Reasons      map[Reason]uint64  `json:"reasons"`
}

type Snapshot struct {
	Version      int                      `json:"version"`
	ID           string                   `json:"trace_id"`
	Source       string                   `json:"head_source"`
	ObservedAt   time.Time                `json:"observed_at"`
	ObservedHead uint64                   `json:"observed_head"`
	LatestHead   uint64                   `json:"latest_head"`
	AppliedState uint64                   `json:"applied_state"`
	StateReady   bool                     `json:"state_ready"`
	Active       bool                     `json:"active"`
	CycleReason  Reason                   `json:"cycle_reason,omitempty"`
	ElapsedNS    time.Duration            `json:"elapsed_ns"`
	Total        Totals                   `json:"totals"`
	Entries      []Entry                  `json:"entries,omitempty"`
	Spans        []Span                   `json:"spans,omitempty"`
	WallNS       map[string]time.Duration `json:"stage_wall_ns"`
	RPCRequests  map[string]uint64        `json:"rpc_requests"`
	RPCExchanges uint64                   `json:"rpc_http_exchanges"`
	RPCCoalesced uint64                   `json:"rpc_coalesced"`
}

type Trace struct {
	mu       sync.Mutex
	origin   time.Time
	now      func() time.Time
	capacity int
	data     Snapshot
	ended    time.Time
}

var nextTrace atomic.Uint64

func NewAt(observed time.Time, head uint64, source string, capacity int) *Trace {
	if observed.IsZero() {
		observed = time.Now()
	}
	return newTrace(fmt.Sprintf("%d-%d", observed.UnixNano(), nextTrace.Add(1)), observed, head, source, capacity, time.Now)
}

// NewReplay records historical decisions on a fixed simulated block clock.
// Replay spans represent simulated time, independent of host execution speed.
func NewReplay(id string, at time.Time, head uint64, capacity int) *Trace {
	return newTrace(id, at, head, "replay", capacity, func() time.Time { return at })
}

func newTrace(id string, observed time.Time, head uint64, source string, capacity int, now func() time.Time) *Trace {
	return &Trace{origin: observed, now: now, capacity: max(capacity, 0), data: Snapshot{
		Version: 1, ID: id, Source: Source(source),
		ObservedAt: observed.UTC(), ObservedHead: head,
		Total:       Totals{Outcomes: make(map[Outcome]uint64), Reasons: make(map[Reason]uint64)},
		RPCRequests: make(map[string]uint64),
	}}
}

var sourcePattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{1,48}$`)

func Source(source string) string {
	if sourcePattern.MatchString(source) {
		return source
	}
	return "unknown"
}

type traceKey struct{}
type attemptKey struct{}
type rpcStageKey struct{}

func WithTrace(ctx context.Context, trace *Trace) context.Context {
	return context.WithValue(ctx, traceKey{}, trace)
}

func From(ctx context.Context) *Trace {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	return t
}

func (t *Trace) ID() string {
	if t == nil {
		return ""
	}
	return t.data.ID
}

func WithRPCStage(ctx context.Context, stage string) context.Context {
	return context.WithValue(ctx, rpcStageKey{}, stage)
}

func WithScopedRPCStage(ctx context.Context, stage string) context.Context {
	if attempt := Current(ctx); attempt != nil {
		stage = attempt.entry.Kind + "_" + stage
	}
	return WithRPCStage(ctx, stage)
}

func RPCStage(ctx context.Context, fallback string) string {
	if stage, ok := ctx.Value(rpcStageKey{}).(string); ok {
		return stage
	}
	return fallback
}

type Attempt struct {
	trace *Trace
	entry Entry
	start time.Time
	done  bool
}

func Begin(ctx context.Context, kind, route, amount string, parent uint64, evaluated bool) (context.Context, *Attempt) {
	t := From(ctx)
	if t == nil {
		return ctx, nil
	}
	start := t.now()
	t.mu.Lock()
	t.data.Total.Started++
	id := t.data.Total.Started
	if evaluated {
		t.data.Total.Attempted++
	}
	t.mu.Unlock()
	if parent == 0 {
		parent = Current(ctx).ID()
	}
	if strings.Contains(route, "://") {
		route = "[redacted]"
	} else if len(route) > 384 {
		route = route[:384]
	}
	a := &Attempt{trace: t, start: start, entry: Entry{ID: id, Parent: parent, Kind: kind,
		Route: route, Amount: amount, Steps: []string{"discovered"}, StartedNS: t.offset(start)}}
	return context.WithValue(ctx, attemptKey{}, a), a
}

func Current(ctx context.Context) *Attempt {
	a, _ := ctx.Value(attemptKey{}).(*Attempt)
	return a
}

func (a *Attempt) ID() uint64 {
	if a == nil {
		return 0
	}
	return a.entry.ID
}

func (a *Attempt) IsKind(kind string) bool { return a != nil && a.entry.Kind == kind }

func (a *Attempt) Mark(step string) {
	if a == nil {
		return
	}
	a.entry.Steps = append(a.entry.Steps, step)
}

func (a *Attempt) Slack(micros string) {
	if a != nil {
		a.entry.ProfitSlackMicro = micros
	}
}

func (a *Attempt) Link(trace string, id uint64) {
	if a != nil && trace != "" && id != 0 {
		a.entry.Parent, a.entry.ParentTrace = id, trace
	}
}

func (a *Attempt) Finish(outcome Outcome, reason Reason, economicsComplete bool) {
	if a == nil {
		return
	}
	t := a.trace
	t.mu.Lock()
	defer t.mu.Unlock()
	if a.done {
		return
	}
	a.done = true
	a.entry.Outcome, a.entry.Reason = outcome, reason
	a.entry.ElapsedNS = t.now().Sub(a.start)
	t.data.Total.Terminal++
	t.data.Total.Outcomes[outcome]++
	t.data.Total.Reasons[reason]++
	if economicsComplete {
		t.data.Total.Completed++
	}
	if len(t.data.Entries) >= t.capacity {
		t.data.Total.DetailsLost++
		return
	}
	t.data.Entries = append(t.data.Entries, a.entry)
}

func ResultFor(reason Reason) Outcome {
	switch reason {
	case OK:
		return Eligible
	case ContextCancelled, Superseded:
		return Cancelled
	case QuoteBudget, SelectionBudget, OptimizationBudget, Stale, Incomplete, Quota:
		return Deferred
	default:
		return Rejected
	}
}

func Start(ctx context.Context, stage, source string) func() {
	t := From(ctx)
	if t == nil {
		return func() {}
	}
	start := t.now()
	id := Current(ctx).ID()
	return func() { t.Interval(id, stage, source, start, t.now()) }
}

func (t *Trace) offset(at time.Time) time.Duration { return max(0, at.Sub(t.origin)) }

func (t *Trace) Interval(id uint64, stage, source string, start, end time.Time) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	switch stage {
	case "rpc_http":
		t.data.RPCExchanges++
	case "rpc_coalesced":
		t.data.RPCCoalesced++
	}
	if len(t.data.Spans) >= t.capacity*8 {
		t.data.Total.SpanOverflow++
		return
	}
	if source != "" {
		source = Source(source)
	}
	t.data.Spans = append(t.data.Spans, Span{id, stage, source, t.offset(start), t.offset(end)})
}

func (t *Trace) RPC(stage string) {
	if t != nil {
		t.mu.Lock()
		t.data.RPCRequests[stage]++
		t.mu.Unlock()
	}
}

func (t *Trace) State(applied uint64, ready bool, reason Reason) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.data.AppliedState, t.data.StateReady, t.data.CycleReason = applied, ready, reason
}

func (t *Trace) End() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ended.IsZero() {
		t.ended = t.now()
	}
}

func (t *Trace) Snapshot(latest uint64) Snapshot {
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.data
	s.LatestHead = latest
	end := t.ended
	if end.IsZero() {
		end = t.now()
	}
	s.ElapsedNS = t.offset(end)
	s.Active = s.Total.Attempted > 0
	s.Entries = append([]Entry(nil), s.Entries...)
	for i := range s.Entries {
		if s.Entries[i].Sizing != nil {
			owned := *s.Entries[i].Sizing
			s.Entries[i].Sizing = &owned
		}
	}
	s.Spans = append([]Span(nil), s.Spans...)
	s.Total.Outcomes, s.Total.Reasons = copyMap(s.Total.Outcomes), copyMap(s.Total.Reasons)
	s.RPCRequests = copyMap(s.RPCRequests)
	s.WallNS = make(map[string]time.Duration)
	grouped := make(map[string][]Span)
	for _, span := range s.Spans {
		grouped[span.Stage] = append(grouped[span.Stage], span)
	}
	for stage, spans := range grouped {
		s.WallNS[stage] = Covered(spans)
	}
	return s
}

// Covered computes a union. It can be used across nested or parallel stages.
func Covered(spans []Span) time.Duration {
	spans = append([]Span(nil), spans...)
	sort.Slice(spans, func(i, j int) bool { return spans[i].StartNS < spans[j].StartNS })
	var end, sum time.Duration
	for _, s := range spans {
		if s.EndNS > end {
			sum += s.EndNS - max(end, s.StartNS)
			end = s.EndNS
		}
	}
	return sum
}

func copyMap[K comparable](src map[K]uint64) map[K]uint64 {
	dst := make(map[K]uint64, len(src))
	for key, val := range src {
		dst[key] = val
	}
	return dst
}
