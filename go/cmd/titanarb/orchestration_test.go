package main

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/orchestration"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

func TestPlanningPublicationUsesQualifiedNetValues(t *testing.T) {
	c, err := orchestration.New(orchestration.DefaultPolicy())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	rev := common.Hash{90}
	block := common.Hash{91}
	for _, id := range []int64{1, 2} {
		if err = c.Register(id); err != nil {
			t.Fatal(err)
		}
		if err = c.SetExposure(id, nil); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []int64{1, 2} {
		asset, other := common.Address{1}, common.Address{2}
		s := execution.PlanSpec{Chain: id, Signer: common.Address{3}, Destination: common.Address{4}, Funding: asset,
			Candidate: common.Hash{byte(id)}, Route: common.Hash{byte(id + 2)}, Block: block, Deployment: common.Hash{5},
			EconomicFrame: common.Hash{6}, RiskVersion: common.Hash{7}, GasVersion: common.Hash{8}, FundingProof: common.Hash{9},
			QuoteProof: common.Hash{10}, BlockNumber: 100, Generation: 1, Created: now, Expires: now.Add(time.Hour), Trace: "fixture",
			Gas: 100, FeeCap: big.NewInt(10), TipCap: big.NewInt(1), MaxLoss: big.NewInt(1000),
			Expected: big.NewInt(3000000), Conservative: big.NewInt(2000000), Required: big.NewInt(1000000),
			Request: execution.Request{Asset: asset, Amount: big.NewInt(100), Deadline: big.NewInt(now.Add(time.Hour).Unix()),
				MinProfit: big.NewInt(1000000), Steps: []execution.SwapStep{
					{Adapter: common.Address{3}, TokenIn: asset, TokenOut: other, AmountOutMinimum: big.NewInt(1)},
					{Adapter: common.Address{3}, TokenIn: other, TokenOut: asset, AmountOutMinimum: big.NewInt(1)}}}}
		source := funding.LegacySource(id, common.Address{5}, asset)
		if err = execution.BindFunding(&s, source, common.Hash{11}, common.Hash{12}, big.NewInt(101)); err != nil {
			t.Fatal(err)
		}
		plan, err := execution.NewPlan(s)
		if err != nil {
			t.Fatal(err)
		}
		a := pricing.Asset{ChainID: id, Address: asset, Decimals: 6}
		econ := market.OfflineEconomics{MaxPriceAge: time.Minute, Prices: map[common.Address]pricing.Rate{
			asset: {Asset: a, USDBound: big.NewRat(id, 1), UpdatedAt: now, Source: "fixture"}},
			Costs: map[common.Hash]market.OfflineCost{s.Candidate: {L1: big.NewInt(1), L2: big.NewInt(2), Calibration: common.Hash{13}, Block: block}}}
		epoch := c.Observe(id, block, rev)
		n, rejected := publishOpportunities(c, epoch, rev, runtimev2.Cycle{Plans: []*execution.Plan{plan}}, econ)
		if n != 1 || rejected != 0 {
			t.Fatal(n, rejected)
		}
	}
	selected := c.Allocate(time.Now())
	if len(selected) != 2 || selected[0].Chain != 2 || selected[0].USD != "4" {
		t.Fatal(selected)
	}
	c.Invalidate(2)
	selected = c.Allocate(time.Now())
	if len(selected) != 1 || selected[0].Chain != 1 {
		t.Fatal(selected)
	}
}
