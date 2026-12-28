package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/titanarb/titanarb-go/internal/config"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/pools"
)

func TestV2DaemonUnqualifiedAndTopologyReuse(t *testing.T) {
	mc, err := config.LoadMarketConfig(filepath.Join("..", "..", "..", "config", "arbitrum.json"))
	if err != nil {
		t.Fatal(err)
	}
	profile, err := config.ResolveChainProfile(42161, "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{ChainID: 42161, ChainProfile: profile, FlashExecutorAddress: "0x1111111111111111111111111111111111111111",
		UniswapV3Adapter: "0x2222222222222222222222222222222222222222", CamelotV3Adapter: "0x3333333333333333333333333333333333333333"}
	d, err := newV2Daemon(cfg, mc, nil, t.TempDir(), v2Services{})
	if err != nil {
		t.Fatal(err)
	}
	ps := []pools.Pool{{Address: "0x4444444444444444444444444444444444444444", Token0: "0x5555555555555555555555555555555555555555", Token1: "0x6666666666666666666666666666666666666666", DEX: pools.UniswapV3, Fee: 500}}
	if err = d.configure(ps); err != nil {
		t.Fatal(err)
	}
	first := d.engine
	if err = d.configure(ps); err != nil || d.engine != first {
		t.Fatal("unchanged topology not reused", err)
	}
	ps[0].Fee = 3000
	if err = d.configure(ps); err != nil || d.engine == first {
		t.Fatal("changed topology not replaced", err)
	}
	if d.session != nil {
		t.Fatal("unexpected execution session")
	}
	if _, err = (unavailableV2Evidence{}).Sizing(context.Background(), market.RouteEvaluationID{}, funding.Source{}); err == nil {
		t.Fatal("unqualified sizing accepted")
	}
}
