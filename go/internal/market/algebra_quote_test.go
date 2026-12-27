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

func TestBoundedAlgebraSnapshotDoesNotGrantReadiness(t *testing.T) {
	hash := fixtureHash(10)
	pool := fixturePool
	pool.DEX, pool.ChainID, pool.LastVerifiedBlock, pool.VerifiedHash, pool.VerifiedAt = pools.CamelotV3, 998, 10, hash, time.Now()
	pool.SqrtPriceX96 = new(big.Int).Lsh(big.NewInt(1), 96)
	pool.Liquidity = new(big.Int)
	tick := int32(0)
	pool.CurrentTick = &tick
	pool.TickState = &pools.TickState{Hash: hash, Spacing: 1, FirstWord: -1, Words: make([]common.Hash, 2)}
	snapshot := MarketSnapshot{ChainID: 998, Deployment: "offline", Generation: 4, Pools: []pools.Pool{pool}, Status: StateStatus{
		Observed: HeadObservation{Number: 10, Hash: hash}, Applied: StateAnchor{Number: 10, Hash: hash}, Verified: true,
	}}
	w := quotes.AlgebraFeeWitness{ChainID: 998, Deployment: "offline", Generation: 4, Block: hash, Pool: common.HexToAddress(pool.Address),
		Operator: common.HexToAddress("0x0123"), Verified: true, Unlocked: true, LastInitialized: true, Timestamp: 1, LastTimestamp: 1, TickSpacing: 60}
	q, err := snapshot.BoundedOfflineAlgebraQuote(pool.Address, w)
	if err != nil || snapshot.Status.ExecutableReady() {
		t.Fatal(err)
	}
	_, err = q.QuoteDetailed(context.Background(), quotes.LocalRequest{TokenIn: pool.Token0, TokenOut: pool.Token1, AmountIn: big.NewInt(100)})
	if !errors.Is(err, quotes.ErrLocalIncomplete) {
		t.Fatalf("missing bitmap row did not block traversal: %v", err)
	}
	snapshot.Status.Observed.Hash = fixtureHash(11)
	if _, err := snapshot.BoundedOfflineAlgebraQuote(pool.Address, w); !errors.Is(err, quotes.ErrLocalIncomplete) {
		t.Fatalf("competing head: %v", err)
	}
}
