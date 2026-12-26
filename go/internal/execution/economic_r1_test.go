package execution

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/opportunity"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/quotes"
	"github.com/titanarb/titanarb-go/internal/routes"
	"github.com/titanarb/titanarb-go/internal/runtimeconfig"
	"github.com/titanarb/titanarb-go/internal/safety"
)

const r1GasPrice = 10_000_000
const r1BlockTime = 1_725_453_737

type r1Chain struct {
	economicChain
	rise        bool
	simulations []string
}

func (c *r1Chain) Call(ctx context.Context, method string, params any, out any) error {
	return (&economicChain{now: r1BlockTime}).Call(ctx, method, params, out)
}

func (c *r1Chain) EthCall(ctx context.Context, call map[string]string) (string, error) {
	if call["to"] == fees.NodeInterface {
		c.feeCalls = append(c.feeCalls, call)
		gas := int64(100_000)
		if c.rise && len(c.simulations) > 0 {
			gas++
		}
		return economicWords(gas, 20_000, r1GasPrice, 123), nil
	}
	if call["to"] == testAddress(7) {
		c.simulations = append(c.simulations, call["data"])
	}
	return c.economicChain.EthCall(ctx, call)
}

func (*r1Chain) GasPrice(context.Context) (*big.Int, error) { return big.NewInt(r1GasPrice), nil }

type r1Quote struct {
	in, out *big.Int
	fee     uint32
}

func (q r1Quote) Quote(_ context.Context, req quotes.Request) (quotes.Result, error) {
	if req.AmountIn.Cmp(q.in) != 0 {
		return quotes.Result{}, fmt.Errorf("unexpected quote input %s", req.AmountIn)
	}
	return quotes.Result{AmountOut: new(big.Int).Set(q.out), Fee: q.fee}, nil
}

func TestR1AuditEconomicPath(t *testing.T) {
	for _, tc := range []struct {
		name, quoted, min, expected, lower string
		accept, rise                       bool
	}{
		{"8bps", "10008000000000000000", "9957960000000000000", "2999000000000000", "-47041000000000000", false, false},
		{"20bps", "10020000000000000000", "9969900000000000000", "14999000000000000", "-35101000000000000", false, false},
		{"40bps", "10040000000000000000", "9989800000000000000", "34999000000000000", "-15201000000000000", false, false},
		{"56bps", "10056000000000000000", "10005720000000000000", "50999000000000000", "719000000000000", false, false},
		{"57bps", "10057000000000000000", "10006715000000000000", "51999000000000000", "1714000000000000", true, false},
		{"one_raw_below", "10056952428810720268", "10006667666666666666", "51951428810720268", "1666666666666666", false, false},
		{"floor_equal", "10056952428810720269", "10006667666666666667", "51951428810720269", "1666666666666667", true, false},
		{"one_raw_above", "10056952428810720270", "10006667666666666668", "51951428810720270", "1666666666666668", true, false},
		{"final_reprice", "10060000000000000000", "10009700000000000000", "54999000000000000", "4699000000000000", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := decisiontrace.WithTrace(context.Background(), decisiontrace.NewAt(time.Now(), 42, "r1", 32))
			chain := &r1Chain{economicChain: economicChain{now: time.Now().Unix()}, rise: tc.rise}
			asset := config.Token{Symbol: "WETH", Address: "0x82aF49447D8a07e3bd95BD0d56f35241523fBab1", Decimals: 18}
			mid := config.Token{Symbol: "TKN", Address: testAddress(2), Decimals: 6}
			market := config.MarketConfig{ETHUSDFeed: testAddress(3), SequencerUptimeFeed: testAddress(5), AavePool: testAddress(6),
				Tokens: map[string]config.Token{"WETH": asset, "TKN": mid}}
			cfg := config.Config{ChainID: 42161, PriceMaxStalenessSeconds: 300, FlashExecutorAddress: testAddress(7),
				UniswapV3Adapter: testAddress(8), CamelotV3Adapter: testAddress(9), PrivateKey: fmt.Sprintf("%064x", 1),
				SlippageBPS: 50, DeadlineSeconds: 30, GasLimitMultiplierBPS: 10_000, DryRun: true}
			service := fees.New(chain, "", market.ETHUSDFeed, 0)
			manager, err := runtimeconfig.Open("", runtimeconfig.Defaults(runtimeconfig.Balanced))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := manager.Set("min_profit_usd", "5"); err != nil {
				t.Fatal(err)
			}
			gate := safety.New(chain, market.ETHUSDFeed, market.SequencerUptimeFeed, 5*time.Minute, time.Minute)
			pipeline, err := NewPipeline(cfg, market, chain, service, gate, manager.Snapshot, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			pool := pools.Pool{Address: testAddress(10), Token0: asset.Address, Token1: mid.Address, DEX: pools.UniswapV3, Fee: 500}
			other := pool
			other.Address, other.DEX = testAddress(11), pools.CamelotV3
			route := routes.Route{Symbols: []string{"WETH", "TKN", "WETH"}, Hops: []pools.Pool{pool, other}}
			principal, _ := new(big.Int).SetString("10000000000000000000", 10)
			quote, _ := new(big.Int).SetString(tc.quoted, 10)
			midQuote := big.NewInt(30_000_000_000)
			detector := opportunity.NewEconomic(chain, market, r1Quote{principal, midQuote, 500}, r1Quote{midQuote, quote, 300}, pipeline.economics, 1, nil)
			opp, err := detector.Evaluate(ctx, route, principal)
			if err != nil {
				t.Fatal(err)
			}
			event := <-detector.Events
			if (event.Type == opportunity.Found) != tc.accept || (!tc.accept && event.Reason != "profitability threshold not met") {
				t.Fatalf("detector event %s: %s", event.Type, event.Reason)
			}
			minimum, _ := new(big.Int).SetString(tc.min, 10)
			if opp.AavePremium.String() != "5000000000000000" || opp.L1DataFee.String() != "200000000000" ||
				opp.GasEstimate.String() != "800000000000" || opp.ExpectedProfit.String() != tc.lower ||
				opp.GrossProfit.Cmp(new(big.Int).Sub(minimum, principal)) != 0 {
				t.Fatalf("unexpected detector premium, gas or lower-bound accounting: %+v", opp)
			}
			quoteNet := new(big.Int).Sub(quote, principal)
			quoteNet.Sub(quoteNet, opp.AavePremium).Sub(quoteNet, big.NewInt(1_000_000_000_000))
			if quoteNet.String() != tc.expected {
				t.Fatalf("quote net %s", quoteNet)
			}

			// Direct invocation exposes the pipeline's independent check even when
			// the detector would normally withhold the candidate.
			out := pipeline.Process(ctx, opp)
			decision, reason := "reject", "unprofitable after final gas repricing"
			if tc.accept {
				decision, reason = "simulated", "broadcast disabled"
			}
			if tc.rise {
				decision, reason = "reject", "economic policy or fee bound changed"
			}
			if out.Decision != decision || out.Reason != reason || out.Simulation == nil || chain.sends != 0 {
				t.Fatalf("pipeline: %+v", out)
			}
			if (!tc.rise && (out.FinalProfit == nil || out.FinalProfit.String() != tc.lower)) || (tc.rise && out.FinalProfit != nil) {
				t.Fatalf("pipeline profit %v", out.FinalProfit)
			}
			if out.Request.MinProfit.String() != "1667666666666667" || out.Request.Steps[0].AmountOutMinimum.String() != "29850000000" ||
				out.Request.Steps[1].AmountOutMinimum.String() != tc.min || out.Request.Deadline.Uint64() != r1BlockTime+30 {
				t.Fatalf("request integers: %+v", out.Request)
			}
			data, err := out.Request.Calldata()
			if err != nil {
				t.Fatal(err)
			}
			if len(chain.calls) != 3 || len(chain.feeCalls) != 3 || len(chain.simulations) != 1 ||
				chain.calls[0].Data != chain.calls[1].Data || chain.calls[0].Data == chain.calls[2].Data ||
				chain.calls[2].Data != fmt.Sprintf("0x%x", data) || chain.simulations[0] != chain.calls[2].Data ||
				chain.feeCalls[0]["data"] == chain.feeCalls[2]["data"] {
				t.Fatal("preliminary and final request inputs were not distinguished")
			}
			cap := int64(1_000_000_000_000)
			if tc.rise {
				cap += r1GasPrice
			}
			if out.Simulation.Fee.TotalWei.Int64() != cap {
				t.Fatalf("final fee %s", out.Simulation.Fee.TotalWei)
			}
			t.Logf("gross=%s modeled_gross=%s quote_net=%s lower_net=%s detector=%s pipeline=%s reason=%q final_fee=%d calldata_sha256=%x",
				new(big.Int).Sub(quote, principal), opp.GrossProfit, quoteNet, tc.lower, event.Type, out.Decision, out.Reason, cap, sha256.Sum256(data))
			if tc.name == "57bps" {
				t.Logf("preliminary=%s final=0x%x", chain.calls[0].Data, data)
			}
		})
	}
}
