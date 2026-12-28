package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/logger"
	"github.com/titanarb/titanarb-go/internal/metrics"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/rpc"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

type bundleEntry struct {
	Profile         string `json:"profile"`
	Market          string `json:"market"`
	Directory       string `json:"directory"`
	Executor        string `json:"executor"`
	UniswapAdapter  string `json:"uniswap_adapter"`
	CamelotAdapter  string `json:"camelot_adapter"`
	ControlTokenRef string `json:"control_token_ref"`
}

func resolveEnv(ref string) (string, error) {
	if !strings.HasPrefix(ref, "env:") {
		return "", errors.New("unsupported reference")
	}
	v := os.Getenv(strings.TrimPrefix(ref, "env:"))
	if v == "" {
		return "", errors.New("reference unavailable")
	}
	return v, nil
}

func runRuntimeBundle(path string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var err error
	if os.Getenv("TITANARB_CONTROL_STDIO") == "1" {
		err = runRuntimeBundleControlled(ctx, path, os.Stdin, os.Stdout)
	} else {
		err = runRuntimeBundleContext(ctx, path)
	}
	if ctx.Err() != nil {
		return nil
	}
	return err
}

func runRuntimeBundleContext(ctx context.Context, path string) error {
	return runRuntimeBundleControlled(ctx, path, nil, nil)
}

type chainControls struct {
	mu          sync.Mutex
	globalMu    sync.Mutex
	stopMu      sync.Mutex
	runtimes    map[int64]*runtimev2.RuntimeContext
	coordinator *orchestration.Coordinator
	journal     *config.RevisionJournal
	stopJournal *config.RevisionJournal
	latches     stopLatches
	globalToken [32]byte
	supervisor  *supervisor
}

// serve reads local, opt-in commands. Tokens are never logged or returned.
func (c *chainControls) serve(ctx context.Context, in io.Reader, out io.Writer) {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	encoder := json.NewEncoder(out)
	var writeMu sync.Mutex
	reply := func(v any) {
		writeMu.Lock()
		defer writeMu.Unlock()
		_ = encoder.Encode(v)
	}
	slots := make(chan struct{}, 8)
	for scanner.Scan() && ctx.Err() == nil {
		var req struct {
			Chain     int64           `json:"chain"`
			Operation string          `json:"operation"`
			Token     string          `json:"token"`
			Config    json.RawMessage `json:"config,omitempty"`
		}
		decoder := json.NewDecoder(strings.NewReader(scanner.Text()))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&req) != nil {
			reply(map[string]any{"ok": false})
			continue
		}
		c.mu.Lock()
		r := c.runtimes[req.Chain]
		c.mu.Unlock()
		handle := func() {
			var err error
			var result []byte
			if strings.HasPrefix(req.Operation, "global_") {
				hash := sha256.Sum256([]byte(req.Token))
				if c.coordinator == nil || req.Token == "" || subtle.ConstantTimeCompare(hash[:], c.globalToken[:]) != 1 {
					err = errors.New("unauthorized")
				} else {
					switch req.Operation {
					case "global_inspect":
						now := time.Now()
						selections := c.coordinator.Allocate(now)
						result, _ = json.Marshal(map[string]any{"inspection": c.coordinator.Inspect(), "recommendations": selections, "reports": c.coordinator.ReportSelections(selections, now), "audit": c.journal.State().Audit})
					case "global_stop":
						err = c.changeStop(0, true, func() error { c.coordinator.Stop(true); return nil })
					case "global_resume":
						err = c.changeStop(0, false, func() error { c.coordinator.Stop(false); return nil })
					case "global_update":
						c.globalMu.Lock()
						defer c.globalMu.Unlock()
						var p orchestration.Policy
						d := json.NewDecoder(strings.NewReader(string(req.Config)))
						d.DisallowUnknownFields()
						if err = d.Decode(&p); err == nil {
							if err = c.coordinator.ValidateUpdate(p); err == nil {
								var raw []byte
								raw, err = json.Marshal(p)
								if err == nil {
									err = c.journal.Commit(raw)
								}
								if err == nil {
									err = c.coordinator.Update(p)
								}
							}
						}
					case "global_rollback":
						c.globalMu.Lock()
						defer c.globalMu.Unlock()
						previous := c.journal.State().Previous
						var p orchestration.Policy
						if len(previous) == 0 || json.Unmarshal(previous, &p) != nil {
							err = errors.New("no previous policy")
						} else if err = c.coordinator.ValidateUpdate(p); err == nil {
							if err = c.journal.Commit(previous); err == nil {
								err = c.coordinator.Rollback()
							}
						}
					case "global_activate", "global_recover":
						if c.supervisor == nil {
							err = errors.New("unavailable")
						} else {
							var ready <-chan bool
							ready, err = c.startHeld(c.supervisor, req.Chain)
							if err == nil {
								select {
								case ok := <-ready:
									if !ok {
										err = errors.New("chain initialization failed")
									}
								case <-ctx.Done():
									err = ctx.Err()
								}
							}
						}
					case "global_suspend", "global_remove":
						if c.supervisor == nil {
							err = errors.New("unavailable")
						} else {
							err = c.supervisor.stop(ctx, req.Chain)
						}
					default:
						err = errors.New("unsupported operation")
					}
				}
			} else if r == nil {
				err = errors.New("unavailable")
			} else {
				switch req.Operation {
				case "inspect":
					result, err = r.Inspect(req.Token)
				case "history":
					var history []runtimev2.RevisionAudit
					history, err = r.InspectHistory(req.Token)
					if err == nil {
						result, _ = json.Marshal(history)
					}
				case "update":
					err = r.Update(ctx, req.Token, req.Config)
				case "rollback":
					err = r.Rollback(ctx, req.Token)
				case "stop":
					err = c.changeStop(req.Chain, true, func() error {
						if err := r.Stop(req.Token); err != nil {
							return err
						}
						return c.coordinator.Pause(req.Chain, true)
					})
				case "pause", "resume":
					_, err = r.Inspect(req.Token)
					if err == nil && c.coordinator != nil {
						if req.Operation == "resume" {
							if r.Stopped() {
								err = errors.New("recover stopped runtime first")
							} else {
								err = c.changeStop(req.Chain, false, func() error { return c.coordinator.Pause(req.Chain, false) })
							}
						} else {
							err = c.coordinator.Pause(req.Chain, true)
						}
					}
				default:
					err = errors.New("unsupported operation")
				}
			}
			response := map[string]any{"ok": err == nil, "chain": req.Chain, "operation": req.Operation}
			if err == nil && result != nil {
				response["config"] = json.RawMessage(result)
			}
			reply(response)
		}
		if req.Operation != "stop" && req.Operation != "global_stop" && req.Operation != "pause" {
			select {
			case slots <- struct{}{}:
				go func() { defer func() { <-slots }(); handle() }()
			default:
				reply(map[string]any{"ok": false, "chain": req.Chain, "operation": req.Operation})
			}
		} else {
			handle()
		}
	}
}

func runRuntimeBundleControlled(ctx context.Context, path string, input io.Reader, output io.Writer, fixtures ...func(int64) v2Services) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var entries []bundleEntry
	policy := orchestration.DefaultPolicy()
	var globalToken string
	raw = bytes.TrimSpace(raw)
	if len(raw) > 0 && raw[0] == '{' {
		var bundle struct {
			Version int                  `json:"version"`
			Policy  orchestration.Policy `json:"orchestration"`
			Token   string               `json:"control_token_ref"`
			Chains  []bundleEntry        `json:"chains"`
		}
		decoder := json.NewDecoder(strings.NewReader(string(raw)))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&bundle) != nil || decoder.Decode(new(any)) != io.EOF || bundle.Version != 1 {
			return errors.New("invalid bundle")
		}
		entries, policy = bundle.Chains, bundle.Policy
		if bundle.Token != "" {
			globalToken, err = resolveEnv(bundle.Token)
			if err != nil {
				return err
			}
		}
	} else if err = json.Unmarshal(raw, &entries); err != nil {
		return errors.New("invalid bundle")
	}
	if len(entries) == 0 || len(entries) > 8 {
		return errors.New("invalid bundle")
	}
	bootstrap, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	journal, err := config.OpenRevisionJournal(path+".orchestration.json", bootstrap)
	if err != nil {
		return errors.New("orchestration journal unavailable")
	}
	stored := journal.State()
	policy = orchestration.Policy{}
	if err = json.Unmarshal(stored.Active, &policy); err != nil {
		return errors.New("invalid stored policy")
	}
	coordinator, err := orchestration.New(policy)
	if err != nil {
		return err
	}
	if len(stored.Previous) > 0 {
		var previous orchestration.Policy
		if json.Unmarshal(stored.Previous, &previous) != nil || coordinator.RestorePrevious(previous) != nil {
			return errors.New("invalid previous policy")
		}
	}
	if err = journal.EnsurePersisted(); err != nil {
		return errors.New("orchestration journal unavailable")
	}
	log := logger.New(true, os.Stderr)
	stopJournal, latches, err := openStopLatches(path + ".stops.json")
	if err != nil {
		return errors.New("stop journal unavailable")
	}
	if latches.Global {
		coordinator.Stop(true)
	}
	controls := &chainControls{runtimes: make(map[int64]*runtimev2.RuntimeContext), coordinator: coordinator, journal: journal, stopJournal: stopJournal, latches: latches}
	if globalToken != "" {
		controls.globalToken = sha256.Sum256([]byte(globalToken))
	}
	entriesByID := make(map[int64]bundleEntry)
	for _, e := range entries {
		data, readErr := os.ReadFile(e.Profile)
		if readErr != nil {
			continue
		}
		rc, parseErr := config.ParseRuntimeConfig(data)
		if parseErr != nil {
			continue
		}
		if _, exists := entriesByID[rc.Chain.ChainID]; exists {
			return errors.New("duplicate chain")
		}
		if coordinator.Register(rc.Chain.ChainID) != nil {
			return errors.New("invalid chain")
		}
		if latches.Chains[strconv.FormatInt(rc.Chain.ChainID, 10)] {
			_ = coordinator.Pause(rc.Chain.ChainID, true)
		}
		entriesByID[rc.Chain.ChainID] = e
	}
	if len(entriesByID) == 0 {
		return errors.New("no configured chain")
	}
	runEntry := func(ctx context.Context, id int64, e bundleEntry, ready chan<- bool) {
		initialized := false
		defer func() {
			if !initialized {
				ready <- false
			}
		}()
		fail := func() { log.Event(logger.Error, "chain_runtime_failed", "runtime", "chain runtime stopped", nil) }
		data, err := os.ReadFile(e.Profile)
		if err != nil {
			fail()
			return
		}
		rc, err := config.ParseRuntimeConfig(data)
		if err != nil || rc.Chain.ChainID != id {
			fail()
			return
		}
		dir, err := filepath.Abs(e.Directory)
		if err != nil || e.Directory == "" {
			fail()
			return
		}
		chainJournal, err := config.OpenRevisionJournal(filepath.Join(dir, fmt.Sprintf("chain-%d", id), "configuration.json"), data)
		if err != nil {
			fail()
			return
		}
		data = chainJournal.State().Active
		rc, err = config.ParseRuntimeConfig(data)
		if err != nil || rc.Chain.ChainID != id {
			fail()
			return
		}
		// Identity preflight must remain available while stopped so recovery
		// can initialize. It shares the same quotas and loses this exception
		// before the runtime is published.
		var initializing atomic.Bool
		initializing.Store(true)
		guard := func(ctx context.Context, group string) error {
			return coordinator.AllowRPCFor(rc.Chain.ChainID, group, rpc.IsRecovery(ctx) || initializing.Load())
		}
		chainCtx := rpc.WithDispatchGuard(ctx, guard)
		var baseMarket config.MarketConfig
		if rc.Market == nil {
			baseMarket, err = config.LoadMarketConfig(e.Market)
			if err != nil {
				fail()
				return
			}
		}
		mc, err := config.WithTradingRegistry(baseMarket, rc.Market, rc.Funding, rc.Routing, rc.Chain.ChainID)
		if err != nil {
			fail()
			return
		}
		cfg := config.Config{ChainID: rc.Chain.ChainID, ChainProfile: rc.Chain, FlashExecutorAddress: e.Executor,
			UniswapV3Adapter: e.UniswapAdapter, CamelotV3Adapter: e.CamelotAdapter, PriceMaxStalenessSeconds: 3600}
		if err = validateV2Configuration(cfg, mc); err != nil {
			fail()
			return
		}
		deployment, _, err := v2Deployment(cfg, mc)
		if err != nil {
			fail()
			return
		}
		token, err := resolveEnv(e.ControlTokenRef)
		if err != nil {
			fail()
			return
		}
		scoped, err := runtimev2.NewRuntimeContext(chainCtx, data, dir, deployment, token, resolveEnv)
		initializing.Store(false)
		if err != nil {
			fail()
			return
		}
		scoped.RPC.SetDispatchGuard(guard)
		scoped.SetRevisionObserver(func() {
			coordinator.Invalidate(scoped.Chain)
			coordinator.Notify(scoped.Chain)
		})
		controls.mu.Lock()
		controls.runtimes[scoped.Chain] = scoped
		controls.mu.Unlock()
		defer func() {
			controls.mu.Lock()
			delete(controls.runtimes, scoped.Chain)
			controls.mu.Unlock()
		}()
		var services v2Services
		if len(fixtures) > 0 && fixtures[0] != nil {
			services = fixtures[0](scoped.Chain)
		}
		services.ready = func() {
			if !initialized {
				initialized = true
				ready <- true
			}
		}
		if err = runScopedMarketWithServices(chainCtx, cfg, baseMarket, scoped, metrics.New(), log, dir, coordinator, services); err != nil && ctx.Err() == nil {
			fail()
		}
	}
	sup := &supervisor{ctx: ctx, coordinator: coordinator, entries: entriesByID, workers: make(map[int64]*chainWorker), run: runEntry}
	controls.supervisor = sup
	if input != nil && output != nil {
		go controls.serve(ctx, input, output)
	}
	var pending []<-chan bool
	for id := range entriesByID {
		ready, startErr := controls.startHeld(sup, id)
		if startErr == nil {
			pending = append(pending, ready)
		}
	}
	started := 0
	for _, ready := range pending {
		select {
		case ok := <-ready:
			if ok {
				started++
			}
		case <-ctx.Done():
			sup.shutdown()
			return ctx.Err()
		}
	}
	if started == 0 {
		sup.shutdown()
		return errors.New("no chain runtime started")
	}
	<-ctx.Done()
	sup.shutdown()
	return ctx.Err()
}
