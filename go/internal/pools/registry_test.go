package pools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/registry"
)

func ra(n int) string { return fmt.Sprintf("0x%040x", n) }
func rw(n int) string { return fmt.Sprintf("0x%064x", n) }

type registryCaller struct{ wrongFactory bool }

func (c registryCaller) BlockNumber(context.Context) (uint64, error) { return 100, nil }
func (c registryCaller) EthCall(ctx context.Context, call map[string]string) (string, error) {
	to, data := strings.ToLower(call["to"]), call["data"]
	switch {
	case data == dex.StaticCall("decimals()"):
		if to == ra(1) {
			return rw(6), nil
		}
		if to == ra(2) {
			return rw(18), nil
		}
	case data[:10] == dex.StaticCall("getPool(address,address,uint24)", make([]byte, 32), make([]byte, 32), make([]byte, 32))[:10]:
		if c.wrongFactory {
			return rw(99), nil
		}
		if to == ra(10) {
			return rw(30), nil
		}
		if to == ra(20) {
			return rw(31), nil
		}
	case data[:10] == dex.StaticCall("poolByPair(address,address)", make([]byte, 32), make([]byte, 32))[:10]:
		if c.wrongFactory {
			return rw(99), nil
		}
		if to == ra(40) {
			return rw(41), nil
		}
	case data == dex.StaticCall("token0()"):
		return rw(1), nil
	case data == dex.StaticCall("token1()"):
		return rw(2), nil
	case data == dex.StaticCall("liquidity()"):
		return rw(1000), nil
	case data == dex.StaticCall("fee()"):
		return rw(500), nil
	case data == dex.StaticCall("slot0()"):
		return rw(1) + strings.TrimPrefix(rw(0), "0x"), nil
	case data == dex.StaticCall("globalState()"):
		return rw(1) + strings.TrimPrefix(rw(0), "0x"), nil
	}
	return "", errors.New("unexpected call")
}
func (c registryCaller) EthCallAt(ctx context.Context, call map[string]string, block string) (string, error) {
	if block != "0x64" {
		return "", errors.New("unexpected discovery block")
	}
	return c.EthCall(ctx, call)
}
func (c registryCaller) EthCallPinned(ctx context.Context, chain int64, h common.Hash, call map[string]string) (string, error) {
	return c.EthCall(ctx, call)
}
func testMarket() registry.Market {
	return registry.Market{Version: 1, Chain: 31337, AavePool: ra(50),
		Assets: []registry.Asset{{Address: ra(1), Symbol: "X", Decimals: 6, Enabled: true, Behavior: "erc20-standard-v1", Observe: true, Route: true, Funding: true, Execution: true},
			{Address: ra(2), Symbol: "X", Decimals: 18, Enabled: true, Behavior: "erc20-standard-v1", Observe: true, Route: true, Execution: true}},
		Deployments: []registry.Deployment{
			{ID: "first", Protocol: registry.UniswapV3, Factory: ra(10), Router: ra(11), Quoter: ra(12), ExecutionAdapter: ra(13), FeeTiers: []uint32{500}, Enabled: true, Discovery: true},
			{ID: "second", Protocol: registry.UniswapV3, Factory: ra(20), Router: ra(21), Quoter: ra(22), ExecutionAdapter: ra(23), FeeTiers: []uint32{500}, Enabled: true, Discovery: true}},
	}
}
func TestRegistryDiscoveryAndPinnedAssociation(t *testing.T) {
	ctx := context.Background()
	m := testMarket()
	r, err := NewRegistryDiscoverer(registryCaller{}, m)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := r.DiscoverPairAt(ctx, ra(1), ra(2), 100)
	if err != nil || len(ps) != 2 || ps[0].DeploymentID == ps[1].DeploymentID {
		t.Fatal(ps, err)
	}
	if !ps[0].ExecutionRestricted {
		t.Fatal("unapproved deployment enabled execution")
	}
	if _, err = ReadPinnedCore(ctx, registryCaller{}, 31337, common.Hash{1}, ps[0], true); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadPinnedCore(ctx, registryCaller{wrongFactory: true}, 31337, common.Hash{1}, ps[0], true); err == nil {
		t.Fatal("wrong factory accepted")
	}
	m.Pools = []registry.Pool{{Address: ra(30), Deployment: "first", Token0: ra(1), Token1: ra(2), Fee: 500, Enabled: false}}
	r, err = NewRegistryDiscoverer(registryCaller{}, m)
	if err != nil {
		t.Fatal(err)
	}
	ps, err = r.DiscoverPairAt(ctx, ra(1), ra(2), 100)
	if err != nil || len(ps) != 1 || ps[0].DeploymentID != "second" {
		t.Fatal(ps, err)
	}
	m.Pools[0].Enabled = true
	m.Pools[0].Quarantined = true
	r, _ = NewRegistryDiscoverer(registryCaller{}, m)
	ps, err = r.DiscoverPairAt(ctx, ra(1), ra(2), 100)
	if err != nil || len(ps) != 1 {
		t.Fatal(ps, err)
	}
	m.Deployments[0].ExecutionEnabled = true
	m.Pools[0].Quarantined = false
	r, _ = NewRegistryDiscoverer(registryCaller{}, m)
	ps, err = r.DiscoverPairAt(ctx, ra(1), ra(2), 100)
	if err != nil || len(ps) != 2 || !ps[0].ExecutionRestricted {
		t.Fatal("pool execution restriction lost", ps, err)
	}
	m.Pools[0].ExecutionEnabled = true
	r, _ = NewRegistryDiscoverer(registryCaller{}, m)
	ps, err = r.DiscoverPairAt(ctx, ra(1), ra(2), 100)
	if err != nil || len(ps) != 2 || ps[0].ExecutionRestricted {
		t.Fatal("explicit execution capability not reflected", ps, err)
	}
	m.Pools[0].Address = ra(99)
	m.Pools[0].Quarantined = false
	r, _ = NewRegistryDiscoverer(registryCaller{}, m)
	if _, err = r.DiscoverPairAt(ctx, ra(1), ra(2), 100); err == nil {
		t.Fatal("missing registered pool accepted")
	}
}

func TestRegistryAlgebraCoreWithoutTickQualification(t *testing.T) {
	m := testMarket()
	m.Deployments = []registry.Deployment{{ID: "algebra", Protocol: registry.AlgebraV19, Factory: ra(40), Router: ra(42), Quoter: ra(43), ExecutionAdapter: ra(44), Enabled: true, Discovery: true}}
	r, err := NewRegistryDiscoverer(registryCaller{}, m)
	if err != nil {
		t.Fatal(err)
	}
	ps, err := r.DiscoverPairAt(context.Background(), ra(1), ra(2), 100)
	if err != nil || len(ps) != 1 || ps[0].ProtocolVersion() != registry.AlgebraV19 {
		t.Fatal(ps, err)
	}
	if _, err = ReadPinnedCore(context.Background(), registryCaller{}, 31337, common.Hash{1}, ps[0], true); err != nil {
		t.Fatal(err)
	}
	if _, err = ReadPinnedCore(context.Background(), registryCaller{wrongFactory: true}, 31337, common.Hash{1}, ps[0], true); err == nil {
		t.Fatal("wrong Algebra factory accepted")
	}
}
