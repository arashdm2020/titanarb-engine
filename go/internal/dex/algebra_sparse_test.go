package dex

import (
	"errors"
	"math/big"
	"reflect"
	"testing"
	"unsafe"

	"github.com/ethereum/go-ethereum/common"
)

func sparseFixture(r AlgebraRing, timestamp uint32, tick int32, liquidity, volume *big.Int) AlgebraSparseInput {
	a := AlgebraSparseAnchor{ChainID: 42161, Deployment: "fixture", Block: common.Hash{1},
		Generation: 1, Pool: common.Address{1}, Operator: common.Address{2},
		PoolRuntime: common.Hash{2}, OperatorRuntime: common.Hash{3}, Timestamp: timestamp, Tick: tick, Index: r.Index}
	liquidity.FillBytes(a.Liquidity[:])
	in := AlgebraSparseInput{Anchor: a, Evidence: common.Hash{4}, Slots: make(map[uint16]AlgebraTimepoint)}
	volume.FillBytes(in.VolumeInBlock[:])
	in.ConfigZto = AlgebraV19FeeConfig{Gamma1: 1, Gamma2: 1, VolumeGamma: 1, BaseFee: 100}
	in.ConfigOtz = AlgebraV19FeeConfig{Gamma1: 1, Gamma2: 1, VolumeGamma: 1, BaseFee: 200}
	return in
}

func gatherSparse(in AlgebraSparseInput, r AlgebraRing) (AlgebraSparseStats, error) {
	for i := 0; i <= AlgebraSparseMaxSlots; i++ {
		stats, err := PlanAlgebraSparse(in)
		var need AlgebraSparseNeedSlot
		if !errors.As(err, &need) {
			return stats, err
		}
		offset := int(need.Index - r.First)
		if offset < len(r.Points) {
			in.Slots[need.Index] = r.Points[offset]
		} else if !r.NextInitialized && need.Index == r.Index+1 {
			in.Slots[need.Index] = AlgebraTimepoint{}
		} else {
			return stats, ErrAlgebraObservation
		}
	}
	return AlgebraSparseStats{}, ErrAlgebraObservation
}

func compareSparse(t *testing.T, r AlgebraRing, timestamp uint32, tick int32, liquidity, volume *big.Int, want AlgebraObservationResult) AlgebraObservationResult {
	t.Helper()
	in := sparseFixture(r, timestamp, tick, liquidity, volume)
	stats, err := gatherSparse(in, r)
	if err != nil {
		t.Fatalf("first %d index %d slots %d timestamp %d: %v", r.First, r.Index, stats.Slots, timestamp, err)
	}
	got, _, err := replayAlgebraSparse(in)
	if err != nil || got.Ring.Index != want.Ring.Index || got.Ring.First != want.Ring.First ||
		got.Written != want.Written || got.Duration != want.Duration ||
		!reflect.DeepEqual(got.Start, want.Start) || !reflect.DeepEqual(got.End, want.End) ||
		got.VolatilityAverage.Cmp(want.VolatilityAverage) != 0 || got.VolumeAverage.Cmp(want.VolumeAverage) != 0 {
		want.Ring.Points = nil
		t.Fatalf("sparse mismatch: %+v, want %+v (%v)", got, want, err)
	}
	return got.AlgebraObservationResult
}

func TestAlgebraSparseLargeAndBoundaries(t *testing.T) {
	for _, size := range []int{1, 2, 63, 4096, 65535, 65536} {
		for _, age := range []uint32{0, 1, 86399, 86400, 86401, 200000} {
			r := largeSparseRing(size)
			if size == 65536 && age%2 == 1 {
				r.First, r.Index = 30000, 29999
			}
			now := r.Points[size-1].Timestamp + age
			liq, vol := big.NewInt(7), big.NewInt(7)
			want, err := AlgebraReplayObservation(r, now, 5, liq, vol)
			if err != nil {
				t.Fatal(err)
			}
			compareSparse(t, r, now, 5, liq, vol, want)
		}
	}
}

func largeSparseRing(size int) AlgebraRing {
	r := AlgebraRing{Index: uint16(size - 1), NextInitialized: size == 65536, Points: make([]AlgebraTimepoint, size)}
	for i := range r.Points {
		cumulative := func(bits uint) *big.Int { return algMod(big.NewInt(int64(i)*3-1000), bits) }
		r.Points[i] = AlgebraTimepoint{true, uint32(i)*3 - 100000, algSigned((1<<55)-1000+int64(i)*3, 56),
			cumulative(160), cumulative(88), cumulative(144), 3}
	}
	return r
}

func TestAlgebraSparseRejectsUnboundEvidence(t *testing.T) {
	r := largeSparseRing(4096)
	in := sparseFixture(r, r.Points[4095].Timestamp+7, 3, big.NewInt(7), big.NewInt(7))
	accept := func(AlgebraSparseInput) error { return nil } // trusted fixture evidence only
	if _, _, err := PrepareAlgebraSparse(in, accept); err == nil {
		t.Fatal("missing slots")
	}
	if _, err := gatherSparse(in, r); err != nil {
		t.Fatal(err)
	}
	if _, _, err := PrepareAlgebraSparse(in, nil); err == nil {
		t.Fatal("missing verifier")
	}
	if _, _, err := PrepareAlgebraSparse(in, func(AlgebraSparseInput) error { return ErrAlgebraObservation }); err == nil {
		t.Fatal("unverified ordering or context")
	}
	w, _, err := PrepareAlgebraSparse(in, accept)
	if err != nil {
		t.Fatal(err)
	}
	last := r.Points[4095].Timestamp
	z, o, i, err := w.Fees(in.Anchor, last, 0, 0)
	if err != nil || z != 100 || o != 200 || i != 4096 {
		t.Fatalf("fees %d %d %d: %v", z, o, i, err)
	}
	for _, change := range []func(*AlgebraSparseAnchor){
		func(a *AlgebraSparseAnchor) { a.Block[0]++ }, func(a *AlgebraSparseAnchor) { a.Generation++ },
		func(a *AlgebraSparseAnchor) { a.Pool[0]++ }, func(a *AlgebraSparseAnchor) { a.Operator[0]++ },
		func(a *AlgebraSparseAnchor) { a.Deployment += "2" }, func(a *AlgebraSparseAnchor) { a.PoolRuntime[0]++ },
	} {
		a := in.Anchor
		change(&a)
		if _, _, _, err := w.Fees(a, last, 0, 0); err == nil {
			t.Fatal("identity reused")
		}
	}
	lastPoint := in.Slots[in.Anchor.Index]
	original := lastPoint
	lastPoint.Volatility = new(big.Int).Lsh(big.NewInt(1), 88)
	in.Slots[in.Anchor.Index] = lastPoint
	if _, _, err := PrepareAlgebraSparse(in, accept); err == nil {
		t.Fatal("corrupt width accepted")
	}
	in.Slots[in.Anchor.Index] = original
	// Force a searched midpoint outside the attested oldest/latest interval.
	now := r.Points[4095].Timestamp
	brackets := sparseFixture(r, now, 3, big.NewInt(7), big.NewInt(7))
	// Space out fixture points so the window requires a lookup.
	for i := range r.Points {
		r.Points[i].Timestamp = uint32(i) * 100
	}
	brackets.Anchor.Timestamp = r.Points[4095].Timestamp
	if _, err := gatherSparse(brackets, r); err != nil {
		t.Fatal(err)
	}
	mid := brackets.Slots[2047]
	mid.Timestamp = brackets.Anchor.Timestamp + 1
	brackets.Slots[2047] = mid
	if _, _, err := PrepareAlgebraSparse(brackets, accept); err == nil {
		t.Fatal("invalid lookup bracket accepted")
	}
	for i := 0; i <= AlgebraSparseMaxSlots; i++ {
		in.Slots[uint16(i)] = AlgebraTimepoint{}
	}
	if _, _, err := PrepareAlgebraSparse(in, accept); err == nil {
		t.Fatal("oversized witness accepted")
	}
}

func BenchmarkAlgebraSparseComparison(b *testing.B) {
	r := largeSparseRing(65536)
	now := r.Points[len(r.Points)-1].Timestamp + 1
	liq, vol := big.NewInt(7), big.NewInt(7)
	in := sparseFixture(r, now, 5, liq, vol)
	stats, err := gatherSparse(in, r)
	if err != nil {
		b.Fatal(err)
	}
	verifyFixture := func(AlgebraSparseInput) error { return nil }
	b.Run("full", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := AlgebraReplayObservation(r, now, 5, liq, vol); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("plan", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			cold := in
			cold.Slots = make(map[uint16]AlgebraTimepoint)
			if _, err := gatherSparse(cold, r); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(stats.Slots), "slots")
		b.ReportMetric(float64(stats.Iterations), "iterations")
	})
	b.Run("prepare", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, _, err := PrepareAlgebraSparse(in, verifyFixture); err != nil {
				b.Fatal(err)
			}
		}
	})
	w, _, err := PrepareAlgebraSparse(in, verifyFixture)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("reuse", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, _, _, err := w.Fees(in.Anchor, r.Points[len(r.Points)-1].Timestamp, 0, 0); err != nil {
				b.Fatal(err)
			}
		}
		b.ReportMetric(float64(int(unsafe.Sizeof(*w))+len(in.Anchor.Deployment)), "witness-B")
	})
}
