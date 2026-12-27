package dex

import (
	"errors"
	"math/big"
)

var ErrAlgebraObservation = errors.New("incomplete or inconsistent Algebra observation history")

// AlgebraTimepoint uses the storage widths of V1.9 DataStorage.Timepoint.
type AlgebraTimepoint struct {
	Initialized                             bool
	Timestamp                               uint32
	TickCumulative                          int64    // int56
	SecondsPerLiquidity, Volatility, Volume *big.Int // uint160, uint88, uint144
	AverageTick                             int32    // int24
}

// AlgebraRing is a canonical, contiguous storage witness, in chronological
// order from the oldest initialized slot through Index. NextInitialized is the
// independently read slot at Index+1, including its initialization bit.
type AlgebraRing struct {
	Index, First    uint16
	NextInitialized bool
	Points          []AlgebraTimepoint
}

type AlgebraObservationResult struct {
	Ring                             AlgebraRing
	Written                          bool
	Start, End                       AlgebraTimepoint
	Duration                         uint32
	VolatilityAverage, VolumeAverage *big.Int
}

// NewAlgebraObservation initializes an empty reference ring as DataStorage
// does. It is suitable for replay from a witnessed initialization event.
func NewAlgebraObservation(timestamp uint32, tick int32) (AlgebraRing, error) {
	if algSigned(int64(tick), 24) != int64(tick) {
		return AlgebraRing{}, ErrAlgebraObservation
	}
	return AlgebraRing{Points: []AlgebraTimepoint{{Initialized: true, Timestamp: timestamp,
		SecondsPerLiquidity: new(big.Int), Volatility: new(big.Int), Volume: new(big.Int), AverageTick: tick}}}, nil
}

func algMod(x *big.Int, bits uint) *big.Int {
	return new(big.Int).Mod(x, new(big.Int).Lsh(big.NewInt(1), bits))
}
func algSigned(x int64, bits uint) int64 {
	m := int64(1) << bits
	x &= m - 1
	if x >= m/2 {
		x -= m
	}
	return x
}
func algInt(x int64) *big.Int                    { return big.NewInt(x) }
func algDelta(a, b *big.Int, bits uint) *big.Int { return algMod(new(big.Int).Sub(a, b), bits) }
func algAdd(a, b *big.Int, bits uint) *big.Int   { return algMod(new(big.Int).Add(a, b), bits) }
func algLTE(a, b, now uint32) bool {
	if (a > now) == (b > now) {
		return a <= b
	}
	return a > now
}
func algPointValid(p AlgebraTimepoint) bool {
	return p.Initialized && algSigned(p.TickCumulative, 56) == p.TickCumulative &&
		algSigned(int64(p.AverageTick), 24) == int64(p.AverageTick) &&
		unsigned(p.SecondsPerLiquidity, 160) && unsigned(p.Volatility, 88) && unsigned(p.Volume, 144)
}
func algClone(p AlgebraTimepoint) AlgebraTimepoint {
	p.SecondsPerLiquidity = new(big.Int).Set(p.SecondsPerLiquidity)
	p.Volatility = new(big.Int).Set(p.Volatility)
	p.Volume = new(big.Int).Set(p.Volume)
	return p
}

// AlgebraReplayObservation performs DataStorage.write and getAverages from
// pre-write storage only. The caller must independently bind every slot and
// the pool inputs to the same canonical hash. No post-write values are inputs.
func AlgebraReplayObservation(r AlgebraRing, timestamp uint32, tick int32, liquidity, blockVolume *big.Int) (AlgebraObservationResult, error) {
	fail := func() (AlgebraObservationResult, error) { return AlgebraObservationResult{}, ErrAlgebraObservation }
	n := len(r.Points)
	if n == 0 || n > 65536 || !unsigned(liquidity, 128) || !unsigned(blockVolume, 128) ||
		algSigned(int64(tick), 24) != int64(tick) || uint16(uint32(r.First)+uint32(n-1)) != r.Index {
		return fail()
	}
	if r.NextInitialized {
		if n != 65536 || r.First != r.Index+1 {
			return fail()
		}
	} else if r.First != 0 || n != int(r.Index)+1 {
		return fail()
	}
	for i, p := range r.Points {
		if !algPointValid(p) {
			return fail()
		}
		if i > 0 {
			prev := r.Points[i-1].Timestamp
			if prev == p.Timestamp || !algLTE(prev, p.Timestamp, timestamp) {
				return fail()
			}
		}
	}
	last := r.Points[n-1]
	if !algLTE(last.Timestamp, timestamp, timestamp) {
		return fail()
	}
	// Copy the entire bounded witness so output never aliases caller-owned ints.
	points := make([]AlgebraTimepoint, n)
	for i, p := range r.Points {
		points[i] = algClone(p)
	}
	r.Points = points
	written := last.Timestamp != timestamp
	if written {
		old := points[0]
		avg := int64(tick)
		window := timestamp - 86400
		if algLTE(old.Timestamp, window, timestamp) {
			if algLTE(last.Timestamp, window, timestamp) {
				if n > 1 {
					prev := points[n-2]
					dt := last.Timestamp - prev.Timestamp
					if dt == 0 {
						return fail()
					}
					avg = algSigned(last.TickCumulative-prev.TickCumulative, 56) / int64(dt)
				}
			} else {
				start, err := algLookup(points, window)
				if err != nil {
					return fail()
				}
				dt := last.Timestamp - window
				if dt == 0 {
					return fail()
				}
				avg = algSigned(last.TickCumulative-start.TickCumulative, 56) / int64(dt)
			}
		} else if last.Timestamp != old.Timestamp {
			avg = algSigned(last.TickCumulative-old.TickCumulative, 56) / int64(last.Timestamp-old.Timestamp)
		}
		prevTick := int64(tick)
		if n > 1 {
			prev := points[n-2]
			prevTick = algSigned(last.TickCumulative-prev.TickCumulative, 56) / int64(last.Timestamp-prev.Timestamp)
			prevTick = algSigned(prevTick, 24)
		}
		avg = algSigned(avg, 24)
		dt := timestamp - last.Timestamp
		v := algVolatility(dt, prevTick, int64(tick), int64(last.AverageTick), avg)
		liq := new(big.Int).Set(liquidity)
		if liq.Sign() == 0 {
			liq.SetInt64(1)
		}
		spl := new(big.Int).Quo(new(big.Int).Lsh(new(big.Int).SetUint64(uint64(dt)), 128), liq)
		next := AlgebraTimepoint{true, timestamp,
			algSigned(last.TickCumulative+int64(tick)*int64(dt), 56),
			algAdd(last.SecondsPerLiquidity, spl, 160),
			algAdd(last.Volatility, v, 88), algAdd(last.Volume, blockVolume, 144), int32(avg)}
		if n == 65536 {
			copy(points, points[1:])
			points[n-1] = next
			r.First++
		} else {
			r.Points = append(points, next)
		}
		r.Index++
		r.NextInitialized = len(r.Points) == 65536
	}
	points = r.Points
	end := points[len(points)-1]
	old := points[0]
	duration := timestamp - old.Timestamp
	start := old
	if algLTE(old.Timestamp, timestamp-86400, timestamp) {
		var err error
		start, err = algLookup(points, timestamp-86400)
		if err != nil {
			return fail()
		}
		duration = 86400
	}
	vol := new(big.Int)
	if duration != 0 {
		vol.Quo(algDelta(end.Volatility, start.Volatility, 88), new(big.Int).SetUint64(uint64(duration)))
	}
	volume := new(big.Int).Rsh(algDelta(end.Volume, start.Volume, 144), 57)
	return AlgebraObservationResult{r, written, algClone(start), algClone(end), duration, vol, volume}, nil
}

// algLookup interpolates exactly as getSingleTimepoint for a target within
// stored history. Its caller supplies chronological, validated points.
func algLookup(points []AlgebraTimepoint, target uint32) (AlgebraTimepoint, error) {
	now := points[len(points)-1].Timestamp
	if !algLTE(points[0].Timestamp, target, now) || !algLTE(target, now, now) {
		return AlgebraTimepoint{}, ErrAlgebraObservation
	}
	lo, hi := 0, len(points)-1
	for lo < hi {
		m := (lo + hi) / 2
		if algLTE(points[m].Timestamp, target, now) {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if points[lo].Timestamp == target {
		return algClone(points[lo]), nil
	}
	if lo == 0 {
		return AlgebraTimepoint{}, ErrAlgebraObservation
	}
	a, b := points[lo-1], points[lo]
	if a.Timestamp == target {
		return algClone(a), nil
	}
	return algInterpolate(a, b, target)
}

func algInterpolate(a, b AlgebraTimepoint, target uint32) (AlgebraTimepoint, error) {
	dt, offset := b.Timestamp-a.Timestamp, target-a.Timestamp
	if dt == 0 || offset >= dt {
		return AlgebraTimepoint{}, ErrAlgebraObservation
	}
	p := algClone(a)
	p.TickCumulative = algSigned(a.TickCumulative+(algSigned(b.TickCumulative-a.TickCumulative, 56)/int64(dt))*int64(offset), 56)
	spl := algDelta(b.SecondsPerLiquidity, a.SecondsPerLiquidity, 160)
	spl.Mul(spl, new(big.Int).SetUint64(uint64(offset))).Quo(spl, new(big.Int).SetUint64(uint64(dt)))
	p.SecondsPerLiquidity = algAdd(a.SecondsPerLiquidity, spl, 160)
	for _, x := range []struct {
		dst, end, start *big.Int
		bits            uint
	}{
		{p.Volatility, b.Volatility, a.Volatility, 88}, {p.Volume, b.Volume, a.Volume, 144},
	} {
		d := algDelta(x.end, x.start, x.bits)
		d.Quo(d, new(big.Int).SetUint64(uint64(dt))).Mul(d, new(big.Int).SetUint64(uint64(offset)))
		x.dst.Set(algAdd(x.start, d, x.bits))
	}
	return p, nil
}

func algVolatility(dt uint32, t0, t1, a0, a1 int64) *big.Int {
	// Solidity signed division truncates toward zero.
	d := new(big.Int).SetUint64(uint64(dt))
	k := algInt((t1 - t0) - (a1 - a0))
	b := new(big.Int).Mul(algInt(t0-a0), d)
	d1 := new(big.Int).Add(d, algInt(1))
	sq := new(big.Int).Mul(d, d1)
	sq.Mul(sq, new(big.Int).Add(new(big.Int).Lsh(new(big.Int).Set(d), 1), algInt(1)))
	num := new(big.Int).Mul(new(big.Int).Mul(k, k), sq)
	term := new(big.Int).Mul(b, k)
	term.Mul(term, new(big.Int).Mul(d, d1)).Mul(term, algInt(6))
	num.Add(num, term)
	term.Mul(b, b).Mul(term, d).Mul(term, algInt(6))
	num.Add(num, term)
	den := new(big.Int).Mul(d, d)
	den.Mul(den, algInt(6))
	return algMod(num.Quo(num, den), 88)
}
