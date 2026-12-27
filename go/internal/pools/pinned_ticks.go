package pools

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
)

// ReadPinnedV3Ticks acquires a bounded contiguous interval. A missing word is
// never interpreted as empty. A dense interval exceeding the budget is unknown.
func ReadPinnedV3Ticks(ctx context.Context, c PinnedCaller, chain int64, hash common.Hash, p Pool, radius, maxTicks int) (*TickState, error) {
	if p.DEX != UniswapV3 || p.CurrentTick == nil || hash == (common.Hash{}) ||
		radius < 0 || radius > 4 || maxTicks < 1 || maxTicks > MaxStateTicks {
		return nil, fmt.Errorf("invalid pinned tick request")
	}
	call := func(sig string, arg ...[]byte) ([][]byte, error) {
		raw, err := c.EthCallPinned(ctx, chain, hash, map[string]string{"to": p.Address, "data": dex.StaticCall(sig, arg...)})
		if err != nil {
			return nil, err
		}
		return dex.DecodeWords(raw)
	}
	words, err := call("tickSpacing()")
	if err != nil || len(words) != 1 {
		return nil, fmt.Errorf("tick spacing unavailable: %w", err)
	}
	spacing := dex.WordInt(words[0])
	if !spacing.IsInt64() || spacing.Sign() <= 0 || spacing.Int64() > 16384 {
		return nil, fmt.Errorf("invalid tick spacing")
	}
	step := int(spacing.Int64())
	tick := int(*p.CurrentTick)
	if tick < MinStateTick || tick > MaxStateTick {
		return nil, fmt.Errorf("invalid current tick")
	}
	compressed := tick / step
	if tick < 0 && tick%step != 0 {
		compressed--
	}
	center := compressed >> 8
	first := max((MinStateTick/step)>>8, center-radius)
	last := min((MaxStateTick/step)>>8, center+radius)
	out := &TickState{Hash: hash, Spacing: step, FirstWord: first}
	signed := func(v int) []byte {
		n := big.NewInt(int64(v))
		if v < 0 {
			n.Add(n, new(big.Int).Lsh(big.NewInt(1), 256))
		}
		return dex.UintWord(n)
	}
	for word := first; word <= last; word++ {
		raw, err := call("tickBitmap(int16)", signed(word))
		if err != nil {
			return nil, err
		}
		if len(raw) != 1 {
			return nil, fmt.Errorf("invalid tick bitmap response")
		}
		bitmap := common.BytesToHash(raw[0])
		out.Words = append(out.Words, bitmap)
		for bit := BitmapBit(bitmap, 0, false); bit >= 0; {
			if len(out.Ticks) >= maxTicks {
				return nil, nil
			}
			index := (word*256 + bit) * step
			if index < MinStateTick || index > MaxStateTick {
				return nil, fmt.Errorf("tick outside domain")
			}
			tickWords, err := call("ticks(int24)", signed(index))
			if err != nil {
				return nil, err
			}
			if len(tickWords) != 8 || dex.WordUint(tickWords[7]).Cmp(big.NewInt(1)) != 0 {
				return nil, fmt.Errorf("invalid initialized tick response")
			}
			out.Ticks = append(out.Ticks, InitializedTick{Index: index, LiquidityGross: dex.WordUint(tickWords[0]), LiquidityNet: dex.WordInt(tickWords[1])})
			if bit == 255 {
				break
			}
			bit = BitmapBit(bitmap, bit+1, false)
		}
	}
	if _, err := out.Coverage(); err != nil {
		return nil, err
	}
	if p.Liquidity == nil {
		return nil, fmt.Errorf("missing active liquidity")
	}
	if err := out.CheckIntervalLiquidity(*p.CurrentTick, p.Liquidity); err != nil {
		return nil, err
	}
	return out, nil
}
