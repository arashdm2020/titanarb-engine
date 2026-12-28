package runtimev2

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

// RuntimeContext owns one chain's state and control boundary. Secrets are
// resolved by the host and never included in the effective configuration.
type RuntimeContext struct {
	Chain            int64
	RPC              *rpc.Client
	State            *market.CanonicalState
	Namespace        string
	mu               sync.Mutex
	token            [32]byte
	resolve          func(string) (string, error)
	active, previous []byte
	stopped          atomic.Bool
}

func NewRuntimeContext(ctx context.Context, raw []byte, dir, deployment, token string, resolve func(string) (string, error)) (*RuntimeContext, error) {
	c, err := config.ParseRuntimeConfig(raw)
	if err != nil || token == "" || resolve == nil || dir == "" || deployment == "" {
		return nil, errors.New("invalid runtime initialization")
	}
	ns := filepath.Join(dir, fmt.Sprintf("chain-%d", c.Chain.ChainID))
	client := rpc.NewManagedWithBudgets(nil, 100, 100, 10000, 10000, 15*time.Second, 2, nil)
	r := &RuntimeContext{Chain: c.Chain.ChainID, RPC: client, Namespace: ns, token: sha256.Sum256([]byte(token)), resolve: resolve}
	if err = r.apply(ctx, raw); err != nil {
		return nil, err
	}
	format := c.Chain.ReceiptFormat
	if format != replay.EVMReceipts && format != replay.NitroReceipts {
		return nil, errors.New("unsupported receipt format")
	}
	r.State, err = market.OpenCanonicalState(filepath.Join(ns, "canonical.json"), r.Chain, deployment, market.RPCStateSource{Client: client, ChainID: r.Chain, ReceiptFormat: format})
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (r *RuntimeContext) authorized(token string) bool {
	h := sha256.Sum256([]byte(token))
	return token != "" && subtle.ConstantTimeCompare(h[:], r.token[:]) == 1
}
func (r *RuntimeContext) apply(ctx context.Context, raw []byte) error {
	c, err := config.ParseRuntimeConfig(raw)
	if err != nil || c.Chain.ChainID != r.Chain {
		return errors.New("invalid or cross-chain configuration")
	}
	if len(r.active) > 0 {
		old, _ := config.ParseRuntimeConfig(r.active)
		if old.Chain != c.Chain {
			return errors.New("chain mechanics change requires restart")
		}
	}
	var providers []rpc.ProviderConfig
	for _, p := range c.Providers {
		if !p.Enabled {
			continue
		}
		url, err := r.resolve(p.SecretRef)
		if err != nil {
			return errors.New("provider secret unavailable")
		}
		providers = append(providers, rpc.ProviderConfig{Name: p.Name, HTTP: url, MaxRPS: p.RequestsPerSecond, TargetRPS: p.RequestsPerSecond, Burst: 1, MaxBlockLag: 5})
	}
	if err = r.RPC.ReloadProviders(ctx, r.Chain, providers, 5); err != nil {
		return err
	}
	r.previous = r.active
	r.active = append([]byte(nil), raw...)
	return nil
}

// Update and Rollback are local headless operations. Neither can authorize sends.
func (r *RuntimeContext) Update(ctx context.Context, token string, raw []byte) error {
	if !r.authorized(token) {
		return errors.New("unauthorized")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.apply(ctx, raw)
}
func (r *RuntimeContext) Rollback(ctx context.Context, token string) error {
	if !r.authorized(token) {
		return errors.New("unauthorized")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.previous) == 0 {
		return errors.New("no previous revision")
	}
	return r.apply(ctx, r.previous)
}
func (r *RuntimeContext) Inspect(token string) ([]byte, error) {
	if !r.authorized(token) {
		return nil, errors.New("unauthorized")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]byte(nil), r.active...), nil
}
func (r *RuntimeContext) Stop(token string) error {
	if !r.authorized(token) {
		return errors.New("unauthorized")
	}
	r.stopped.Store(true)
	return nil
}
func (r *RuntimeContext) Stopped() bool { return r.stopped.Load() }
