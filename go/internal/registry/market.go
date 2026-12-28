// Package registry defines chain-scoped market configuration. Addresses, not
// display names, identify assets and pools.
package registry

import (
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"github.com/ethereum/go-ethereum/common"
)

const (
	UniswapV3          = "uniswap-v3-core@1.0.0"
	AlgebraV19         = "algebra-v1.9-directional-fee@a45417ed"
	MaxDiscoveryProbes = 8192
	MaxPools           = 4096
)

type Asset struct {
	Address          string `json:"address"`
	Symbol           string `json:"symbol"`
	Decimals         uint8  `json:"decimals"`
	Enabled          bool   `json:"enabled"`
	Behavior         string `json:"behavior"` // only standard ERC-20 is supported
	Observe          bool   `json:"observe"`
	Route            bool   `json:"route"`
	Funding          bool   `json:"funding"`
	Execution        bool   `json:"execution"`
	PriceSource      string `json:"price_source,omitempty"`
	MaxFundingRaw    string `json:"max_funding_raw,omitempty"`
	MinPoolLiquidity string `json:"min_pool_liquidity,omitempty"`
	// Restrictions are deny-only. Unknown restrictions are rejected.
	Restrictions []string `json:"restrictions,omitempty"`
}

type Deployment struct {
	ID               string   `json:"id"`
	Protocol         string   `json:"protocol"`
	Factory          string   `json:"factory"`
	Router           string   `json:"router"`
	Quoter           string   `json:"quoter"`
	ExecutionAdapter string   `json:"execution_adapter"`
	FeeTiers         []uint32 `json:"fee_tiers,omitempty"`
	Enabled          bool     `json:"enabled"`
	Discovery        bool     `json:"discovery"`
	ExecutionEnabled bool     `json:"execution_enabled"`
}

type Pool struct {
	Address          string `json:"address"`
	Deployment       string `json:"deployment"`
	Token0           string `json:"token0"`
	Token1           string `json:"token1"`
	Fee              uint32 `json:"fee"`
	Enabled          bool   `json:"enabled"`
	Quarantined      bool   `json:"quarantined"`
	ExecutionEnabled bool   `json:"execution_enabled"`
}

type Market struct {
	Version     int          `json:"version"`
	Chain       int64        `json:"chain"`
	AavePool    string       `json:"aave_pool"`
	Assets      []Asset      `json:"assets"`
	Deployments []Deployment `json:"deployments"`
	Pools       []Pool       `json:"pools,omitempty"`
}

var idPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)

func address(s string) (common.Address, bool) {
	a := common.HexToAddress(s)
	return a, common.IsHexAddress(s) && a != (common.Address{})
}
func Supported(protocol string) bool { return protocol == UniswapV3 || protocol == AlgebraV19 }
func (a Asset) Has(role string) bool {
	if !a.Enabled {
		return false
	}
	for _, r := range a.Restrictions {
		if r == "no_execution" && (role == "execution" || role == "funding") {
			return false
		}
		if r == "no_funding" && role == "funding" {
			return false
		}
	}
	switch role {
	case "observe":
		return a.Observe
	case "route":
		return a.Route
	case "funding":
		return a.Funding
	case "execution":
		return a.Execution
	}
	return false
}

func (m Market) Validate(chain int64) error {
	if m.Version != 1 || chain <= 0 || m.Chain != chain || len(m.Assets) < 1 || len(m.Assets) > 64 ||
		len(m.Deployments) < 1 || len(m.Deployments) > 32 || len(m.Pools) > MaxPools {
		return errors.New("invalid market registry bounds or identity")
	}
	if _, ok := address(m.AavePool); m.AavePool != "" && !ok {
		return errors.New("invalid Aave pool identity")
	}
	assets := map[common.Address]Asset{}
	for _, a := range m.Assets {
		key, ok := address(a.Address)
		if !ok || a.Behavior != "erc20-standard-v1" || len(a.Symbol) > 32 || a.Decimals > 36 ||
			(a.Funding && !a.Execution) || (a.Execution && !a.Route) || (a.Route && !a.Observe) {
			return errors.New("invalid asset descriptor")
		}
		if _, exists := assets[key]; exists {
			return errors.New("duplicate asset address")
		}
		for _, r := range a.Restrictions {
			if r != "no_execution" && r != "no_funding" {
				return errors.New("unsupported asset restriction")
			}
		}
		if a.PriceSource != "" && !idPattern.MatchString(a.PriceSource) {
			return errors.New("invalid price reference")
		}
		if a.MaxFundingRaw != "" && !RawLimit(a.MaxFundingRaw) || a.MinPoolLiquidity != "" && !RawLimit(a.MinPoolLiquidity) {
			return errors.New("invalid asset limit")
		}
		assets[key] = a
	}
	deps := map[string]Deployment{}
	factories := map[common.Address]bool{}
	for _, d := range m.Deployments {
		factory, ok := address(d.Factory)
		if !idPattern.MatchString(d.ID) || !Supported(d.Protocol) || !ok || factories[factory] {
			return errors.New("invalid or duplicate deployment")
		}
		if _, exists := deps[d.ID]; exists {
			return errors.New("duplicate deployment identity")
		}
		for _, s := range []string{d.Router, d.Quoter, d.ExecutionAdapter} {
			if _, ok := address(s); !ok {
				return errors.New("invalid deployment address")
			}
		}
		if len(d.FeeTiers) > 16 || (d.Protocol == UniswapV3 && len(d.FeeTiers) == 0) ||
			(d.Protocol == AlgebraV19 && len(d.FeeTiers) != 0) {
			return errors.New("invalid fee model")
		}
		fees := map[uint32]bool{}
		for _, f := range d.FeeTiers {
			if f == 0 || f >= 1000000 || fees[f] {
				return errors.New("invalid fee tier")
			}
			fees[f] = true
		}
		deps[d.ID] = d
		factories[factory] = true
	}
	seen := map[common.Address]bool{}
	for _, p := range m.Pools {
		addr, ok := address(p.Address)
		a, aok := address(p.Token0)
		b, bok := address(p.Token1)
		d, exists := deps[p.Deployment]
		_, x := assets[a]
		_, y := assets[b]
		if !ok || !aok || !bok || a == b || strings.Compare(strings.ToLower(a.Hex()), strings.ToLower(b.Hex())) >= 0 ||
			!exists || !x || !y || seen[addr] {
			return errors.New("invalid registered pool")
		}
		validFee := d.Protocol == AlgebraV19 && p.Fee == 0
		for _, f := range d.FeeTiers {
			validFee = validFee || p.Fee == f
		}
		if !validFee {
			return fmt.Errorf("pool fee inconsistent with deployment %s", d.ID)
		}
		seen[addr] = true
	}
	// Discovery probes each configured fee tier for each selected pair.
	// Reject an excessive universe before making any RPC calls.
	observed := 0
	for _, a := range m.Assets {
		if a.Has("observe") {
			observed++
		}
	}
	probes := 0
	for _, d := range m.Deployments {
		if !d.Enabled {
			continue
		}
		pairs := observed * (observed - 1) / 2
		if !d.Discovery {
			unique := map[[2]common.Address]bool{}
			for _, p := range m.Pools {
				a, b := common.HexToAddress(p.Token0), common.HexToAddress(p.Token1)
				if p.Deployment == d.ID && p.Enabled && !p.Quarantined && assets[a].Has("observe") && assets[b].Has("observe") {
					unique[[2]common.Address{a, b}] = true
				}
			}
			pairs = len(unique)
		}
		tiers := len(d.FeeTiers)
		if d.Protocol == AlgebraV19 {
			tiers = 1
		}
		probes += pairs * tiers
		if probes > MaxDiscoveryProbes {
			return errors.New("market discovery probe budget exceeded")
		}
	}
	return nil
}

// RawLimit validates optional raw-unit operational caps without float conversion.
func RawLimit(s string) bool {
	n, ok := new(big.Int).SetString(s, 10)
	return ok && n.Sign() >= 0 && n.BitLen() <= 256
}
