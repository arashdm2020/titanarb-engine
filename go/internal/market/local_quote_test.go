package market

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/quotes"
)

func TestOfflineQuoteBindsMarketSnapshot(t *testing.T) {
	hash := fixtureHash(10)
	p := fixturePool
	p.ChainID, p.LastVerifiedBlock, p.VerifiedHash, p.VerifiedAt = 998, 10, hash, time.Now()
	p.Fee = 10000
	p.SqrtPriceX96 = new(big.Int).Lsh(big.NewInt(1), 96)
	p.Liquidity = big.NewInt(0)
	tick := int32(0)
	p.CurrentTick = &tick
	p.TickState = &pools.TickState{Hash: hash, Spacing: 200, FirstWord: -18, Words: make([]common.Hash, 36)}
	snapshot := MarketSnapshot{ChainID: 998, Deployment: "offline", Generation: 1, Pools: []pools.Pool{p}, Status: StateStatus{
		Observed: HeadObservation{Number: 10, Hash: hash}, Applied: StateAnchor{Number: 10, Hash: hash},
		Verified: true, TickStateComplete: true,
	}}
	q, err := snapshot.OfflineV3Quote(p.Address, quotes.UniswapV3CoreV100, quotes.UniswapV3ReferenceHash())
	if err != nil {
		t.Fatal(err)
	}
	quote, err := q.QuoteExactInput(context.Background(), quotes.LocalRequest{TokenIn: p.Token0, TokenOut: p.Token1, AmountIn: big.NewInt(100)})
	if err != nil || quote.InputConsumed.Sign() != 0 || quote.AmountOut.Sign() != 0 {
		t.Fatal(quote, err)
	}
	snapshot.Status.TickStateComplete = false
	p.TickState.Words = p.TickState.Words[:2]
	p.TickState.FirstWord = -1
	if _, err := snapshot.OfflineV3Quote(p.Address, quotes.UniswapV3CoreV100, quotes.UniswapV3ReferenceHash()); !errors.Is(err, quotes.ErrLocalIncomplete) {
		t.Fatal("partial snapshot admitted via full readiness", err)
	}
	if _, err := snapshot.BoundedOfflineV3Quote(p.Address, quotes.UniswapV3CoreV100, quotes.UniswapV3ReferenceHash()); err != nil || snapshot.Status.ExecutableReady() {
		t.Fatal("bounded quote factory changed readiness", err)
	}
	snapshot.Status.Observed.Hash = fixtureHash(11)
	if _, err := snapshot.BoundedOfflineV3Quote(p.Address, quotes.UniswapV3CoreV100, quotes.UniswapV3ReferenceHash()); !errors.Is(err, quotes.ErrLocalIncomplete) {
		t.Fatal("superseded bounded snapshot admitted", err)
	}
	if _, err := snapshot.OfflineV3Quote(p.Address, quotes.UniswapV3CoreV100, quotes.UniswapV3ReferenceHash()); !errors.Is(err, quotes.ErrLocalIncomplete) {
		t.Fatal("snapshot with conflicting observed hash admitted", err)
	}
}
