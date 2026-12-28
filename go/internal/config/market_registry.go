package config

import (
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/registry"
)

// WithMarketRegistry replaces the legacy market universe with address-keyed
// descriptors. Funding-provider identity remains owned by the existing policy.
func WithMarketRegistry(base MarketConfig, m *registry.Market, chain int64) (MarketConfig, error) {
	if m == nil {
		return base, nil
	}
	if err := m.Validate(chain); err != nil {
		return MarketConfig{}, err
	}
	// Legacy venue and network fields are not part of the new registry.
	base = MarketConfig{Registry: m, AavePool: m.AavePool}
	base.Tokens = make(map[string]Token, len(m.Assets))
	base.ExecutionAssetNames = nil
	base.MarketAssetNames = nil
	base.BaseAsset = ""
	base.IntermediateTokens = nil
	for _, a := range m.Assets {
		key := strings.ToLower(common.HexToAddress(a.Address).Hex())
		base.Tokens[key] = Token{Symbol: a.Symbol, Address: key, Decimals: a.Decimals, USDFeed: a.PriceSource}
		if a.Has("funding") {
			base.ExecutionAssetNames = append(base.ExecutionAssetNames, key)
		}
		if a.Has("route") {
			base.MarketAssetNames = append(base.MarketAssetNames, key)
		}
	}
	return base, nil
}

func WithTradingRegistry(base MarketConfig, m *registry.Market, f *registry.FundingConfig, r *registry.RoutingConfig, chain int64) (MarketConfig, error) {
	mc, err := WithMarketRegistry(base, m, chain)
	if err != nil {
		return MarketConfig{}, err
	}
	if f != nil {
		if err = f.Validate(chain, m); err != nil {
			return MarketConfig{}, err
		}
	}
	if r != nil {
		if err = r.Validate(chain, m); err != nil {
			return MarketConfig{}, err
		}
	}
	mc.Funding, mc.Routing = f, r
	return mc, nil
}
