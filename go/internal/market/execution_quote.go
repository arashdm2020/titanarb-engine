package market

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/quotes"
)

type QuotedHop struct {
	Pool, From, To  common.Address
	Venue, Protocol string
	Deployment      string `json:",omitempty"`
	Fee             uint32
	Output, Minimum *big.Int
}

// ExecutionQuote is planning evidence only. It never grants signing authority.
type ExecutionQuote struct {
	ID                                                      RouteEvaluationID
	Route, Proof, FrameProof, RiskVersion, GasVersion       common.Hash
	Asset                                                   common.Address
	FundingSource                                           funding.Source
	Repayment                                               *big.Int
	Amount, Expected, Conservative, Required, ContractFloor *big.Int
	Hops                                                    []QuotedHop
}

func (d *IncrementalDiscovery) SizingCurrent(id RouteEvaluationID) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	_, found := d.byID[id.Candidate]
	return found && d.frame != nil && d.frame.sequence == id.EconomicFrame &&
		d.current(d.frame.view, nil) && d.frame.view.ref == id.Snapshot
}

func (d *IncrementalDiscovery) CandidateFunding(id RouteEvaluationID) (common.Address, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i, ok := d.byID[id.Candidate]
	if !ok || d.frame == nil || d.frame.sequence != id.EconomicFrame || !d.current(d.frame.view, nil) {
		return common.Address{}, false
	}
	return d.slots[i].c.Funding, true
}

// CandidateFundingSource resolves structural funding identity without requiring
// a quote, so the evidence source can fetch the correct provider's witness.
func (d *IncrementalDiscovery) CandidateFundingSource(id RouteEvaluationID) (funding.Source, bool) {
	_, s, ok := d.CandidateIdentity(id)
	return s, ok
}

func (d *IncrementalDiscovery) CandidateIdentity(id RouteEvaluationID) (common.Hash, funding.Source, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	i, ok := d.byID[id.Candidate]
	if !ok || d.frame == nil || d.frame.sequence != id.EconomicFrame || !d.current(d.frame.view, nil) {
		return common.Hash{}, funding.Source{}, false
	}
	c := d.slots[i].c
	s, valid := d.frame.view.fundingSource(c)
	return c.RouteID, s, valid
}

// FundingAlternatives is the structural source count for this route's asset.
// It lets the planner defer a partially enumerated funding comparison.
func (d *IncrementalDiscovery) FundingAlternatives(id RouteEvaluationID) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	i, ok := d.byID[id.Candidate]
	if !ok || d.frame == nil || d.frame.sequence != id.EconomicFrame || !d.current(d.frame.view, nil) {
		return 0
	}
	if d.frame.view.policy.Sources == nil {
		return 1
	}
	n := 0
	for _, s := range d.frame.view.policy.Sources {
		if s.Asset == d.slots[i].c.Funding {
			n++
		}
	}
	return n
}

// QuoteForExecution re-evaluates the selected integer amount on the exact
// published frame. A stale sizing result, partial hop or zero minimum fails.
func (d *IncrementalDiscovery) QuoteForExecution(ctx context.Context, sized SizingResult, w SizingFunding) (ExecutionQuote, error) {
	var out ExecutionQuote
	if sized.Search.Best == nil || !sized.Search.Best.Feasible || !d.SizingCurrent(sized.ID) {
		return out, errOfflineSuperseded
	}
	x := sized.Search.Best.Amount
	if x == nil || x.Sign() <= 0 {
		return out, errors.New("invalid sized amount")
	}
	checked, err := d.SizeCandidate(ctx, sized.ID.Candidate, SizingOptions{Min: x, Max: x, MaxEvaluations: 2, Cycle: optimizer.NewSizeBudget(2), Funding: w})
	if err != nil || checked.ID != sized.ID || checked.Search.Best == nil || !checked.Search.Best.Feasible {
		return out, errors.Join(errors.New("sizing revalidation failed"), err)
	}
	d.mu.Lock()
	f := d.frame
	index, ok := d.byID[sized.ID.Candidate]
	if !ok || f == nil || f.sequence != sized.ID.EconomicFrame {
		d.mu.Unlock()
		return out, errOfflineSuperseded
	}
	c := d.slots[index].c
	if f.view.Conditions(c)&(DiscoveryAssetExecutionRestricted|DiscoveryPoolExecutionRestricted|DiscoveryLiquidityRestricted) != 0 {
		d.mu.Unlock()
		return out, errors.New("market registry restricts execution")
	}
	d.mu.Unlock()
	source, _, err := f.fundingEvidence(c)
	if err != nil {
		return out, err
	}
	// Revalidation above has checked the supplied evidence against this frame.
	fq, err := funding.Prepare(source, w, x, f.view.ref.Chain, f.view.ref.Block, f.economics.RiskVersion, f.economics.Now)
	if err != nil {
		return out, err
	}
	out.FundingSource, out.Repayment = source, fq.Repayment
	out.ID, out.Route, out.Asset = checked.ID, c.RouteID, c.Funding
	out.RiskVersion, out.GasVersion = f.economics.RiskVersion, f.economics.GasVersion
	out.FrameProof = f.proof
	out.Amount = new(big.Int).Set(x)
	out.Expected = new(big.Int).Set(checked.Search.Best.Expected)
	out.Conservative = new(big.Int).Set(checked.Search.Best.Conservative)
	out.ContractFloor = new(big.Int).Set(checked.Search.Best.EncodedFloor)
	floor, err := f.economics.Floor.Raw(f.economics.Prices[c.Funding], f.economics.Now, f.economics.MaxPriceAge)
	if err != nil {
		return ExecutionQuote{}, err
	}
	out.Required = floor.Units()
	amount := new(big.Int).Set(x)
	for _, idx := range c.Edges[:c.Hops] {
		edge, ok := f.view.topology.Edge(idx)
		if !ok {
			return ExecutionQuote{}, ErrDiscoverySnapshot
		}
		q, err := f.quoter(edge)
		if err != nil {
			q, err = f.snapshot.BoundedOfflineV3Quote(edge.Pool.Address.Hex(), edge.Pool.Deployment.Protocol, edge.Pool.Deployment.Reference)
		}
		if err != nil {
			return ExecutionQuote{}, err
		}
		v, err := q.QuoteExactInput(ctx, quotes.LocalRequest{TokenIn: edge.From.Hex(), TokenOut: edge.To.Hex(), AmountIn: amount})
		if err != nil || v.AmountOut == nil || v.InputConsumed == nil || v.InputConsumed.Cmp(amount) != 0 {
			return ExecutionQuote{}, errors.Join(quotes.ErrLocalIncomplete, err)
		}
		minimum := new(big.Int).Mul(v.AmountOut, new(big.Int).SetUint64(10000-f.economics.SlippageBPS))
		minimum.Quo(minimum, big.NewInt(10000))
		if minimum.Sign() <= 0 {
			return ExecutionQuote{}, errors.New("zero hop minimum")
		}
		out.Hops = append(out.Hops, QuotedHop{Pool: edge.Pool.Address, From: edge.From, To: edge.To, Venue: string(edge.Pool.Deployment.Venue),
			Protocol: edge.Pool.Deployment.Protocol, Deployment: edge.Pool.Deployment.ID, Fee: edge.Pool.FixedFee, Output: new(big.Int).Set(v.AmountOut), Minimum: minimum})
		amount = new(big.Int).Set(v.AmountOut)
	}
	if !d.SizingCurrent(out.ID) {
		return ExecutionQuote{}, errOfflineSuperseded
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return ExecutionQuote{}, err
	}
	sum := sha256.Sum256(raw)
	out.Proof = common.BytesToHash(sum[:])
	return out, nil
}
