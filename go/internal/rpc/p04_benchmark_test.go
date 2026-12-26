package rpc

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

// The same test file also builds against the immediate pre-P04 commit.
func BenchmarkP04Pinned(b *testing.B) {
	for _, trial := range []struct {
		name  string
		width int
		cold  bool
	}{
		{"cold_serial", 1, true}, {"warm_serial", 1, false}, {"warm_concurrent", 8, false},
	} {
		b.Run(trial.name, func(b *testing.B) {
			var items atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Method string }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, "invalid fixture request", 400)
					return
				}
				items.Add(1)
				time.Sleep(2 * time.Millisecond)
				result := "0x12"
				if req.Method == "eth_chainId" {
					result = "0x1"
				}
				fmt.Fprintf(w, `{"jsonrpc":"2.0","id":1,"result":%q}`, result)
			}))
			defer server.Close()
			client := New(server.URL, time.Second, 0, nil)
			hash := common.HexToHash("0x1")
			call := map[string]string{"data": "0xab"}
			latency := make([]time.Duration, b.N)
			b.ReportAllocs()
			b.ResetTimer()
			for i := range latency {
				if trial.cold {
					client = New(server.URL, time.Second, 0, nil)
				}
				started := time.Now()
				var group sync.WaitGroup
				start := make(chan struct{})
				for n := 0; n < trial.width; n++ {
					group.Add(1)
					go func() {
						defer group.Done()
						<-start
						ctx := context.Background()
						var value string
						var err error
						if p, ok := any(client).(interface {
							EthCallPinned(context.Context, int64, common.Hash, map[string]string) (string, error)
						}); ok {
							value, err = p.EthCallPinned(ctx, 1, hash, call)
						} else {
							err = client.Call(ctx, "eth_call", []any{call, map[string]any{"blockHash": hash, "requireCanonical": true}}, &value)
						}
						if err != nil || value != "0x12" {
							b.Errorf("fixture result=%q err=%v", value, err)
						}
					}()
				}
				close(start)
				group.Wait()
				latency[i] = time.Since(started)
			}
			b.StopTimer()
			slices.Sort(latency)
			for _, q := range []int{50, 95, 99} {
				b.ReportMetric(float64(latency[(q*len(latency)+99)/100-1].Microseconds()), fmt.Sprintf("p%d_us/wave", q))
			}
			b.ReportMetric(float64(items.Load())/float64(b.N*trial.width), "items/eval")
			b.ReportMetric(float64(items.Load())/float64(b.N*trial.width), "http/eval")
		})
	}
}
