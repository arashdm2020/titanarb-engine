package quotes

import (
	"context"
	"errors"
	"math/big"
	"runtime"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
)

func TestBoundedV3VerifiedEmptyVersusMissing(t *testing.T) {
	for _, spacing := range []int{1, 10, 60, 200} {
		state := localFixture()
		tick := int32(spacing)
		state.Pool.CurrentTick = &tick
		state.Pool.SqrtPriceX96, _ = dex.SqrtRatioAtTick(int(tick))
		state.Pool.TickState = &pools.TickState{Hash: state.Block, Spacing: spacing, FirstWord: 0, Words: []common.Hash{{}}}
		if _, err := NewOfflineV3(state); !errors.Is(err, ErrLocalIncomplete) {
			t.Fatalf("spacing %d readiness: %v", spacing, err)
		}
		engine, err := NewBoundedOfflineV3(state)
		if err != nil {
			t.Fatalf("spacing %d admission: %v", spacing, err)
		}
		req := LocalRequest{TokenIn: state.Pool.Token0, TokenOut: state.Pool.Token1, AmountIn: big.NewInt(1_000_000)}
		req.PriceLimit, _ = dex.SqrtRatioAtTick(0)
		got, err := engine.QuoteExactInput(context.Background(), req)
		if err != nil || got.FinalPrice.Cmp(req.PriceLimit) != 0 || got.InputConsumed.Sign() == 0 || got.TickCrossings != 0 {
			t.Fatalf("spacing %d verified zero word: %+v %v", spacing, got, err)
		}
		req.PriceLimit, _ = dex.SqrtRatioAtTick(-spacing)
		got, err = engine.QuoteExactInput(context.Background(), req)
		if !errors.Is(err, ErrLocalIncomplete) || got.AmountOut != nil {
			t.Fatalf("spacing %d unknown left word: %+v %v", spacing, got, err)
		}
		req.TokenIn, req.TokenOut = req.TokenOut, req.TokenIn
		req.PriceLimit, _ = dex.SqrtRatioAtTick(spacing * 256)
		got, err = engine.QuoteExactInput(context.Background(), req)
		if !errors.Is(err, ErrLocalIncomplete) || got.AmountOut != nil {
			t.Fatalf("spacing %d unknown right word: %+v %v", spacing, got, err)
		}
		state.Pool.TickState.Hash = common.HexToHash("0xbeef")
		if _, err = NewBoundedOfflineV3(state); !errors.Is(err, ErrLocalIncomplete) {
			t.Fatalf("spacing %d wrong anchor: %v", spacing, err)
		}
	}
}

// Measure retained heap with live, fully populated cache instances. The
// instances stay reachable across the second GC and memory sample.
func BenchmarkBoundedCacheRetention(b *testing.B) {
	const engines = 32
	ctx := context.Background()
	state := localFixture()
	req := LocalRequest{TokenIn: state.Pool.Token0, TokenOut: state.Pool.Token1}
	var net int64
	for range b.N {
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		keep := make([]*Local, engines)
		for i := range keep {
			quoter, err := NewOfflineV3(state)
			if err != nil {
				b.Fatal(err)
			}
			for j := 1; j <= 256; j++ {
				req.AmountIn = big.NewInt(int64(j))
				if _, err := quoter.QuoteExactInput(ctx, req); err != nil {
					b.Fatal(err)
				}
			}
			keep[i] = quoter
		}
		runtime.GC()
		runtime.ReadMemStats(&after)
		net += int64(after.HeapAlloc) - int64(before.HeapAlloc)
		runtime.KeepAlive(keep)
	}
	b.ReportMetric(float64(net)/float64(b.N*engines), "retained_B/full_quoter")
}

func TestBoundedV3RejectsUnsupportedIntervalEvidence(t *testing.T) {
	state := localFixture()
	state.Pool.TickState = &pools.TickState{Hash: state.Block, Spacing: 1, FirstWord: 0, Words: []common.Hash{common.HexToHash("0x02")}}
	if _, err := NewBoundedOfflineV3(state); !errors.Is(err, ErrLocalIncomplete) {
		t.Fatal("missing initialized tick admitted", err)
	}
	state.Pool.TickState.Ticks = []pools.InitializedTick{{Index: 1, LiquidityGross: big.NewInt(30001), LiquidityNet: big.NewInt(-30001)}}
	if _, err := NewBoundedOfflineV3(state); !errors.Is(err, ErrLocalIncomplete) {
		t.Fatal("invalid active-liquidity transition admitted", err)
	}
}
