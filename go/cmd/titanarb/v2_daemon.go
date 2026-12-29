package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gorilla/websocket"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/execution"
	fundingpkg "github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/logger"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/metrics"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/registry"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/rpc"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
	"github.com/titanarb/titanarb-go/internal/shadow"
	ws "github.com/titanarb/titanarb-go/internal/websocket"
)

// No production qualification authority has been established. In particular,
// configuration addresses and a successful quote do not qualify a deployment,
// funding reserve, price, fee model, or signer.
type unavailableV2Evidence struct{}

func (unavailableV2Evidence) Sizing(context.Context, market.RouteEvaluationID, fundingpkg.Source) (market.SizingOptions, error) {
	return market.SizingOptions{}, errors.New("qualified sizing evidence unavailable")
}
func (unavailableV2Evidence) Qualify(context.Context, market.ExecutionQuote, market.SizingFunding) (runtimev2.Terms, error) {
	return runtimev2.Terms{}, errors.New("deployment qualification unavailable")
}
func (unavailableV2Evidence) Revalidate(context.Context, execution.PlanSpec, string) error {
	return errors.New("execution qualification unavailable")
}

// Services are installed only after independent qualification. The default
// daemon has no qualified economics, signer, or submission authority.
type v2Services struct {
	ready        func()
	State        *market.CanonicalState
	Evidence     runtimev2.EvidenceSource
	Economics    func(context.Context, market.HeadObservation, []pools.Pool) (market.OfflineEconomics, error)
	OpenRecovery func() (*runtimev2.ExecutionSession, error)
}

type v2Daemon struct {
	sessionMu      sync.Mutex
	recoveryWake   chan struct{}
	economicPolicy *config.EconomicPolicy
	services       v2Services
	session        *runtimev2.ExecutionSession // nil until independently qualified; never enabled by environment.
	recoveryCursor common.Hash
	client         *rpc.Client
	cfg            config.Config
	market         config.MarketConfig
	state          *market.CanonicalState
	discoverer     interface {
		DiscoverPairAt(context.Context, string, string, uint64) ([]pools.Pool, error)
	}
	deployment string
	policy     common.Hash
	engine     *runtimev2.Engine
	topology   [32]byte
	universe   []pools.Pool
	discovered market.HeadObservation
}

func validateV2Configuration(cfg config.Config, mc config.MarketConfig) error {
	if err := cfg.ChainProfile.Validate(cfg.ChainID); err != nil {
		return err
	}
	if mc.Registry != nil {
		if err := mc.Registry.Validate(cfg.ChainID); err != nil {
			return err
		}
		values := []string{cfg.FlashExecutorAddress}
		if mc.Funding == nil {
			values = append(values, mc.AavePool)
		} else if err := mc.Funding.Validate(cfg.ChainID, mc.Registry); err != nil {
			return err
		}
		for _, v := range values {
			if !common.IsHexAddress(v) || common.HexToAddress(v) == (common.Address{}) {
				return errors.New("invalid execution or funding address")
			}
		}
		return nil
	}
	for _, value := range []string{cfg.FlashExecutorAddress, cfg.UniswapV3Adapter, cfg.CamelotV3Adapter,
		mc.AavePool, mc.UniswapFactory, mc.UniswapSwapRouter, mc.UniswapQuoterV2,
		mc.CamelotFactory, mc.CamelotSwapRouter, mc.CamelotQuoter} {
		if !common.IsHexAddress(value) || common.HexToAddress(value) == (common.Address{}) {
			return errors.New("invalid V2 deployment address")
		}
	}
	executor, uni, camelot := common.HexToAddress(cfg.FlashExecutorAddress), common.HexToAddress(cfg.UniswapV3Adapter), common.HexToAddress(cfg.CamelotV3Adapter)
	if executor == uni || executor == camelot || uni == camelot {
		return errors.New("overlapping V2 execution contracts")
	}
	for _, fee := range mc.UniswapFeeTiers {
		if fee >= 1000000 {
			return errors.New("invalid Uniswap fee tier")
		}
	}
	return nil
}
func v2Deployment(cfg config.Config, mc config.MarketConfig) (string, [32]byte, error) {
	if mc.Registry != nil {
		raw, err := json.Marshal(struct {
			Chain    int64
			Market   *registry.Market
			Executor string
			Funding  *registry.FundingConfig `json:",omitempty"`
			Routing  *registry.RoutingConfig `json:",omitempty"`
		}{cfg.ChainID, mc.Registry, cfg.FlashExecutorAddress, mc.Funding, mc.Routing})
		if err != nil {
			return "", [32]byte{}, err
		}
		digest := sha256.Sum256(raw)
		return fmt.Sprintf("%x", digest), digest, nil
	}
	identity, err := json.Marshal(struct {
		Chain                  int64
		Market                 config.MarketConfig
		Executor, Uni, Camelot string
	}{cfg.ChainID, mc, cfg.FlashExecutorAddress, cfg.UniswapV3Adapter, cfg.CamelotV3Adapter})
	if err != nil {
		return "", [32]byte{}, err
	}
	digest := sha256.Sum256(identity)
	return fmt.Sprintf("%x", digest), digest, nil
}

func newV2Daemon(cfg config.Config, mc config.MarketConfig, client *rpc.Client, dir string, services v2Services) (*v2Daemon, error) {
	if err := validateV2Configuration(cfg, mc); err != nil {
		return nil, err
	}
	deployment, digest, err := v2Deployment(cfg, mc)
	if err != nil {
		return nil, err
	}
	state := services.State
	if state == nil {
		state, err = market.OpenCanonicalState(filepath.Join(dir, "v2-canonical-"+deployment+".json"),
			cfg.ChainID, deployment, market.RPCStateSource{Client: client, ChainID: cfg.ChainID, ReceiptFormat: cfg.ChainProfile.ReceiptFormat})
	}
	if err != nil {
		return nil, err
	}
	if services.Evidence == nil {
		services.Evidence = unavailableV2Evidence{}
	}
	var discoverer interface {
		DiscoverPairAt(context.Context, string, string, uint64) ([]pools.Pool, error)
	}
	if mc.Registry != nil {
		discoverer, err = pools.NewRegistryDiscoverer(client, *mc.Registry)
		if err != nil {
			return nil, err
		}
	} else {
		discoverer = pools.NewDiscoverer(client, mc.UniswapFactory, mc.CamelotFactory, mc.UniswapFeeTiers)
	}
	d := &v2Daemon{services: services, client: client, cfg: cfg, market: mc, state: state, deployment: deployment, recoveryWake: make(chan struct{}, 1),
		policy:     common.BytesToHash(digest[:]),
		discoverer: discoverer}
	if services.OpenRecovery != nil {
		session, err := services.OpenRecovery()
		if err != nil || session == nil || session.Lifecycle == nil || session.Receipts == nil {
			if session != nil && session.Lifecycle != nil {
				_ = session.Lifecycle.Close()
			}
			return nil, errors.New("incomplete recovery services")
		}
		session.Enabled = false
		d.session = session
		d.recoveryWake <- struct{}{}
	}
	return d, nil
}

// Factory lookups are topology hints at a numeric height. Check canonical
// identity on both sides; all state used by the engine is subsequently read
// through the hash-pinned canonical source. These hints never qualify a pool.
func (d *v2Daemon) discover(ctx context.Context, h market.HeadObservation) ([]pools.Pool, error) {
	if _, err := d.client.VerifyCanonicalBlock(ctx, d.cfg.ChainID, h.Number, h.Hash); err != nil {
		return nil, err
	}
	names := d.market.MarketAssets()
	if d.market.Registry != nil {
		names = d.market.DiscoveryAssets()
	}
	if len(names) < 2 || len(names) > 64 || len(d.market.UniswapFeeTiers) > 16 {
		return nil, errors.New("invalid V2 discovery bounds")
	}
	found := make(map[common.Address]pools.Pool)
	for i, a := range names {
		for _, b := range names[i+1:] {
			ta, tb := d.market.Tokens[a], d.market.Tokens[b]
			if !common.IsHexAddress(ta.Address) || !common.IsHexAddress(tb.Address) {
				return nil, errors.New("invalid token identity")
			}
			ps, err := d.discoverer.DiscoverPairAt(ctx, ta.Address, tb.Address, h.Number)
			if err != nil {
				return nil, err
			}
			for _, p := range ps {
				key := common.HexToAddress(p.Address)
				if key == (common.Address{}) || !p.Supports(ta.Address, tb.Address) {
					return nil, errors.New("invalid discovered pool")
				}
				if old, ok := found[key]; ok && (old.DEX != p.DEX || old.DeploymentID != p.DeploymentID || old.Fee != p.Fee || old.Token0 != p.Token0 || old.Token1 != p.Token1) {
					return nil, errors.New("conflicting discovered pool")
				}
				found[key] = p
				if d.market.Registry != nil && len(found) > registry.MaxPools {
					return nil, errors.New("market pool capacity exceeded")
				}
			}
		}
	}
	if _, err := d.client.VerifyCanonicalBlock(ctx, d.cfg.ChainID, h.Number, h.Hash); err != nil {
		return nil, err
	}
	out := make([]pools.Pool, 0, len(found))
	for _, p := range found {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Address < out[j].Address })
	if len(out) == 0 {
		return nil, errors.New("no discovered pools")
	}
	return out, nil
}

func (d *v2Daemon) configure(ps []pools.Pool) error {
	type identity struct {
		Address, Token0, Token1 string
		Venue                   pools.DEX
		Fee                     uint32
		Deployment              string
	}
	ids := make([]identity, 0, len(ps))
	for _, p := range ps {
		ids = append(ids, identity{p.Address, p.Token0, p.Token1, p.DEX, p.Fee, p.DeploymentID})
	}
	raw, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	hash := sha256.Sum256(raw)
	if d.engine != nil && hash == d.topology {
		return nil
	}
	catalog := make(map[common.Address]routes.Deployment, len(ps))
	for _, p := range ps {
		if d.market.Registry != nil {
			var found *registry.Deployment
			for i := range d.market.Registry.Deployments {
				x := &d.market.Registry.Deployments[i]
				if x.ID == p.DeploymentID && x.Enabled {
					found = x
					break
				}
			}
			if found == nil || found.Protocol != p.ProtocolVersion() || !strings.EqualFold(found.Factory, p.Factory) {
				return errors.New("unresolved registered deployment")
			}
			dep := routes.Deployment{ID: found.ID, Factory: common.HexToAddress(found.Factory), Venue: p.DEX, Protocol: found.Protocol}
			switch found.Protocol {
			case registry.UniswapV3:
				dep.Reference = quotes.UniswapV3ReferenceHash()
			case registry.AlgebraV19:
				dep.Reference = quotes.AlgebraV19ReferenceHash()
			default:
				return errors.New("unsupported protocol")
			}
			catalog[common.HexToAddress(p.Address)] = dep
			continue
		}
		dep := routes.Deployment{Venue: p.DEX, Protocol: "deployment-unqualified"}
		switch p.DEX {
		case pools.UniswapV3:
			dep.Factory = common.HexToAddress(d.market.UniswapFactory)
			dep.Protocol, dep.Reference = quotes.UniswapV3CoreV100, quotes.UniswapV3ReferenceHash()
		case pools.CamelotV3:
			dep.Factory = common.HexToAddress(d.market.CamelotFactory)
		default:
			return errors.New("unsupported venue")
		}
		catalog[common.HexToAddress(p.Address)] = dep
	}
	var funding, tokens []common.Address
	for _, name := range d.market.ExecutionAssets() {
		funding = append(funding, common.HexToAddress(d.market.Tokens[name].Address))
	}
	for _, name := range d.market.MarketAssets() {
		tokens = append(tokens, common.HexToAddress(d.market.Tokens[name].Address))
	}
	gl := routes.GraphLimits{MaxVertices: 1024, MaxEdges: 8192, ByteBudget: 64 << 20}
	policy := routes.RoutePolicy{AavePool: common.HexToAddress(d.market.AavePool), Funding: funding, AllowedTokens: tokens,
		MinHops: 2, MaxHops: 4, MaxCandidates: 4096, MaxWork: 200000, ByteBudget: 32 << 20}
	if d.market.Routing != nil {
		r := d.market.Routing
		policy.MinHops, policy.MaxHops, policy.MaxCandidates, policy.MaxWork, policy.ByteBudget = r.MinHops, r.MaxHops, r.MaxCandidates, r.MaxWork, r.ByteBudget
		policy.ExecutorMaxHops = registry.ExecutorV1MaxHops
		policy.Protocols, policy.Deployments = r.Protocols, r.Deployments
		if len(r.Assets) > 0 {
			allow := map[common.Address]bool{}
			for _, a := range r.Assets {
				allow[common.HexToAddress(a)] = true
			}
			filter := func(in []common.Address) []common.Address {
				out := make([]common.Address, 0, len(in))
				for _, a := range in {
					if allow[a] {
						out = append(out, a)
					}
				}
				return out
			}
			policy.AllowedTokens = filter(tokens)
			funding = filter(funding)
			policy.Funding = funding
		}
		for _, a := range r.Intermediates {
			policy.Intermediates = append(policy.Intermediates, common.HexToAddress(a))
		}
	}
	if d.market.Funding != nil {
		policy.Sources = make([]fundingpkg.Source, 0)
		allowed := map[common.Address]bool{}
		for _, a := range funding {
			allowed[a] = true
		}
		for _, s := range fundingpkg.Sources(*d.market.Funding) {
			if allowed[s.Asset] {
				policy.Sources = append(policy.Sources, s)
			}
		}
	}
	if d.market.Registry != nil {
		policy.FundingCaps = make(map[common.Address]string)
		policy.PriceSources = make(map[common.Address]string)
		policy.AssetDecimals = make(map[common.Address]uint8)
		policy.ExecutionTokens = make(map[common.Address]bool)
		for _, a := range d.market.Registry.Assets {
			key := common.HexToAddress(a.Address)
			policy.PriceSources[key] = a.PriceSource
			policy.AssetDecimals[key] = a.Decimals
			policy.ExecutionTokens[key] = a.Has("execution")
			if a.Has("funding") && a.MaxFundingRaw != "" {
				policy.FundingCaps[common.HexToAddress(a.Address)] = a.MaxFundingRaw
			}
		}
	}
	pub, err := market.NewRouteDiscovery(d.cfg.ChainID, d.deployment, catalog, gl, policy)
	if err != nil {
		return err
	}
	discovery, err := market.NewIncrementalDiscovery(d.state, pub, market.IncrementalLimits{
		MaxCandidates: 4096, MaxPostings: 65536, MaxInputs: 4096, Batch: 32, BurstBatch: 64, PriorityBurst: 4,
		FullCutoffPercent: 60, ByteBudget: 256 << 20, EvaluationTimeout: 2 * time.Second, TraceEntries: 64})
	if err != nil {
		return err
	}
	adapters := map[string]common.Address{string(pools.UniswapV3): common.HexToAddress(d.cfg.UniswapV3Adapter),
		string(pools.CamelotV3): common.HexToAddress(d.cfg.CamelotV3Adapter)}
	if d.market.Registry != nil {
		adapters = make(map[string]common.Address)
		for _, dep := range d.market.Registry.Deployments {
			if dep.Enabled {
				adapters[dep.ID] = common.HexToAddress(dep.ExecutionAdapter)
			}
		}
	}
	engine, err := runtimev2.New(d.state, discovery, d.services.Evidence, adapters, 16)
	if err != nil {
		return err
	}
	if d.session != nil {
		d.session.Authority = engine
		d.session.Enabled = false
	}
	d.engine, d.topology = engine, hash
	return nil
}

func (d *v2Daemon) process(ctx context.Context, h market.HeadObservation, publish ...func(runtimev2.Cycle, market.OfflineEconomics)) (runtimev2.Cycle, error) {
	refresh := len(d.universe) == 0 || h.Number < d.discovered.Number ||
		(h.Number == d.discovered.Number && h.Hash != d.discovered.Hash) ||
		h.Number-d.discovered.Number >= 128
	if refresh {
		ps, err := d.discover(ctx, h)
		if err != nil {
			return runtimev2.Cycle{}, err
		}
		if err = d.configure(ps); err != nil {
			return runtimev2.Cycle{}, err
		}
		d.universe, d.discovered = ps, h
	}
	// The production economic frame is deliberately unknown until a qualified
	// source is installed. No prices, funding or calibrated costs are invented.
	econ := market.OfflineEconomics{Now: time.Now().UTC(), MaxPriceAge: time.Duration(d.cfg.PriceMaxStalenessSeconds) * time.Second}
	if d.services.Economics != nil {
		var err error
		econ, err = d.services.Economics(ctx, h, d.universe)
		if err != nil {
			return runtimev2.Cycle{}, err
		}
	}
	if p := d.economicPolicy; p != nil {
		if econ.RiskVersion != common.HexToHash(p.RiskVersion) || econ.Floor <= 0 {
			return runtimev2.Cycle{}, errors.New("qualified economic policy evidence unavailable")
		}
		if floor := pricing.USDMicros(p.MinimumUSDMicros); floor > econ.Floor {
			econ.Floor = floor
		}
		if age := time.Duration(p.MaxPriceAgeSeconds) * time.Second; age < econ.MaxPriceAge {
			econ.MaxPriceAge = age
		}
	}
	if err := d.engine.IngestObserved(ctx, h, d.universe, d.policy, econ); err != nil {
		return runtimev2.Cycle{}, err
	}
	cycle, err := d.engine.PlanCycle(ctx, 16, optimizer.NewSizeBudget(128))
	if err == nil && ctx.Err() == nil && len(publish) > 0 && publish[0] != nil {
		publish[0](cycle, econ)
	}
	// The production daemon never submits plans. Execution requires a separately
	// qualified session and explicit authorization outside this observation path.
	return cycle, err
}
func (d *v2Daemon) recoverySession() *runtimev2.ExecutionSession {
	d.sessionMu.Lock()
	defer d.sessionMu.Unlock()
	return d.session
}
func (d *v2Daemon) syncExposure(c *orchestration.Coordinator) bool {
	if c == nil {
		return false
	}
	s := d.recoverySession()
	if s == nil || s.Lifecycle == nil {
		c.UnknownExposure(d.cfg.ChainID)
		return false
	}
	open := s.Lifecycle.Exposure()
	items := make([]orchestration.Reservation, 0, len(open))
	for _, v := range open {
		if v.Chain != d.cfg.ChainID || v.Gas == 0 || v.Gas > uint64(^uint(0)>>1) {
			c.UnknownExposure(d.cfg.ChainID)
			return false
		}
		items = append(items, orchestration.Reservation{ID: v.ID, Route: v.Route, Chain: v.Chain, Units: int(v.Gas)})
	}
	if c.SetExposure(d.cfg.ChainID, items) != nil {
		c.UnknownExposure(d.cfg.ChainID)
		return false
	}
	return len(items) == 0
}

// Recovery runs independently of discovery and planning. Missing services
// leave the journal untouched and never authorize an opportunity.
func (d *v2Daemon) recoverLoop(ctx context.Context, done chan<- struct{}, coordinator *orchestration.Coordinator, log *logger.Logger) {
	defer close(done)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-d.recoveryWake:
		}
		s := d.recoverySession()
		if s == nil {
			continue
		}
		d.syncExposure(coordinator)
		if coordinator != nil && len(s.PendingIdentity()) > 0 {
			coordinator.Invalidate(d.cfg.ChainID)
		}
		attempt, cancel := context.WithTimeout(rpc.WithRecoveryDispatch(ctx), 15*time.Second)
		next, unresolved, err := s.Recover(attempt, d.recoveryCursor, 16)
		cancel()
		d.syncExposure(coordinator)
		d.recoveryCursor = next
		if err != nil && log != nil {
			log.Event(logger.Warn, "recovery_pending", "runtime", "receipt reconciliation incomplete", map[string]any{"chain": d.cfg.ChainID, "unresolved": unresolved})
		}
	}
}

func runV2Daemon(ctx context.Context, cfg config.Config, client *rpc.Client, m *metrics.Metrics, log *logger.Logger, dir string, _ uint64, scoped *runtimev2.RuntimeContext) error {
	var mc config.MarketConfig
	var err error
	if scoped == nil {
		mc, err = loadMarketConfig()
	} else {
		revision, _ := scoped.MarketRevision()
		if revision == nil {
			mc, err = loadMarketConfig()
		}
	}
	if err != nil {
		return err
	}
	if scoped != nil {
		revision, _ := scoped.MarketRevision()
		initial, err := config.WithMarketRegistry(mc, revision, cfg.ChainID)
		if err != nil {
			return err
		}
		if _, _, err = v2Deployment(cfg, initial); err != nil {
			return err
		}
		return runScopedMarket(ctx, cfg, mc, scoped, m, log, dir)
	}
	return runV2DaemonMarket(ctx, cfg, mc, client, m, log, dir, scoped)
}

// Registry revisions retire the prior state before the old worker is joined.
func runScopedMarket(ctx context.Context, cfg config.Config, base config.MarketConfig, scoped *runtimev2.RuntimeContext,
	m *metrics.Metrics, log *logger.Logger, dir string, coordinators ...*orchestration.Coordinator) error {
	var coordinator *orchestration.Coordinator
	if len(coordinators) > 0 {
		coordinator = coordinators[0]
	}
	return runScopedMarketWithServices(ctx, cfg, base, scoped, m, log, dir, coordinator, v2Services{})
}
func runScopedMarketWithServices(ctx context.Context, cfg config.Config, base config.MarketConfig, scoped *runtimev2.RuntimeContext,
	m *metrics.Metrics, log *logger.Logger, dir string, coordinator *orchestration.Coordinator, services v2Services) error {
	dir = scoped.Namespace
	for ctx.Err() == nil && !scoped.Stopped() {
		revision, funds, routing, work := scoped.TradingRevision()
		mc, err := config.WithTradingRegistry(base, revision, funds, routing, cfg.ChainID)
		if err != nil {
			return err
		}
		if err = validateV2Configuration(cfg, mc); err != nil {
			return err
		}
		next, _, err := v2Deployment(cfg, mc)
		if err != nil {
			return err
		}
		if err = scoped.BindMarketState(next, work); err != nil {
			if work.Err() != nil && ctx.Err() == nil && !scoped.Stopped() {
				continue
			}
			return err
		}
		err = runV2DaemonMarketWithServices(work, cfg, mc, scoped.RPC, m, log, dir, scoped, coordinator, services)
		if work.Err() != nil && ctx.Err() == nil && !scoped.Stopped() {
			continue
		}
		return err
	}
	return nil
}

func runV2DaemonMarket(ctx context.Context, cfg config.Config, mc config.MarketConfig, client *rpc.Client, m *metrics.Metrics, log *logger.Logger, dir string, scoped *runtimev2.RuntimeContext, coordinators ...*orchestration.Coordinator) error {
	var coordinator *orchestration.Coordinator
	if len(coordinators) > 0 {
		coordinator = coordinators[0]
	}
	return runV2DaemonMarketWithServices(ctx, cfg, mc, client, m, log, dir, scoped, coordinator, v2Services{})
}
func runV2DaemonMarketWithServices(ctx context.Context, cfg config.Config, mc config.MarketConfig, client *rpc.Client, m *metrics.Metrics, log *logger.Logger, dir string, scoped *runtimev2.RuntimeContext, coordinator *orchestration.Coordinator, services v2Services) error {
	var publicationMu sync.Mutex
	if scoped != nil && services.State == nil {
		services.State = scoped.State
	}
	d, err := newV2Daemon(cfg, mc, client, dir, services)
	if err != nil {
		return err
	}
	if services.ready != nil {
		services.ready()
	}
	if scoped != nil {
		d.economicPolicy = scoped.EconomicPolicy()
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	recoveryDone := make(chan struct{})
	go d.recoverLoop(ctx, recoveryDone, coordinator, log)
	w := ws.NewManaged(wssEndpoints(cfg), log, m)
	var events <-chan ws.NewBlockEvent
	if scoped != nil {
		go func() {
			select {
			case <-scoped.Done():
				cancel()
			case <-ctx.Done():
			}
		}()
		events = ws.StartReloadable(ctx, scoped.WebSocketEndpoints, scoped.Changes(), log, m,
			func(ctx context.Context, conn *websocket.Conn) error {
				return ws.CheckIdentity(ctx, conn, scoped.Chain, scoped.ValidateHead)
			})
	} else {
		events = w.Start(ctx)
	}
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	var changes <-chan struct{}
	if coordinator != nil {
		changes = coordinator.Changes(cfg.ChainID)
	}
	go func() {
		defer close(done)
		var processed orchestration.Epoch
		for {
			select {
			case <-ctx.Done():
				return
			case <-wake:
				h := d.state.Status().Observed
				if h.Hash == (common.Hash{}) {
					continue
				}
				status := d.state.Status()
				var current orchestration.Epoch
				if coordinator != nil && scoped != nil {
					current = coordinator.Current(cfg.ChainID, h.Hash, scoped.Revision())
				}
				if status.Verified && status.Applied.Hash == h.Hash && (coordinator == nil || current == processed) {
					continue
				}
				attempt, stop := context.WithTimeout(ctx, 2*time.Minute)
				var cycle runtimev2.Cycle
				var err error
				var epoch orchestration.Epoch
				if coordinator != nil && scoped != nil {
					revision := scoped.Revision()
					epoch = coordinator.Current(cfg.ChainID, h.Hash, revision)
					var work context.Context
					var finish, release func()
					work, finish, err = coordinator.WorkContext(attempt, epoch)
					if err == nil {
						release, err = coordinator.Acquire(work, cfg.ChainID)
					}
					if err == nil {
						if epoch.Chain == 0 || coordinator.Current(cfg.ChainID, h.Hash, revision).Chain == 0 {
							err = orchestration.ErrStale
						} else {
							cycle, err = d.process(work, h, func(c runtimev2.Cycle, e market.OfflineEconomics) {
								publicationMu.Lock()
								defer publicationMu.Unlock()
								status := d.state.Status()
								if work.Err() != nil || scoped.Revision() != revision || !status.Verified || status.Applied.Hash != h.Hash || status.Observed.Hash != h.Hash {
									return
								}
								if !d.syncExposure(coordinator) {
									coordinator.InvalidateEpoch(epoch)
									return
								}
								published, rejected := publishOpportunities(coordinator, epoch, revision, c, e)
								started := time.Now()
								selected := coordinator.Allocate(started)
								fields := map[string]any{"chain": cfg.ChainID, "published": published, "unvalued_or_stale": rejected,
									"selected_count": len(selected), "allocation_us": time.Since(started).Microseconds(), "status": coordinator.Status()}
								if len(selected) > 0 {
									fields["selected_chain"] = selected[0].Chain
									fields["conservative_usd"] = selected[0].USD
									fields["funding_adapter"] = selected[0].FundingAdapter
								}
								log.Event(logger.Debug, "orchestration_publication", "runtime", "chain opportunity publication", map[string]any{
									"decision": fields})
							})
						}
						release()
					}
					if finish != nil {
						finish()
					}
				} else {
					cycle, err = d.process(attempt, h)
				}
				if err != nil && coordinator != nil {
					coordinator.InvalidateEpoch(epoch)
				}
				if err == nil {
					processed = epoch
				}
				stop()
				fields := map[string]any{"block": h.Number, "plans": len(cycle.Plans),
					"deferred": cycle.Deferred, "rejected": cycle.Rejected, "broadcast_enabled": false}
				// Observation only. A cycle has no independent reference by default.
				// Do not interpret these counters as AC10 qualification.
				fields["shadow"] = shadow.Summarize(cycle)
				if err != nil {
					fields["error_type"] = fmt.Sprintf("%T", err)
					log.Event(logger.Warn, "v2_cycle_incomplete", "runtime", "V2 cycle incomplete", fields)
				} else {
					log.Event(logger.Debug, "v2_cycle", "runtime", "V2 observation cycle", fields)
				}
			}
		}
	}()
	defer func() {
		cancel()
		<-done
		<-recoveryDone
		if d.session != nil && d.session.Lifecycle != nil {
			_ = d.session.Lifecycle.Close()
		}
	}()
	observe := func(h market.HeadObservation, force bool) {
		publicationMu.Lock()
		defer publicationMu.Unlock()
		changed := d.state.Observe(h)
		observed := d.state.Status().Observed
		if changed || (force && observed.Number == h.Number && observed.Hash == h.Hash) {
			if coordinator != nil && scoped != nil {
				if coordinator.Observe(cfg.ChainID, h.Hash, scoped.Revision()).Chain == 0 {
					return
				}
			}
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}
	poll := func(force bool) {
		pollCtx, stop := context.WithTimeout(ctx, 15*time.Second)
		defer stop()
		b, err := client.GetBlockByNumber(pollCtx, "latest")
		if err != nil {
			if coordinator != nil {
				coordinator.Invalidate(cfg.ChainID)
			}
			return
		}
		n, err := parseHexBlock(b.Number)
		hash, hashErr := market.ParseStateHash(b.Hash)
		if err != nil || hashErr != nil {
			return
		}
		if coordinator != nil && scoped != nil && coordinator.Current(cfg.ChainID, hash, scoped.Revision()).Chain == 0 {
			force = true
		}
		observe(market.HeadObservation{Number: n, Hash: hash, At: time.Now(), Provider: "http_poll"}, force)
		// Retry an incomplete initial discovery even if the head is unchanged.
		if !d.state.Status().Verified {
			select {
			case wake <- struct{}{}:
			default:
			}
		}
	}
	poll(false)
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	log.Event(logger.Info, "v2_runtime_started", "runtime", "V2 observation started; execution unavailable", nil)
	for {
		select {
		case <-ctx.Done():
			return nil
		case e, ok := <-events:
			if !ok {
				return nil
			}
			n, err := parseHexBlock(e.Number)
			hash, hashErr := market.ParseStateHash(e.Hash)
			if err == nil && hashErr == nil {
				observe(market.HeadObservation{Number: n, Hash: hash, At: e.ObservedAt, Provider: e.Provider}, false)
			}
		case <-changes:
			poll(true)
		case <-ticker.C:
			if scoped != nil && scoped.Stopped() {
				return nil
			}
			// Periodic HTTP confirmation also recovers disconnected subscriptions.
			poll(false)
		}
	}
}
