package market

import (
	"context"
	"errors"
	"math/big"
	"reflect"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
)

type OfflineFunding struct {
	Amount, Available, RiskCap *big.Int
	PremiumBPS                 uint16
}

// OfflineCost is a route-specific native cost bound, with disjoint L1 and
// L2 components. The caller supplies calibration provenance for this scope.
type OfflineCost struct {
	L1, L2      *big.Int
	Calibration common.Hash
	Block       common.Hash
}

type OfflineEconomics struct {
	Now                     time.Time
	MaxPriceAge             time.Duration
	Floor                   pricing.USDMicros
	SlippageBPS             uint64
	RiskVersion, GasVersion common.Hash
	Prices                  map[common.Address]pricing.Rate // zero address is the native asset
	Funding                 map[common.Address]OfflineFunding
	FundingQuotes           map[common.Hash]funding.Evidence            `json:",omitempty"`
	Costs                   map[common.Hash]OfflineCost                 // funding-specific candidate ID
	Algebra                 map[common.Address]quotes.AlgebraFeeWitness // consumed during publication
}

type DiscoverySample struct {
	Origin                                              RouteEvaluationID
	Trace                                               string
	Attempt                                             uint64
	Reason                                              decisiontrace.Reason
	Expected, Conservative, RequiredOutput, SlackMicros string
	FeasibleAtSample, AlternateSize                     bool
	Conditions                                          DiscoveryConditions
}

type localDiscoveryQuoter interface {
	QuoteExactInput(context.Context, quotes.LocalRequest) (quotes.LocalResult, error)
}

type offlineFrame struct {
	proof     common.Hash
	view      *DiscoveryView
	sequence  uint64
	snapshot  MarketSnapshot
	economics OfflineEconomics
	pools     map[common.Address]int
	local     map[common.Address]localDiscoveryQuoter
	localMu   *sync.Mutex
}

func (f *offlineFrame) evaluationID(c routes.Candidate) RouteEvaluationID {
	id := f.view.EvaluationID(c)
	id.EconomicFrame = f.sequence
	return id
}

func boundedInt(x *big.Int) *big.Int {
	if x == nil || x.Sign() < 0 || x.BitLen() > 256 {
		return nil
	}
	return new(big.Int).Set(x)
}

func ownEconomics(in OfflineEconomics) OfflineEconomics {
	out := in
	out.Algebra = nil
	out.Prices = make(map[common.Address]pricing.Rate, len(in.Prices))
	for k, v := range in.Prices {
		if v.USDBound == nil || v.USDBound.Sign() <= 0 || v.USDBound.Num().BitLen() > 256 || v.USDBound.Denom().BitLen() > 256 {
			continue
		}
		v.USDBound = new(big.Rat).Set(v.USDBound)
		out.Prices[k] = v
	}
	out.Funding = make(map[common.Address]OfflineFunding, len(in.Funding))
	for k, v := range in.Funding {
		out.Funding[k] = OfflineFunding{boundedInt(v.Amount), boundedInt(v.Available), boundedInt(v.RiskCap), v.PremiumBPS}
	}
	if in.FundingQuotes != nil {
		out.FundingQuotes = make(map[common.Hash]funding.Evidence, len(in.FundingQuotes))
		for k, v := range in.FundingQuotes {
			out.FundingQuotes[k] = ownFunding(v)
		}
	}
	out.Costs = make(map[common.Hash]OfflineCost, len(in.Costs))
	for k, v := range in.Costs {
		out.Costs[k] = OfflineCost{boundedInt(v.L1), boundedInt(v.L2), v.Calibration, v.Block}
	}
	return out
}

func (f *offlineFrame) quoter(edge routes.EdgeID) (localDiscoveryQuoter, error) {
	f.localMu.Lock()
	defer f.localMu.Unlock()
	addr := edge.Pool.Address
	if q := f.local[addr]; q != nil {
		return q, nil
	}
	i, ok := f.pools[addr]
	if !ok || edge.Pool.Deployment.Protocol != quotes.UniswapV3CoreV100 {
		return nil, quotes.ErrLocalIncomplete
	}
	state := quotes.LocalState{ChainID: f.view.ref.Chain, Deployment: f.view.ref.Deployment, Block: f.view.ref.Block,
		Generation: f.view.ref.Generation, ProtocolVersion: edge.Pool.Deployment.Protocol, ReferenceHash: edge.Pool.Deployment.Reference,
		Verified: f.snapshot.Status.Verified, Pool: f.snapshot.Pools[i]}
	q, err := quotes.NewOfflineV3(state)
	if err != nil {
		return nil, err
	}
	f.local[addr] = q
	return q, nil
}

func (f *offlineFrame) evaluate(ctx context.Context, c routes.Candidate) DiscoverySample {
	r := DiscoverySample{Origin: f.evaluationID(c), Conditions: f.view.Conditions(c), AlternateSize: true}
	fail := func(reason decisiontrace.Reason) DiscoverySample { r.Reason = reason; return r }
	if r.Conditions&DiscoveryMathUnsupported != 0 {
		return fail(decisiontrace.UnsupportedMath)
	}
	if !f.snapshot.Status.Verified || f.snapshot.Status.Quarantined || r.Conditions&(DiscoveryPoolStateMissing|DiscoveryLiquidityRestricted) != 0 {
		return fail(decisiontrace.Incomplete)
	}
	e := f.economics
	if e.Floor <= 0 || e.SlippageBPS >= 10_000 || e.RiskVersion == (common.Hash{}) || e.Now.IsZero() {
		return fail(decisiontrace.Policy)
	}
	source, evidence, err := f.fundingEvidence(c)
	if err != nil {
		return fail(decisiontrace.Funding)
	}
	amount := evidence.Amount
	if raw, ok := f.view.policy.FundingCaps[c.Funding]; ok {
		cap, valid := new(big.Int).SetString(raw, 10)
		if !valid || amount == nil || amount.Cmp(cap) > 0 {
			return fail(decisiontrace.Funding)
		}
	}
	if amount == nil || amount.Sign() <= 0 || amount.BitLen() > 255 || evidence.Available == nil || evidence.RiskCap == nil ||
		amount.Cmp(evidence.Available) > 0 || amount.Cmp(evidence.RiskCap) > 0 {
		return fail(decisiontrace.Funding)
	}
	if _, _, err := funding.Bounds(source, evidence, amount, amount); err != nil {
		return fail(decisiontrace.Funding)
	}
	model, ok := funding.Model(source.Adapter)
	if !ok {
		return fail(decisiontrace.Funding)
	}
	fq, err := model.Quote(evidence, amount)
	if err != nil {
		return fail(decisiontrace.Funding)
	}
	premium := fq.Fee
	native, price := e.Prices[common.Address{}], e.Prices[c.Funding]
	if native.Asset != (pricing.Asset{ChainID: f.view.ref.Chain, Decimals: 18}) || price.Asset.Address != c.Funding ||
		price.Asset.ChainID != f.view.ref.Chain || price.Asset.Decimals > 77 || !f.view.registeredPrice(c.Funding, price) ||
		!native.Valid(e.Now, e.MaxPriceAge) || !price.Valid(e.Now, e.MaxPriceAge) {
		return fail(decisiontrace.UnknownPrice)
	}
	bound := e.Costs[c.ID]
	if bound.L1 == nil || bound.L2 == nil || bound.Block != f.view.ref.Block || bound.Calibration == (common.Hash{}) ||
		e.GasVersion == (common.Hash{}) {
		return fail(decisiontrace.UnknownGas)
	}
	wei, err := pricing.NewRawAmount(native.Asset, new(big.Int).Add(bound.L1, bound.L2))
	if err != nil {
		return fail(decisiontrace.UnknownGas)
	}
	cost, err := pricing.ConvertCost(wei, native, price, e.Now, e.MaxPriceAge)
	if err != nil {
		return fail(decisiontrace.UnknownGas)
	}
	floor, err := e.Floor.Raw(price, e.Now, e.MaxPriceAge)
	if err != nil {
		return fail(decisiontrace.UnknownPrice)
	}
	terms, err := pricing.NewTerms(floor, cost, e.Now)
	if err != nil {
		return fail(decisiontrace.UnknownEconomics)
	}
	out := amount
	var minimum *big.Int
	for _, i := range c.Edges[:c.Hops] {
		edge, _ := f.view.topology.Edge(i)
		if funding.Conflicts(source, evidence, edge.Pool.Address) {
			return fail(decisiontrace.Funding)
		}
		q, err := f.quoter(edge)
		if err != nil {
			return fail(decisiontrace.Incomplete)
		}
		done := decisiontrace.Start(ctx, "local_discovery_quote", "offline")
		pool := f.snapshot.Pools[f.pools[edge.Pool.Address]]
		in, outToken := pool.Token0, pool.Token1
		if edge.From == edge.Pool.Token1 {
			in, outToken = outToken, in
		}
		result, err := q.QuoteExactInput(ctx, quotes.LocalRequest{TokenIn: in, TokenOut: outToken, AmountIn: out})
		done()
		if err != nil || result.InputConsumed == nil || result.InputConsumed.Cmp(out) != 0 || result.AmountOut == nil ||
			result.AmountOut.Sign() <= 0 {
			return fail(decisiontrace.ErrorReason(err, decisiontrace.LocalQuoteFailure))
		}
		out = result.AmountOut
		// Matches the executor builder's floor rounding on each fee-inclusive
		// hop quote. Its final minimum is the existing conservative input.
		minimum = new(big.Int).Mul(out, new(big.Int).SetUint64(10_000-e.SlippageBPS))
		minimum.Quo(minimum, big.NewInt(10_000))
		if minimum.Sign() == 0 {
			return fail(decisiontrace.LocalQuoteFailure)
		}
	}
	endEconomics := decisiontrace.Start(ctx, "economic_evaluation", "offline")
	defer endEconomics()
	expected, err := terms.Evaluate(amount, out, premium)
	if err != nil {
		return fail(decisiontrace.UnknownEconomics)
	}
	lower, err := terms.Evaluate(amount, minimum, premium)
	if err != nil {
		return fail(decisiontrace.UnknownEconomics)
	}
	slack, err := pricing.ValueUSDMicros(new(big.Int).Sub(lower.ExpectedProfit, floor.Units()), price, e.Now, e.MaxPriceAge)
	if err != nil {
		return fail(decisiontrace.UnknownEconomics)
	}
	r.Expected, r.Conservative, r.RequiredOutput, r.SlackMicros = expected.ExpectedProfit.String(), lower.ExpectedProfit.String(), lower.RequiredOutput.String(), slack.String()
	r.Conditions &^= DiscoveryEconomicsUnevaluated
	r.FeasibleAtSample, r.AlternateSize = lower.Profitable, !lower.Profitable
	if !lower.Profitable {
		return fail(decisiontrace.NetProfit)
	}
	return fail(decisiontrace.OK)
}

func sameOfflinePool(a, b pools.Pool) bool {
	if a.Fee != b.Fee || !reflect.DeepEqual(a.Liquidity, b.Liquidity) ||
		!reflect.DeepEqual(a.SqrtPriceX96, b.SqrtPriceX96) || !reflect.DeepEqual(a.CurrentTick, b.CurrentTick) {
		return false
	}
	if a.TickState == nil || b.TickState == nil {
		return a.TickState == nil && b.TickState == nil
	}
	x, y := *a.TickState, *b.TickState
	x.Hash, y.Hash = common.Hash{}, common.Hash{}
	return reflect.DeepEqual(x, y)
}

func rateChanged(a, b OfflineEconomics, key common.Address) bool {
	x, y := a.Prices[key], b.Prices[key]
	return !reflect.DeepEqual(x, y) || x.Valid(a.Now, a.MaxPriceAge) != y.Valid(b.Now, b.MaxPriceAge)
}

var errOfflineSuperseded = errors.New("offline discovery view superseded")
