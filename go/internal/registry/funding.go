package registry

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
)

const (
	AaveV3 = "aave-v3-simple@1"
	// Bounds of the installed FlashArbitrageExecutor ABI and bytecode.
	ExecutorV1MinHops = 2
	ExecutorV1MaxHops = 4
	// FixtureCredit is an offline-only deferred-settlement model.
	FixtureCredit = "fixture-credit@1"
)

type FundingAsset struct {
	Address string `json:"address"`
	MinRaw  string `json:"min_raw,omitempty"`
	MaxRaw  string `json:"max_raw,omitempty"`
}

type FundingProvider struct {
	ID               string         `json:"id"`
	Deployment       string         `json:"deployment"`
	Adapter          string         `json:"adapter"`
	Assets           []FundingAsset `json:"assets"`
	Enabled          bool           `json:"enabled"`
	Quarantined      bool           `json:"quarantined"`
	ExecutionEnabled bool           `json:"execution_enabled"`
}

type FundingConfig struct {
	Version   int               `json:"version"`
	Chain     int64             `json:"chain"`
	Providers []FundingProvider `json:"providers"`
}

// RoutingConfig is bounded by the installed executor's capabilities at activation.
type RoutingConfig struct {
	Version       int      `json:"version"`
	Chain         int64    `json:"chain"`
	MinHops       int      `json:"min_hops"`
	MaxHops       int      `json:"max_hops"`
	MaxCandidates int      `json:"max_candidates"`
	MaxWork       int      `json:"max_work"`
	ByteBudget    int64    `json:"byte_budget"`
	PoolReuse     string   `json:"pool_reuse,omitempty"`
	Assets        []string `json:"assets,omitempty"`
	Intermediates []string `json:"intermediates,omitempty"`
	Protocols     []string `json:"protocols,omitempty"`
	Deployments   []string `json:"deployments,omitempty"`
}

func (c FundingConfig) Validate(chain int64, market *Market) error {
	if c.Version != 1 || c.Chain != chain || chain <= 0 || market == nil || len(c.Providers) > 32 {
		return errors.New("invalid funding registry identity")
	}
	assets := map[common.Address]bool{}
	for _, a := range market.Assets {
		assets[common.HexToAddress(a.Address)] = true
	}
	ids, deployments := map[string]bool{}, map[common.Address]bool{}
	for _, p := range c.Providers {
		d, ok := address(p.Deployment)
		if !idPattern.MatchString(p.ID) || ids[p.ID] || !ok || deployments[d] ||
			(p.Adapter != AaveV3 && p.Adapter != FixtureCredit) || (p.Adapter == FixtureCredit && p.ExecutionEnabled) ||
			len(p.Assets) == 0 || len(p.Assets) > 64 {
			return errors.New("invalid funding provider")
		}
		ids[p.ID], deployments[d] = true, true
		seen := map[common.Address]bool{}
		for _, a := range p.Assets {
			addr, ok := address(a.Address)
			if !ok || !assets[addr] || seen[addr] || (a.MinRaw != "" && !RawLimit(a.MinRaw)) || (a.MaxRaw != "" && !RawLimit(a.MaxRaw)) {
				return errors.New("invalid funding asset")
			}
			if a.MinRaw != "" && a.MaxRaw != "" {
				lo, _ := new(big.Int).SetString(a.MinRaw, 10)
				hi, _ := new(big.Int).SetString(a.MaxRaw, 10)
				if lo.Cmp(hi) > 0 {
					return errors.New("inverted funding interval")
				}
			}
			seen[addr] = true
		}
	}
	return nil
}

// The installed FlashArbitrageExecutor supports two through four hops.
func (c RoutingConfig) Validate(chain int64, market *Market) error {
	if c.Version != 1 || c.Chain != chain || chain <= 0 || market == nil || c.MinHops < ExecutorV1MinHops ||
		c.MaxHops < c.MinHops || c.MaxHops > ExecutorV1MaxHops || (c.PoolReuse != "" && c.PoolReuse != "forbid") ||
		c.MaxCandidates < 1 || c.MaxCandidates > 1<<19 ||
		c.MaxWork < 1 || c.MaxWork > 10000000 || c.ByteBudget < 1024 || c.ByteBudget > 512<<20 ||
		len(c.Protocols) > 32 || len(c.Deployments) > 32 {
		return errors.New("invalid routing limits or executor capability")
	}
	assets := map[common.Address]bool{}
	deps := map[string]bool{}
	for _, a := range market.Assets {
		assets[common.HexToAddress(a.Address)] = true
	}
	for _, d := range market.Deployments {
		deps[d.ID] = true
	}
	for _, list := range [][]string{c.Assets, c.Intermediates} {
		if len(list) > 64 {
			return errors.New("routing asset limit")
		}
		seen := map[common.Address]bool{}
		for _, s := range list {
			a, ok := address(s)
			if !ok || !assets[a] || seen[a] {
				return errors.New("invalid routing asset")
			}
			seen[a] = true
		}
	}
	protocols, deployments := map[string]bool{}, map[string]bool{}
	for _, s := range c.Protocols {
		if !Supported(s) || protocols[s] {
			return errors.New("unsupported routing protocol")
		}
		protocols[s] = true
	}
	for _, s := range c.Deployments {
		if !deps[s] || deployments[s] {
			return errors.New("unknown routing deployment")
		}
		deployments[s] = true
	}
	return nil
}
