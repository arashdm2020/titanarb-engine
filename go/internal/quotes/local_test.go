package quotes

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
)

func TestLocalMissingStateFailsClosed(t *testing.T) {
	q := &Local{}
	result, err := q.QuoteExactInput(context.Background(), LocalRequest{})
	if !errors.Is(err, ErrLocalIncomplete) || result.AmountOut != nil {
		t.Fatal(result, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = q.QuoteExactInput(ctx, LocalRequest{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func localFixture() LocalState {
	hash := common.HexToHash("0x01")
	words := make([]common.Hash, 36)
	// Positions [-400,400], [-200,200] and [-600,600].
	words[17][0] = 0xe0
	words[18][31] = 0x0e
	var ticks []pools.InitializedTick
	for _, index := range []int{-600, -400, -200, 200, 400, 600} {
		net := int64(10000)
		if index > 0 {
			net = -net
		}
		ticks = append(ticks, pools.InitializedTick{Index: index, LiquidityGross: big.NewInt(10000), LiquidityNet: big.NewInt(net)})
	}
	tick := int32(0)
	price, _ := dex.SqrtRatioAtTick(0)
	return LocalState{ChainID: 999, Deployment: "offline", Block: hash, Generation: 1, ProtocolVersion: UniswapV3CoreV100, ReferenceHash: UniswapV3ReferenceHash(), Verified: true,
		Pool: pools.Pool{Address: "0x0000000000000000000000000000000000000001", Token0: "0x0000000000000000000000000000000000000002", Token1: "0x0000000000000000000000000000000000000003",
			ChainID: 999, DEX: pools.UniswapV3, Fee: 3000, CurrentTick: &tick, SqrtPriceX96: price, Liquidity: big.NewInt(30000), LastVerifiedBlock: 1, VerifiedHash: hash, VerifiedAt: time.Now(),
			TickState: &pools.TickState{Hash: hash, Spacing: 200, FirstWord: -18, Words: words, Ticks: ticks}}}
}

func TestLocalV3PriceLimitAndOwnership(t *testing.T) {
	state := localFixture()
	q, err := NewOfflineV3(state)
	if err != nil {
		t.Fatal(err)
	}
	for _, left := range []bool{false, true} {
		in, out := state.Pool.Token0, state.Pool.Token1
		tick := -500
		if !left {
			in, out = out, in
			tick = 500
		}
		limit, _ := dex.SqrtRatioAtTick(tick)
		req := LocalRequest{TokenIn: in, TokenOut: out, AmountIn: big.NewInt(10000), PriceLimit: limit}
		got, err := q.QuoteExactInput(context.Background(), req)
		if err != nil || got.TickCrossings != 2 || got.FinalLiquidity.Int64() != 10000 || got.FinalPrice.Cmp(limit) != 0 ||
			got.InputConsumed.Cmp(req.AmountIn) >= 0 || got.AmountOut.Sign() <= 0 {
			t.Fatal(got, err)
		}
		outBefore := new(big.Int).Set(got.AmountOut)
		got.AmountOut.SetInt64(0)
		cached, err := q.QuoteExactInput(context.Background(), req)
		if err != nil || cached.AmountOut.Cmp(outBefore) != 0 {
			t.Fatal(cached, err)
		}
		req.AmountIn = big.NewInt(1)
		tiny, err := q.QuoteExactInput(context.Background(), req)
		if err != nil || tiny.AmountOut.Sign() != 0 || tiny.FeeAmount.Int64() != 1 {
			t.Fatal(tiny, err)
		}
		req.AmountIn = big.NewInt(0)
		if _, err := q.QuoteExactInput(context.Background(), req); !errors.Is(err, dex.ErrIntegerRange) {
			t.Fatal(err)
		}
	}
	state.Pool.DEX = pools.CamelotV3
	if _, err := NewOfflineV3(state); !errors.Is(err, ErrLocalUnsupported) {
		t.Fatal(err)
	}
	state = localFixture()
	state.Pool.TickState.Words = state.Pool.TickState.Words[:2]
	state.Pool.TickState.Ticks = nil
	if _, err := NewOfflineV3(state); !errors.Is(err, ErrLocalIncomplete) {
		t.Fatal(err)
	}
}

func BenchmarkLocalV3(b *testing.B) {
	for _, name := range []string{"single_left", "single_right", "multi_left", "multi_right", "cache_miss", "cache_hit", "concurrent_cache_hit"} {
		b.Run(name, func(b *testing.B) {
			state := localFixture()
			q, err := NewOfflineV3(state)
			if err != nil {
				b.Fatal(err)
			}
			ctx := context.Background()
			left := name != "single_right" && name != "multi_right"
			in, out := state.Pool.Token0, state.Pool.Token1
			tick := -500
			if !left {
				in, out = out, in
				tick = 500
			}
			limit, _ := dex.SqrtRatioAtTick(tick)
			amount := big.NewInt(25)
			if name == "multi_left" || name == "multi_right" {
				amount = big.NewInt(10000)
			}
			req := LocalRequest{TokenIn: in, TokenOut: out, AmountIn: amount, PriceLimit: limit}
			if _, err := q.QuoteExactInput(ctx, req); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			if name == "concurrent_cache_hit" {
				const waveSize = 1024
				series := make([]time.Duration, b.N)
				var wave atomic.Uint64
				b.RunParallel(func(pb *testing.PB) {
					for pb.Next() {
						start := time.Now()
						for j := 0; j < waveSize; j++ {
							if _, err := q.QuoteExactInput(ctx, req); err != nil {
								b.Error(err)
							}
						}
						series[wave.Add(1)-1] = time.Since(start) / waveSize
					}
				})
				b.StopTimer()
				reportQuotePercentiles(b, series)
				b.ReportMetric(float64(b.N*waveSize)/b.Elapsed().Seconds(), "quotes/s")
				return
			}
			waveSize := 512
			if name == "cache_hit" {
				waveSize = 1024
			}
			series := make([]time.Duration, b.N)
			var crossings uint64
			for i := range series {
				start := time.Now()
				for j := 0; j < waveSize; j++ {
					var r LocalResult
					var err error
					if name == "cache_hit" || name == "cache_miss" {
						if name == "cache_miss" {
							clear(q.cache)
						}
						r, err = q.QuoteExactInput(ctx, req)
					} else {
						r, err = quoteV3(ctx, state.Pool, amount, limit, left)
					}
					if err != nil {
						b.Fatal(err)
					}
					crossings += r.TickCrossings
				}
				series[i] = time.Since(start) / time.Duration(waveSize)
			}
			b.StopTimer()
			reportQuotePercentiles(b, series)
			b.ReportMetric(float64(crossings)/float64(b.N*waveSize), "crossings/quote")
			b.ReportMetric(float64(b.N*waveSize)/b.Elapsed().Seconds(), "quotes/s")
		})
	}
}

func reportQuotePercentiles(b *testing.B, series []time.Duration) {
	slices.Sort(series)
	for _, q := range []int{50, 95, 99} {
		b.ReportMetric(float64(series[(q*len(series)+99)/100-1].Nanoseconds()), fmt.Sprintf("p%d_ns", q))
	}
}
