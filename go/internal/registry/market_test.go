package registry

import (
	"fmt"
	"testing"
)

func testAddress(n int) string { return fmt.Sprintf("0x%040x", n) }
func TestMarketValidationAndRoles(t *testing.T) {
	m := Market{Version: 1, Chain: 31337, AavePool: testAddress(50),
		Assets: []Asset{
			{Address: testAddress(1), Symbol: "SAME", Decimals: 6, Enabled: true, Behavior: "erc20-standard-v1", Observe: true, Route: true, Funding: true, Execution: true},
			{Address: testAddress(2), Symbol: "SAME", Decimals: 18, Enabled: true, Behavior: "erc20-standard-v1", Observe: true, Route: true, Execution: true, Restrictions: []string{"no_execution"}},
		},
		Deployments: []Deployment{{ID: "one", Protocol: UniswapV3, Factory: testAddress(10), Router: testAddress(11),
			Quoter: testAddress(12), ExecutionAdapter: testAddress(13), FeeTiers: []uint32{500}, Enabled: true, Discovery: true},
			{ID: "two", Protocol: UniswapV3, Factory: testAddress(20), Router: testAddress(21), Quoter: testAddress(22),
				ExecutionAdapter: testAddress(23), FeeTiers: []uint32{500}, Enabled: true, Discovery: true}},
		Pools: []Pool{{Address: testAddress(30), Deployment: "one", Token0: testAddress(1), Token1: testAddress(2), Fee: 500, Enabled: true}}}
	if err := m.Validate(31337); err != nil {
		t.Fatal(err)
	}
	if m.Assets[1].Has("execution") || !m.Assets[1].Has("route") {
		t.Fatal("restriction lost")
	}
	for _, mutate := range []func(*Market){
		func(x *Market) { x.Chain = 1 },
		func(x *Market) { x.Assets[1].Address = x.Assets[0].Address },
		func(x *Market) { x.Assets[0].Behavior = "rebasing" },
		func(x *Market) { x.Deployments[0].Protocol = "unknown" },
		func(x *Market) { x.Deployments[0].Factory = "bad" },
		func(x *Market) { x.Pools[0].Fee = 3000 },
		func(x *Market) { x.Pools[0].Deployment = "missing" },
	} {
		x := m
		x.Assets = append([]Asset(nil), m.Assets...)
		x.Deployments = append([]Deployment(nil), m.Deployments...)
		x.Pools = append([]Pool(nil), m.Pools...)
		mutate(&x)
		if x.Validate(31337) == nil {
			t.Fatal("invalid registry accepted", x)
		}
	}
}

func TestMarketDiscoveryProbeBudget(t *testing.T) {
	m := Market{Version: 1, Chain: 31337, AavePool: testAddress(500)}
	for i := 1; i <= 64; i++ {
		m.Assets = append(m.Assets, Asset{Address: testAddress(i), Behavior: "erc20-standard-v1", Enabled: true, Observe: true})
	}
	for i := 0; i < 5; i++ {
		m.Deployments = append(m.Deployments, Deployment{ID: fmt.Sprint(i), Protocol: UniswapV3,
			Factory: testAddress(100 + i*4), Router: testAddress(101 + i*4), Quoter: testAddress(102 + i*4),
			ExecutionAdapter: testAddress(103 + i*4), FeeTiers: []uint32{500}, Enabled: true, Discovery: true})
	}
	if m.Validate(31337) == nil {
		t.Fatal("unbounded discovery accepted")
	}
	m.Deployments = m.Deployments[:4]
	if err := m.Validate(31337); err != nil {
		t.Fatal(err)
	}
}
