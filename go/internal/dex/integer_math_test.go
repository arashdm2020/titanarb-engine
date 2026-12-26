package dex

import (
	"math/big"
	"testing"
)

func TestIntegerMathBoundaries(t *testing.T) {
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
	if n, err := MulDiv(max, max, max, false); err != nil || n.Cmp(max) != 0 {
		t.Fatal(n, err)
	}
	if _, err := MulDiv(max, max, big.NewInt(1), false); err == nil {
		t.Fatal("overflow accepted")
	}
	if _, err := MulDiv(big.NewInt(1), big.NewInt(1), big.NewInt(0), false); err == nil {
		t.Fatal("zero divisor")
	}
	for _, up := range []bool{false, true} {
		want := int64(2)
		if up {
			want = 3
		}
		if n, err := MulDiv(big.NewInt(5), big.NewInt(1), big.NewInt(2), up); err != nil || n.Int64() != want {
			t.Fatal(n, err)
		}
	}
	if _, err := AddLiquidity(big.NewInt(0), big.NewInt(-1)); err == nil {
		t.Fatal("underflow accepted")
	}
	if n, err := AddLiquidity(big.NewInt(10), big.NewInt(-10)); err != nil || n.Sign() != 0 {
		t.Fatal(n, err)
	}
	q := new(big.Int).Lsh(big.NewInt(1), 96)
	twoQ := new(big.Int).Lsh(new(big.Int).Set(q), 1)
	for _, token0 := range []bool{false, true} {
		want := int64(10)
		if token0 {
			want = 5
		}
		for _, up := range []bool{false, true} {
			n, err := AmountDelta(q, twoQ, big.NewInt(10), token0, up)
			if err != nil || n.Int64() != want {
				t.Fatal(n, err)
			}
		}
	}
	if q.BitLen() != 97 {
		t.Fatal("mutated input")
	}
}
