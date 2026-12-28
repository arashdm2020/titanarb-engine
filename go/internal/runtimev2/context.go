package runtimev2

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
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
	"github.com/titanarb/titanarb-go/internal/registry"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
	ws "github.com/titanarb/titanarb-go/internal/websocket"
)

// RuntimeContext owns one chain's state and control boundary. Secrets are
// resolved by the host and never included in the effective configuration.
type RuntimeContext struct {
	Chain             int64
	RPC               *rpc.Client
	State             *market.CanonicalState
	Namespace         string
	mu                sync.Mutex
	token             [32]byte
	resolve           func(string) (string, error)
	active, previous  []byte
	stopped           atomic.Bool
	done              chan struct{}
	changes           chan struct{}
	lifetime          context.Context
	cancel            context.CancelFunc
	marketContext     context.Context
	marketCancel      context.CancelFunc
	allowLegacyMarket bool
	onRevision        func()
	audit             []RevisionAudit
	journal           *config.RevisionJournal
}
type RevisionAudit struct {
	Digest common.Hash
	At     time.Time
}

func NewRuntimeContext(ctx context.Context, raw []byte, dir, deployment, token string, resolve func(string) (string, error)) (*RuntimeContext, error) {
	c, err := config.ParseRuntimeConfig(raw)
	if err != nil || token == "" || resolve == nil || dir == "" || !validMarketDirectory(deployment) {
		return nil, errors.New("invalid runtime initialization")
	}
	ns := filepath.Join(dir, fmt.Sprintf("chain-%d", c.Chain.ChainID))
	journal, err := config.OpenRevisionJournal(filepath.Join(ns, "configuration.json"), raw)
	if err != nil {
		return nil, errors.New("configuration journal unavailable")
	}
	stored := journal.State()
	effective, err := config.ParseRuntimeConfig(stored.Active)
	if err != nil || effective.Chain != c.Chain {
		return nil, errors.New("persisted chain profile mismatch")
	}
	if len(stored.Previous) != 0 {
		previous, err := config.ParseRuntimeConfig(stored.Previous)
		if err != nil || previous.Chain != c.Chain {
			return nil, errors.New("invalid previous chain profile")
		}
	}
	raw, c = stored.Active, effective
	client := rpc.NewManagedWithBudgets(nil, 100, 100, 10000, 10000, 15*time.Second, 2, nil)
	r := &RuntimeContext{Chain: c.Chain.ChainID, RPC: client, Namespace: ns, token: sha256.Sum256([]byte(token)), resolve: resolve, done: make(chan struct{}), changes: make(chan struct{}, 1), journal: journal}
	r.allowLegacyMarket = c.Market == nil
	r.lifetime, r.cancel = context.WithCancel(ctx)
	r.marketContext, r.marketCancel = context.WithCancel(r.lifetime)
	if err = r.apply(ctx, raw, false); err != nil {
		r.cancel()
		return nil, err
	}
	r.previous = stored.Previous
	r.audit = nil
	for _, event := range stored.Audit {
		r.audit = append(r.audit, RevisionAudit{common.HexToHash(event.Digest), event.At})
	}
	// Initial activation precedes all subscribers.
	<-r.changes
	format := c.Chain.ReceiptFormat
	if format != replay.EVMReceipts && format != replay.NitroReceipts {
		return nil, errors.New("unsupported receipt format")
	}
	statePath := filepath.Join(ns, "canonical.json")
	if c.Market != nil {
		statePath = filepath.Join(ns, "markets", deployment, "canonical.json")
	}
	r.State, err = market.OpenCanonicalState(statePath, r.Chain, deployment, market.RPCStateSource{Client: client, ChainID: r.Chain, ReceiptFormat: format})
	if err != nil {
		return nil, err
	}
	return r, nil
}

func (r *RuntimeContext) authorized(token string) bool {
	h := sha256.Sum256([]byte(token))
	return token != "" && subtle.ConstantTimeCompare(h[:], r.token[:]) == 1
}
func (r *RuntimeContext) apply(ctx context.Context, raw []byte, persist bool) error {
	// Provider preflight includes queueing and multiple requests. Bound the
	// entire revision operation even when the caller supplied no deadline.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ctx = r.RPC.GuardContext(ctx)
	c, err := config.ParseRuntimeConfig(raw)
	if err != nil || c.Chain.ChainID != r.Chain {
		return errors.New("invalid or cross-chain configuration")
	}
	if c.Market == nil && !r.allowLegacyMarket {
		return errors.New("legacy market fallback unavailable")
	}
	marketChanged := false
	if len(r.active) > 0 {
		old, _ := config.ParseRuntimeConfig(r.active)
		if old.Chain != c.Chain {
			return errors.New("chain mechanics change requires restart")
		}
		marketChanged = !reflect.DeepEqual(old.Market, c.Market) ||
			!reflect.DeepEqual(old.Funding, c.Funding) || !reflect.DeepEqual(old.Routing, c.Routing) ||
			!reflect.DeepEqual(old.EconomicPolicy, c.EconomicPolicy)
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
	before := r.journal.EnsurePersisted
	if persist {
		before = func() error {
			if err := ctx.Err(); err != nil {
				return err
			}
			return r.journal.Commit(raw)
		}
	}
	if err = r.RPC.ReloadProviders(ctx, r.Chain, providers, 5, before); err != nil {
		return err
	}
	r.previous = r.active
	r.active = append([]byte(nil), raw...)
	sum := sha256.Sum256(raw)
	r.audit = append(r.audit, RevisionAudit{common.Hash(sum), time.Now().UTC()})
	if len(r.audit) > 128 {
		r.audit = append([]RevisionAudit(nil), r.audit[len(r.audit)-128:]...)
	}
	if r.onRevision != nil {
		r.onRevision()
	}
	if marketChanged {
		if r.State != nil {
			r.State.Retire()
		}
		r.marketCancel()
		r.marketContext, r.marketCancel = context.WithCancel(r.lifetime)
	}
	select {
	case r.changes <- struct{}{}:
	default:
	}
	return nil
}

// MarketRevision returns an owned configuration and a cancellation context
// invalidated synchronously when the registry changes.
func (r *RuntimeContext) MarketRevision() (*registry.Market, context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := config.ParseRuntimeConfig(r.active)
	if err != nil {
		return nil, r.marketContext
	}
	return c.Market, r.marketContext
}

func (r *RuntimeContext) TradingRevision() (*registry.Market, *registry.FundingConfig, *registry.RoutingConfig, context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := config.ParseRuntimeConfig(r.active)
	if err != nil {
		return nil, nil, nil, r.marketContext
	}
	return c.Market, c.Funding, c.Routing, r.marketContext
}

// BindMarketState is called by the chain supervisor only after the previous
// market worker has joined. Separate journals preserve prior recovery data.
func validMarketDirectory(deployment string) bool {
	return deployment != "" && deployment != "." && deployment != ".." && filepath.Base(deployment) == deployment
}

func (r *RuntimeContext) BindMarketState(deployment string, revision context.Context) error {
	if !validMarketDirectory(deployment) {
		return errors.New("invalid market identity")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if revision != r.marketContext || revision.Err() != nil {
		return context.Canceled
	}
	c, err := config.ParseRuntimeConfig(r.active)
	if err != nil {
		return err
	}
	path := filepath.Join(r.Namespace, "markets", deployment, "canonical.json")
	if c.Market == nil {
		path = filepath.Join(r.Namespace, "canonical.json")
	}
	state, err := market.OpenCanonicalState(path, r.Chain, deployment, market.RPCStateSource{Client: r.RPC, ChainID: r.Chain, ReceiptFormat: c.Chain.ReceiptFormat})
	if err == nil {
		r.State = state
	}
	return err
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
	return r.apply(ctx, raw, true)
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
	return r.apply(ctx, r.previous, true)
}
func (r *RuntimeContext) Inspect(token string) ([]byte, error) {
	if !r.authorized(token) {
		return nil, errors.New("unauthorized")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]byte(nil), r.active...), nil
}
func (r *RuntimeContext) InspectHistory(token string) ([]RevisionAudit, error) {
	if !r.authorized(token) {
		return nil, errors.New("unauthorized")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]RevisionAudit(nil), r.audit...), nil
}

// Revision identifies the effective configuration without exposing its contents.
func (r *RuntimeContext) Revision() common.Hash {
	r.mu.Lock()
	defer r.mu.Unlock()
	sum := sha256.Sum256(r.active)
	return common.BytesToHash(sum[:])
}

// SetRevisionObserver installs the scoped invalidation hook before the worker
// is exposed to controls. The hook must not call back into RuntimeContext.
func (r *RuntimeContext) SetRevisionObserver(fn func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.onRevision = fn
}
func (r *RuntimeContext) EconomicPolicy() *config.EconomicPolicy {
	r.mu.Lock()
	defer r.mu.Unlock()
	c, err := config.ParseRuntimeConfig(r.active)
	if err != nil || c.EconomicPolicy == nil {
		return nil
	}
	p := *c.EconomicPolicy
	return &p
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
