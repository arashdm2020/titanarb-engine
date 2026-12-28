package market

import (
	"context"
	"errors"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/quotes"
)

// SizingFunding is independently supplied, block-bound Aave reserve and policy
// evidence. Available is the verified borrowable amount, not the token balance.
type SizingFunding struct {
	Chain                                           int64
	Provider, Asset                                 common.Address
	Block, Policy, Provenance                       common.Hash
	Expires                                         time.Time
	Verified, Active, Paused, FlashEnabled, Allowed bool
	Available, PolicyCap, RiskCap                   *big.Int
	PremiumBPS                                      uint16
}

type SizingOptions struct {
	Min, Max, Seed *big.Int
	MaxEvaluations int
	Cycle          *optimizer.SizeBudget
	Funding        SizingFunding
}

type SizingResult struct {
	ID       RouteEvaluationID
	Funding  common.Address
	Min, Max *big.Int
	Search   optimizer.SizeResult
	Reason   decisiontrace.Reason
	// Offline sizing cannot authorize execution, even with a global optimum.
	ExecutionAuthorized bool
}

type SizingItem struct {
	ID      common.Hash
	Options SizingOptions
}

type SizingBatch struct {
	Results  []SizingResult
	Next     int
	Deferred int
}

// SizeBatch bounds candidate time and shares a cycle budget. Next is the
// caller's round-robin cursor for the next cycle, including on cancellation.
func (d *IncrementalDiscovery) SizeBatch(ctx context.Context, items []SizingItem, start int, cycle *optimizer.SizeBudget, perCandidate time.Duration) (SizingBatch, error) {
	b := SizingBatch{Next: start, Deferred: len(items)}
	if len(items) == 0 {
		b.Next = 0
		return b, nil
	}
	if len(items) > 256 || start < 0 || start >= len(items) || cycle == nil || perCandidate <= 0 {
		return b, errors.New("invalid sizing batch limits")
	}
	for b.Deferred > 0 {
		if err := ctx.Err(); err != nil {
			return b, err
		}
		if cycle.Used() >= cycle.Limit() {
			break
		}
		item := items[b.Next]
		item.Options.Cycle = cycle
		timed, cancel := context.WithTimeout(ctx, perCandidate)
		r, _ := d.SizeCandidate(timed, item.ID, item.Options)
		cancel()
		b.Results = append(b.Results, r)
		b.Next = (b.Next + 1) % len(items)
		b.Deferred--
	}
	return b, nil
}

type sizingHop struct {
	q       localDiscoveryQuoter
	in, out string
}
type sizeFrame struct {
	hops          []sizingHop
	terms         pricing.Terms
	premium, slip uint16
	failure       decisiontrace.Reason
}

func (s *sizeFrame) EvaluateSize(ctx context.Context, amount *big.Int) (optimizer.SizeValue, error) {
	var zero optimizer.SizeValue
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	out := new(big.Int).Set(amount)
	for _, hop := range s.hops {
		result, err := hop.q.QuoteExactInput(ctx, quotes.LocalRequest{TokenIn: hop.in, TokenOut: hop.out, AmountIn: out})
		if err != nil {
			s.failure = decisiontrace.LocalQuoteFailure
			if errors.Is(err, quotes.ErrLocalIncomplete) {
				s.failure = decisiontrace.Incomplete
			}
			if errors.Is(err, quotes.ErrLocalUnsupported) {
				s.failure = decisiontrace.UnsupportedMath
			}
			return zero, err
		} // Missing witnesses are unknown, not an amount rejection.
		if result.InputConsumed == nil || result.AmountOut == nil {
			return zero, quotes.ErrLocalIncomplete
		}
		if result.InputConsumed.Cmp(out) != 0 || result.AmountOut.Sign() <= 0 {
			return zero, &optimizer.AmountFailure{Reason: "partial_or_zero_output"}
		}
		// The execution calldata floors each hop independently. An amount
		// whose rounded minimum is zero cannot be executed.
		minimum := new(big.Int).Mul(result.AmountOut, big.NewInt(int64(10000-s.slip)))
		if minimum.Quo(minimum, big.NewInt(10000)).Sign() <= 0 {
			return zero, &optimizer.AmountFailure{Reason: "zero_hop_minimum"}
		}
		out = result.AmountOut
	}
	premium, err := pricing.FundingPremium(amount, big.NewInt(int64(s.premium)))
	if err != nil {
		return zero, err
	}
	expected, err := s.terms.Evaluate(amount, out, premium)
	if err != nil {
		return zero, err
	}
	lowerOut := new(big.Int).Mul(out, big.NewInt(int64(10000-s.slip)))
	lowerOut.Quo(lowerOut, big.NewInt(10000))
	lower, err := s.terms.Evaluate(amount, lowerOut, premium)
	if err != nil {
		return zero, err
	}
	return optimizer.SizeValue{Amount: new(big.Int).Set(amount), Gross: expected.GrossProfit,
		Expected: expected.ExpectedProfit, Conservative: lower.ExpectedProfit, Required: lower.RequiredOutput,
		EncodedFloor: s.terms.ContractFloor(), Feasible: lower.Profitable}, nil
}

// SizeCandidate is the explicit offline P07→P08 boundary. It accepts a
// structural candidate from this publication, including a rejected sample.
// The caller must recheck the returned identity before using it downstream.
func (d *IncrementalDiscovery) SizeCandidate(ctx context.Context, id common.Hash, opts SizingOptions) (SizingResult, error) {
	result := SizingResult{Reason: decisiontrace.UnknownEconomics}
	ctx, attempt := decisiontrace.Begin(ctx, "offline_sizing", id.Hex(), "", 0, true)
	defer func() {
		raw := func(x *big.Int) string {
			if x == nil {
				return ""
			}
			return x.String()
		}
		evidence := decisiontrace.SizingEvidence{Block: result.ID.Snapshot.Block.Hex(),
			Policy: result.ID.Snapshot.Policy.Hex(), Funding: result.Funding.Hex(),
			Minimum: raw(result.Min), Maximum: raw(result.Max), Generation: result.ID.Snapshot.Generation,
			EconomicFrame: result.ID.EconomicFrame, Strategy: result.Search.Strategy,
			Qualification: result.Search.Qualification, Status: result.Search.Status, Evaluations: result.Search.Evaluations}
		if opts.Cycle != nil {
			evidence.CycleLimit = opts.Cycle.Limit()
		}
		if best := result.Search.Best; best != nil {
			evidence.Selected, evidence.Expected, evidence.Conservative = raw(best.Amount), raw(best.Expected), raw(best.Conservative)
		}
		attempt.Sizing(evidence)
		outcome := decisiontrace.Deferred
		if result.Reason == decisiontrace.AnalysisOnly {
			outcome = decisiontrace.Rejected
		}
		if result.Reason == decisiontrace.ContextCancelled || result.Reason == decisiontrace.Superseded {
			outcome = decisiontrace.Cancelled
		}
		attempt.Finish(outcome, result.Reason, result.Search.Best != nil)
	}()
	d.mu.Lock()
	f := d.frame
	index, found := d.byID[id]
	if f == nil || !found || !d.current(f.view, nil) {
		d.mu.Unlock()
		result.Reason = decisiontrace.Superseded
		return result, errOfflineSuperseded
	}
	c := d.slots[index].c
	result.ID, result.Funding = f.evaluationID(c), c.Funding
	d.mu.Unlock()
	current := func() bool {
		d.mu.Lock()
		defer d.mu.Unlock()
		return d.frame == f && d.current(f.view, nil)
	}
	e := f.economics
	fund, ok := e.Funding[c.Funding]
	w := opts.Funding
	if !ok || !w.Verified || !w.Active || w.Paused || !w.FlashEnabled || !w.Allowed ||
		w.Chain != f.view.ref.Chain || w.Asset != c.Funding || w.Provider == (common.Address{}) ||
		w.Provider != f.view.policy.AavePool || w.Block != f.view.ref.Block || w.Policy != e.RiskVersion ||
		w.Provenance == (common.Hash{}) || w.Expires.IsZero() || !e.Now.Before(w.Expires) ||
		w.Available == nil || w.PolicyCap == nil || w.RiskCap == nil ||
		fund.Available == nil || fund.RiskCap == nil || w.Available.Cmp(fund.Available) != 0 ||
		w.RiskCap.Cmp(fund.RiskCap) != 0 || w.PremiumBPS != fund.PremiumBPS || w.PremiumBPS > 10000 {
		result.Reason = decisiontrace.Funding
		return result, errors.New("unverified or incompatible Aave funding evidence")
	}
	lo, hi := boundedInt(opts.Min), boundedInt(opts.Max)
	if lo == nil || hi == nil || lo.Sign() <= 0 || hi.Cmp(lo) < 0 {
		result.Reason = decisiontrace.Funding
		return result, errors.New("invalid sizing interval")
	}
	for _, cap := range []*big.Int{w.Available, w.PolicyCap, w.RiskCap, new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(1))} {
		if cap == nil || cap.Sign() <= 0 || cap.BitLen() > 256 {
			result.Reason = decisiontrace.Funding
			return result, errors.New("invalid funding cap")
		}
		if hi.Cmp(cap) > 0 {
			hi.Set(cap)
		}
	}
	if raw, ok := f.view.policy.FundingCaps[c.Funding]; ok {
		cap, valid := new(big.Int).SetString(raw, 10)
		if !valid || cap.Sign() <= 0 {
			result.Reason = decisiontrace.Funding
			return result, errors.New("asset funding cap unavailable")
		}
		if hi.Cmp(cap) > 0 {
			hi.Set(cap)
		}
	}
	result.Min, result.Max = lo, hi
	if hi.Cmp(lo) < 0 {
		result.Reason = decisiontrace.Funding
		return result, errors.New("empty funding interval")
	}
	// Global tick completeness can be false for an unrelated pool or a bounded
	// Algebra witness. Each local quoter still checks its own required coverage;
	// this offline path never grants execution readiness.
	if !f.snapshot.Status.Verified || f.snapshot.Status.Quarantined ||
		f.snapshot.Status.Observed.Hash != f.snapshot.Status.Applied.Hash ||
		f.snapshot.Status.Observed.Number != f.snapshot.Status.Applied.Number || f.view.Conditions(c)&
		(DiscoveryPoolStateMissing|DiscoveryMathUnsupported|DiscoveryLiquidityRestricted) != 0 {
		result.Reason = decisiontrace.Incomplete
		return result, quotes.ErrLocalIncomplete
	}
	price, native := e.Prices[c.Funding], e.Prices[common.Address{}]
	if e.Now.IsZero() || e.Floor <= 0 || e.SlippageBPS >= 10000 || e.RiskVersion == (common.Hash{}) ||
		!f.view.registeredPrice(c.Funding, price) ||
		price.Asset.Address != c.Funding || price.Asset.ChainID != f.view.ref.Chain ||
		native.Asset != (pricing.Asset{ChainID: f.view.ref.Chain, Decimals: 18}) ||
		!price.Valid(e.Now, e.MaxPriceAge) || !native.Valid(e.Now, e.MaxPriceAge) {
		result.Reason = decisiontrace.UnknownPrice
		return result, errors.New("invalid economic frame")
	}
	cost := e.Costs[c.ID]
	if cost.L1 == nil || cost.L2 == nil || cost.Block != f.view.ref.Block ||
		cost.Calibration == (common.Hash{}) || e.GasVersion == (common.Hash{}) {
		result.Reason = decisiontrace.UnknownGas
		return result, errors.New("uncalibrated route cost")
	}
	wei, err := pricing.NewRawAmount(native.Asset, new(big.Int).Add(cost.L1, cost.L2))
	if err != nil {
		return result, err
	}
	converted, err := pricing.ConvertCost(wei, native, price, e.Now, e.MaxPriceAge)
	if err != nil {
		return result, err
	}
	floor, err := e.Floor.Raw(price, e.Now, e.MaxPriceAge)
	if err != nil {
		return result, err
	}
	terms, err := pricing.NewTerms(floor, converted, e.Now)
	if err != nil {
		return result, err
	}
	sf := &sizeFrame{terms: terms, premium: w.PremiumBPS, slip: uint16(e.SlippageBPS)}
	rate := big.NewRat(1, 1)
	spot := true
	seen := make(map[common.Address]bool)
	token := c.Funding
	for _, idx := range c.Edges[:c.Hops] {
		edge, exists := f.view.topology.Edge(idx)
		if !exists || edge.From != token || seen[edge.Pool.Address] {
			result.Reason = decisiontrace.UnsupportedMath
			return result, quotes.ErrLocalUnsupported
		}
		seen[edge.Pool.Address] = true
		token = edge.To
		q, err := f.quoter(edge)
		if err != nil && edge.Pool.Deployment.Protocol == quotes.UniswapV3CoreV100 {
			// A bounded witness is sufficient only for the words actually
			// traversed. The local quote fails if any dependency is absent.
			q, err = f.snapshot.BoundedOfflineV3Quote(edge.Pool.Address.Hex(), edge.Pool.Deployment.Protocol, edge.Pool.Deployment.Reference)
		}
		if err != nil {
			result.Reason = decisiontrace.Incomplete
			return result, err
		}
		sf.hops = append(sf.hops, sizingHop{q, edge.From.Hex(), edge.To.Hex()})
		i := f.pools[edge.Pool.Address]
		p := f.snapshot.Pools[i]
		if p.ProtocolVersion() != quotes.UniswapV3CoreV100 || p.SqrtPriceX96 == nil || p.SqrtPriceX96.Sign() <= 0 ||
			p.SqrtPriceX96.BitLen() > 160 || p.Fee != edge.Pool.FixedFee {
			spot = false
			continue
		}
		square := new(big.Int).Mul(p.SqrtPriceX96, p.SqrtPriceX96)
		unit := new(big.Int).Lsh(big.NewInt(1), 192)
		r := new(big.Rat).SetFrac(square, unit)
		if edge.From == edge.Pool.Token1 {
			r.Inv(r)
		}
		rate.Mul(rate, r)
	}
	if token != c.Funding || len(sf.hops) < 2 {
		result.Reason = decisiontrace.UnsupportedMath
		return result, quotes.ErrLocalUnsupported
	}
	var bound *optimizer.SpotBound
	if spot {
		bound = &optimizer.SpotBound{Rate: rate, PremiumBPS: w.PremiumBPS, SlippageBPS: uint16(e.SlippageBPS), Cost: converted.Units()}
	}
	req := optimizer.SizeRequest{Min: lo, Max: hi, Seed: opts.Seed, Floor: floor.Units(),
		MaxEvaluations: opts.MaxEvaluations, Cycle: opts.Cycle, Bound: bound, Current: current}
	result.Search = optimizer.SolveSize(ctx, sf, req)
	if !current() {
		result.Search.Best, result.Search.Analytical, result.Search.Upper = nil, nil, nil
		result.Search.Qualification = "none"
		result.Reason = decisiontrace.Superseded
		return result, errOfflineSuperseded
	}
	switch result.Search.Status {
	case "cancelled":
		result.Reason = decisiontrace.ErrorReason(ctx.Err(), decisiontrace.ContextCancelled)
	case "superseded":
		result.Reason = decisiontrace.Superseded
	case "budget_exhausted":
		result.Reason = decisiontrace.OptimizationBudget
	case "complete":
		if result.Search.Best == nil {
			result.Reason = decisiontrace.NoFeasibleSize
		} else {
			result.Reason = decisiontrace.AnalysisOnly
		}
	case "evaluation_failed":
		result.Reason = sf.failure
		if result.Reason == "" {
			result.Reason = decisiontrace.UnknownEconomics
		}
	default:
		result.Reason = decisiontrace.UnknownEconomics
	}
	return result, nil
}

// Compile-time assertion that sizing uses only the local P06 interface.
var _ optimizer.SizeEvaluator = (*sizeFrame)(nil)
