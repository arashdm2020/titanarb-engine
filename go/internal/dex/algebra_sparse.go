package dex

import (
	"errors"
	"math/big"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

const (
	AlgebraSparseMaxSlots            = 69
	AlgebraSparseMaxLookupIterations = 32
)

// AlgebraSparseAnchor identifies a canonical block-end simulation context.
// Runtime hashes identify the pool and operator code verified by the caller.
type AlgebraSparseAnchor struct {
	ChainID                      int64
	Deployment                   string
	Block                        common.Hash
	Generation                   uint64
	Pool, Operator               common.Address
	PoolRuntime, OperatorRuntime common.Hash
	Timestamp                    uint32
	Tick                         int32
	Liquidity                    [16]byte
	Index                        uint16
}

type AlgebraSparseInput struct {
	Anchor AlgebraSparseAnchor
	// Evidence identifies the external provenance record for this exact input.
	Evidence             common.Hash
	Slots                map[uint16]AlgebraTimepoint
	VolumeInBlock        [16]byte
	ConfigZto, ConfigOtz AlgebraV19FeeConfig
}

// AlgebraSparseEvidenceVerifier is a trusted offline verification boundary.
// It must verify the exact input against canonical block-end state, including
// the runtime revision, slot values, both configurations and pool context.
// It must also establish contiguous initialization and strict chronological
// ordering over the whole occupied ring, with ages spanning less than 2^32
// seconds relative to the anchor. Sparse slot membership alone cannot do so.
type AlgebraSparseEvidenceVerifier func(AlgebraSparseInput) error

type AlgebraSparseWitness struct {
	anchor          AlgebraSparseAnchor
	lastTimestamp   uint32
	index, zto, otz uint16
	written         bool
}

func (w *AlgebraSparseWitness) Fees(anchor AlgebraSparseAnchor, lastTimestamp uint32, currentZto, currentOtz uint16) (uint16, uint16, uint16, error) {
	if w == nil || anchor != w.anchor || lastTimestamp != w.lastTimestamp {
		return 0, 0, 0, ErrAlgebraObservation
	}
	if !w.written {
		return currentZto, currentOtz, w.index, nil
	}
	return w.zto, w.otz, w.index, nil
}

// AlgebraSparseNeedSlot identifies the next deterministic acquisition step.
type AlgebraSparseNeedSlot struct{ Index uint16 }

func (AlgebraSparseNeedSlot) Error() string { return "missing required Algebra observation slot" }

type AlgebraSparseStats struct{ Slots, Iterations int }

// PlanAlgebraSparse identifies the next required slot or reports a complete
// transcript. Planning confers no authenticity and does not issue requests.
func PlanAlgebraSparse(input AlgebraSparseInput) (AlgebraSparseStats, error) {
	_, stats, err := replayAlgebraSparse(input)
	return stats, err
}

func PrepareAlgebraSparse(input AlgebraSparseInput, verify AlgebraSparseEvidenceVerifier) (*AlgebraSparseWitness, AlgebraSparseStats, error) {
	a := input.Anchor
	if verify == nil || a.ChainID <= 0 || len(a.Deployment) == 0 || len(a.Deployment) > 256 ||
		a.Block == (common.Hash{}) || a.PoolRuntime == (common.Hash{}) || a.OperatorRuntime == (common.Hash{}) ||
		input.Evidence == (common.Hash{}) || a.Pool == (common.Address{}) || a.Operator == (common.Address{}) {
		return nil, AlgebraSparseStats{}, ErrAlgebraObservation
	}
	result, stats, err := replayAlgebraSparse(input)
	if err != nil {
		return nil, stats, err
	}
	if err := verify(input); err != nil {
		return nil, stats, errors.Join(ErrAlgebraObservation, err)
	}
	a.Deployment = strings.Clone(a.Deployment)
	w := &AlgebraSparseWitness{anchor: a, lastTimestamp: result.lastTimestamp, index: result.Ring.Index, written: result.Written}
	if w.written {
		for _, c := range []AlgebraV19FeeConfig{input.ConfigZto, input.ConfigOtz} {
			if c.Gamma1 == 0 || c.Gamma2 == 0 || c.VolumeGamma == 0 {
				return nil, stats, ErrAlgebraObservation
			}
		}
		w.zto, err = AlgebraV19Fee(result.VolatilityAverage, result.VolumeAverage, input.ConfigZto)
		if err == nil {
			w.otz, err = AlgebraV19Fee(result.VolatilityAverage, result.VolumeAverage, input.ConfigOtz)
		}
		if err != nil {
			return nil, stats, err
		}
	}
	return w, stats, nil
}

type algebraSparseResult struct {
	AlgebraObservationResult
	lastTimestamp uint32
}

func replayAlgebraSparse(input AlgebraSparseInput) (algebraSparseResult, AlgebraSparseStats, error) {
	var out algebraSparseResult
	var stats AlgebraSparseStats
	a := input.Anchor
	if len(input.Slots) > AlgebraSparseMaxSlots || algSigned(int64(a.Tick), 24) != int64(a.Tick) {
		return out, stats, ErrAlgebraObservation
	}
	seen := make(map[uint16]AlgebraTimepoint, AlgebraSparseMaxSlots)
	read := func(index uint16) (AlgebraTimepoint, error) {
		if p, ok := seen[index]; ok {
			return p, nil
		}
		p, ok := input.Slots[index]
		if !ok {
			return p, AlgebraSparseNeedSlot{index}
		}
		if len(seen) == AlgebraSparseMaxSlots || (p.Initialized && !algPointValid(p)) {
			return p, ErrAlgebraObservation
		}
		seen[index] = p
		stats.Slots++
		return p, nil
	}
	run := func() error {
		last, err := read(a.Index)
		if err != nil {
			return err
		}
		next, err := read(a.Index + 1)
		if err != nil {
			return err
		}
		first := uint16(0)
		if next.Initialized {
			first = a.Index + 1
		} else if a.Index == 65535 {
			return ErrAlgebraObservation
		}
		old, err := read(first)
		if err != nil {
			return err
		}
		if !last.Initialized || !old.Initialized || !algLTE(old.Timestamp, last.Timestamp, a.Timestamp) ||
			(first != a.Index && old.Timestamp == last.Timestamp) {
			return ErrAlgebraObservation
		}
		out.lastTimestamp = last.Timestamp
		index, end := a.Index, last
		window := a.Timestamp - 86400
		// Follow the upstream midpoint and adjacent-slot search on valid,
		// contiguous initialized ranges. Reject impossible branches.
		lookup := func(first, last uint16, lower, upper AlgebraTimepoint, point func(uint16) (AlgebraTimepoint, error)) (AlgebraTimepoint, error) {
			if window == upper.Timestamp {
				return upper, nil
			}
			left, right := 0, int(last-first)
			for depth := 0; depth < 16 && left <= right; depth++ {
				stats.Iterations++
				mid := (left + right) / 2
				if mid == int(last-first) {
					return AlgebraTimepoint{}, ErrAlgebraObservation
				}
				before, err := point(first + uint16(mid))
				if err != nil {
					return before, err
				}
				if !before.Initialized || !algLTE(lower.Timestamp, before.Timestamp, a.Timestamp) ||
					!algLTE(before.Timestamp, upper.Timestamp, a.Timestamp) {
					return before, ErrAlgebraObservation
				}
				if !algLTE(before.Timestamp, window, a.Timestamp) {
					right = mid - 1
					continue
				}
				after, err := point(first + uint16(mid+1))
				if err != nil {
					return after, err
				}
				if !after.Initialized || before.Timestamp == after.Timestamp ||
					!algLTE(before.Timestamp, after.Timestamp, a.Timestamp) || !algLTE(after.Timestamp, upper.Timestamp, a.Timestamp) {
					return after, ErrAlgebraObservation
				}
				if window == before.Timestamp {
					return before, nil
				}
				if window == after.Timestamp {
					return after, nil
				}
				if algLTE(window, after.Timestamp, a.Timestamp) {
					return algInterpolate(before, after, window)
				}
				left = mid + 1
			}
			return AlgebraTimepoint{}, ErrAlgebraObservation
		}
		out.Written = last.Timestamp != a.Timestamp
		if out.Written {
			previousTick := int64(a.Tick)
			var lastIntervalTick int64 = previousTick
			if first != index {
				prev, err := read(index - 1)
				if err != nil {
					return err
				}
				if !prev.Initialized || prev.Timestamp == last.Timestamp ||
					!algLTE(old.Timestamp, prev.Timestamp, a.Timestamp) || !algLTE(prev.Timestamp, last.Timestamp, a.Timestamp) {
					return ErrAlgebraObservation
				}
				lastIntervalTick = algSigned(last.TickCumulative-prev.TickCumulative, 56) / int64(last.Timestamp-prev.Timestamp)
				previousTick = algSigned(lastIntervalTick, 24)
			}
			averageTick := int64(a.Tick)
			if algLTE(old.Timestamp, window, a.Timestamp) {
				averageTick = lastIntervalTick
				if !algLTE(last.Timestamp, window, a.Timestamp) {
					start, err := lookup(first, index, old, last, read)
					if err != nil {
						return err
					}
					averageTick = algSigned(last.TickCumulative-start.TickCumulative, 56) / int64(last.Timestamp-window)
				}
			} else if first != index {
				averageTick = algSigned(last.TickCumulative-old.TickCumulative, 56) / int64(last.Timestamp-old.Timestamp)
			}
			averageTick = algSigned(averageTick, 24)
			dt := a.Timestamp - last.Timestamp
			liquidity := new(big.Int).SetBytes(a.Liquidity[:])
			if liquidity.Sign() == 0 {
				liquidity.SetInt64(1)
			}
			spl := new(big.Int).Quo(new(big.Int).Lsh(new(big.Int).SetUint64(uint64(dt)), 128), liquidity)
			end = AlgebraTimepoint{true, a.Timestamp, algSigned(last.TickCumulative+int64(a.Tick)*int64(dt), 56),
				algAdd(last.SecondsPerLiquidity, spl, 160),
				algAdd(last.Volatility, algVolatility(dt, previousTick, int64(a.Tick), int64(last.AverageTick), averageTick), 88),
				algAdd(last.Volume, new(big.Int).SetBytes(input.VolumeInBlock[:]), 144), int32(averageTick)}
			index++
			if next.Initialized {
				first++
				old, err = read(first)
				if err != nil {
					return err
				}
				if !old.Initialized || old.Timestamp == next.Timestamp ||
					!algLTE(next.Timestamp, old.Timestamp, a.Timestamp) || !algLTE(old.Timestamp, last.Timestamp, a.Timestamp) {
					return ErrAlgebraObservation
				}
			}
		}
		start := old
		duration := a.Timestamp - old.Timestamp
		if algLTE(old.Timestamp, window, a.Timestamp) {
			start, err = lookup(first, index, old, end, func(i uint16) (AlgebraTimepoint, error) {
				if i == index {
					return end, nil
				}
				return read(i)
			})
			if err != nil {
				return err
			}
			duration = 86400
		}
		volatility, volume := new(big.Int), new(big.Int)
		if duration != 0 {
			volatility.Quo(algDelta(end.Volatility, start.Volatility, 88), new(big.Int).SetUint64(uint64(duration)))
			volume.Rsh(algDelta(end.Volume, start.Volume, 144), 57)
		}
		out.AlgebraObservationResult = AlgebraObservationResult{Ring: AlgebraRing{Index: index, First: first}, Written: out.Written,
			Start: algClone(start), End: algClone(end), Duration: duration, VolatilityAverage: volatility, VolumeAverage: volume}
		return nil
	}
	err := run()
	return out, stats, err
}
