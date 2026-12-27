package runtimev2

import (
	"context"
	"errors"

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
	Enabled   bool
}

func (s *ExecutionSession) Execute(ctx context.Context, p *execution.Plan) (execution.Intent, error) {
	if s == nil || !s.Enabled || s.Lifecycle == nil || s.Authority == nil ||
		s.Simulator == nil || s.Signer == nil || s.Submitter == nil || s.Receipts == nil {
		return execution.Intent{}, errors.New("execution session disabled or incomplete")
	}
	return s.Lifecycle.Execute(ctx, p, s.Authority, s.Simulator, s.Signer, s.Submitter)
}

// Recover checks a bounded batch. Errors leave reservations intact. Callers
// retain the next cursor and must report unresolved intents to operators.
func (s *ExecutionSession) Recover(ctx context.Context, after common.Hash, limit int) (next common.Hash, unresolved int, err error) {
	if s == nil || s.Lifecycle == nil || s.Receipts == nil || limit < 1 || limit > 256 {
		return after, 0, errors.New("recovery services or bounds unavailable")
	}
	ids := s.Lifecycle.RecoveryIDs()
	start := 0
	for start < len(ids) && ids[start].Hex() <= after.Hex() {
		start++
	}
	end := min(start+limit, len(ids))
	failures := 0
	for _, id := range ids[start:end] {
		if ctx.Err() != nil {
			return next, len(s.Lifecycle.RecoveryIDs()), ctx.Err()
		}
		p, e := s.Lifecycle.RecoverPlan(id)
		if e == nil {
			_, e = s.Lifecycle.Reconcile(ctx, p, s.Receipts)
		}
		if e != nil {
			failures++
		}
		next = id
	}
	if end == len(ids) {
		next = common.Hash{}
	}
	unresolved = len(s.Lifecycle.RecoveryIDs())
	if failures != 0 {
		err = errors.New("one or more receipt checks remain unresolved")
	}
	return
}
func (s *ExecutionSession) Stop(reason string) error {
	if s == nil || s.Lifecycle == nil {
		return errors.New("execution journal unavailable")
	}
	return s.Lifecycle.Stop(reason)
}

// PendingIdentity exposes no signed payload or secret.
func (s *ExecutionSession) PendingIdentity() []common.Hash {
	if s == nil || s.Lifecycle == nil {
		return nil
	}
	return s.Lifecycle.RecoveryIDs()
}
