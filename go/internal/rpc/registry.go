package rpc

import (
	"context"
	"errors"
)

// ReloadProviders verifies every enabled endpoint before atomically routing
// subsequent reads to the new client. Existing calls finish on their old client.
// The caller must authorize and resolve secret references before invoking it.
func (c *Client) ReloadProviders(ctx context.Context, chain int64, configs []ProviderConfig, maxHeadLag uint64, beforeActivate ...func() error) error {
	if chain <= 0 || len(configs) == 0 || len(configs) > 64 {
		return errors.New("invalid registry")
	}
	c.reloadMu.Lock()
	defer c.reloadMu.Unlock()
	old := c.registry.Load()
	if old == nil {
		old = c
	}
	ordered := append([]ProviderConfig(nil), configs...)
	// Input order is the deterministic priority order.
	seen := map[string]bool{}
	heads := make([]uint64, len(ordered))
	var best uint64
	for i, p := range ordered {
		if p.Name == "" || p.HTTP == "" || seen[p.Name] {
			return errors.New("invalid provider identity")
		}
		seen[p.Name] = true
		probe := NewManaged([]ProviderConfig{p}, old.http.Timeout, 0, old.metrics)
		probe.readLimiter, probe.premiumLimiter = old.readLimiter, old.premiumLimiter
		probe.ethBudget, probe.hotBudget, probe.readSlots = old.ethBudget, old.hotBudget, old.readSlots
		old.mu.Lock()
		for _, prev := range old.providers {
			if p.QuotaGroup != "" && prev.cfg.QuotaGroup == p.QuotaGroup {
				probe.providers[0].quota = prev.quota
				break
			}
		}
		old.mu.Unlock()
		id, err := probe.ChainID(ctx)
		if err != nil || id != chain {
			return errors.New("provider chain verification failed")
		}
		h, err := probe.BlockNumber(ctx)
		if err != nil || h == 0 {
			return errors.New("provider head verification failed")
		}
		heads[i] = h
		if h > best {
			best = h
		}
	}
	for _, h := range heads {
		if best-h > maxHeadLag {
			return errors.New("provider head is stale")
		}
	}
	next := NewManaged(ordered, old.http.Timeout, old.retries, old.metrics)
	// Keep shared global budgets and slots across generations.
	next.readLimiter, next.premiumLimiter = old.readLimiter, old.premiumLimiter
	next.ethBudget, next.hotBudget, next.readSlots = old.ethBudget, old.hotBudget, old.readSlots
	old.mu.Lock()
	next.observer, next.failureObserver = old.observer, old.failureObserver
	quotas := map[string]*sharedQuota{}
	providers := map[string]*providerState{}
	for _, p := range old.providers {
		if p.cfg.QuotaGroup != "" && p.quota != nil {
			quotas[p.cfg.QuotaGroup] = p.quota
		}
		providers[p.cfg.Name] = p
	}
	for _, p := range next.providers {
		if q := quotas[p.cfg.QuotaGroup]; p.cfg.QuotaGroup != "" && q != nil {
			if p.quota == nil || p.quota.limit != q.limit || p.quota.reserve != q.reserve {
				old.mu.Unlock()
				return errors.New("quota changes require scoped restart")
			}
			p.quota = q
		}
		if prev := providers[p.cfg.Name]; prev != nil && prev.cfg == p.cfg {
			p.limiter = prev.limiter
		}
	}
	old.mu.Unlock()

	if len(beforeActivate) > 0 && beforeActivate[0] != nil {
		if err := beforeActivate[0](); err != nil {
			return err
		}
	}
	c.registry.Store(next)
	return nil
}
