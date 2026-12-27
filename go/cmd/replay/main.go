// Command replay captures or verifies read-only historical EVM data.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"os/signal"
	"slices"
	"strings"
	"time"

	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// measuredCaller records elapsed time including queueing and pacing. It never
// retains request parameters, responses or provider errors.
type measuredCaller struct {
	client replay.Caller
	stats  map[string]methodStats
}

type methodStats struct {
	Calls   uint64 `json:"calls"`
	Errors  uint64 `json:"errors"`
	TotalMS int64  `json:"total_ms"`
	MinMS   int64  `json:"min_ms"`
	MaxMS   int64  `json:"max_ms"`
}

func (c measuredCaller) Call(ctx context.Context, method string, params any, out any) error {
	start := time.Now()
	err := c.client.Call(ctx, method, params, out)
	elapsed := time.Since(start).Milliseconds()
	stats := c.stats[method]
	if stats.Calls == 0 || elapsed < stats.MinMS {
		stats.MinMS = elapsed
	}
	if elapsed > stats.MaxMS {
		stats.MaxMS = elapsed
	}
	stats.Calls++
	stats.TotalMS += elapsed
	if err != nil {
		stats.Errors++
	}
	c.stats[method] = stats
	return err
}

func run(ctx context.Context, args []string) error {
	if len(args) == 1 && args[0] == "sonar-events" {
		var count uint64
		err := replay.ReadProvisionalLogs(ctx, os.Stdin, 42161, func(replay.ProvisionalLog) error {
			count++
			return nil
		})
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "PROVISIONAL", "records": count})
	}
	if len(args) == 0 || !slices.Contains([]string{"capture", "verify", "window", "economics"}, args[0]) {
		return fmt.Errorf("usage: replay {capture|verify|economics} -dataset PATH or replay window -boundaries PATH")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	dir := flags.String("dataset", "", "external directory for historical data")
	planPath := flags.String("plan", "", "capture plan JSON")
	boundaries := flags.String("boundaries", "", "external full-header UTC boundary witnesses")
	maxCalls := flags.Uint64("max-calls", 20, "maximum RPC requests per capture invocation")
	rps := flags.Int("rps", 2, "RPC requests per second")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	deadline := flags.Duration("deadline", 0, "optional capture deadline")
	archive := flags.Bool("archive", false, "use bounded archive acquisition transport")
	workers := flags.Int("workers", 1, "block workers")
	window := flags.Int("window", 1, "maximum uncommitted block heights")
	connections := flags.Int("connections", 2, "maximum concurrent HTTP requests per provider")
	inFlight := flags.Int("in-flight", 4, "maximum admitted JSON-RPC items per provider")
	batch := flags.Int("batch", 1, "maximum JSON-RPC items per batch")
	batchMethods := flags.String("batch-methods", "", "comma-separated supported primary batch methods")
	responseLimit := flags.Int64("response-bytes", 16<<20, "maximum response bytes per HTTP request")
	retries := flags.Int("rate-retries", 0, "maximum rate-limit retries per item within the RPC budget")
	verifyEvery := flags.Uint64("verify-every", 0, "secondary header check interval including endpoints")
	secondaryRoutes := flags.String("secondary-methods", "", "comma-separated pinned read methods routed to secondary")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if args[0] == "window" {
		if *boundaries == "" || flags.NArg() != 0 {
			return fmt.Errorf("explicit UTC boundary witnesses required")
		}
		file, err := os.Open(*boundaries)
		if err != nil {
			return err
		}
		defer file.Close()
		var inputs []replay.BoundaryWitness
		if err := json.NewDecoder(file).Decode(&inputs); err != nil {
			return err
		}
		verified, err := replay.VerifyUTCWindow(inputs)
		if err != nil {
			return err
		}
		return encoder.Encode(verified)
	}
	if *dir == "" || flags.NArg() != 0 {
		return fmt.Errorf("explicit dataset directory required")
	}
	if args[0] == "verify" || args[0] == "economics" {
		store, err := replay.Open(*dir)
		if err != nil {
			return err
		}
		if args[0] == "economics" {
			stream := json.NewEncoder(os.Stdout)
			return store.WalkEconomicEvidence(ctx, func(row replay.EconomicEvidence) error { return stream.Encode(row) })
		}
		manifest, err := store.Manifest()
		if err == nil && len(manifest.Gaps) > 0 {
			err = replay.ErrGap
		}
		return errors.Join(encoder.Encode(manifest), err)
	}
	endpoint := os.Getenv("TITANARB_REPLAY_RPC_URL")
	u, err := url.Parse(endpoint)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return fmt.Errorf("valid TITANARB_REPLAY_RPC_URL required")
	}
	if *timeout <= 0 || *rps <= 0 || *maxCalls == 0 || *deadline < 0 {
		return fmt.Errorf("positive request budget, rate and timeout and nonnegative deadline required")
	}
	if *deadline > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *deadline)
		defer cancel()
	}
	file, err := os.Open(*planPath)
	if err != nil {
		return err
	}
	defer file.Close()
	var plan replay.Plan
	decoder := json.NewDecoder(file)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return err
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		return fmt.Errorf("capture plan must contain exactly one JSON object")
	}
	var client replay.Caller
	var acquisition *replay.ArchiveRPC
	stats := make(map[string]methodStats)
	options := replay.CaptureOptions{Workers: *workers, Window: *window, VerifyEvery: *verifyEvery}
	routes := make(map[string]string)
	if *archive {
		methods := []string{"eth_chainId", "eth_getBlockByNumber", "eth_getBlockReceipts", "eth_getLogs", "eth_call"}
		primary := replay.ArchiveProfile{Name: plan.Provider, Endpoint: endpoint, ItemsPerSecond: *rps,
			Batch: *batch, BatchMethods: methodsList(*batchMethods), Connections: *connections,
			InFlight: *inFlight, MaxResponseBytes: *responseLimit, Timeout: *timeout, RateLimitRetries: *retries}
		profiles := []replay.ArchiveProfile{primary}
		if *verifyEvery > 0 {
			secondary := primary
			secondary.Name = "secondary"
			secondary.Endpoint = os.Getenv("TITANARB_REPLAY_SECONDARY_URL")
			secondary.Batch = 1
			secondary.BatchMethods = nil
			secondary.Methods = slices.Clone(methods[:2])
			primary.Methods = slices.Clone(methods)
			for _, method := range methodsList(*secondaryRoutes) {
				if !slices.Contains(methods[2:], method) {
					return fmt.Errorf("only hash-pinned reads may be routed to the secondary")
				}
				primary.Methods = slices.DeleteFunc(primary.Methods, func(candidate string) bool { return candidate == method })
				secondary.Methods = append(secondary.Methods, method)
				routes[method] = secondary.Name
			}
			profiles = []replay.ArchiveProfile{primary, secondary}
		} else if *secondaryRoutes != "" {
			return fmt.Errorf("secondary routing requires independent header checks")
		}
		acquisition, err = replay.NewArchiveRPC(replay.NewArchiveBudget(*maxCalls), profiles...)
		if err != nil {
			return err
		}
		client = acquisition
		if *verifyEvery > 0 {
			options.Secondary = acquisition.ForProvider("secondary")
		}
	} else {
		if *workers != 1 || *window != 1 || *batch != 1 || *verifyEvery != 0 || *secondaryRoutes != "" || *retries != 0 {
			return fmt.Errorf("worker, batch, retry and secondary settings require -archive")
		}
		legacy := rpc.NewManagedWithReadBudget([]rpc.ProviderConfig{{Name: plan.Provider, HTTP: endpoint, TargetRPS: *rps}}, *rps, *timeout, 0, nil)
		client = measuredCaller{client: legacy, stats: stats}
	}
	if !maps.Equal(plan.ReadSources, routes) {
		return fmt.Errorf("plan read_sources must match the configured secondary routing")
	}
	store, err := replay.Create(*dir, plan)
	if err != nil {
		return err
	}
	capture, err := replay.NewParallelCapture(client, *maxCalls, options)
	if err != nil {
		return err
	}
	start := time.Now()
	manifest, err := capture.Run(ctx, store)
	elapsed := time.Since(start)
	var providerStats []replay.ArchiveStats
	if acquisition != nil {
		providerStats = acquisition.Stats()
	}
	status := "COMPLETE"
	if err != nil {
		status = "BLOCKED"
	}
	return errors.Join(encoder.Encode(struct {
		replay.Manifest
		CaptureStatus     string                  `json:"capture_status"`
		RPCCalls          uint64                  `json:"rpc_calls"`
		RequestsPerSecond int                     `json:"requests_per_second"`
		MaxCalls          uint64                  `json:"request_budget"`
		Timeout           string                  `json:"timeout"`
		ElapsedMS         int64                   `json:"elapsed_ms"`
		Methods           map[string]methodStats  `json:"methods,omitempty"`
		Providers         []replay.ArchiveStats   `json:"providers,omitempty"`
		Acquisition       replay.AcquisitionStats `json:"acquisition"`
	}{manifest, status, capture.Calls(), *rps, *maxCalls, timeout.String(), elapsed.Milliseconds(), stats, providerStats, capture.Stats()}), err)
}

func methodsList(value string) []string {
	if value == "" {
		return nil
	}
	return strings.Split(value, ",")
}
