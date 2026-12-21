package fees

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pricing"
)

type RouteFee struct {
	FeeEstimate
	GasLimit uint64
	FeeCap   *big.Int
	// Calibrated requires pinned-fork validation of the fee path and bounds.
	Calibrated bool
}

// EstimateRoute bounds total cost by the padded gas limit times the fee cap.
// Both gas estimates already include parent-chain data gas.
func (s *Service) EstimateRoute(ctx context.Context, from, to string, calldata []byte, estimated, multiplierBPS uint64, feeCap *big.Int) (RouteFee, error) {
	if !common.IsHexAddress(from) || common.HexToAddress(from) == (common.Address{}) ||
		!common.IsHexAddress(to) || common.HexToAddress(to) == (common.Address{}) || len(calldata) < 4 ||
		estimated == 0 || multiplierBPS < 10_000 || feeCap == nil || feeCap.Sign() <= 0 ||
		feeCap.BitLen() > 256 || s.safetyBPS > 10_000 {
		return RouteFee{}, fmt.Errorf("incomplete or invalid route fee inputs")
	}
	destination, err := dex.AddressWord(to)
	if err != nil {
		return RouteFee{}, err
	}
	nodeData := dex.DynamicBytesCall("gasEstimateComponents(address,bool,bytes)", [][]byte{destination, dex.BoolWord(false)}, calldata)
	raw, err := s.caller.EthCall(ctx, map[string]string{"from": from, "to": NodeInterface, "data": nodeData})
	if err != nil {
		return RouteFee{}, err
	}
	node, err := dex.DecodeWords(raw)
	if err != nil || len(node) != 4 {
		return RouteFee{}, fmt.Errorf("invalid gas component response")
	}
	gas, parent, base := dex.WordUint(node[0]), dex.WordUint(node[1]), dex.WordUint(node[2])
	if !gas.IsUint64() || gas.Sign() <= 0 || parent.Cmp(gas) > 0 || base.Sign() <= 0 || feeCap.Cmp(base) < 0 {
		return RouteFee{}, fmt.Errorf("inconsistent gas components or fee cap")
	}
	units := new(big.Int).SetUint64(max(estimated, gas.Uint64()))
	limit := roundBPS(units, multiplierBPS)
	cap := roundBPS(feeCap, 10_000+s.safetyBPS)
	total := new(big.Int).Mul(limit, cap)
	if !limit.IsUint64() || total.BitLen() > 256 {
		return RouteFee{}, fmt.Errorf("route fee cap overflow")
	}
	l1 := new(big.Int).Mul(parent, base)
	l2 := new(big.Int).Mul(new(big.Int).Sub(gas, parent), base)
	margin := new(big.Int).Sub(total, new(big.Int).Add(l1, l2))
	return RouteFee{FeeEstimate: FeeEstimate{L2Cost: l2, L1Cost: l1, TotalWei: total,
		SafetyMarginWei: margin, Timestamp: time.Now().UTC()}, GasLimit: limit.Uint64(), FeeCap: cap}, nil
}

func roundBPS(n *big.Int, bps uint64) *big.Int {
	result := new(big.Int).Mul(n, new(big.Int).SetUint64(bps))
	return result.Add(result, big.NewInt(9_999)).Quo(result, big.NewInt(10_000))
}

func (s *Service) ReadRate(ctx context.Context, asset pricing.Asset, feed string, now time.Time, maxAge time.Duration) (pricing.Rate, error) {
	if !common.IsHexAddress(feed) || common.HexToAddress(feed) == (common.Address{}) {
		return pricing.Rate{}, fmt.Errorf("USD feed is missing")
	}
	raw, err := s.caller.EthCall(ctx, map[string]string{"to": feed, "data": dex.StaticCall("decimals()")})
	if err != nil {
		return pricing.Rate{}, err
	}
	words, err := dex.DecodeWords(raw)
	if err != nil || len(words) != 1 || dex.WordUint(words[0]).Cmp(big.NewInt(77)) > 0 {
		return pricing.Rate{}, fmt.Errorf("invalid USD feed decimals")
	}
	denominator := new(big.Int).Exp(big.NewInt(10), dex.WordUint(words[0]), nil)
	raw, err = s.caller.EthCall(ctx, map[string]string{"to": feed, "data": dex.StaticCall("latestRoundData()")})
	if err != nil {
		return pricing.Rate{}, err
	}
	words, err = dex.DecodeWords(raw)
	if err != nil || len(words) != 5 {
		return pricing.Rate{}, fmt.Errorf("invalid USD feed round")
	}
	round, updated := dex.WordUint(words[0]), dex.WordUint(words[3])
	if round.Sign() <= 0 || !updated.IsInt64() || updated.Sign() <= 0 || dex.WordUint(words[4]).Cmp(round) < 0 {
		return pricing.Rate{}, fmt.Errorf("incomplete USD feed round")
	}
	rate := pricing.Rate{Asset: asset, USDBound: new(big.Rat).SetFrac(dex.WordInt(words[1]), denominator), UpdatedAt: time.Unix(updated.Int64(), 0)}
	if !rate.Valid(now, maxAge) {
		return pricing.Rate{}, fmt.Errorf("USD feed price missing, nonpositive, stale or future")
	}
	return rate, nil
}
