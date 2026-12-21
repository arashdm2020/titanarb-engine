package pricing

import (
	"math/big"
	"testing"
	"testing/quick"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

func TestFundingAssetGoldens(t *testing.T) {
	now := time.Unix(1_000, 0)
	native := Rate{Asset: Asset{ChainID: 42161, Decimals: 18}, USDBound: big.NewRat(3_000, 1), UpdatedAt: now}
	wei, err := NewRawAmount(native.Asset, big.NewInt(166_666_666_666_667))
	if err != nil {
		t.Fatal(err)
	}
	floor, err := ParseUSDFloor("1.000000")
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name        string
		decimals    uint8
		price       *big.Rat
		cost, floor int64
	}{
		{"WETH", 18, big.NewRat(3000, 1), 166666666666667, 333333333333334},
		{"USDC", 6, big.NewRat(1, 1), 500001, 1000000},
		{"USDT depeg", 6, big.NewRat(4, 5), 625001, 1250000},
		{"ARB", 18, big.NewRat(1, 2), 1000000000000002000, 2000000000000000000},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantCost := big.NewInt(tt.cost)
			rate := Rate{Asset: Asset{ChainID: 42161, Address: common.HexToAddress("0x1000"), Decimals: tt.decimals},
				USDBound: tt.price, UpdatedAt: now}
			cost, err := ConvertCost(wei, native, rate, now, time.Minute)
			if err != nil || cost.Units().Cmp(wantCost) != 0 {
				t.Fatalf("cost = %+v, want %s, error %v", cost, wantCost, err)
			}
			rawFloor, err := floor.Raw(rate, now, time.Minute)
			if err != nil || rawFloor.Units().Cmp(big.NewInt(tt.floor)) != 0 {
				t.Fatalf("raw floor = %+v, error %v", rawFloor, err)
			}
			terms, err := NewTerms(rawFloor, cost, now)
			if err != nil {
				t.Fatal(err)
			}
			amount, premium := big.NewInt(100), big.NewInt(1)
			atFloor := new(big.Int).Add(terms.ContractFloor(), big.NewInt(101))
			for _, difference := range []int64{-1, 0, 1} {
				out := new(big.Int).Add(atFloor, big.NewInt(difference))
				got, err := terms.Evaluate(amount, out, premium)
				if err != nil || got.Profitable != (difference >= 0) || got.RequiredOutput.Cmp(atFloor) != 0 {
					t.Fatalf("at floor %+d: %+v, %v", difference, got, err)
				}
			}
			usd, err := ValueUSDMicros(rawFloor.Units(), rate, now, time.Minute)
			if err != nil || usd.Int64() != int64(floor) {
				t.Fatalf("normalized floor = %v, %v", usd, err)
			}
			loss, err := ValueUSDMicros(big.NewInt(-1), rate, now, time.Minute)
			if err != nil || loss.Int64() != -1 {
				t.Fatalf("negative one-unit USD rounding = %v, %v", loss, err)
			}
		})
	}
}

func TestCostConversionRoundsUpByLessThanOneRawUnit(t *testing.T) {
	now := time.Unix(1_000, 0)
	err := quick.Check(func(wei uint32, eth, token uint16, decimals bool) bool {
		from := Rate{Asset: Asset{ChainID: 42161, Decimals: 18}, USDBound: big.NewRat(int64(eth)+1, 1), UpdatedAt: now}
		to := Rate{Asset: Asset{ChainID: 42161, Address: common.HexToAddress("0x1000"), Decimals: 6},
			USDBound: big.NewRat(int64(token)+1, 1000), UpdatedAt: now}
		if decimals {
			to.Asset.Decimals = 18
		}
		amount, err := NewRawAmount(from.Asset, new(big.Int).SetUint64(uint64(wei)))
		if err != nil {
			return false
		}
		got, err := ConvertCost(amount, from, to, now, time.Minute)
		if err != nil {
			return false
		}
		denominator := int64(1)
		if !decimals {
			denominator = 1_000_000_000_000
		}
		exact := new(big.Rat).Mul(big.NewRat(int64(wei), denominator), big.NewRat((int64(eth)+1)*1000, int64(token)+1))
		delta := new(big.Rat).Sub(new(big.Rat).SetInt(got.Units()), exact)
		return delta.Sign() >= 0 && delta.Cmp(big.NewRat(1, 1)) < 0
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCostConversionRejectsUnknownRatesAndWrongIdentity(t *testing.T) {
	now := time.Unix(1_000, 0)
	from := Rate{Asset: Asset{ChainID: 42161, Decimals: 18}, USDBound: big.NewRat(1, 1), UpdatedAt: now}
	amount, err := NewRawAmount(from.Asset, big.NewInt(1))
	if err != nil {
		t.Fatal(err)
	}
	for _, to := range []Rate{
		{Asset: from.Asset, UpdatedAt: now},
		{Asset: from.Asset, USDBound: big.NewRat(0, 1), UpdatedAt: now},
		{Asset: from.Asset, USDBound: from.USDBound, UpdatedAt: now.Add(-time.Hour)},
		{Asset: from.Asset, USDBound: from.USDBound, UpdatedAt: now.Add(time.Second)},
		{Asset: Asset{ChainID: 1, Decimals: 18}, USDBound: from.USDBound, UpdatedAt: now},
	} {
		if _, err := ConvertCost(amount, from, to, now, time.Minute); err == nil {
			t.Errorf("accepted invalid rate %+v", to)
		}
	}
}
