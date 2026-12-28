package main

import (
	"context"
	"math/big"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/registry"
)

// This source is an offline canonical-state fixture, not a deployment witness.
type m03StateSource struct{}

func (m03StateSource) Header(_ context.Context, h common.Hash) (market.StateHeader, error) {
	return market.StateHeader{StateAnchor: market.StateAnchor{Number: 10, Hash: h, Parent: common.Hash{2}}, ReceiptRoot: common.Hash{3}}, nil
}
func (m03StateSource) Verify(context.Context, market.StateHeader) error { return nil }
func (m03StateSource) Logs(context.Context, market.StateHeader) ([]types.Log, error) {
	return []types.Log{}, nil
}
func (m03StateSource) Pool(_ context.Context, _ market.StateAnchor, p pools.Pool, _ bool) (pools.Pool, error) {
	tick := int32(0)
	p.CurrentTick, p.SqrtPriceX96, p.Liquidity = &tick, new(big.Int).Lsh(big.NewInt(1), 96), big.NewInt(1000000)
	return p, nil
}

func TestDaemonFundingAndRoutingPolicies(t *testing.T) {
	addr := func(n int64) string { return common.BigToAddress(big.NewInt(n)).Hex() }
	chain, _ := config.ResolveChainProfile(31337, "evm-receipts-v1")
	cfg := config.Config{ChainID: 31337, ChainProfile: chain, FlashExecutorAddress: addr(50)}
	m := registry.Market{Version: 1, Chain: 31337, Assets: []registry.Asset{
		{Address: addr(1), Behavior: "erc20-standard-v1", Enabled: true, Observe: true, Route: true, Funding: true, Execution: true},
		{Address: addr(2), Behavior: "erc20-standard-v1", Enabled: true, Observe: true, Route: true, Execution: true},
	}, Deployments: []registry.Deployment{{ID: "uni", Protocol: registry.UniswapV3, Factory: addr(10), Router: addr(11), Quoter: addr(12), ExecutionAdapter: addr(13), FeeTiers: []uint32{500}, Enabled: true, Discovery: true}}}
	ps := []pools.Pool{
		{Address: addr(100), Token0: addr(1), Token1: addr(2), DEX: pools.UniswapV3, Fee: 500, DeploymentID: "uni", Protocol: registry.UniswapV3, Factory: addr(10)},
		{Address: addr(101), Token0: addr(1), Token1: addr(2), DEX: pools.UniswapV3, Fee: 500, DeploymentID: "uni", Protocol: registry.UniswapV3, Factory: addr(10)},
	}
	for _, tc := range []struct{ providers, hops, want int }{{1, 2, 2}, {2, 2, 4}, {2, 3, 0}} {
		f := registry.FundingConfig{Version: 1, Chain: 31337, Providers: []registry.FundingProvider{
			{ID: "aave", Deployment: addr(40), Adapter: registry.AaveV3, Enabled: true, Assets: []registry.FundingAsset{{Address: addr(1)}}},
			{ID: "credit", Deployment: addr(41), Adapter: registry.FixtureCredit, Enabled: true, Assets: []registry.FundingAsset{{Address: addr(1)}}},
		}}
		f.Providers = f.Providers[:tc.providers]
		r := registry.RoutingConfig{Version: 1, Chain: 31337, MinHops: tc.hops, MaxHops: tc.hops, MaxCandidates: 100, MaxWork: 1000, ByteBudget: 32 << 20}
		mc, err := config.WithTradingRegistry(config.MarketConfig{}, &m, &f, &r, cfg.ChainID)
		if err != nil {
			t.Fatal(err)
		}
		dep, _, err := v2Deployment(cfg, mc)
		if err != nil {
			t.Fatal(err)
		}
		state, err := market.OpenCanonicalState(filepath.Join(t.TempDir(), "state.json"), cfg.ChainID, dep, m03StateSource{})
		if err != nil {
			t.Fatal(err)
		}
		d, err := newV2Daemon(cfg, mc, nil, t.TempDir(), v2Services{State: state})
		if err != nil {
			t.Fatal(err)
		}
		if err = d.configure(ps); err != nil {
			t.Fatal(err)
		}
		head := market.HeadObservation{Number: 10, Hash: common.Hash{1}, At: time.Now()}
		if err = d.engine.Ingest(context.Background(), head, ps, d.policy, market.OfflineEconomics{Now: time.Now()}); err != nil {
			t.Fatal(err)
		}
		complete := false
		for i := 0; i < 20; i++ {
			cycle, err := d.engine.PlanCycle(context.Background(), 16, optimizer.NewSizeBudget(128))
			if err != nil {
				t.Fatal(err)
			}
			if cycle.Discovery.EnumerationComplete {
				if cycle.Discovery.Indexed != tc.want {
					t.Fatalf("providers=%d hops=%d: indexed=%d want=%d", tc.providers, tc.hops, cycle.Discovery.Indexed, tc.want)
				}
				if len(cycle.Plans) != 0 {
					t.Fatal("unqualified fixture produced a plan")
				}
				complete = true
				break
			}
		}
		if !complete {
			t.Fatal("enumeration did not complete")
		}
	}
}
