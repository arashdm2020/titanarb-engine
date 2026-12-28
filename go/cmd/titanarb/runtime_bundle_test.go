package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/orchestration"
)

func TestBundleStartsIndependentDaemonWorkers(t *testing.T) {
	dir := t.TempDir()
	makeRPC := func(chain int64) (string, <-chan struct{}) {
		called := make(chan struct{}, 1)
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var q struct {
				Method string          `json:"method"`
				ID     json.RawMessage `json:"id"`
			}
			if json.NewDecoder(r.Body).Decode(&q) != nil {
				http.Error(w, "bad", 400)
				return
			}
			var result any = "0x64"
			switch q.Method {
			case "eth_chainId":
				result = fmt.Sprintf("0x%x", chain)
			case "eth_getBlockByNumber":
				result = map[string]any{"number": "0x64", "hash": fmt.Sprintf("0x%064x", 100), "timestamp": fmt.Sprintf("0x%x", time.Now().Unix())}
			case "eth_call":
				select {
				case called <- struct{}{}:
				default:
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "error": map[string]any{"code": -32601, "message": "fixture stop"}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result})
		}))
		t.Cleanup(s.Close)
		return s.URL, called
	}
	var entries []bundleEntry
	var calls []<-chan struct{}
	for i, chain := range []int64{42161, 31337} {
		url, called := makeRPC(chain)
		witness, _ := makeRPC(chain)
		t.Setenv(fmt.Sprintf("TEST_RPC_%d", i), url)
		t.Setenv(fmt.Sprintf("TEST_WITNESS_%d", i), witness)
		t.Setenv(fmt.Sprintf("TEST_TOKEN_%d", i), "fixture-token")
		name := "evm-receipts-v1"
		if chain == 42161 {
			name = "arbitrum-nitro-v1"
		}
		profile, err := config.ResolveChainProfile(chain, name)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := json.Marshal(config.RuntimeConfig{Schema: 1, Chain: profile, WitnessRef: fmt.Sprintf("env:TEST_WITNESS_%d", i),
			Providers: []config.ProviderProfile{{Name: "primary", SecretRef: fmt.Sprintf("env:TEST_RPC_%d", i), ChainID: chain, RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}})
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, fmt.Sprintf("profile-%d.json", i))
		if err = os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
		entries = append(entries, bundleEntry{Profile: path, Market: filepath.Join("..", "..", "..", "config", "arbitrum.json"),
			Directory: filepath.Join(dir, fmt.Sprintf("state-%d", i)), Executor: "0x1111111111111111111111111111111111111111",
			UniswapAdapter: "0x2222222222222222222222222222222222222222", CamelotAdapter: "0x3333333333333333333333333333333333333333",
			ControlTokenRef: fmt.Sprintf("env:TEST_TOKEN_%d", i)})
		calls = append(calls, called)
	}
	// A broken chain configuration must not prevent the other workers starting.
	entries = append(entries, bundleEntry{Profile: filepath.Join(dir, "missing")})
	t.Setenv("TEST_GLOBAL_TOKEN", "global-fixture")
	raw, err := json.Marshal(map[string]any{"version": 1, "orchestration": orchestration.DefaultPolicy(), "control_token_ref": "env:TEST_GLOBAL_TOKEN", "chains": entries})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "bundle.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	input, send := io.Pipe()
	read, output := io.Pipe()
	defer input.Close()
	defer send.Close()
	defer read.Close()
	defer output.Close()
	done := make(chan error, 1)
	servicesStarted := make(chan int64, 4)
	go func() {
		done <- runRuntimeBundleControlled(ctx, path, input, output, func(id int64) v2Services {
			servicesStarted <- id
			return v2Services{}
		})
	}()
	for i, c := range calls {
		select {
		case <-c:
		case <-time.After(15 * time.Second):
			t.Fatalf("worker %d did not enter daemon discovery", i)
		}
	}
	seen := map[int64]bool{}
	for len(seen) < 2 {
		select {
		case id := <-servicesStarted:
			seen[id] = true
		case <-time.After(5 * time.Second):
			t.Fatal("chain services not bound")
		}
	}
	encoder, decoder := json.NewEncoder(send), json.NewDecoder(read)
	command := func(chain int64, operation, token string, want bool) {
		t.Helper()
		if err := encoder.Encode(map[string]any{"chain": chain, "operation": operation, "token": token}); err != nil {
			t.Fatal(err)
		}
		var reply struct {
			OK bool `json:"ok"`
		}
		if err := decoder.Decode(&reply); err != nil || reply.OK != want {
			t.Fatalf("control %s: %v, %v", operation, reply.OK, err)
		}
	}
	command(42161, "stop", "wrong", false)
	command(0, "global_stop", "wrong", false)
	command(42161, "pause", "fixture-token", true)
	command(31337, "inspect", "fixture-token", true)
	command(42161, "resume", "fixture-token", true)
	command(42161, "global_suspend", "global-fixture", true)
	command(31337, "inspect", "fixture-token", true)
	command(42161, "global_activate", "global-fixture", true)
	command(0, "global_stop", "global-fixture", true)
	command(0, "global_resume", "global-fixture", true)
	command(42161, "stop", "fixture-token", true)
	command(31337, "inspect", "fixture-token", true)
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("daemon workers did not stop")
	}
}
