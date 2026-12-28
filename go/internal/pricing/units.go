package pricing

import (
	"fmt"
	"math/big"
	"regexp"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

type Asset struct {
	ChainID  int64
	Address  common.Address
	Decimals uint8
}

// RawAmount holds unsigned uint256 units of a single asset. A zero address
// identifies native wei on its chain.
type RawAmount struct {
	asset Asset
	units *big.Int
}

func NewRawAmount(asset Asset, units *big.Int) (RawAmount, error) {
	if asset.ChainID <= 0 || asset.Decimals > 77 || (asset.Address == (common.Address{}) && asset.Decimals != 18) ||
		units == nil || units.Sign() < 0 || units.BitLen() > 256 {
		return RawAmount{}, fmt.Errorf("invalid raw amount or asset")
	}
	return RawAmount{asset: asset, units: new(big.Int).Set(units)}, nil
}

func (a RawAmount) Units() *big.Int { return new(big.Int).Set(a.units) }

type Rate struct {
	Asset     Asset
	USDBound  *big.Rat
	UpdatedAt time.Time
	Source    string `json:",omitempty"`
}

func (r Rate) Valid(now time.Time, maxAge time.Duration) bool {
	return r.USDBound != nil && r.USDBound.Sign() > 0 && !r.UpdatedAt.IsZero() &&
		maxAge > 0 && !r.UpdatedAt.After(now) && now.Sub(r.UpdatedAt) <= maxAge
}

func ConvertCost(a RawAmount, from, to Rate, now time.Time, maxAge time.Duration) (RawAmount, error) {
	if a.units == nil || a.asset != from.Asset || from.Asset.ChainID != to.Asset.ChainID ||
		!from.Valid(now, maxAge) || !to.Valid(now, maxAge) {
		return RawAmount{}, fmt.Errorf("unknown, stale or mismatched asset price")
	}
	usd := new(big.Rat).Mul(new(big.Rat).SetFrac(a.units, scale(a.asset.Decimals)), from.USDBound)
	return usdToRaw(usd, to)
}

type USDMicros int64

var decimalUSD = regexp.MustCompile(`^(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]{1,2})?$`)

func ParseUSDFloor(raw string) (USDMicros, error) {
	if len(raw) <= 64 && decimalUSD.MatchString(raw) {
		usd, ok := new(big.Rat).SetString(raw)
		if ok && usd.Sign() > 0 && usd.Cmp(big.NewRat(1_000_000, 1)) <= 0 {
			// A policy entered below a full micro-dollar is rounded up.
			return USDMicros(ceil(usd.Mul(usd, big.NewRat(1_000_000, 1))).Int64()), nil
		}
	}
	return 0, fmt.Errorf("USD floor must be positive and at most 1000000")
}

func (floor USDMicros) Raw(rate Rate, now time.Time, maxAge time.Duration) (RawAmount, error) {
	if floor <= 0 || !rate.Valid(now, maxAge) {
		return RawAmount{}, fmt.Errorf("unknown USD floor or stale funding price")
	}
	return usdToRaw(big.NewRat(int64(floor), 1_000_000), rate)
}

func usdToRaw(usd *big.Rat, rate Rate) (RawAmount, error) {
	raw := new(big.Rat).Quo(usd, rate.USDBound)
	raw.Mul(raw, new(big.Rat).SetInt(scale(rate.Asset.Decimals)))
	return NewRawAmount(rate.Asset, ceil(raw))
}

func scale(decimals uint8) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)
}

func ceil(value *big.Rat) *big.Int {
	units, rem := new(big.Int), new(big.Int)
	units.QuoRem(value.Num(), value.Denom(), rem)
	if rem.Sign() > 0 {
		units.Add(units, big.NewInt(1))
	}
	return units
}

// ValueUSDMicros values a signed delta at the supplied USD rate and rounds
// down, including for losses.
func ValueUSDMicros(delta *big.Int, rate Rate, now time.Time, maxAge time.Duration) (*big.Int, error) {
	if delta == nil || !rate.Valid(now, maxAge) {
		return nil, fmt.Errorf("unknown delta or funding price")
	}
	usd := new(big.Rat).Mul(new(big.Rat).SetFrac(delta, scale(rate.Asset.Decimals)), rate.USDBound)
	usd.Mul(usd, big.NewRat(1_000_000, 1))
	return new(big.Int).Div(usd.Num(), usd.Denom()), nil
}

func FundingPremium(amount, bps *big.Int) (*big.Int, error) {
	if amount == nil || amount.Sign() <= 0 || amount.BitLen() > 256 || bps == nil ||
		bps.Sign() < 0 || bps.Cmp(big.NewInt(10_000)) > 0 {
		return nil, fmt.Errorf("invalid funding amount or premium")
	}
	return ceil(new(big.Rat).SetFrac(new(big.Int).Mul(amount, bps), big.NewInt(10_000))), nil
}

// Terms binds a normalized policy to a single funding asset and fee cap.
type Terms struct {
	Floor, Cost RawAmount
	Version     time.Time
}

func NewTerms(floor, cost RawAmount, version time.Time) (Terms, error) {
	if floor.units == nil || cost.units == nil || floor.asset != cost.asset ||
		floor.units.Sign() <= 0 || cost.units.Sign() <= 0 || version.IsZero() {
		return Terms{}, fmt.Errorf("invalid economic terms")
	}
	return Terms{Floor: floor, Cost: cost, Version: version}, nil
}

func (t Terms) ContractFloor() *big.Int {
	return new(big.Int).Add(t.Floor.units, t.Cost.units)
}

// Evaluate applies the same funding, total gas and policy arithmetic at each
// decision point. AmountOut already includes the venue's swap fees.
func (t Terms) Evaluate(in, out, premium *big.Int) (Result, error) {
	for _, amount := range []*big.Int{in, out, premium, t.ContractFloor()} {
		if _, err := NewRawAmount(t.Floor.asset, amount); err != nil {
			return Result{}, err
		}
	}
	if in.Sign() <= 0 {
		return Result{}, fmt.Errorf("loan principal must be positive")
	}
	return Evaluate(Inputs{AmountIn: in, AmountOut: out, AavePremium: premium, MinProfit: t.Floor.units, L2Fee: t.Cost.units}), nil
}
