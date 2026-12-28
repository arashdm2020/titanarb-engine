package main

import (
	"math"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

// Only plans produced by the existing qualified planning boundary are
// published. Missing valuation or calibrated cost evidence stays unknown.
func publishOpportunities(c *orchestration.Coordinator, epoch orchestration.Epoch, revision common.Hash, cycle runtimev2.Cycle, econ market.OfflineEconomics) (published, rejected int) {
	if !c.ClearPublication(epoch) {
		return 0, len(cycle.Plans)
	}
	now := time.Now().UTC()
	for _, p := range cycle.Plans {
		s := p.Spec()
		rate, priced := econ.Prices[s.Funding]
		cost, calibrated := econ.Costs[s.Candidate]
		if !priced || !calibrated || cost.Block != s.Block || cost.Calibration == (common.Hash{}) ||
			s.Gas > uint64(math.MaxInt) || rate.Asset.ChainID != s.Chain || rate.Asset.Address != s.Funding {
			rejected++
			continue
		}
		e := orchestration.Evidence{ID: p.ID(), Route: s.Route, Funding: s.FundingProvider, Block: s.Block, Revision: revision,
			EconomicFrame: s.EconomicFrame, FundingProof: s.FundingProof, RiskVersion: s.RiskVersion, GasVersion: s.GasVersion,
			Chain: s.Chain, Asset: rate.Asset, Rate: rate, Expected: s.Expected, Conservative: s.Conservative, Required: s.Required,
			L1Cost: cost.L1, L2Cost: cost.L2, Repayment: s.Repayment, Expires: s.Expires, MaxPriceAge: econ.MaxPriceAge,
			Qualified: true, Resource: int(s.Gas)}
		e.FundingAdapter = s.FundingAdapter
		if err := c.Publish(epoch, e, now); err != nil {
			rejected++
			continue
		}
		published++
	}
	return
}
