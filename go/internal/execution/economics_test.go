package execution

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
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
	trace := decisiontrace.NewAt(time.Now(), 42, "fixture", 32)
	ctx := decisiontrace.WithTrace(context.Background(), trace)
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
	cycle := trace.Snapshot(42)
	simulations := 0
	for _, span := range cycle.Spans {
		if span.Stage == "simulation" && span.EndNS >= span.StartNS && span.Decision != 0 {
			simulations++
		}
	}
	if cycle.Total.Outcomes[decisiontrace.Simulated] != 1 || cycle.Total.Reasons[decisiontrace.Policy] != 2 ||
		cycle.Total.Terminal != 3 || cycle.Entries[0].ProfitSlackMicro != "2536000" ||
		simulations != 2 {
		t.Fatalf("simulation and policy attribution mismatch: %+v", cycle)
	}
}

func TestMeasureEconomicScreeningRPCOverhead(t *testing.T) {
	now := time.Now().Unix()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int
			Method string
			Params []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad fixture request", http.StatusBadRequest)
			return
		}
		var result any
		switch req.Method {
		case "eth_getBlockByNumber":
			result = map[string]string{"timestamp": fmt.Sprintf("0x%x", now)}
		case "eth_estimateGas":
			result = "0x186a0"
		case "eth_gasPrice":
			result = "0x3b9aca00"
		case "eth_call":
			var call map[string]string
			if len(req.Params) == 0 || json.Unmarshal(req.Params[0], &call) != nil {
				http.Error(w, "bad call fixture", http.StatusBadRequest)
				return
			}
			if call["to"] == testAddress(10) {
				result = economicWords(1, 0, 0, 0, 0, 1_000_000_000)
			} else {
				fixture := &economicChain{now: now}
				raw, err := fixture.EthCall(r.Context(), call)
				if err != nil {
					http.Error(w, "unknown call fixture", http.StatusBadRequest)
					return
				}
				result = raw
			}
		default:
			http.Error(w, "unknown method fixture", http.StatusBadRequest)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer server.Close()
	chain := rpc.New(server.URL, time.Second, 0, nil)
	service := fees.New(chain, testAddress(10), testAddress(3), 0)
	makeCtx := func() (context.Context, *decisiontrace.Trace, *decisiontrace.Attempt) {
		trace := decisiontrace.NewAt(time.Now(), 42, "fixture", 32)
		ctx := rpc.WithRequestMetadata(decisiontrace.WithTrace(context.Background(), trace), "legacy", 42)
		ctx, entry := decisiontrace.Begin(ctx, "screen", "fixture", "1000", 0, true)
		return ctx, trace, entry
	}
	legacyCtx, legacyTrace, legacyAttempt := makeCtx()
	if _, err := service.Estimate(legacyCtx, 5_000_000, []byte{1, 2, 3, 4}); err != nil {
		t.Fatal(err)
	}
	legacyAttempt.Finish(decisiontrace.Eligible, decisiontrace.OK, true)
	legacy := legacyTrace.Snapshot(42).RPCRequests["legacy"]
	if legacy != 4 {
		t.Fatalf("legacy economics RPCs = %d", legacy)
	}
	cfg := config.Config{ChainID: 42161, PriceMaxStalenessSeconds: 300, FlashExecutorAddress: testAddress(7),
		UniswapV3Adapter: testAddress(8), CamelotV3Adapter: testAddress(9), DeadlineSeconds: 30, GasLimitMultiplierBPS: 10_000}
	settings := runtimeconfig.Defaults(runtimeconfig.Balanced)
	model := newRouteEconomics(cfg, chain, service, func() runtimeconfig.Settings { return settings }, testAddress(11))
	for _, tt := range []struct {
		token config.Token
		price uint64
	}{
		{config.Token{Symbol: "USDC", Address: testAddress(1), Decimals: 6, USDFeed: testAddress(4)}, 4},
		{config.Token{Symbol: "WETH", Address: "0x82aF49447D8a07e3bd95BD0d56f35241523fBab1", Decimals: 18}, 2},
	} {
		ctx, trace, entry := makeCtx()
		market := config.MarketConfig{ETHUSDFeed: testAddress(3), Tokens: map[string]config.Token{
			tt.token.Symbol: tt.token, "TKN": {Symbol: "TKN", Address: testAddress(2), Decimals: 18},
		}}
		route := routes.Route{Symbols: []string{tt.token.Symbol, "TKN", tt.token.Symbol}}
		hops := []opportunity.Hop{
			{Pool: pools.Pool{DEX: pools.UniswapV3}, AmountIn: big.NewInt(1000), AmountOut: big.NewInt(1500), Fee: 500},
			{Pool: pools.Pool{DEX: pools.CamelotV3}, AmountIn: big.NewInt(1500), AmountOut: big.NewInt(2000)},
		}
		if _, err := model.QuoteEconomics(ctx, market, tt.token, route, hops); err != nil {
			t.Fatal(err)
		}
		entry.Finish(decisiontrace.Eligible, decisiontrace.OK, true)
		s := trace.Snapshot(42)
		price, gas := s.RPCRequests["screen_economic_price"], s.RPCRequests["screen_economic_gas"]
		if price != tt.price || gas != 4 || len(s.RPCRequests) != 2 {
			t.Fatalf("%s screening counters %+v", tt.token.Symbol, s.RPCRequests)
		}
		t.Logf("%s cold economics RPCs legacy=%d current=%d price=%d gas=%d", tt.token.Symbol, legacy, price+gas, price, gas)
	}
}
