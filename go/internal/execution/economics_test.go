package execution

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/opportunity"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/rpc"
	"github.com/titanarb/titanarb-go/internal/runtimeconfig"
	"github.com/titanarb/titanarb-go/internal/safety"
)

func testAddress(n int) string { return fmt.Sprintf("0x%040x", n) }

type economicChain struct {
	Chain
	now      int64
	calls    []rpc.CallMessage
	feeCalls []map[string]string
	sends    int
}

func (c *economicChain) Call(_ context.Context, method string, _ any, out any) error {
	if method != "eth_getBlockByNumber" {
		return fmt.Errorf("unexpected method %s", method)
	}
	return json.Unmarshal([]byte(fmt.Sprintf(`{"timestamp":"0x%x"}`, c.now)), out)
}

func (c *economicChain) EthCall(_ context.Context, call map[string]string) (string, error) {
	switch {
	case call["to"] == fees.NodeInterface:
		c.feeCalls = append(c.feeCalls, call)
		return economicWords(100_000, 20_000, 1_000_000_000, 123), nil
	case call["to"] == testAddress(6):
		return economicWords(5), nil
	case call["to"] == testAddress(5):
		return economicWords(1, 0, c.now-100, c.now-100, 1), nil
	case call["to"] == testAddress(3) || call["to"] == testAddress(4):
		if call["data"] == dex.StaticCall("decimals()") {
			return economicWords(8), nil
		}
		price := int64(300_000_000_000)
		if call["to"] == testAddress(4) {
			price = 80_000_000
		}
		return economicWords(1, price, c.now, c.now, 1), nil
	case call["to"] == testAddress(7):
		return "0x", nil
	}
	return "", fmt.Errorf("unexpected eth_call destination")
}

func economicWords(values ...int64) string {
	result := "0x"
	for _, v := range values {
		result += hex.EncodeToString(dex.UintWord(big.NewInt(v)))
	}
	return result
}

func (c *economicChain) EstimateGas(_ context.Context, call rpc.CallMessage) (uint64, error) {
	c.calls = append(c.calls, call)
	return 100_000, nil
}

func (*economicChain) GasPrice(context.Context) (*big.Int, error) {
	return big.NewInt(1_000_000_000), nil
}
func (c *economicChain) SendRawTransaction(context.Context, string) (string, error) {
	c.sends++
	return "", fmt.Errorf("unexpected broadcast")
}

func TestDetectorAndPipelineShareDepeggedPolicyAndActualRouteCost(t *testing.T) {
	ctx := context.Background()
	chain := &economicChain{now: time.Now().Unix()}
	token := config.Token{Symbol: "USDC", Address: testAddress(1), Decimals: 6, USDFeed: testAddress(4)}
	market := config.MarketConfig{ETHUSDFeed: testAddress(3), SequencerUptimeFeed: testAddress(5), AavePool: testAddress(6),
		Tokens: map[string]config.Token{"USDC": token, "TKN": {Symbol: "TKN", Address: testAddress(2), Decimals: 18}}}
	cfg := config.Config{ChainID: 42161, PriceMaxStalenessSeconds: 300, FlashExecutorAddress: testAddress(7),
		UniswapV3Adapter: testAddress(8), CamelotV3Adapter: testAddress(9), PrivateKey: fmt.Sprintf("%064x", 1),
		SlippageBPS: 100, DeadlineSeconds: 30, GasLimitMultiplierBPS: 10_000, DryRun: true}
	service := fees.New(chain, "", market.ETHUSDFeed, 0)
	manager, err := runtimeconfig.Open("", runtimeconfig.Defaults(runtimeconfig.Balanced))
	if err != nil {
		t.Fatal(err)
	}
	gate := safety.New(chain, market.ETHUSDFeed, market.SequencerUptimeFeed, 5*time.Minute, time.Minute)
	p, err := NewPipeline(cfg, market, chain, service, gate, manager.Snapshot, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	route := routes.Route{Symbols: []string{"USDC", "TKN", "USDC"}}
	amount := big.NewInt(10_000_000)
	hops := []opportunity.Hop{
		{Pool: pools.Pool{DEX: pools.UniswapV3}, AmountIn: amount, AmountOut: big.NewInt(1_000_000), Fee: 500},
		{Pool: pools.Pool{DEX: pools.CamelotV3}, AmountIn: big.NewInt(1_000_000), AmountOut: big.NewInt(20_000_000)},
	}
	quote, err := p.economics.QuoteEconomics(ctx, market, token, route, hops)
	if err != nil {
		t.Fatal(err)
	}
	if quote.Terms.Floor.Units().Int64() != 6_250_000 || quote.Terms.Cost.Units().Int64() != 375_000 ||
		quote.ParentCost.Int64() != 75_000 {
		t.Fatalf("unexpected detector economics %+v", quote)
	}
	opp := &opportunity.Opportunity{Route: route, Hops: hops, AmountIn: amount, PolicyVersion: quote.Terms.Version}
	out := p.Process(ctx, opp)
	if out.Decision != "simulated" || out.Request.MinProfit.Cmp(quote.Terms.ContractFloor()) != 0 ||
		out.FinalProfit.Int64() != 9_420_000 {
		t.Fatalf("unexpected pipeline economics: %+v", out)
	}
	final, err := out.Request.Calldata()
	if err != nil {
		t.Fatal(err)
	}
	finalCall := chain.calls[len(chain.calls)-1]
	finalFeeCall := chain.feeCalls[len(chain.feeCalls)-1]
	address, _ := dex.AddressWord(cfg.FlashExecutorAddress)
	if finalCall.From != p.WalletAddress().Hex() || finalCall.To != cfg.FlashExecutorAddress ||
		finalCall.Data != "0x"+hex.EncodeToString(final) || finalFeeCall["from"] != finalCall.From ||
		finalFeeCall["data"] != dex.DynamicBytesCall("gasEstimateComponents(address,bool,bytes)", [][]byte{address, dex.BoolWord(false)}, final) {
		t.Fatal("final estimator did not inspect the actual request")
	}
	p.config.DryRun = false
	p.config.ExecutionMode = "live"
	p.config.BroadcastEnabled = true
	if out := p.Process(ctx, opp); out.Decision != "reject" || out.Reason != "route costs lack pinned-fork calibration" || chain.sends != 0 {
		t.Fatalf("uncalibrated costs reached live execution: %+v", out)
	}
	if _, err := manager.Set("min_profit_usd", "6"); err != nil {
		t.Fatal(err)
	}
	if out := p.Process(ctx, opp); out.Decision != "reject" || out.Reason != "candidate economic policy changed" {
		t.Fatalf("old policy reached execution: %+v", out)
	}
}
