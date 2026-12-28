package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/logger"
	"github.com/titanarb/titanarb-go/internal/metrics"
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
	mu       sync.Mutex
	runtimes map[int64]*runtimev2.RuntimeContext
	claimed  map[int64]bool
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
			if r == nil {
				err = errors.New("unavailable")
			} else {
				switch req.Operation {
				case "inspect":
					result, err = r.Inspect(req.Token)
				case "update":
					err = r.Update(ctx, req.Token, req.Config)
				case "rollback":
					err = r.Rollback(ctx, req.Token)
				case "stop":
					err = r.Stop(req.Token)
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
		if req.Operation != "stop" {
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

func runRuntimeBundleControlled(ctx context.Context, path string, input io.Reader, output io.Writer) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var entries []bundleEntry
	if err = json.Unmarshal(raw, &entries); err != nil || len(entries) == 0 || len(entries) > 8 {
		return errors.New("invalid bundle")
	}
	log := logger.New(true, os.Stderr)
	controls := &chainControls{runtimes: make(map[int64]*runtimev2.RuntimeContext), claimed: make(map[int64]bool)}
	if input != nil && output != nil {
		go controls.serve(ctx, input, output)
	}
	var wg sync.WaitGroup
	var started atomic.Int32
	// Each worker owns its initialization and cancellation. A failed chain
	// remains stopped while other workers continue.
	for _, entry := range entries {
		wg.Add(1)
		go func(e bundleEntry) {
			defer wg.Done()
			fail := func() { log.Event(logger.Error, "chain_runtime_failed", "runtime", "chain runtime stopped", nil) }
			data, err := os.ReadFile(e.Profile)
			if err != nil {
				fail()
				return
			}
			rc, err := config.ParseRuntimeConfig(data)
			if err != nil {
				fail()
				return
			}
			controls.mu.Lock()
			duplicate := controls.claimed[rc.Chain.ChainID]
			controls.claimed[rc.Chain.ChainID] = true
			controls.mu.Unlock()
			if duplicate {
				fail()
				return
			}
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
			dir, err := filepath.Abs(e.Directory)
			if err != nil || e.Directory == "" {
				fail()
				return
			}
			scoped, err := runtimev2.NewRuntimeContext(ctx, data, dir, deployment, token, resolveEnv)
			if err != nil {
				fail()
				return
			}
			controls.mu.Lock()
			controls.runtimes[scoped.Chain] = scoped
			controls.mu.Unlock()
			started.Add(1)
			defer func() {
				controls.mu.Lock()
				delete(controls.runtimes, scoped.Chain)
				controls.mu.Unlock()
			}()
			if err = runScopedMarket(ctx, cfg, baseMarket, scoped, metrics.New(), log, dir); err != nil && ctx.Err() == nil {
				fail()
			}
		}(entry)
	}
	wg.Wait()
	if started.Load() == 0 && ctx.Err() == nil {
		return errors.New("no chain runtime started")
	}
	return ctx.Err()
}
