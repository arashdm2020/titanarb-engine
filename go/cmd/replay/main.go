// Command replay captures or verifies read-only historical EVM data.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/signal"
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

func run(ctx context.Context, args []string) error {
	if len(args) == 0 || (args[0] != "capture" && args[0] != "verify") {
		return fmt.Errorf("usage: replay {capture|verify} -dataset PATH")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	dir := flags.String("dataset", "", "external directory for historical data")
	planPath := flags.String("plan", "", "capture plan JSON")
	maxCalls := flags.Uint64("max-calls", 20, "maximum RPC requests per capture invocation")
	rps := flags.Int("rps", 2, "RPC requests per second")
	timeout := flags.Duration("timeout", 10*time.Second, "per-request timeout")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if *dir == "" || flags.NArg() != 0 {
		return fmt.Errorf("explicit dataset directory required")
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if args[0] == "verify" {
		store, err := replay.Open(*dir)
		if err != nil {
			return err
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
	if *timeout <= 0 || *rps <= 0 || *maxCalls == 0 {
		return fmt.Errorf("positive request budget, rate and timeout required")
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
	store, err := replay.Create(*dir, plan)
	if err != nil {
		return err
	}
	client := rpc.NewManagedWithReadBudget([]rpc.ProviderConfig{{Name: plan.Provider, HTTP: endpoint, TargetRPS: *rps}}, *rps, *timeout, 0, nil)
	capture, err := replay.NewCapture(client, *maxCalls)
	if err != nil {
		return err
	}
	manifest, err := capture.Run(ctx, store)
	status := "COMPLETE"
	if err != nil {
		status = "BLOCKED"
	}
	return errors.Join(encoder.Encode(struct {
		replay.Manifest
		CaptureStatus     string `json:"capture_status"`
		RPCCalls          uint64 `json:"rpc_calls"`
		RequestsPerSecond int    `json:"requests_per_second"`
		MaxCalls          uint64 `json:"request_budget"`
		Timeout           string `json:"timeout"`
	}{manifest, status, capture.Calls(), *rps, *maxCalls, timeout.String()}), err)
}
