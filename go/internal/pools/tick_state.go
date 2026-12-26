package pools

import (
	"encoding/binary"
	"fmt"
	"math/big"
	"math/bits"
	"sort"

	"github.com/ethereum/go-ethereum/common"
)

const (
	MinStateTick      = -887272
	MaxStateTick      = 887272
	MaxStateTickWords = 128
	MaxStateTicks     = 4096
)

type InitializedTick struct {
	Index          int
	LiquidityGross *big.Int
	LiquidityNet   *big.Int
}

// TickState carries pinned bitmap words and the initialized tick records they
// commit to. Consecutive words covering the venue domain are required for
// executable readiness. An explicitly present zero word proves emptiness.
// Words outside the consecutive interval are unknown.
type TickState struct {
	Hash      common.Hash
	Spacing   int
	FirstWord int
	Words     []common.Hash
	Ticks     []InitializedTick
}

func (s *TickState) clone() *TickState {
	if s == nil {
		return nil
	}
	out := *s
	out.Words = append([]common.Hash(nil), s.Words...)
	out.Ticks = make([]InitializedTick, len(s.Ticks))
	for i, tick := range s.Ticks {
		out.Ticks[i] = tick
		if tick.LiquidityGross != nil {
			out.Ticks[i].LiquidityGross = new(big.Int).Set(tick.LiquidityGross)
		}
		if tick.LiquidityNet != nil {
			out.Ticks[i].LiquidityNet = new(big.Int).Set(tick.LiquidityNet)
		}
	}
	return &out
}

// Coverage validates bitmap and tick consistency, then distinguishes valid
// partial evidence from an entire supported tick domain.
func (s *TickState) Coverage() (bool, error) {
	if s == nil {
		return false, nil
	}
	if s.Hash == (common.Hash{}) || s.Spacing <= 0 || s.Spacing > 16384 || s.FirstWord < -3500 || s.FirstWord > 3500 ||
		len(s.Words) == 0 || len(s.Words) > MaxStateTickWords || len(s.Ticks) > MaxStateTicks {
		return false, fmt.Errorf("invalid tick state scope")
	}
	index := 0
	for wordID, raw := range s.Words {
		for bit := BitmapBit(raw, 0, false); bit >= 0; {
			at := ((s.FirstWord+wordID)*256 + bit) * s.Spacing
			if index >= len(s.Ticks) || at < MinStateTick || at > MaxStateTick {
				return false, fmt.Errorf("tick bitmap has an uncovered bit")
			}
			tick := s.Ticks[index]
			if tick.Index != at || tick.LiquidityGross == nil || tick.LiquidityGross.Sign() <= 0 || tick.LiquidityGross.BitLen() > 128 ||
				tick.LiquidityNet == nil || tick.LiquidityNet.Cmp(new(big.Int).Neg(tick.LiquidityGross)) < 0 ||
				tick.LiquidityNet.Cmp(tick.LiquidityGross) > 0 || !validInt128(tick.LiquidityNet) {
				return false, fmt.Errorf("invalid initialized tick")
			}
			index++
			if bit == 255 {
				break
			}
			bit = BitmapBit(raw, bit+1, false)
		}
	}
	if index != len(s.Ticks) {
		return false, fmt.Errorf("tick absent from bitmap")
	}
	return s.CompleteDomain(), nil
}

// BitmapBit finds the next set bit, including the starting bit. Word bytes
// follow the EVM big-endian uint256 encoding and bits are numbered from its LSB.
func BitmapBit(word common.Hash, start int, left bool) int {
	if start < 0 || start > 255 {
		return -1
	}
	limb, offset := start/64, uint(start%64)
	direction := 1
	if left {
		direction = -1
	}
	for i := limb; i >= 0 && i < 4; i += direction {
		value := binary.BigEndian.Uint64(word[(3-i)*8:])
		if i == limb {
			if left {
				value &= ^uint64(0) >> (63 - offset)
			} else {
				value &= ^uint64(0) << offset
			}
		}
		if value != 0 {
			if left {
				return i*64 + 63 - bits.LeadingZeros64(value)
			}
			return i*64 + bits.TrailingZeros64(value)
		}
	}
	return -1
}

// CheckIntervalLiquidity starts from independently verified active liquidity.
// The loaded interval must give valid liquidity on either side of every tick.
// Its endpoints can have nonzero liquidity from positions outside the witness.
func (s *TickState) CheckIntervalLiquidity(current int32, active *big.Int) error {
	split := sort.Search(len(s.Ticks), func(i int) bool { return s.Ticks[i].Index > int(current) })
	var value big.Int
	value.Set(active)
	for i := split - 1; i >= 0; i-- {
		value.Sub(&value, s.Ticks[i].LiquidityNet)
		if value.Sign() < 0 || value.BitLen() > 128 {
			return fmt.Errorf("invalid liquidity below current tick")
		}
	}
	value.Set(active)
	for _, tick := range s.Ticks[split:] {
		value.Add(&value, tick.LiquidityNet)
		if value.Sign() < 0 || value.BitLen() > 128 {
			return fmt.Errorf("invalid liquidity above current tick")
		}
	}
	return nil
}

// CompleteDomain is for evidence already validated by Coverage.
func (s *TickState) CompleteDomain() bool {
	if s == nil || s.Spacing <= 0 {
		return false
	}
	first := (MinStateTick / s.Spacing) >> 8
	last := (MaxStateTick / s.Spacing) >> 8
	return s.FirstWord <= first && s.FirstWord+len(s.Words)-1 >= last
}

// CheckLiquidity reconciles already validated complete tick coverage with the
// independently read current tick and active liquidity.
func (s *TickState) CheckLiquidity(current int32, active *big.Int) error {
	var total, atCurrent big.Int
	for _, tick := range s.Ticks {
		total.Add(&total, tick.LiquidityNet)
		if total.Sign() < 0 || total.BitLen() > 128 {
			return fmt.Errorf("invalid cumulative tick liquidity")
		}
		if tick.Index <= int(current) {
			atCurrent.Set(&total)
		}
	}
	if total.Sign() != 0 || atCurrent.Cmp(active) != 0 {
		return fmt.Errorf("tick liquidity does not reconcile with pool state")
	}
	return nil
}

func validInt128(n *big.Int) bool {
	if n.Sign() >= 0 {
		return n.BitLen() < 128
	}
	min := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 127))
	return n.Cmp(min) >= 0
}

// TickAt looks up an initialized tick in the snapshot without searching a
// live endpoint.
func (s *TickState) TickAt(index int) (InitializedTick, bool) {
	if s == nil {
		return InitializedTick{}, false
	}
	i := sort.Search(len(s.Ticks), func(i int) bool { return s.Ticks[i].Index >= index })
	if i == len(s.Ticks) || s.Ticks[i].Index != index {
		return InitializedTick{}, false
	}
	tick := s.Ticks[i]
	tick.LiquidityGross = new(big.Int).Set(tick.LiquidityGross)
	tick.LiquidityNet = new(big.Int).Set(tick.LiquidityNet)
	return tick, true
}

// LiquidityNetAt writes an owned copy into caller-provided scratch space.
func (s *TickState) LiquidityNetAt(index int, dst *big.Int) bool {
	i := sort.Search(len(s.Ticks), func(i int) bool { return s.Ticks[i].Index >= index })
	if i == len(s.Ticks) || s.Ticks[i].Index != index {
		return false
	}
	dst.Set(s.Ticks[i].LiquidityNet)
	return true
}
