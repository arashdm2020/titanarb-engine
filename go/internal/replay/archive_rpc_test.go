package replay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

func archiveTestProfile(endpoint string) ArchiveProfile {
	return ArchiveProfile{Name: "mock", Endpoint: endpoint, ItemsPerSecond: 10000,
		Batch: 4, BatchMethods: []string{"eth_getBlockReceipts", "eth_getLogs", "eth_call"},
		Connections: 8, InFlight: 24, MaxResponseBytes: 2 << 20, Timeout: 2 * time.Second}
}

func TestArchiveBatchResponses(t *testing.T) {
	for _, scenario := range []struct {
		name, payload string
		want          [2]bool
	}{
		{"out_of_order", `[{"jsonrpc":"2.0","id":2,"result":22},{"jsonrpc":"2.0","id":1,"result":11}]`, [2]bool{true, true}},
		{"partial_error", `[{"jsonrpc":"2.0","id":2,"error":{"code":-32601}},{"jsonrpc":"2.0","id":1,"result":11}]`, [2]bool{true, false}},
		{"missing", `[{"jsonrpc":"2.0","id":1,"result":11}]`, [2]bool{true, false}},
		{"duplicate", `[{"jsonrpc":"2.0","id":1,"result":11},{"jsonrpc":"2.0","id":1,"result":22}]`, [2]bool{false, false}},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, scenario.payload)
			}))
			defer server.Close()
			a, err := NewArchiveRPC(NewArchiveBudget(2), archiveTestProfile(server.URL))
			if err != nil {
				t.Fatal(err)
			}
			var one, two int
			reads := []Read{{"eth_call", []any{}, &one}, {"eth_call", []any{}, &two}}
			failed := a.Batch(context.Background(), reads)
			for i, ok := range scenario.want {
				if ok != (failed[i] == nil) {
					t.Fatalf("item %d: %v", i, failed[i])
				}
			}
			if (scenario.want[0] && one != 11) || (scenario.want[1] && two != 22) {
				t.Fatalf("mismatched batch values: %d %d", one, two)
			}
			if err := a.Call(context.Background(), "eth_call", []any{}, &one); !errors.Is(err, ErrBudget) {
				t.Fatalf("budget not enforced: %v", err)
			}
			if stats := a.Stats()[0]; stats.HTTPRequests != 1 || stats.RPCItems != 2 {
				t.Fatalf("incorrect request counters: %+v", stats)
			}
		})
	}
}

func TestArchiveThrottleResetAndConfiguredRouting(t *testing.T) {
	var requests atomic.Int64
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		switch requests.Add(1) {
		case 1:
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(429)
		case 2:
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":7}`)
		default:
			conn, _, err := w.(http.Hijacker).Hijack()
			if err == nil {
				conn.Close()
			}
		}
	}))
	defer bad.Close()
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":8}`)
	}))
	defer good.Close()
	assertProfile := archiveTestProfile(bad.URL)
	assertProfile.Methods = []string{"eth_call"}
	assertProfile.RateLimitRetries = 1
	secondary := archiveTestProfile(good.URL)
	secondary.Name = "second"
	secondary.Methods = []string{"eth_chainId"}
	a, err := NewArchiveRPC(NewArchiveBudget(4), assertProfile, secondary)
	if err != nil {
		t.Fatal(err)
	}
	var value uint64
	started := time.Now()
	if err := a.Call(context.Background(), "eth_call", []any{}, &value); err != nil || value != 7 || time.Since(started) < time.Second {
		t.Fatalf("rate-limit recovery: %d in %v, %v", value, time.Since(started), err)
	}
	if err := a.Call(context.Background(), "eth_call", []any{}, &value); err == nil || isRateLimit(err) {
		t.Fatalf("transport failure misclassified: %v", err)
	}
	if err := a.Call(context.Background(), "eth_chainId", []any{}, &value); err != nil || value != 8 {
		t.Fatalf("configured method routing: %d %v", value, err)
	}
	if st := a.Stats(); st[0].TransportErrors != 1 || st[0].RateLimits != 1 || st[0].RPCItems != 3 || st[1].RPCItems != 1 {
		t.Fatalf("incorrect error attribution: %+v", st)
	}
}

func TestArchiveInFlightAndResponseBounds(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		fmt.Fprint(w, strings.Repeat("x", 256))
	}))
	defer server.Close()
	profile := archiveTestProfile(server.URL)
	profile.Batch, profile.InFlight, profile.MaxResponseBytes = 1, 1, 128
	a, err := NewArchiveRPC(NewArchiveBudget(3), profile)
	if err != nil {
		t.Fatal(err)
	}
	first := make(chan error, 1)
	go func() {
		var value int
		first <- a.Call(context.Background(), "eth_call", []any{}, &value)
	}()
	<-entered
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	var value int
	err = a.Call(ctx, "eth_call", []any{}, &value)
	close(release)
	if !errors.Is(err, context.DeadlineExceeded) || !errors.Is(<-first, ErrInconsistent) || a.Stats()[0].HTTPRequests != 1 {
		t.Fatal("in-flight cancellation or response bounds did not hold")
	}
}

func TestArchiveBatchChargesClientRateByItem(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `[{"jsonrpc":"2.0","id":1,"result":1},{"jsonrpc":"2.0","id":2,"result":2}]`)
	}))
	defer server.Close()
	profile := archiveTestProfile(server.URL)
	profile.ItemsPerSecond, profile.Batch = 2, 2
	a, err := NewArchiveRPC(NewArchiveBudget(3), profile)
	if err != nil {
		t.Fatal(err)
	}
	var one, two int
	if got := a.Batch(context.Background(), []Read{{"eth_call", []any{}, &one}, {"eth_call", []any{}, &two}}); got[0] != nil || got[1] != nil {
		t.Fatal(got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := a.Call(ctx, "eth_call", []any{}, &one); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("no client rate wait after two batch items: %v", err)
	}
	if st := a.Stats()[0]; st.RPCItems != 2 || st.HTTPRequests != 1 || st.RateLimits != 0 {
		t.Fatalf("pacing was counted as a provider throttle: %+v", st)
	}
}

func extendedArchiveFixture(count uint64) *fixture {
	f := newFixture(8453)
	first := f.plan.First.Number
	base := f.headers[first]
	baseReceipt := f.receipts[base.Hash][0]
	for n := first + 3; n < first+count; n++ {
		header := *base
		header.Number, header.Timestamp = hexutil.Uint64(n), base.Timestamp+hexutil.Uint64(n-first)
		header.Hash, header.Parent = testHash(10000+n), f.headers[n-1].Hash
		// Keep the timestamps monotonic across the transition from the
		// three-block reusable fixture.
		header.Timestamp = f.headers[n-1].Timestamp + 1
		header.Transactions = []common.Hash{testHash(20000 + n)}
		log := *baseReceipt.Logs[0]
		log.BlockHash, log.TxHash, log.BlockNumber = header.Hash, header.Transactions[0], n
		receipt := *baseReceipt
		receipt.BlockHash, receipt.TxHash, receipt.BlockNumber = header.Hash, log.TxHash, new(big.Int).SetUint64(n)
		receipt.Logs = []*types.Log{&log}
		f.headers[n] = &header
		f.receipts[header.Hash] = types.Receipts{&receipt}
		f.logs[header.Hash] = []types.Log{log}
	}
	f.plan.Last = f.headers[first+count-1].ref().Anchor
	f.plan.StateCalls = append(f.plan.StateCalls, StateCall{ID: "second", To: common.HexToAddress("0x20"), Data: hexutil.Bytes{1, 2, 3, 5}})
	return f
}

func benchmarkArchiveServer(f *fixture, delay time.Duration, fault string) *httptest.Server {
	var calls atomic.Int64
	type testRequest struct {
		ID     int
		Method string
		Params []json.RawMessage
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !waitMock(r.Context(), delay) {
			return
		}
		if calls.Add(1) == 10 {
			switch fault {
			case "throttle":
				w.Header().Set("Retry-After", "1")
				w.WriteHeader(429)
				return
			case "loss":
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					conn.Close()
				}
				return
			}
		}
		var raw json.RawMessage
		if json.NewDecoder(r.Body).Decode(&raw) != nil {
			w.WriteHeader(400)
			return
		}
		var requests []testRequest
		batch := raw[0] == '['
		if batch {
			_ = json.Unmarshal(raw, &requests)
		} else {
			requests = make([]testRequest, 1)
			_ = json.Unmarshal(raw, &requests[0])
		}
		var replies []any
		for i := len(requests) - 1; i >= 0; i-- {
			q := requests[i]
			var value any
			switch q.Method {
			case "eth_chainId":
				value = hexutil.Uint64(f.plan.ChainID)
			case "eth_getBlockByNumber":
				var number hexutil.Uint64
				_ = json.Unmarshal(q.Params[0], &number)
				value = f.headers[uint64(number)]
			case "eth_getBlockReceipts":
				var hash common.Hash
				_ = json.Unmarshal(q.Params[0], &hash)
				value = f.receipts[hash]
			case "eth_getLogs":
				var query map[string]common.Hash
				_ = json.Unmarshal(q.Params[0], &query)
				value = f.logs[query["blockHash"]]
			case "eth_call":
				value = hexutil.Bytes{120}
			}
			replies = append(replies, map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": value})
		}
		if batch {
			_ = json.NewEncoder(w).Encode(replies)
		} else {
			_ = json.NewEncoder(w).Encode(replies[0])
		}
	}))
}

func waitMock(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

func BenchmarkArchiveCapture(b *testing.B) {
	const blocks = 32
	fixture := extendedArchiveFixture(blocks)
	for _, test := range []struct {
		name    string
		latency time.Duration
		workers int
		batch   int
		fault   string
	}{
		{"local-sequential", 0, 1, 1, ""},
		{"local-batch-8", 0, 8, 4, ""},
		{"latency35-sequential", 35 * time.Millisecond, 1, 1, ""},
		{"latency35-workers4", 35 * time.Millisecond, 4, 1, ""},
		{"latency35-batch-8", 35 * time.Millisecond, 8, 4, ""},
		{"latency120-batch-8", 120 * time.Millisecond, 8, 4, ""},
		{"throttle-batch-8", 35 * time.Millisecond, 8, 4, "throttle"},
		{"loss-batch-8", 35 * time.Millisecond, 8, 4, "loss"},
	} {
		b.Run(test.name, func(b *testing.B) {
			var elapsed, checkpoint, transferred, stored, items, httpCalls, queue, decode, p50, p95, p99, limits, resets, recovery float64
			for b.Loop() {
				server := benchmarkArchiveServer(fixture, test.latency, test.fault)
				profile := archiveTestProfile(server.URL)
				profile.Batch = test.batch
				profile.RateLimitRetries = 1
				client, err := NewArchiveRPC(NewArchiveBudget(300), profile)
				if err != nil {
					b.Fatal(err)
				}
				store, err := Create(b.TempDir(), fixture.plan)
				if err != nil {
					b.Fatal(err)
				}
				options := CaptureOptions{Workers: test.workers, Window: 2 * test.workers}
				job, err := NewParallelCapture(client, 300, options)
				if err != nil {
					b.Fatal(err)
				}
				started := time.Now()
				manifest, err := job.Run(context.Background(), store)
				checkpoint += float64(job.Stats().CheckpointNS)
				if test.fault == "loss" {
					if err == nil || manifest.CapturedBlocks >= blocks {
						b.Fatal("connection loss did not interrupt acquisition")
					}
					resume, resumeErr := NewParallelCapture(client, 300, options)
					if resumeErr != nil {
						b.Fatal(resumeErr)
					}
					restarted := time.Now()
					manifest, err = resume.Run(context.Background(), store)
					recovery += time.Since(restarted).Seconds()
					checkpoint += float64(resume.Stats().CheckpointNS)
				}
				elapsed += time.Since(started).Seconds()
				server.Close()
				if err != nil || manifest.CapturedBlocks != blocks {
					b.Fatalf("incomplete benchmark: %d blocks, %v", manifest.CapturedBlocks, err)
				}
				stat := client.Stats()[0]
				files, err := filepath.Glob(filepath.Join(store.dir, "block-*.json"))
				if err != nil {
					b.Fatal(err)
				}
				for _, file := range files {
					info, err := os.Stat(file)
					if err != nil {
						b.Fatal(err)
					}
					stored += float64(info.Size())
				}
				transferred += float64(stat.ResponseBytes)
				items += float64(stat.RPCItems)
				httpCalls += float64(stat.HTTPRequests)
				limits += float64(stat.RateLimits)
				resets += float64(stat.TransportErrors)
				queue += float64(stat.QueueNS)
				decode += float64(stat.DecodeNS)
				p50 += float64(stat.P50NS)
				p95 += float64(stat.P95NS)
				p99 += float64(stat.P99NS)
			}
			n := float64(b.N)
			b.ReportMetric(n*blocks/elapsed, "blocks/s")
			b.ReportMetric(items/(n*blocks), "items/block")
			b.ReportMetric(httpCalls/(n*blocks), "http/block")
			b.ReportMetric(transferred/(n*blocks), "wire_B/block")
			b.ReportMetric(stored/(n*blocks), "record_B/block")
			b.ReportMetric(stored/elapsed, "record_B/s")
			b.ReportMetric(limits/n, "throttles/run")
			b.ReportMetric(resets/n, "resets/run")
			b.ReportMetric(recovery/n*1000, "recovery_ms/run")
			b.ReportMetric(checkpoint/(n*blocks)/1e6, "checkpoint_ms/block")
			b.ReportMetric(queue/httpCalls/1e6, "queue_ms/http")
			b.ReportMetric(decode/httpCalls/1e6, "decode_ms/http")
			b.ReportMetric(p50/n/1e6, "p50_ms")
			b.ReportMetric(p95/n/1e6, "p95_ms")
			b.ReportMetric(p99/n/1e6, "p99_ms")
		})
	}
}
