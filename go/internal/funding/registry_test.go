package funding

import (
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/registry"
)

func TestFundingModelsAndRevisionSafety(t *testing.T) {
	addr := func(n int64) string { return common.BigToAddress(big.NewInt(n)).Hex() }
	cfg := registry.FundingConfig{Version: 1, Chain: 77, Providers: []registry.FundingProvider{
		{ID: "flash", Deployment: addr(10), Adapter: registry.AaveV3, Enabled: true, ExecutionEnabled: true,
			Assets: []registry.FundingAsset{{Address: addr(1), MinRaw: "10", MaxRaw: "1000"}}},
		{ID: "credit", Deployment: addr(11), Adapter: registry.FixtureCredit, Enabled: true,
			Assets: []registry.FundingAsset{{Address: addr(1)}}},
	}}
	m := &registry.Market{Assets: []registry.Asset{{Address: addr(1)}}}
	if err := cfg.Validate(77, m); err != nil {
		t.Fatal(err)
	}
	src := Sources(cfg)
	if len(src) != 2 || src[0].ID == src[1].ID || src[0].Asset != src[1].Asset {
		t.Fatal(src)
	}
	now, block, policy := time.Unix(1000, 0), common.Hash{1}, common.Hash{2}
	e := Evidence{Chain: 77, Provider: src[0].Deployment, Asset: src[0].Asset, Source: src[0].ID,
		Revision: src[0].Revision, Block: block, Policy: policy, Provenance: common.Hash{3},
		Expires: now.Add(time.Minute), Verified: true, DependenciesVerified: true, Active: true, FlashEnabled: true, Allowed: true,
		Available: big.NewInt(500), PolicyCap: big.NewInt(400), RiskCap: big.NewInt(300), PremiumBPS: 5}
	if err := Validate(src[0], e, 77, block, policy, now); err != nil {
		t.Fatal(err)
	}
	lo, hi, err := Bounds(src[0], e, big.NewInt(1), big.NewInt(999))
	if err != nil || lo.Int64() != 10 || hi.Int64() != 300 {
		t.Fatal(lo, hi, err)
	}
	q, err := Prepare(src[0], e, big.NewInt(10001), 77, block, policy, now)
	if err == nil || q.Fee != nil {
		t.Fatal("capacity bypass")
	}
	q, err = Prepare(src[0], e, big.NewInt(101), 77, block, policy, now)
	if err != nil || q.Fee.Int64() != 1 || q.Repayment.Int64() != 102 {
		t.Fatal(q, err)
	}
	stale := e
	stale.Expires = now
	if Validate(src[0], stale, 77, block, policy, now) == nil {
		t.Fatal("stale evidence")
	}
	wrong := e
	wrong.Source = src[1].ID
	if Validate(src[0], wrong, 77, block, policy, now) == nil {
		t.Fatal("source substitution")
	}
	shared := e
	shared.DependentPools = []common.Address{common.HexToAddress(addr(90))}
	if Validate(src[0], shared, 77, block, policy, now) != nil ||
		!Conflicts(src[0], shared, shared.DependentPools[0]) || Conflicts(src[0], shared, common.HexToAddress(addr(91))) {
		t.Fatal("shared liquidity dependency")
	}
	if !VerifySettlement(registry.AaveV3, big.NewInt(100), big.NewInt(101), big.NewInt(101)) ||
		VerifySettlement(registry.AaveV3, big.NewInt(100), big.NewInt(101), big.NewInt(102)) ||
		VerifySettlement(registry.FixtureCredit, big.NewInt(100), big.NewInt(101), big.NewInt(101)) {
		t.Fatal("settlement capability or obligation bypass")
	}
	credit := e
	credit.Provider, credit.Source = src[1].Deployment, src[1].ID
	credit.CreditEnabled, credit.FlashEnabled, credit.FlatFee = true, false, big.NewInt(7)
	model, _ := Model(src[1].Adapter)
	cq, err := model.Quote(credit, big.NewInt(101))
	if err != nil || cq.Fee.Int64() != 8 || cq.Repayment.Int64() != 109 {
		t.Fatal(cq, err)
	}
	if _, err := Prepare(src[1], credit, big.NewInt(101), 77, block, policy, now); err == nil {
		t.Fatal("fixture execution enabled")
	}
	cfg.Providers[0].Enabled = false
	next := Sources(cfg)
	if len(next) != 1 || next[0].Revision == src[0].Revision || Validate(next[0], credit, 77, block, policy, now) == nil {
		t.Fatal("revision did not invalidate old evidence")
	}
	cfg.Providers[1].ExecutionEnabled = true
	if cfg.Validate(77, m) == nil {
		t.Fatal("fixture execution configuration accepted")
	}
}

func TestRoutingConfigRejectsUnsupportedAndDuplicateLimits(t *testing.T) {
	m := &registry.Market{Deployments: []registry.Deployment{{ID: "one"}}}
	r := registry.RoutingConfig{Version: 1, Chain: 77, MinHops: 2, MaxHops: 4, MaxCandidates: 100,
		MaxWork: 1000, ByteBudget: 1 << 20, PoolReuse: "forbid", Deployments: []string{"one"}}
	if err := r.Validate(77, m); err != nil {
		t.Fatal(err)
	}
	r.Deployments = []string{"one", "one"}
	if r.Validate(77, m) == nil {
		t.Fatal("duplicate deployment filter")
	}
	r.Deployments = nil
	r.PoolReuse = "allow"
	if r.Validate(77, m) == nil {
		t.Fatal("unmodeled pool reuse")
	}
	r.PoolReuse, r.MaxHops = "forbid", 5
	if r.Validate(77, m) == nil {
		t.Fatal("unsupported executor length")
	}
}
