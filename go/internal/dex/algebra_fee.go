package dex

import "math/big"

// AlgebraV19FeeConfig is the Directional Fees AdaptiveFee configuration.
type AlgebraV19FeeConfig struct {
	Alpha1, Alpha2       uint16
	Beta1, Beta2         uint32
	Gamma1, Gamma2       uint16
	VolumeBeta           uint32
	VolumeGamma, BaseFee uint16
}

// AlgebraV19Fee uses the uint88 window volatility and the post-shift
// uint256 volume average from DataStorageOperator.getFees.
func AlgebraV19Fee(volatility, volume *big.Int, c AlgebraV19FeeConfig) (uint16, error) {
	if !unsigned(volatility, 88) || !unsigned(volume, 256) ||
		uint32(c.Alpha1)+uint32(c.Alpha2)+uint32(c.BaseFee) > 65535 {
		return 0, ErrIntegerRange
	}
	scaled := new(big.Int).Quo(volatility, big.NewInt(15))
	sum := algebraSigmoid(scaled, c.Gamma1, c.Alpha1, c.Beta1) + algebraSigmoid(scaled, c.Gamma2, c.Alpha2, c.Beta2)
	return c.BaseFee + algebraSigmoid(volume, c.VolumeGamma, sum, c.VolumeBeta), nil
}

func algebraSigmoid(value *big.Int, gamma, alpha uint16, beta uint32) uint16 {
	shift := big.NewInt(int64(beta))
	distance := new(big.Int).Sub(value, shift)
	positive := distance.Sign() > 0
	distance.Abs(distance)
	if distance.Cmp(big.NewInt(int64(gamma)*6)) >= 0 {
		if positive {
			return alpha
		}
		return 0
	}
	g := big.NewInt(int64(gamma))
	g8 := new(big.Int).Exp(g, big.NewInt(8), nil)
	powerG, powerX := new(big.Int).Set(g8), big.NewInt(1)
	sum := new(big.Int).Set(g8)
	var term big.Int
	for _, divisor := range [...]int64{1, 2, 6, 24, 120, 720, 5040, 40320} {
		powerG.Quo(powerG, g)
		powerX.Mul(powerX, distance)
		term.Mul(powerX, powerG).Quo(&term, big.NewInt(divisor))
		sum.Add(sum, &term)
	}
	base := g8
	if positive {
		base = sum
	}
	term.Mul(base, big.NewInt(int64(alpha)))
	sum.Add(sum, g8)
	return uint16(term.Quo(&term, sum).Uint64())
}
