package dex

import "math/big"

const MinV3Tick, MaxV3Tick = -887272, 887272

var tickFactors = func() []*big.Int {
	encoded := []string{
		"fffcb933bd6fad37aa2d162d1a594001", "fff97272373d413259a46990580e213a",
		"fff2e50f5f656932ef12357cf3c7fdcc", "ffe5caca7e10e4e61c3624eaa0941cd0",
		"ffcb9843d60f6159c9db58835c926644", "ff973b41fa98c081472e6896dfb254c0",
		"ff2ea16466c96a3843ec78b326b52861", "fe5dee046a99a2a811c461f1969c3053",
		"fcbe86c7900a88aedcffc83b479aa3a4", "f987a7253ac413176f2b074cf7815e54",
		"f3392b0822b70005940c7a398e4b70f3", "e7159475a2c29b7443b29c7fa6e889d9",
		"d097f3bdfd2022b8845ad8f792aa5825", "a9f746462d870fdf8a65dc1f90e061e5",
		"70d869a156d2a1b890bb3df62baf32f7", "31be135f97d08fd981231505542fcfa6",
		"9aa508b5b7a84e1c677de54f3e99bc9", "5d6af8dedb81196699c329225ee604",
		"2216e584f5fa1ea926041bedfe98", "48a170391f7dc42444e8fa2",
	}
	factors := make([]*big.Int, len(encoded))
	for i, value := range encoded {
		factors[i], _ = new(big.Int).SetString(value, 16)
	}
	return factors
}()

var maxUint256 = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 256), big.NewInt(1))
var q128 = new(big.Int).Lsh(big.NewInt(1), 128)

func SqrtRatioAtTick(tick int) (*big.Int, error) {
	if tick < MinV3Tick || tick > MaxV3Tick {
		return nil, ErrIntegerRange
	}
	var ratio, product big.Int
	out := new(big.Int)
	sqrtRatioAtTick(out, &ratio, &product, tick)
	return out, nil
}

func sqrtRatioAtTick(out, ratio, product *big.Int, tick int) {
	absolute := tick
	if absolute < 0 {
		absolute = -absolute
	}
	ratio.Set(q128)
	for bit, factor := range tickFactors {
		if absolute&(1<<bit) != 0 {
			product.Mul(ratio, factor)
			ratio.Rsh(product, 128)
		}
	}
	if tick > 0 {
		ratio.Quo(maxUint256, ratio)
	}
	out.Rsh(ratio, 32)
	if ratio.TrailingZeroBits() < 32 {
		out.Add(out, big.NewInt(1))
	}
}

func TickAtSqrtRatio(price *big.Int) (int, error) {
	return TickAtSqrtRatioBetween(price, MinV3Tick, MaxV3Tick)
}

// TickAtSqrtRatioBetween uses a checked tick bracket from the swap step.
func TickAtSqrtRatioBetween(price *big.Int, lo, hi int) (int, error) {
	if price == nil || lo < MinV3Tick || hi > MaxV3Tick || lo >= hi {
		return 0, ErrIntegerRange
	}
	var result, ratio, product big.Int
	sqrtRatioAtTick(&result, &ratio, &product, lo)
	if price.Cmp(&result) < 0 {
		return 0, ErrIntegerRange
	}
	sqrtRatioAtTick(&result, &ratio, &product, hi)
	if price.Cmp(&result) >= 0 {
		return 0, ErrIntegerRange
	}
	for hi-lo > 1 {
		mid := lo + (hi-lo)/2
		sqrtRatioAtTick(&result, &ratio, &product, mid)
		if result.Cmp(price) <= 0 {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo, nil
}

// nextInputPrice follows the V3 token0 overflow fallback and token1
// truncation. The result is a checked uint160.
func nextInputPrice(price, liquidity, amount *big.Int, zeroForOne bool) (*big.Int, error) {
	if liquidity.Sign() == 0 {
		return nil, ErrIntegerRange
	}
	if amount.Sign() == 0 {
		return new(big.Int).Set(price), nil
	}
	numerator := new(big.Int).Lsh(new(big.Int).Set(liquidity), 96)
	if zeroForOne {
		product := new(big.Int).Mul(amount, price)
		denominator := new(big.Int).Add(product, numerator)
		if denominator.BitLen() <= 256 {
			return MulDiv(numerator, price, denominator, true)
		}
		denominator.Quo(numerator, price).Add(denominator, amount)
		return DivRoundingUp(numerator, denominator)
	}
	change := new(big.Int).Lsh(new(big.Int).Set(amount), 96)
	change.Quo(change, liquidity).Add(change, price)
	if !unsigned(change, 160) {
		return nil, ErrIntegerRange
	}
	return change, nil
}

type V3Step struct {
	Price, Input, Output, Fee *big.Int
}

func ComputeV3Step(price, target, liquidity, remaining *big.Int, fee uint32) (V3Step, error) {
	if fee >= 1_000_000 || !unsigned(remaining, 255) || !unsigned(price, 160) || !unsigned(target, 160) {
		return V3Step{}, ErrIntegerRange
	}
	zeroForOne := price.Cmp(target) >= 0
	return computeExactInputStep(price, target, liquidity, remaining, fee, zeroForOne, false)
}

// ComputeAlgebraV19Step implements the exact-input branch of Directional
// Fees PriceMovementMath. The token delta and input price primitives have the
// same staged rounding as V3 in the verified valid-price domain.
func ComputeAlgebraV19Step(price, target, liquidity, remaining *big.Int, fee uint16, zeroForOne bool) (V3Step, error) {
	if !unsigned(remaining, 255) || !unsigned(price, 160) || !unsigned(target, 160) ||
		zeroForOne && target.Cmp(price) > 0 || !zeroForOne && target.Cmp(price) < 0 {
		return V3Step{}, ErrIntegerRange
	}
	return computeExactInputStep(price, target, liquidity, remaining, uint32(fee), zeroForOne, true)
}

func computeExactInputStep(price, target, liquidity, remaining *big.Int, fee uint32, zeroForOne, algebra bool) (V3Step, error) {
	feeComplement := big.NewInt(int64(1_000_000 - fee))
	net, err := MulDiv(remaining, feeComplement, big.NewInt(1_000_000), false)
	if err != nil {
		return V3Step{}, err
	}
	input, err := AmountDelta(price, target, liquidity, zeroForOne, true)
	if err != nil {
		return V3Step{}, err
	}
	next := new(big.Int).Set(target)
	reached := net.Cmp(input) >= 0
	if !reached {
		next, err = nextInputPrice(price, liquidity, net, zeroForOne)
		if err != nil {
			return V3Step{}, err
		}
		if algebra && next.Cmp(target) == 0 {
			reached = true
		} else {
			input, err = AmountDelta(price, next, liquidity, zeroForOne, true)
			if err != nil {
				return V3Step{}, err
			}
		}
	}
	output, err := AmountDelta(price, next, liquidity, !zeroForOne, false)
	if err != nil {
		return V3Step{}, err
	}
	var charged *big.Int
	if reached {
		charged, err = MulDiv(input, big.NewInt(int64(fee)), feeComplement, true)
		if err != nil {
			return V3Step{}, err
		}
	} else {
		charged = new(big.Int).Sub(remaining, input)
	}
	return V3Step{next, input, output, charged}, nil
}
