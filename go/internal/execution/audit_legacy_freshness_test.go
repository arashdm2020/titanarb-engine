package execution

import (
	"context"
	"fmt"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/opportunity"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/rpc"
	"github.com/titanarb/titanarb-go/internal/runtimeconfig"
	"github.com/titanarb/titanarb-go/internal/safety"
	"math/big"
	"testing"
	"time"
)

type auditChain struct {
	*economicChain
	head *uint64
}

func (c *auditChain) EstimateGas(ctx context.Context, m rpc.CallMessage) (uint64, error) {
	*c.head = 200
	return c.economicChain.EstimateGas(ctx, m)
}
func TestAuditLegacyRejectsStaleAfterSimulation(t *testing.T) {
	head := uint64(100)
	chain := &auditChain{&economicChain{now: time.Now().Unix()}, &head}
	token := config.Token{Symbol: "USDC", Address: testAddress(1), Decimals: 6, USDFeed: testAddress(4)}
	market := config.MarketConfig{ETHUSDFeed: testAddress(3), SequencerUptimeFeed: testAddress(5), AavePool: testAddress(6), Tokens: map[string]config.Token{"USDC": token, "TKN": {Symbol: "TKN", Address: testAddress(2), Decimals: 18}}}
	cfg := config.Config{ChainID: 42161, PriceMaxStalenessSeconds: 300, FlashExecutorAddress: testAddress(7), UniswapV3Adapter: testAddress(8), CamelotV3Adapter: testAddress(9), PrivateKey: fmt.Sprintf("%064x", 1), SlippageBPS: 100, DeadlineSeconds: 30, GasLimitMultiplierBPS: 10000, DryRun: true, MaxCandidateStalenessBlocks: 2}
	manager, _ := runtimeconfig.Open("", runtimeconfig.Defaults(runtimeconfig.Balanced))
	p, err := NewPipeline(cfg, market, chain, fees.New(chain, "", market.ETHUSDFeed, 0), safety.New(chain, market.ETHUSDFeed, market.SequencerUptimeFeed, 5*time.Minute, time.Minute), manager.Snapshot, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.SetLatestBlockSource(func() uint64 { return head })
	opp := &opportunity.Opportunity{SourceBlock: 100, Route: routes.Route{Symbols: []string{"USDC", "TKN", "USDC"}}, AmountIn: big.NewInt(10000000), Hops: []opportunity.Hop{{Pool: pools.Pool{DEX: pools.UniswapV3}, AmountIn: big.NewInt(10000000), AmountOut: big.NewInt(1000000), Fee: 500}, {Pool: pools.Pool{DEX: pools.CamelotV3}, AmountIn: big.NewInt(1000000), AmountOut: big.NewInt(20000000)}}}
	quote, err := p.economics.QuoteEconomics(context.Background(), market, token, opp.Route, opp.Hops)
	if err != nil {
		t.Fatal(err)
	}
	opp.PolicyVersion = quote.Terms.Version
	head = 100
	out := p.Process(context.Background(), opp)
	t.Logf("source=100 head_after_estimate=%d decision=%s reason=%s sends=%d", head, out.Decision, out.Reason, chain.sends)
	if head != 200 || out.Decision != "reject" || chain.sends != 0 {
		t.Fatal(out)
	}
}
