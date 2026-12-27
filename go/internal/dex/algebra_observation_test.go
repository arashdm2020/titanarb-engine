package dex

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

func observationInitial(t uint32, tick int32) AlgebraRing {
	r, err := NewAlgebraObservation(t, tick)
	if err != nil {
		panic(err)
	}
	return r
}

func observationWord(x *big.Int) []byte {
	return algMod(x, 256).FillBytes(make([]byte, 32))
}
func observationDigest(previous []byte, r AlgebraObservationResult) []byte {
	p := r.End
	encoded := append([]byte{}, previous...)
	for _, x := range []*big.Int{algInt(int64(r.Ring.Index)), algInt(1),
		new(big.Int).SetUint64(uint64(p.Timestamp)), algInt(p.TickCumulative), p.SecondsPerLiquidity,
		p.Volatility, algInt(int64(p.AverageTick)), p.Volume, r.VolatilityAverage, r.VolumeAverage} {
		encoded = append(encoded, observationWord(x)...)
	}
	return crypto.Keccak256(encoded)
}

func TestAlgebraObservationBoundaries(t *testing.T) {
	r := observationInitial(^uint32(0)-5, -10)
	v, err := AlgebraReplayObservation(r, 4, 20, big.NewInt(0), big.NewInt(7))
	if err != nil || v.Ring.Index != 1 || v.End.Timestamp != 4 || v.Duration != 10 || v.End.Volume.Uint64() != 7 {
		t.Fatalf("wrap: %+v %v", v, err)
	}
	if r.Points[0].Volume.Sign() != 0 {
		t.Fatal("input mutated")
	}
	v.End.Volume.SetInt64(99)
	if v.Ring.Points[1].Volume.Uint64() != 7 {
		t.Fatal("result aliases ring")
	}
	if _, err = AlgebraReplayObservation(AlgebraRing{}, 0, 0, big.NewInt(1), big.NewInt(0)); err == nil {
		t.Fatal("missing history")
	}
	r.NextInitialized = true
	if _, err = AlgebraReplayObservation(r, 1, 0, big.NewInt(1), big.NewInt(0)); err == nil {
		t.Fatal("missing oldest slots")
	}
}

// Solidity generates only expected digests. All Go writes are reconstructed
// from initial state and the original tick/liquidity/volume inputs.
func TestAlgebraV19ObservationReference(t *testing.T) {
	hexPath := os.Getenv("TITANARB_P063_OBSERVATION_HEX")
	if hexPath == "" {
		t.Skip("set TITANARB_P063_OBSERVATION_HEX to the independent Solidity runtime")
	}
	const cases = 2000
	const width = 4 + 32*(2+8*4)
	dir := t.TempDir()
	input, output := filepath.Join(dir, "input.bin"), filepath.Join(dir, "output.bin")
	f, err := os.Create(input)
	if err != nil {
		t.Fatal(err)
	}
	selector := crypto.Keccak256([]byte("run(uint32,int24,uint32[8],int24[8],uint128[8],uint128[8])"))[:4]
	type scenario struct {
		time     uint32
		tick     int32
		times    [8]uint32
		ticks    [8]int32
		liq, vol [8]*big.Int
	}
	list := make([]scenario, cases)
	rng := rand.New(rand.NewSource(60631))
	for i := range list {
		s := &list[i]
		s.time = uint32(rng.Uint64())
		if i%4 == 0 {
			s.time = ^uint32(0) - uint32(rng.Intn(100000))
		}
		s.tick = int32(rng.Intn(1774545) - 887272)
		tm := s.time
		for j := 0; j < 8; j++ {
			steps := []uint32{0, 1, 2, 86399, 86400, 86401, 3600, uint32(rng.Intn(200000))}
			tm += steps[rng.Intn(len(steps))]
			s.times[j] = tm
			s.ticks[j] = int32(rng.Intn(1774545) - 887272)
			s.liq[j] = new(big.Int).SetUint64(rng.Uint64())
			s.vol[j] = new(big.Int).SetUint64(rng.Uint64())
			if (i+j)%11 == 0 {
				s.liq[j].SetInt64(0)
			}
		}
		wire := append([]byte{}, selector...)
		wire = append(wire, observationWord(new(big.Int).SetUint64(uint64(s.time)))...)
		wire = append(wire, observationWord(algInt(int64(s.tick)))...)
		for _, x := range s.times {
			wire = append(wire, observationWord(new(big.Int).SetUint64(uint64(x)))...)
		}
		for _, x := range s.ticks {
			wire = append(wire, observationWord(algInt(int64(x)))...)
		}
		for _, x := range s.liq {
			wire = append(wire, observationWord(x)...)
		}
		for _, x := range s.vol {
			wire = append(wire, observationWord(x)...)
		}
		if len(wire) != width {
			t.Fatal("width")
		}
		if _, err = f.Write(wire); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join("..", "..", "..", "docs", "v2", "evidence", "P06.3", "observation-runner.cjs"), hexPath, input, output, algInt(width).String())
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("EVM %v %s", err, b)
	}
	raw, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw) != cases*129 {
		t.Fatal("response length")
	}
	for i, s := range list {
		r := observationInitial(s.time, s.tick)
		digest := make([]byte, 32)
		for j := 0; j < 8; j++ {
			result, err := AlgebraReplayObservation(r, s.times[j], s.ticks[j], s.liq[j], s.vol[j])
			if err != nil {
				t.Fatalf("case %d step %d: %v", i, j, err)
			}
			sparse := compareSparse(t, r, s.times[j], s.ticks[j], s.liq[j], s.vol[j], result)
			r = result.Ring
			digest = observationDigest(digest, sparse)
		}
		wire := raw[i*129 : (i+1)*129]
		if wire[0] != 0 || hex.EncodeToString(digest) != hex.EncodeToString(wire[1:33]) {
			t.Fatalf("case %d Go=%x EVM=%x", i, digest, wire[:33])
		}
	}
	t.Logf("seed 60631: %d independent sequences, %d observation writes/lookups", cases, cases*8)
}

func TestAlgebraV19ObservationIndexWrapReference(t *testing.T) {
	hexPath := os.Getenv("TITANARB_P063_OBSERVATION_HEX")
	if hexPath == "" {
		t.Skip("set TITANARB_P063_OBSERVATION_HEX to the independent Solidity runtime")
	}
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	if err := os.WriteFile(in, crypto.Keccak256([]byte("wrap()"))[:4], 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join("..", "..", "..", "docs", "v2", "evidence", "P06.3", "observation-runner.cjs"), hexPath, in, out, "4")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("EVM %v %s", err, b)
	}
	raw, err := os.ReadFile(out)
	if err != nil || len(raw) != 129 || raw[0] != 0 {
		t.Fatalf("invalid EVM reply: %v", err)
	}
	r := AlgebraRing{Index: 65535, First: 0, NextInitialized: true, Points: make([]AlgebraTimepoint, 65536)}
	for i := range r.Points {
		r.Points[i] = AlgebraTimepoint{true, uint32(i + 1), int64(i * 3), new(big.Int), new(big.Int), new(big.Int), 3}
	}
	result, err := AlgebraReplayObservation(r, 65537, 3, big.NewInt(7), big.NewInt(9))
	if err != nil || result.Ring.Index != 0 || result.Ring.First != 1 {
		t.Fatalf("wrap: %v", err)
	}
	sparse := compareSparse(t, r, 65537, 3, big.NewInt(7), big.NewInt(9), result)
	digest := observationDigest(make([]byte, 32), sparse)
	if hex.EncodeToString(digest) != hex.EncodeToString(raw[1:33]) {
		t.Fatalf("Go=%x EVM=%x", digest, raw[1:33])
	}
}

func BenchmarkAlgebraObservationReplay(b *testing.B) {
	for _, size := range []int{1, 64, 2048, 65536} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			r := AlgebraRing{Index: uint16(size - 1), NextInitialized: size == 65536, Points: make([]AlgebraTimepoint, size)}
			for i := range r.Points {
				r.Points[i] = AlgebraTimepoint{true, uint32(i + 1), int64(i * 3), new(big.Int), new(big.Int), new(big.Int), 3}
			}
			liq, vol := big.NewInt(1000000), big.NewInt(100)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, err := AlgebraReplayObservation(r, uint32(size+1), 4, liq, vol); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkAlgebraObservationConcurrent(b *testing.B) {
	r := AlgebraRing{Index: 63, Points: make([]AlgebraTimepoint, 64)}
	for i := range r.Points {
		r.Points[i] = AlgebraTimepoint{true, uint32(i + 1), int64(i * 3), new(big.Int), new(big.Int), new(big.Int), 3}
	}
	liq, vol := big.NewInt(1000000), big.NewInt(100)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := AlgebraReplayObservation(r, 65, 4, liq, vol); err != nil {
				b.Error(err)
			}
		}
	})
}

func BenchmarkAlgebraObservationRetention(b *testing.B) {
	for _, size := range []int{2048, 65536} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			r := AlgebraRing{Index: uint16(size - 1), NextInitialized: size == 65536, Points: make([]AlgebraTimepoint, size)}
			for i := range r.Points {
				r.Points[i] = AlgebraTimepoint{true, uint32(i + 1), int64(i * 3), new(big.Int), new(big.Int), new(big.Int), 3}
			}
			var total int64
			for i := 0; i < b.N; i++ {
				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				result, err := AlgebraReplayObservation(r, uint32(size+1), 4, big.NewInt(1000000), big.NewInt(100))
				if err != nil {
					b.Fatal(err)
				}
				runtime.GC()
				runtime.ReadMemStats(&after)
				total += int64(after.HeapAlloc) - int64(before.HeapAlloc)
				runtime.KeepAlive(result)
			}
			b.ReportMetric(float64(total)/float64(b.N), "retained_B/result")
		})
	}
}
