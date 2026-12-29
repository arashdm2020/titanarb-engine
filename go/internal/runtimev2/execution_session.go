package runtimev2

import (
	"context"
	"errors"
	"sort"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/execution"
)

// ExecutionSession connects the durable lifecycle to the runtime authority.
// The daemon does not install a signer, submitter or enabled session without
// separately qualified services. Recovery never signs or broadcasts.
type ExecutionSession struct {
	Lifecycle *execution.Lifecycle
	Authority *Engine
	Simulator execution.ExactSimulator
	Signer    execution.PlanSigner
	Submitter execution.Submitter
	Receipts  execution.ReceiptVerifier
	Release   ReleaseAuthority
	Enabled   bool
}

// ReleaseAuthority is installed only with independently qualified owner policy
// and a durable budget journal. Recovery remains available when stopped.
type ReleaseAuthority interface {
	Validate(context.Context, execution.PlanSpec, string) error
	Pending() []common.Hash
	Reconcile(context.Context, common.Hash, common.Hash) error
	Review(context.Context, int) error
	Stop() error
	Close() error
}

type sessionAuthority struct {
	engine  *Engine
	release ReleaseAuthority
}

func (a sessionAuthority) Validate(ctx context.Context, p execution.PlanSpec, stage string) error {
	if a.release == nil {
		return errors.New("release authority unavailable")
	}
	if err := a.engine.Validate(ctx, p, stage); err != nil {
		return err
	}
	return a.release.Validate(ctx, p, stage)
}

func (s *ExecutionSession) Execute(ctx context.Context, p *execution.Plan) (execution.Intent, error) {
	if s == nil || !s.Enabled || s.Lifecycle == nil || s.Authority == nil ||
		s.Simulator == nil || s.Signer == nil || s.Submitter == nil || s.Receipts == nil || s.Release == nil {
		return execution.Intent{}, errors.New("execution session disabled or incomplete")
	}
	return s.Lifecycle.Execute(ctx, p, sessionAuthority{s.Authority, s.Release}, s.Simulator, s.Signer, s.Submitter)
}

func (s *ExecutionSession) recoveryIDs() []common.Hash {
	set := make(map[common.Hash]bool)
	for _, id := range s.Lifecycle.RecoveryIDs() {
		set[id] = true
	}
	if s.Release != nil {
		for _, id := range s.Release.Pending() {
			set[id] = true
		}
	}
	ids := make([]common.Hash, 0, len(set))
	for id := range set {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].Hex() < ids[j].Hex() })
	return ids
}

// Recover checks a bounded batch. Errors leave reservations intact. Callers
// retain the next cursor and must report unresolved intents to operators.
func (s *ExecutionSession) Recover(ctx context.Context, after common.Hash, limit int) (next common.Hash, unresolved int, err error) {
	if s == nil || s.Lifecycle == nil || s.Receipts == nil || limit < 1 || limit > 256 {
		return after, 0, errors.New("recovery services or bounds unavailable")
	}
	ids := s.recoveryIDs()
	lifecycleIDs := make(map[common.Hash]bool)
	for _, id := range s.Lifecycle.RecoveryIDs() {
		lifecycleIDs[id] = true
	}
	releaseIDs := make(map[common.Hash]bool)
	if s.Release != nil {
		for _, id := range s.Release.Pending() {
			releaseIDs[id] = true
		}
	}
	start := 0
	for start < len(ids) && ids[start].Hex() <= after.Hex() {
		start++
	}
	end := min(start+limit, len(ids))
	failures := 0
	for _, id := range ids[start:end] {
		if ctx.Err() != nil {
			return next, len(s.recoveryIDs()), ctx.Err()
		}
		var e error
		if lifecycleIDs[id] {
			var p *execution.Plan
			p, e = s.Lifecycle.RecoverPlan(id)
			if e == nil {
				_, e = s.Lifecycle.Reconcile(ctx, p, s.Receipts)
			}
		}
		if e == nil && releaseIDs[id] {
			e = s.Release.Reconcile(ctx, id, common.Hash{})
		}
		if e != nil {
			failures++
		}
		next = id
	}
	if end == len(ids) {
		next = common.Hash{}
	}
	unresolved = len(s.recoveryIDs())
	if failures != 0 {
		err = errors.New("one or more receipt checks remain unresolved")
	}
	if s.Release != nil {
		err = errors.Join(err, s.Release.Review(ctx, limit))
	}
	return
}
func (s *ExecutionSession) Stop(reason string) error {
	if s == nil || s.Lifecycle == nil {
		return errors.New("execution journal unavailable")
	}
	err := s.Lifecycle.Stop(reason)
	if s.Release != nil {
		err = errors.Join(err, s.Release.Stop())
	}
	return err
}

// Close releases both journals without deleting either one.
func (s *ExecutionSession) Close() error {
	if s == nil {
		return nil
	}
	var err error
	if s.Lifecycle != nil {
		err = s.Lifecycle.Close()
	}
	if s.Release != nil {
		err = errors.Join(err, s.Release.Close())
	}
	return err
}

// PendingIdentity exposes no signed payload or secret.
func (s *ExecutionSession) PendingIdentity() []common.Hash {
	if s == nil || s.Lifecycle == nil {
		return nil
	}
	return s.recoveryIDs()
}
