package pools

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
)

type auditTickRPC struct {
	t       *testing.T
	hash    common.Hash
	missing bool
	calls   int
}

func (a *auditTickRPC) EthCallPinned(_ context.Context, chain int64, h common.Hash, call map[string]string) (string, error) {
	a.calls++
	if chain != 998 || h != a.hash {
		a.t.Fatal("unpinned call")
	}
	data := call["data"]
	word := func(n *big.Int) string {
		x := new(big.Int).Set(n)
		if x.Sign() < 0 {
			x.Add(x, new(big.Int).Lsh(big.NewInt(1), 256))
		}
		return fmt.Sprintf("%064x", x)
	}
	if data == dex.StaticCall("tickSpacing()") {
		return "0x" + word(big.NewInt(200)), nil
	}
	if strings.HasPrefix(data, dex.StaticCall("tickBitmap(int16)")) {
		if a.missing {
			return "0x", nil
		}
		arg := data[len(data)-64:]
		n, _ := new(big.Int).SetString(arg, 16)
		if n.Bit(255) == 1 {
			n.Sub(n, new(big.Int).Lsh(big.NewInt(1), 256))
		}
		b := new(big.Int)
		if n.Int64() == -1 {
			b.SetBit(b, 255, 1)
		}
		if n.Sign() == 0 {
			b.SetBit(b, 1, 1)
		}
		return "0x" + word(b), nil
	}
	if strings.HasPrefix(data, dex.StaticCall("ticks(int24)")) {
		n, _ := new(big.Int).SetString(data[len(data)-64:], 16)
		net := big.NewInt(-20)
		if n.Bit(255) == 1 {
			net.SetInt64(20)
		}
		out := "0x" + word(big.NewInt(20)) + word(net)
		for range 5 {
			out += word(big.NewInt(0))
		}
		out += word(big.NewInt(1))
		return out, nil
	}
	return "", fmt.Errorf("unexpected method")
}
func TestAuditPinnedInitializedTickWitness(t *testing.T) {
	tick := int32(0)
	hash := common.Hash{1}
	p := Pool{DEX: UniswapV3, Address: common.Address{1}.Hex(), CurrentTick: &tick, Liquidity: big.NewInt(20)}
	rpc := &auditTickRPC{t: t, hash: hash}
	s, err := ReadPinnedV3Ticks(context.Background(), rpc, 998, hash, p, 1, 10)
	if err != nil || s == nil || len(s.Ticks) != 2 || s.Ticks[0].Index != -200 || s.Ticks[1].Index != 200 || s.CompleteDomain() {
		t.Fatal(s, err)
	}
	if complete, err := s.Coverage(); err != nil || complete {
		t.Fatal(complete, err)
	}
	if s.Ticks[0].LiquidityNet.Int64() != 20 || s.Ticks[1].LiquidityNet.Int64() != -20 {
		t.Fatal("signed liquidity")
	}
	rpc.missing = true
	if _, err = ReadPinnedV3Ticks(context.Background(), rpc, 998, hash, p, 1, 10); err == nil {
		t.Fatal("missing bitmap accepted")
	}
	rpc.missing = false
	if s, err = ReadPinnedV3Ticks(context.Background(), rpc, 998, hash, p, 1, 1); err != nil || s != nil {
		t.Fatal("dense cap", err)
	}
	p.DEX = CamelotV3
	if _, err = ReadPinnedV3Ticks(context.Background(), rpc, 998, hash, p, 1, 10); err == nil {
		t.Fatal("unsupported venue")
	}
}
func TestAuditBitmapDomainBoundaries(t *testing.T) {
	for _, tc := range []struct{ spacing, words int }{{1, 6932}, {10, 694}, {60, 116}, {200, 36}} {
		// Arithmetic right shift is floor division for signed compressed ticks.
		first := (MinStateTick / tc.spacing) >> 8
		last := (MaxStateTick / tc.spacing) >> 8
		if last-first+1 != tc.words {
			t.Fatalf("spacing=%d words=%d", tc.spacing, last-first+1)
		}
		s := TickState{Hash: common.Hash{1}, Spacing: tc.spacing, FirstWord: first, Words: make([]common.Hash, tc.words)}
		if tc.words > MaxStateTickWords {
			if _, err := s.Coverage(); err == nil {
				t.Fatal("oversized witness accepted", tc)
			}
			s.Words = s.Words[:MaxStateTickWords]
			if complete, err := s.Coverage(); err != nil || complete {
				t.Fatal("bounded witness marked complete", tc, err)
			}
			continue
		}
		if complete, err := s.Coverage(); err != nil || !complete {
			t.Fatal(tc, err)
		}
		s.Words = s.Words[:len(s.Words)-1]
		if complete, err := s.Coverage(); err != nil || complete {
			t.Fatal("partial marked complete", tc, err)
		}
	}
}
