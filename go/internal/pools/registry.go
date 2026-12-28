package pools

import (
	"context"
	"errors"
	"math/big"
	"sort"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/registry"
)

// ProtocolAdapter owns the protocol-specific discovery and state capabilities.
// Quote mathematics remains in quotes to keep the state reader independent.
type ProtocolAdapter interface {
	DiscoverPairAt(context.Context, string, string, uint64) ([]Pool, error)
	SupportsTicks() bool
}

type protocolAdapter struct {
	reader   *Discoverer
	protocol string
}

func (a protocolAdapter) DiscoverPairAt(ctx context.Context, x, y string, n uint64) ([]Pool, error) {
	if a.protocol == registry.UniswapV3 {
		var out []Pool
		for _, fee := range a.reader.fees {
			p, err := a.reader.uniswapPool(ctx, x, y, fee, n)
			if err != nil {
				return nil, err
			}
			if p != nil {
				out = append(out, *p)
			}
		}
		return out, nil
	}
	if a.protocol == registry.AlgebraV19 {
		p, err := a.reader.camelotPool(ctx, x, y, n)
		if err != nil || p == nil {
			return nil, err
		}
		return []Pool{*p}, nil
	}
	return nil, errors.New("unsupported protocol")
}
func (a protocolAdapter) SupportsTicks() bool { return a.protocol == registry.UniswapV3 }

type registeredAdapter struct {
	deployment registry.Deployment
	adapter    ProtocolAdapter
}
type RegistryDiscoverer struct {
	adapters []registeredAdapter
	assets   map[common.Address]registry.Asset
	explicit map[common.Address]registry.Pool
	pairs    map[[2]common.Address][]registry.Pool
}

func pairKey(a, b common.Address) [2]common.Address {
	if strings.ToLower(a.Hex()) > strings.ToLower(b.Hex()) {
		a, b = b, a
	}
	return [2]common.Address{a, b}
}

func NewRegistryDiscoverer(c Caller, m registry.Market) (*RegistryDiscoverer, error) {
	if err := m.Validate(m.Chain); err != nil {
		return nil, err
	}
	if _, ok := c.(historicalCaller); !ok {
		return nil, errors.New("historical discovery capability required")
	}
	r := &RegistryDiscoverer{assets: map[common.Address]registry.Asset{}, explicit: map[common.Address]registry.Pool{}, pairs: map[[2]common.Address][]registry.Pool{}}
	for _, a := range m.Assets {
		r.assets[common.HexToAddress(a.Address)] = a
	}
	for _, p := range m.Pools {
		r.explicit[common.HexToAddress(p.Address)] = p
		key := pairKey(common.HexToAddress(p.Token0), common.HexToAddress(p.Token1))
		r.pairs[key] = append(r.pairs[key], p)
	}
	for _, d := range m.Deployments {
		if !d.Enabled {
			continue
		}
		var reader *Discoverer
		switch d.Protocol {
		case registry.UniswapV3:
			reader = NewDiscoverer(c, d.Factory, "", d.FeeTiers)
		case registry.AlgebraV19:
			reader = NewDiscoverer(c, "", d.Factory, nil)
		default:
			return nil, errors.New("unsupported protocol")
		}
		r.adapters = append(r.adapters, registeredAdapter{d, protocolAdapter{reader, d.Protocol}})
	}
	sort.Slice(r.adapters, func(i, j int) bool { return r.adapters[i].deployment.ID < r.adapters[j].deployment.ID })
	return r, nil
}

// DiscoverPairAt reconciles explicit registrations with factory discovery.
// A configured disabled/quarantined pool cannot be reintroduced by discovery.
func (r *RegistryDiscoverer) DiscoverPairAt(ctx context.Context, a, b string, n uint64) ([]Pool, error) {
	x, y := common.HexToAddress(a), common.HexToAddress(b)
	if !common.IsHexAddress(a) || !common.IsHexAddress(b) || x == y || !r.assets[x].Has("observe") || !r.assets[y].Has("observe") {
		return nil, errors.New("invalid registry pair")
	}
	var out []Pool
	pair := r.pairs[pairKey(x, y)]
	for _, entry := range r.adapters {
		d := entry.deployment
		registered := false
		for _, p := range pair {
			if p.Deployment == d.ID && p.Enabled && !p.Quarantined &&
				((strings.EqualFold(p.Token0, a) && strings.EqualFold(p.Token1, b)) ||
					(strings.EqualFold(p.Token0, b) && strings.EqualFold(p.Token1, a))) {
				registered = true
				break
			}
		}
		if !d.Discovery && !registered {
			continue
		}
		ps, err := entry.adapter.DiscoverPairAt(ctx, a, b, n)
		if err != nil {
			return nil, err
		}
		matched := map[common.Address]bool{}
		for _, p := range ps {
			exp, ok := r.explicit[common.HexToAddress(p.Address)]
			if ok && exp.Deployment != d.ID {
				return nil, errors.New("conflicting pool deployment")
			}
			if ok && (!exp.Enabled || exp.Quarantined) {
				continue
			}
			if ok && (!p.Supports(exp.Token0, exp.Token1) || p.Fee != exp.Fee) {
				return nil, errors.New("registered pool metadata mismatch")
			}
			if !d.Discovery && !ok {
				continue
			}
			matched[common.HexToAddress(p.Address)] = true
			p.DeploymentID, p.Protocol, p.Factory = d.ID, d.Protocol, strings.ToLower(d.Factory)
			p.MetadataBound = true
			p.ExecutionRestricted = !d.ExecutionEnabled || (ok && !exp.ExecutionEnabled)
			p.Token0Decimals = r.assets[common.HexToAddress(p.Token0)].Decimals
			p.Token1Decimals = r.assets[common.HexToAddress(p.Token1)].Decimals
			min := new(big.Int)
			for _, token := range []common.Address{x, y} {
				if v, ok := new(big.Int).SetString(r.assets[token].MinPoolLiquidity, 10); ok && v.Cmp(min) > 0 {
					min.Set(v)
				}
			}
			if min.Sign() > 0 {
				p.MinLiquidityRaw = min.String()
			}
			out = append(out, p)
		}
		for _, p := range pair {
			if p.Deployment == d.ID && p.Enabled && !p.Quarantined && !matched[common.HexToAddress(p.Address)] {
				return nil, errors.New("registered pool missing from factory")
			}
		}
	}
	return out, nil
}
