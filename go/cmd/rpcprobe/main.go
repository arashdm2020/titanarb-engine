// Command rpcprobe validates read-only historical RPC capabilities.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	path := flag.String("plan", "", "capability plan JSON")
	maxCalls := flag.Uint64("max-calls", 32, "RPC call budget per provider")
	rps := flag.Int("rps", 2, "maximum requests per second per provider")
	timeout := flag.Duration("timeout", 8*time.Second, "per-request timeout")
	deadline := flag.Duration("deadline", 90*time.Second, "total probe deadline")
	flag.Parse()
	if *maxCalls == 0 || *rps <= 0 || *timeout <= 0 || *deadline <= 0 {
		return fmt.Errorf("positive probe budgets required")
	}
	data, err := os.ReadFile(*path)
	if err != nil {
		return err
	}
	var plan replay.CapabilityPlan
	if err := json.Unmarshal(data, &plan); err != nil {
		return err
	}
	providers := config.ReadRPCProviders()
	for _, key := range []string{"TITANARB_REPLAY_RPC_URL", "TITANARB_PROBE_RPC_URL"} {
		if endpoint := strings.TrimSpace(os.Getenv(key)); endpoint != "" {
			providers = append(providers, config.RPCProviderConfig{HTTP: endpoint})
		}
	}
	ctx, cancel := context.WithTimeout(ctx, *deadline)
	defer cancel()
	reports := []replay.CapabilityReport{}
	seen := map[string]bool{}
	skipped := 0
	for _, provider := range providers {
		endpoint := provider.HTTP
		if endpoint == "" || seen[endpoint] {
			continue
		}
		seen[endpoint] = true
		u, err := url.Parse(endpoint)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			skipped++
			continue
		}
		label := fmt.Sprintf("provider-%d", len(reports)+1)
		rate := *rps
		for _, cap := range []int{provider.MaxRPS, provider.TargetRPS} {
			if cap > 0 {
				rate = min(rate, cap)
			}
		}
		client := rpc.NewManagedWithReadBudget([]rpc.ProviderConfig{{Name: label, HTTP: endpoint, TargetRPS: rate}}, rate, *timeout, 0, nil)
		report, err := replay.ProbeCapabilities(ctx, client, label, *maxCalls, plan)
		if err != nil {
			return err
		}
		reports = append(reports, report)
	}
	if err := json.NewEncoder(os.Stdout).Encode(struct {
		Providers []replay.CapabilityReport `json:"providers"`
		Skipped   int                       `json:"invalid_http_endpoints"`
	}{reports, skipped}); err != nil {
		return err
	}
	if len(reports) == 0 {
		return fmt.Errorf("no configured HTTP RPC endpoints")
	}
	return nil
}
