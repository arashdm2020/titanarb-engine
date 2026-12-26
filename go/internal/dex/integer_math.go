package dex

import (
	"errors"
	"math/big"
)

var ErrIntegerRange = errors.New("AMM integer range or division error")

func unsigned(value *big.Int, width int) bool {
	return value != nil && value.Sign() >= 0 && value.BitLen() <= width
}

// MulDiv permits a 512-bit intermediate and checks the uint256 result.
// Inputs and results are independently owned.
func MulDiv(a, b, denominator *big.Int, roundUp bool) (*big.Int, error) {
	if !unsigned(a, 256) || !unsigned(b, 256) || !unsigned(denominator, 256) || denominator.Sign() == 0 {
		return nil, ErrIntegerRange
	}
	product := new(big.Int).Mul(a, b)
	result, remainder := new(big.Int), new(big.Int)
	result.QuoRem(product, denominator, remainder)
	if roundUp && remainder.Sign() != 0 {
		result.Add(result, big.NewInt(1))
	}
	if !unsigned(result, 256) {
		return nil, ErrIntegerRange
	}
	return result, nil
}

func DivRoundingUp(numerator, denominator *big.Int) (*big.Int, error) {
	return MulDiv(numerator, big.NewInt(1), denominator, true)
}

// AddLiquidity applies an int128 delta to uint128 active liquidity.
func AddLiquidity(liquidity, delta *big.Int) (*big.Int, error) {
	min := new(big.Int).Neg(new(big.Int).Lsh(big.NewInt(1), 127))
	max := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 127), big.NewInt(1))
	if !unsigned(liquidity, 128) || delta == nil || delta.Cmp(min) < 0 || delta.Cmp(max) > 0 {
		return nil, ErrIntegerRange
	}
	result := new(big.Int).Add(liquidity, delta)
	if !unsigned(result, 128) {
		return nil, ErrIntegerRange
	}
	return result, nil
}

// AmountDelta returns the unsigned token delta between two Q64.96 prices.
// Token0 uses the staged division required for its rounding semantics.
func AmountDelta(priceA, priceB, liquidity *big.Int, token0, roundUp bool) (*big.Int, error) {
	if !unsigned(priceA, 160) || !unsigned(priceB, 160) || priceA.Sign() == 0 || priceB.Sign() == 0 || !unsigned(liquidity, 128) {
		return nil, ErrIntegerRange
	}
	a, b := priceA, priceB
	if a.Cmp(b) > 0 {
		a, b = b, a
	}
	difference := new(big.Int).Sub(b, a)
	if !token0 {
		return MulDiv(liquidity, difference, new(big.Int).Lsh(big.NewInt(1), 96), roundUp)
	}
	numerator := new(big.Int).Lsh(new(big.Int).Set(liquidity), 96)
	intermediate, err := MulDiv(numerator, difference, b, roundUp)
	if err != nil {
		return nil, err
	}
	return MulDiv(intermediate, big.NewInt(1), a, roundUp)
}
