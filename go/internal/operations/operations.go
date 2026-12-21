// Package operations asynchronously persists and forwards operational events.
// It has no dependency on the execution pipeline and is deliberately fail-open.
package operations

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/observability"
	"github.com/titanarb/titanarb-go/internal/telegram"
)

type Event struct {
	Category, Name, Message string
	Severity                telegram.Severity
	Fields                  map[string]any
	Notify                  bool
	decision                *decisiontrace.Snapshot
}
type Sink struct {
	writer   *observability.Writer
	telegram *telegram.Client
	queue    chan Event
	done     chan struct{}
	dropped  atomic.Uint64
	closeMu  sync.RWMutex
	closed   bool
	ledgerMu sync.Mutex
	ledger   LedgerStats
}

type LedgerCount struct {
	Traces, Decisions uint64
}

type LedgerStats struct {
	Submitted, Persisted, Queued, Dropped, WriteFailed LedgerCount
	RecentLosses                                       []LedgerLoss
	LossOverflow                                       uint64
}

type LedgerLoss struct {
	TraceID   string
	Reason    string
	Decisions uint64
}

func (s *Sink) rememberLoss(trace *decisiontrace.Snapshot, reason string) {
	const limit = 16
	if len(s.ledger.RecentLosses) == limit {
		copy(s.ledger.RecentLosses, s.ledger.RecentLosses[1:])
		s.ledger.RecentLosses = s.ledger.RecentLosses[:limit-1]
		s.ledger.LossOverflow++
	}
	s.ledger.RecentLosses = append(s.ledger.RecentLosses, LedgerLoss{trace.ID, reason, trace.Total.Terminal})
}

func (c *LedgerCount) add(n uint64) { c.Traces++; c.Decisions += n }

func (s *Sink) DecisionStats() LedgerStats {
	if s == nil {
		return LedgerStats{}
	}
	s.ledgerMu.Lock()
	defer s.ledgerMu.Unlock()
	result := s.ledger
	result.RecentLosses = append([]LedgerLoss(nil), result.RecentLosses...)
	return result
}

func (s *Sink) PublishDecision(trace decisiontrace.Snapshot) {
	if s != nil {
		s.Publish(Event{Category: observability.Performance, Name: "decision_trace", decision: &trace,
			Fields: map[string]any{"trace": trace, "ledger_before_submit": s.DecisionStats()}})
	}
}

func New(dir string, notifier *telegram.Client) (*Sink, error) {
	writer, err := observability.New(dir)
	if err != nil {
		return nil, err
	}
	s := &Sink{writer: writer, telegram: notifier, queue: make(chan Event, 256), done: make(chan struct{})}
	go s.run()
	return s, nil
}
func (s *Sink) Publish(event Event) {
	if s == nil {
		return
	}
	s.closeMu.RLock()
	defer s.closeMu.RUnlock()
	if event.decision != nil {
		s.ledgerMu.Lock()
		defer s.ledgerMu.Unlock()
		n := event.decision.Total.Terminal
		s.ledger.Submitted.add(n)
		if s.closed {
			s.ledger.Dropped.add(n)
			s.rememberLoss(event.decision, "SINK_CLOSED")
			return
		}
		select {
		case s.queue <- event:
			s.ledger.Queued.add(n)
		default:
			s.ledger.Dropped.add(n)
			s.rememberLoss(event.decision, "SINK_BACKPRESSURE")
			s.dropped.Add(1)
		}
		return
	}
	if s.closed {
		return
	}
	if event.Category == "" {
		event.Category = observability.Performance
	}
	event.Fields = cloneFields(event.Fields)
	select {
	case s.queue <- event:
	default:
		s.dropped.Add(1)
	}
}
func (s *Sink) Dropped() uint64 {
	if s == nil {
		return 0
	}
	return s.dropped.Load()
}
func (s *Sink) run() {
	for event := range s.queue {
		err := s.writer.Write(event.Category, event.Name, event.Fields)
		if event.decision != nil {
			n := event.decision.Total.Terminal
			s.ledgerMu.Lock()
			s.ledger.Queued.Traces--
			s.ledger.Queued.Decisions -= n
			if err != nil {
				s.ledger.WriteFailed.add(n)
				s.rememberLoss(event.decision, "PERSISTENCE_FAILURE")
			} else {
				s.ledger.Persisted.add(n)
			}
			s.ledgerMu.Unlock()
		}
		if event.Notify && s.telegram != nil {
			s.telegram.Notify(telegram.Message{Severity: event.Severity, Event: event.Name, Text: event.Message, Fields: stringFields(event.Fields)})
		}
	}
	close(s.done)
}
func (s *Sink) Close(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.closeMu.Lock()
	if !s.closed {
		s.closed = true
		close(s.queue)
	}
	s.closeMu.Unlock()
	select {
	case <-s.done:
		if s.telegram != nil {
			return s.telegram.Close(ctx)
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func stringFields(input map[string]any) map[string]string {
	if len(input) == 0 {
		return nil
	}
	out := make(map[string]string, len(input))
	for k, v := range input {
		out[k] = strings.TrimSpace(toString(v))
	}
	return out
}

func cloneFields(input map[string]any) map[string]any {
	if len(input) == 0 {
		return nil
	}
	out := make(map[string]any, len(input))
	for key, value := range input {
		if nested, ok := value.(map[string]any); ok {
			out[key] = cloneFields(nested)
			continue
		}
		out[key] = value
	}
	return out
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}
