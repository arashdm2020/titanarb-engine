package rpc

import "context"

// DispatchGuard accounts actual HTTP attempts across independently managed
// clients. It cannot authorize transaction submission.
type DispatchGuard func(context.Context, string) error
type dispatchGuard struct{ check DispatchGuard }
type dispatchGuardKey struct{}
type recoveryKey struct{}

// WithRecoveryDispatch marks read-only receipt reconciliation, which may
// continue while planning is stopped. It never authorizes submission.
func WithRecoveryDispatch(ctx context.Context) context.Context {
	return context.WithValue(WithRequestClass(ctx, Critical), recoveryKey{}, true)
}
func IsRecovery(ctx context.Context) bool { v, _ := ctx.Value(recoveryKey{}).(bool); return v }

func WithDispatchGuard(ctx context.Context, check DispatchGuard) context.Context {
	if check == nil {
		return ctx
	}
	return context.WithValue(ctx, dispatchGuardKey{}, check)
}
func (c *Client) SetDispatchGuard(check DispatchGuard) {
	if check == nil {
		c.dispatchGuard.Store(nil)
		return
	}
	c.dispatchGuard.Store(&dispatchGuard{check})
}
func (c *Client) GuardContext(ctx context.Context) context.Context {
	if _, ok := ctx.Value(dispatchGuardKey{}).(DispatchGuard); ok {
		return ctx
	}
	if g := c.dispatchGuard.Load(); g != nil {
		return WithDispatchGuard(ctx, g.check)
	}
	return ctx
}
