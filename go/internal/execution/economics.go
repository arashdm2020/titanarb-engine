package execution

import (
	"context"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/opportunity"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/rpc"
	"github.com/titanarb/titanarb-go/internal/runtimeconfig"
	"github.com/titanarb/titanarb-go/internal/simulation"
	"github.com/titanarb/titanarb-go/internal/wallet"
)

type RouteEconomics struct {
	cfg    config.Config
	chain  Chain
	fees   *fees.Service
	sender string
	policy func() runtimeconfig.Settings
}

func NewRouteEconomics(cfg config.Config, chain Chain, service *fees.Service, policy func() runtimeconfig.Settings) (*RouteEconomics, error) {
	w, err := wallet.New(cfg.PrivateKey, chain)
	if err != nil {
		return nil, err
	}
	return newRouteEconomics(cfg, chain, service, policy, w.Address().Hex()), nil
}

func newRouteEconomics(cfg config.Config, chain Chain, service *fees.Service, policy func() runtimeconfig.Settings, sender string) *RouteEconomics {
	cfg.PrivateKey = ""
	return &RouteEconomics{cfg: cfg, chain: chain, fees: service, sender: sender, policy: policy}
}

type pricedRequest struct {
	request Request
	terms   pricing.Terms
	parent  *big.Int
	rates   routeRates
}

type routeRates struct {
	native, funding pricing.Rate
	floor           pricing.RawAmount
	maxAge          time.Duration
	version         time.Time
}

func (r routeRates) rawCost(wei *big.Int, now time.Time) (pricing.RawAmount, error) {
	total, err := pricing.NewRawAmount(r.native.Asset, wei)
	if err != nil {
		return pricing.RawAmount{}, err
	}
	return pricing.ConvertCost(total, r.native, r.funding, now, r.maxAge)
}

func (r routeRates) terms(fee fees.FeeEstimate, now time.Time) (pricing.Terms, *big.Int, error) {
	cost, err := r.rawCost(fee.TotalWei, now)
	if err != nil {
		return pricing.Terms{}, nil, err
	}
	parent, err := r.rawCost(fee.L1Cost, now)
	if err != nil {
		return pricing.Terms{}, nil, err
	}
	terms, err := pricing.NewTerms(r.floor, cost, r.version)
	return terms, parent.Units(), err
}

func (m *RouteEconomics) QuoteEconomics(ctx context.Context, market config.MarketConfig, asset config.Token, route routes.Route, hops []opportunity.Hop) (opportunity.EconomicQuote, error) {
	if len(hops) == 0 {
		return opportunity.EconomicQuote{}, fmt.Errorf("missing route hops")
	}
	opp := &opportunity.Opportunity{Route: route, Hops: hops, AmountIn: hops[0].AmountIn}
	plan, err := m.prepare(ctx, market, asset, opp)
	if err != nil {
		return opportunity.EconomicQuote{}, err
	}
	return opportunity.EconomicQuote{Terms: plan.terms, ParentCost: plan.parent,
		MinOutput:   plan.request.Steps[len(plan.request.Steps)-1].AmountOutMinimum,
		FundingRate: plan.rates.funding, MaxRateAge: plan.rates.maxAge}, nil
}

func (m *RouteEconomics) prepare(ctx context.Context, market config.MarketConfig, token config.Token, opp *opportunity.Opportunity) (pricedRequest, error) {
	if m.policy == nil || m.fees == nil || m.cfg.ChainID != config.ArbitrumOneChainID ||
		m.cfg.PriceMaxStalenessSeconds == 0 || m.cfg.PriceMaxStalenessSeconds > uint64(math.MaxInt64/int64(time.Second)) ||
		!common.IsHexAddress(token.Address) || common.HexToAddress(token.Address) == (common.Address{}) {
		return pricedRequest{}, fmt.Errorf("route pricing prerequisites unavailable")
	}
	policy := m.policy()
	if err := policy.Validate(); err != nil || policy.UpdatedAt.IsZero() {
		return pricedRequest{}, decisiontrace.WithReason(decisiontrace.Policy, fmt.Errorf("invalid economic policy"))
	}
	if !opp.PolicyVersion.IsZero() && opp.PolicyVersion != policy.UpdatedAt {
		return pricedRequest{}, decisiontrace.WithReason(decisiontrace.Policy, fmt.Errorf("candidate economic policy changed"))
	}
	maxAge := time.Duration(m.cfg.PriceMaxStalenessSeconds) * time.Second
	now := time.Now().UTC()
	priceCtx := decisiontrace.WithScopedRPCStage(ctx, "economic_price")
	native, err := m.fees.ReadRate(priceCtx, pricing.Asset{ChainID: m.cfg.ChainID, Decimals: 18}, market.ETHUSDFeed, now, maxAge)
	if err != nil {
		return pricedRequest{}, decisiontrace.WithReason(rpc.DecisionReason(err, decisiontrace.UnknownPrice), err)
	}
	asset := pricing.Asset{ChainID: m.cfg.ChainID, Address: common.HexToAddress(token.Address), Decimals: token.Decimals}
	funding := native
	// ETH parity is scoped to the canonical Arbitrum WETH address.
	if strings.EqualFold(token.Address, "0x82aF49447D8a07e3bd95BD0d56f35241523fBab1") && token.Decimals == 18 {
		funding.Asset = asset
	} else {
		funding, err = m.fees.ReadRate(priceCtx, asset, token.USDFeed, now, maxAge)
		if err != nil {
			return pricedRequest{}, decisiontrace.WithReason(rpc.DecisionReason(err, decisiontrace.UnknownPrice), err)
		}
	}
	floorUSD, err := pricing.ParseUSDFloor(string(policy.MinProfitUSD))
	if err != nil {
		return pricedRequest{}, err
	}
	floor, err := floorUSD.Raw(funding, time.Now(), maxAge)
	if err != nil {
		return pricedRequest{}, err
	}
	gasCtx := decisiontrace.WithScopedRPCStage(ctx, "economic_gas")
	request, err := buildRequest(gasCtx, m.chain, m.cfg, market, opp, floor.Units())
	if err != nil {
		return pricedRequest{}, err
	}
	data, err := request.Calldata()
	if err != nil {
		return pricedRequest{}, err
	}
	fee, err := simulation.Estimate(gasCtx, m.chain, m.fees, m.sender, m.cfg.FlashExecutorAddress, data, m.cfg.GasLimitMultiplierBPS)
	if err != nil {
		return pricedRequest{}, decisiontrace.WithReason(rpc.DecisionReason(err, decisiontrace.UnknownGas), err)
	}
	rates := routeRates{native: native, funding: funding, floor: floor, maxAge: maxAge, version: policy.UpdatedAt}
	terms, parent, err := rates.terms(fee.FeeEstimate, time.Now())
	if err != nil {
		return pricedRequest{}, err
	}
	request.MinProfit = terms.ContractFloor()
	if request.MinProfit.BitLen() > 256 || !m.current(terms.Version) {
		return pricedRequest{}, fmt.Errorf("invalid contract floor or economic policy changed")
	}
	return pricedRequest{request: request, terms: terms, parent: parent, rates: rates}, nil
}

func (m *RouteEconomics) current(version time.Time) bool {
	return m.policy != nil && m.policy().UpdatedAt == version
}
