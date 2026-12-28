package quotes

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
)

var (
	ErrLocalIncomplete  = errors.New("incomplete canonical local quote state")
	ErrLocalUnsupported = errors.New("unqualified protocol math version")
)

// LocalState binds a pool to the canonical snapshot and the protocol reference
// identity. Generation is the caller's snapshot generation, not a dirty ticket.
type LocalState struct {
	ChainID         int64
	Deployment      string
	Block           common.Hash
	Generation      uint64
	ProtocolVersion string
	ReferenceHash   common.Hash
	Verified        bool
	Pool            pools.Pool
}

type LocalRequest struct {
	TokenIn    string
	TokenOut   string
	AmountIn   *big.Int
	PriceLimit *big.Int
}

type LocalResult struct {
	InputConsumed  *big.Int
	AmountOut      *big.Int
	FeeAmount      *big.Int
	FinalPrice     *big.Int
	FinalTick      int32
	FinalLiquidity *big.Int
	TickCrossings  uint64
}

// Local has no RPC dependency. Until a protocol reference is qualified it
// explicitly rejects requests. Unsupported requests never populate a cache.
type Local struct {
	pool       pools.Pool
	algebra    bool
	reverseFee uint16
	mu         sync.RWMutex
	cache      map[localKey]LocalResult
}

type localKey struct {
	zeroForOne    bool
	amount, limit [32]byte
}

const UniswapV3CoreV100 = "uniswap-v3-core@1.0.0"

// UniswapV3ReferenceHash identifies the npm source archive used by the
// differential harness. It does not attest a deployed pool.
func UniswapV3ReferenceHash() common.Hash {
	return common.HexToHash("0xb74cf691f3713a6d6add72d861b5678c7bf2609ad8a0f53730e544e8e92d9928")
}

// NewOfflineV3 constructs a fixture quoter for a caller-supplied reference.
// The instance owns the entire state. Recreate it for each snapshot identity.
func NewOfflineV3(state LocalState) (*Local, error) {
	return newOfflineV3(state, false)
}

// NewBoundedOfflineV3 admits verified interval evidence for offline quoting.
// Each swap step still requires the bitmap word it reads.
func NewBoundedOfflineV3(state LocalState) (*Local, error) {
	return newOfflineV3(state, true)
}

func newOfflineV3(state LocalState, bounded bool) (*Local, error) {
	p := state.Pool
	if state.ProtocolVersion != UniswapV3CoreV100 || p.ProtocolVersion() != UniswapV3CoreV100 || state.ReferenceHash != UniswapV3ReferenceHash() {
		return nil, ErrLocalUnsupported
	}
	return newOfflinePool(state, bounded)
}

func newOfflinePool(state LocalState, bounded bool) (*Local, error) {
	p := state.Pool
	if !common.IsHexAddress(p.Address) || !common.IsHexAddress(p.Token0) || !common.IsHexAddress(p.Token1) ||
		common.HexToAddress(p.Address) == (common.Address{}) || common.HexToAddress(p.Token0) == (common.Address{}) ||
		common.HexToAddress(p.Token1) == (common.Address{}) || strings.EqualFold(p.Token0, p.Token1) || p.Fee >= 1_000_000 {
		return nil, ErrLocalIncomplete
	}
	if state.ChainID <= 0 || state.Deployment == "" || state.Block == (common.Hash{}) || state.Generation == 0 ||
		!state.Verified || p.ChainID != state.ChainID || p.VerifiedHash != state.Block || p.FreshnessBlock() == 0 ||
		p.CurrentTick == nil || p.Liquidity == nil || p.Liquidity.Sign() < 0 || p.Liquidity.BitLen() > 128 ||
		p.SqrtPriceX96 == nil || p.TickState == nil {
		return nil, ErrLocalIncomplete
	}
	if p.TickState.Hash != state.Block {
		return nil, ErrLocalIncomplete
	}
	complete, err := p.TickState.Coverage()
	if err != nil || !complete && !bounded {
		return nil, ErrLocalIncomplete
	}
	if complete {
		err = p.TickState.CheckLiquidity(*p.CurrentTick, p.Liquidity)
	} else {
		err = p.TickState.CheckIntervalLiquidity(*p.CurrentTick, p.Liquidity)
	}
	if err != nil {
		return nil, ErrLocalIncomplete
	}
	implied, err := dex.TickAtSqrtRatio(p.SqrtPriceX96)
	if err != nil {
		return nil, ErrLocalIncomplete
	}
	if implied != int(*p.CurrentTick) {
		boundary, _ := dex.SqrtRatioAtTick(implied)
		if implied != int(*p.CurrentTick)+1 || implied%p.TickState.Spacing != 0 || p.SqrtPriceX96.Cmp(boundary) != 0 {
			return nil, ErrLocalIncomplete
		}
	}
	return &Local{pool: p.Clone(), cache: make(map[localKey]LocalResult)}, nil
}

var (
	minLocalPrice, _ = dex.SqrtRatioAtTick(dex.MinV3Tick)
	maxLocalPrice, _ = dex.SqrtRatioAtTick(dex.MaxV3Tick)
	minLocalLimit    = new(big.Int).Add(minLocalPrice, big.NewInt(1))
	maxLocalLimit    = new(big.Int).Sub(maxLocalPrice, big.NewInt(1))
)

func (q *Local) QuoteExactInput(ctx context.Context, req LocalRequest) (LocalResult, error) {
	if err := ctx.Err(); err != nil {
		return LocalResult{}, err
	}
	p := q.pool
	if p.TickState == nil {
		return LocalResult{}, ErrLocalIncomplete
	}
	if !p.Supports(req.TokenIn, req.TokenOut) || req.AmountIn == nil || req.AmountIn.Sign() <= 0 || req.AmountIn.BitLen() > 255 {
		return LocalResult{}, dex.ErrIntegerRange
	}
	zeroForOne := strings.EqualFold(req.TokenIn, p.Token0)
	limit := req.PriceLimit
	if limit == nil {
		limit = maxLocalLimit
		if zeroForOne {
			limit = minLocalLimit
		}
	}
	if limit.Cmp(minLocalPrice) <= 0 || limit.Cmp(maxLocalPrice) >= 0 ||
		zeroForOne && limit.Cmp(p.SqrtPriceX96) >= 0 || !zeroForOne && limit.Cmp(p.SqrtPriceX96) <= 0 {
		return LocalResult{}, dex.ErrIntegerRange
	}
	key := localKey{zeroForOne: zeroForOne}
	req.AmountIn.FillBytes(key.amount[:])
	limit.FillBytes(key.limit[:])
	q.mu.RLock()
	cached, ok := q.cache[key]
	q.mu.RUnlock()
	if ok {
		return cached.clone(), nil
	}
	if q.algebra && !zeroForOne {
		p.Fee = uint32(q.reverseFee)
	}
	result, err := quoteConcentrated(ctx, p, req.AmountIn, limit, zeroForOne, q.algebra)
	if err != nil {
		return LocalResult{}, err
	}
	owned := result.clone()
	q.mu.Lock()
	if len(q.cache) == 256 {
		clear(q.cache)
	}
	q.cache[key] = owned
	q.mu.Unlock()
	return result, nil
}

func (r LocalResult) clone() LocalResult {
	values := new([5]big.Int)
	r.InputConsumed = values[0].Set(r.InputConsumed)
	r.AmountOut = values[1].Set(r.AmountOut)
	r.FeeAmount = values[2].Set(r.FeeAmount)
	r.FinalPrice = values[3].Set(r.FinalPrice)
	r.FinalLiquidity = values[4].Set(r.FinalLiquidity)
	return r
}

func nextV3Tick(s *pools.TickState, tick int, left bool) (int, bool, error) {
	compressed := tick / s.Spacing
	if tick < 0 && tick%s.Spacing != 0 {
		compressed--
	}
	if !left {
		compressed++
	}
	word, bit := compressed>>8, compressed&255
	index := word - s.FirstWord
	if index < 0 || index >= len(s.Words) {
		// The valid extreme can fall in the unused part of the adjacent word.
		if left && compressed < dex.MinV3Tick/s.Spacing {
			return dex.MinV3Tick, false, nil
		}
		if !left && compressed > dex.MaxV3Tick/s.Spacing {
			return dex.MaxV3Tick, false, nil
		}
		return 0, false, ErrLocalIncomplete
	}
	if found := pools.BitmapBit(s.Words[index], bit, left); found >= 0 {
		return (word*256 + found) * s.Spacing, true, nil
	}
	if left {
		return max(dex.MinV3Tick, word*256*s.Spacing), false, nil
	}
	return min(dex.MaxV3Tick, (word*256+255)*s.Spacing), false, nil
}

func quoteV3(ctx context.Context, p pools.Pool, amount, limit *big.Int, left bool) (LocalResult, error) {
	return quoteConcentrated(ctx, p, amount, limit, left, false)
}

func quoteConcentrated(ctx context.Context, p pools.Pool, amount, limit *big.Int, left, algebra bool) (LocalResult, error) {
	remaining := new(big.Int).Set(amount)
	var delta big.Int
	r := LocalResult{InputConsumed: new(big.Int), AmountOut: new(big.Int), FeeAmount: new(big.Int),
		FinalPrice: new(big.Int).Set(p.SqrtPriceX96), FinalTick: *p.CurrentTick, FinalLiquidity: new(big.Int).Set(p.Liquidity)}
	for steps := 0; remaining.Sign() > 0 && r.FinalPrice.Cmp(limit) != 0; steps++ {
		if err := ctx.Err(); err != nil {
			return LocalResult{}, err
		}
		if steps > len(p.TickState.Ticks)+len(p.TickState.Words)+2 {
			return LocalResult{}, ErrLocalIncomplete
		}
		next, initialized, err := nextV3Tick(p.TickState, int(r.FinalTick), left)
		if err != nil {
			return LocalResult{}, err
		}
		boundary, _ := dex.SqrtRatioAtTick(next)
		target := boundary
		if left && target.Cmp(limit) < 0 || !left && target.Cmp(limit) > 0 {
			target = limit
		}
		var step dex.V3Step
		if algebra {
			step, err = dex.ComputeAlgebraV19Step(r.FinalPrice, target, r.FinalLiquidity, remaining, uint16(p.Fee), left)
		} else {
			step, err = dex.ComputeV3Step(r.FinalPrice, target, r.FinalLiquidity, remaining, p.Fee)
		}
		if err != nil {
			return LocalResult{}, err
		}
		remaining.Sub(remaining, step.Input).Sub(remaining, step.Fee)
		r.AmountOut.Add(r.AmountOut, step.Output)
		r.FeeAmount.Add(r.FeeAmount, step.Fee)
		if remaining.Sign() < 0 || r.AmountOut.BitLen() > 255 {
			return LocalResult{}, dex.ErrIntegerRange
		}
		if step.Price.Cmp(boundary) == 0 {
			if initialized {
				if !p.TickState.LiquidityNetAt(next, &delta) {
					return LocalResult{}, ErrLocalIncomplete
				}
				if left {
					delta.Neg(&delta)
					// Solidity 0.7 wraps unary minus at int128 minimum.
					if delta.BitLen() == 128 {
						delta.Neg(&delta)
					}
				}
				r.FinalLiquidity, err = dex.AddLiquidity(r.FinalLiquidity, &delta)
				if err != nil {
					return LocalResult{}, err
				}
				r.TickCrossings++
			}
			r.FinalTick = int32(next)
			if left {
				r.FinalTick--
			}
		} else if step.Price.Cmp(r.FinalPrice) != 0 {
			lo, hi := int(r.FinalTick), next
			if left {
				lo, hi = next, int(r.FinalTick)+1
			}
			tick, err := dex.TickAtSqrtRatioBetween(step.Price, lo, hi)
			if err != nil {
				return LocalResult{}, err
			}
			r.FinalTick = int32(tick)
		}
		r.FinalPrice = step.Price
	}
	r.InputConsumed.Sub(amount, remaining)
	return r, nil
}
