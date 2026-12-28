package runtimev2

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gorilla/websocket"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
	ws "github.com/titanarb/titanarb-go/internal/websocket"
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
	done             chan struct{}
	changes          chan struct{}
	lifetime         context.Context
	cancel           context.CancelFunc
}

func NewRuntimeContext(ctx context.Context, raw []byte, dir, deployment, token string, resolve func(string) (string, error)) (*RuntimeContext, error) {
	c, err := config.ParseRuntimeConfig(raw)
	if err != nil || token == "" || resolve == nil || dir == "" || deployment == "" {
		return nil, errors.New("invalid runtime initialization")
	}
	ns := filepath.Join(dir, fmt.Sprintf("chain-%d", c.Chain.ChainID))
	client := rpc.NewManagedWithBudgets(nil, 100, 100, 10000, 10000, 15*time.Second, 2, nil)
	r := &RuntimeContext{Chain: c.Chain.ChainID, RPC: client, Namespace: ns, token: sha256.Sum256([]byte(token)), resolve: resolve, done: make(chan struct{}), changes: make(chan struct{}, 1)}
	r.lifetime, r.cancel = context.WithCancel(ctx)
	if err = r.apply(ctx, raw); err != nil {
		r.cancel()
		return nil, err
	}
	// Initial activation precedes all subscribers.
	<-r.changes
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
	sort.SliceStable(c.Providers, func(i, j int) bool { return c.Providers[i].Priority < c.Providers[j].Priority })
	for _, p := range c.Providers {
		if !p.Enabled {
			continue
		}
		url, err := r.resolve(p.SecretRef)
		if err != nil {
			return errors.New("provider secret unavailable")
		}
		providers = append(providers, rpc.ProviderConfig{Name: p.Name, HTTP: url, MaxRPS: p.RequestsPerSecond, TargetRPS: p.RequestsPerSecond, Burst: 1, MaxBlockLag: 5,
			TimeoutMillis: p.TimeoutMillis, QuotaGroup: p.QuotaGroup, GroupItemsPerMinute: p.GroupItemsPerMinute, GroupCriticalReserve: p.GroupCriticalReserve})
	}
	witnessURL, err := r.resolve(c.WitnessRef)
	if err != nil {
		return errors.New("independent witness unavailable")
	}
	for _, p := range providers {
		if p.HTTP == witnessURL {
			return errors.New("witness must be separate from providers")
		}
	}
	witness := rpc.NewManaged([]rpc.ProviderConfig{{Name: "witness", HTTP: witnessURL, MaxRPS: 2}}, 15*time.Second, 0, nil)
	id, err := witness.ChainID(ctx)
	if err != nil || id != r.Chain {
		return errors.New("witness chain mismatch")
	}
	head, err := trustedHead(ctx, witness, c.WitnessMaxAgeSeconds)
	if err != nil {
		return errors.New("witness head unavailable")
	}
	for _, p := range providers {
		probe := rpc.NewManaged([]rpc.ProviderConfig{p}, 15*time.Second, 0, nil)
		id, err := probe.ChainID(ctx)
		if err != nil || id != r.Chain {
			return errors.New("provider chain mismatch")
		}
		n, err := probe.BlockNumber(ctx)
		if err != nil || n == 0 || n > head || head-n > 5 {
			return errors.New("provider freshness mismatch")
		}
		b, err := witness.GetBlockByNumber(ctx, fmt.Sprintf("0x%x", n))
		if err != nil {
			return errors.New("witness block unavailable")
		}
		hash, err := market.ParseStateHash(b.Hash)
		if err != nil {
			return err
		}
		if _, err = probe.VerifyCanonicalBlock(ctx, r.Chain, n, hash); err != nil {
			return errors.New("provider canonical mismatch")
		}
	}
	for _, p := range c.Providers {
		if !p.Enabled || p.WebSocketRef == "" {
			continue
		}
		address, err := r.resolve(p.WebSocketRef)
		u, parseErr := url.Parse(address)
		if err != nil || parseErr != nil || u.Host == "" || (u.Scheme != "ws" && u.Scheme != "wss") {
			return errors.New("invalid websocket reference")
		}
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		conn, _, dialErr := websocket.DefaultDialer.DialContext(probeCtx, address, nil)
		if dialErr != nil {
			cancel()
			return errors.New("websocket unavailable")
		}
		check := func(ctx context.Context, n uint64, h common.Hash) error {
			head, err := trustedHead(ctx, witness, c.WitnessMaxAgeSeconds)
			if err != nil || n > head || head-n > 5 {
				return errors.New("stale websocket")
			}
			_, err = witness.VerifyCanonicalBlock(ctx, r.Chain, n, h)
			return err
		}
		checkErr := ws.CheckIdentity(probeCtx, conn, r.Chain, check)
		if checkErr == nil {
			checkErr = ws.CheckSubscription(probeCtx, conn)
		}
		_ = conn.Close()
		cancel()
		if checkErr != nil {
			return errors.New("websocket identity mismatch")
		}
	}
	if ctx.Err() != nil || r.Stopped() {
		return errors.New("runtime stopped or cancelled")
	}
	if err = r.RPC.ReloadProviders(ctx, r.Chain, providers, 5); err != nil {
		return err
	}
	r.previous = r.active
	r.active = append([]byte(nil), raw...)
	select {
	case r.changes <- struct{}{}:
	default:
	}
	return nil
}

// Update and Rollback are local headless operations. Neither can authorize sends.
func (r *RuntimeContext) Update(ctx context.Context, token string, raw []byte) error {
	if !r.authorized(token) {
		return errors.New("unauthorized")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(r.lifetime, cancel)
	defer stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Stopped() {
		return errors.New("runtime stopped")
	}
	return r.apply(ctx, raw)
}
func (r *RuntimeContext) Rollback(ctx context.Context, token string) error {
	if !r.authorized(token) {
		return errors.New("unauthorized")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(r.lifetime, cancel)
	defer stop()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.Stopped() {
		return errors.New("runtime stopped")
	}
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
	if r.stopped.CompareAndSwap(false, true) {
		r.cancel()
		close(r.done)
	}
	return nil
}
func (r *RuntimeContext) Stopped() bool { return r.stopped.Load() }

func (r *RuntimeContext) Done() <-chan struct{}    { return r.done }
func (r *RuntimeContext) Changes() <-chan struct{} { return r.changes }
func (r *RuntimeContext) WebSocketEndpoints() []ws.Endpoint {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := config.ParseRuntimeConfig(r.active)
	if err != nil {
		return nil
	}
	var out []ws.Endpoint
	sort.SliceStable(c.Providers, func(i, j int) bool { return c.Providers[i].Priority < c.Providers[j].Priority })
	for _, p := range c.Providers {
		if !p.Enabled || p.WebSocketRef == "" {
			continue
		}
		url, err := r.resolve(p.WebSocketRef)
		if err == nil && url != "" {
			out = append(out, ws.Endpoint{Name: p.Name, URL: url})
		}
	}
	return out
}

func (r *RuntimeContext) ValidateHead(ctx context.Context, number uint64, hash common.Hash) error {
	r.mu.Lock()
	c, err := config.ParseRuntimeConfig(r.active)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	url, err := r.resolve(c.WitnessRef)
	r.mu.Unlock()
	if err != nil {
		return errors.New("witness unavailable")
	}
	w := rpc.NewManaged([]rpc.ProviderConfig{{Name: "witness", HTTP: url, MaxRPS: 2}}, 15*time.Second, 0, nil)
	head, err := trustedHead(ctx, w, c.WitnessMaxAgeSeconds)
	if err != nil || number > head || head-number > 5 {
		return errors.New("stale websocket head")
	}
	_, err = w.VerifyCanonicalBlock(ctx, r.Chain, number, hash)
	return err
}

// The configured witness is an operator-designated trust source. Check its
// own wall-clock freshness as well as provider height and hash agreement.
func trustedHead(ctx context.Context, client *rpc.Client, maxAge int) (uint64, error) {
	if maxAge == 0 {
		maxAge = 120
	}
	n, err := client.BlockNumber(ctx)
	if err != nil || n == 0 {
		return 0, errors.New("witness head unavailable")
	}
	b, err := client.GetBlockByNumber(ctx, fmt.Sprintf("0x%x", n))
	if err != nil || b.Number != fmt.Sprintf("0x%x", n) {
		return 0, errors.New("witness header unavailable")
	}
	if _, err = market.ParseStateHash(b.Hash); err != nil {
		return 0, err
	}
	ts, err := strconv.ParseUint(strings.TrimPrefix(b.Timestamp, "0x"), 16, 64)
	now := time.Now().Unix()
	if err != nil || ts > uint64(now+30) || ts < uint64(now-int64(maxAge)) {
		return 0, errors.New("witness header is stale or in the future")
	}
	return n, nil
}
