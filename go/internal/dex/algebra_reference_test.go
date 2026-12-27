package dex

import (
	"math/big"
	"math/rand"
	"os"
	"strconv"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

func TestAlgebraV19SolidityReference(t *testing.T) {
	path := os.Getenv("TITANARB_P062_REFERENCE_HEX")
	if path == "" {
		t.Skip("set TITANARB_P062_REFERENCE_HEX to the compiled Algebra harness")
	}
	n := 1_000_000
	if raw := os.Getenv("TITANARB_P062_CASES"); raw != "" {
		var err error
		n, err = strconv.Atoi(raw)
		if err != nil || n < 1 {
			t.Fatal("invalid case count")
		}
	}
	reverts := runSolidityReference(t, path, 196, func(visit referenceVisitor) { walkAlgebraReference(n, visit) })
	t.Logf("seed 60621: %d swap steps, %d matched reverts, 4096 adaptive fee cases", n, reverts)
}

func walkAlgebraReference(n int, visit referenceVisitor) {
	stepSelector := crypto.Keccak256([]byte("step(bool,uint160,uint160,uint128,int256,uint16)"))[:4]
	feeSelector := crypto.Keccak256([]byte("fee(uint88,uint256,uint256)"))[:4]
	rand := rand.New(rand.NewSource(60621))
	prices := make([]*big.Int, 2055)
	for i := range prices {
		prices[i], _ = SqrtRatioAtTick(rand.Intn(MaxV3Tick-MinV3Tick+1) + MinV3Tick)
	}
	for i, tick := range []int{MinV3Tick, MinV3Tick + 1, -1, 0, 1, MaxV3Tick - 1, MaxV3Tick} {
		prices[i], _ = SqrtRatioAtTick(tick)
	}
	for i := 0; i < n; i++ {
		price, target := prices[rand.Intn(len(prices))], prices[rand.Intn(len(prices))]
		left := price.Cmp(target) >= 0
		if i%211 == 0 && price.Cmp(target) != 0 {
			left = !left
		}
		liquidity, amount := new(big.Int).SetUint64(rand.Uint64()), new(big.Int).SetUint64(rand.Uint64())
		if i%13 == 0 {
			amount.Lsh(amount, uint(i%192))
		}
		if i%17 == 0 {
			liquidity.Lsh(liquidity, uint(i%65))
		}
		if i%19 == 0 {
			liquidity.SetInt64(0)
		}
		if i%23 == 0 {
			amount.SetInt64(1)
		}
		if i%29 == 0 {
			amount.SetInt64(0)
		}
		fee := uint16(rand.Uint32())
		direction := big.NewInt(0)
		if left {
			direction.SetInt64(1)
		}
		input := make([]byte, 196)
		copy(input, stepSelector)
		for j, num := range []*big.Int{direction, price, target, liquidity, amount, big.NewInt(int64(fee))} {
			num.FillBytes(input[4+j*32 : 36+j*32])
		}
		visit(i, input, func() ([]*big.Int, error) {
			step, err := ComputeAlgebraV19Step(price, target, liquidity, amount, fee, left)
			return []*big.Int{step.Price, step.Input, step.Output, step.Fee}, err
		})
	}
	for i := 0; i < 4096; i++ {
		c := AlgebraV19FeeConfig{Alpha1: uint16(rand.Intn(20000)), Alpha2: uint16(rand.Intn(20000)), BaseFee: uint16(rand.Intn(25000)),
			Beta1: rand.Uint32() % 500, Beta2: rand.Uint32() % 500, Gamma1: uint16(rand.Intn(200)), Gamma2: uint16(rand.Intn(200)),
			VolumeBeta: rand.Uint32() % 500, VolumeGamma: uint16(rand.Intn(200))}
		volatility := big.NewInt(rand.Int63n(15000))
		volume := big.NewInt(rand.Int63n(1500))
		if i%19 == 0 {
			volatility.Lsh(volatility, 60)
		}
		if i%23 == 0 {
			volume.Lsh(volume, 200)
		}
		input := make([]byte, 196)
		copy(input, feeSelector)
		packed := new(big.Int)
		for j, x := range []uint64{uint64(c.Alpha1), uint64(c.Alpha2), uint64(c.Beta1), uint64(c.Beta2), uint64(c.Gamma1), uint64(c.Gamma2), uint64(c.VolumeBeta), uint64(c.VolumeGamma), uint64(c.BaseFee)} {
			shifts := [...]uint{0, 16, 32, 64, 96, 112, 128, 160, 176}
			packed.Or(packed, new(big.Int).Lsh(new(big.Int).SetUint64(x), shifts[j]))
		}
		for j, num := range []*big.Int{volatility, volume, packed} {
			num.FillBytes(input[4+j*32 : 36+j*32])
		}
		visit(n+i, input, func() ([]*big.Int, error) {
			got, err := AlgebraV19Fee(volatility, volume, c)
			return []*big.Int{big.NewInt(int64(got))}, err
		})
	}
}
