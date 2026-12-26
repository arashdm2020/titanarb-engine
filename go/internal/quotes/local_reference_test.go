package quotes

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/titanarb/titanarb-go/internal/dex"
)

func TestLocalV3PoolReference(t *testing.T) {
	code := os.Getenv("TITANARB_P06_REFERENCE_HEX")
	if code == "" {
		t.Skip("set TITANARB_P06_REFERENCE_HEX in the upstream reference directory")
	}
	state := localFixture()
	state.Pool.Fee = 10000
	engine, err := NewOfflineV3(state)
	if err != nil {
		t.Fatal(err)
	}
	var input [][]any
	var requests []LocalRequest
	for _, left := range []bool{false, true} {
		for _, distance := range []int{0, 1, 199, 200, 201, 400, 500, 600, 601, 12000} {
			tick := distance
			in, out := state.Pool.Token1, state.Pool.Token0
			if left {
				tick = -tick
				in, out = out, in
			}
			limit, _ := dex.SqrtRatioAtTick(tick)
			for _, amount := range []string{"0", "1", "2", "25", "500", "10000", "57896044618658097711785492504343953926634992332820282019728792003956564819967"} {
				raw, _ := new(big.Int).SetString(amount, 10)
				input = append(input, []any{left, amount, limit.String()})
				requests = append(requests, LocalRequest{TokenIn: in, TokenOut: out, AmountIn: raw, PriceLimit: limit})
			}
		}
	}
	random := rand.New(rand.NewSource(60602))
	for i := 0; i < 2048; i++ {
		left := random.Intn(2) == 0
		tick := 1 + random.Intn(1800)
		in, out := state.Pool.Token1, state.Pool.Token0
		if left {
			tick = -tick
			in, out = out, in
		}
		limit, _ := dex.SqrtRatioAtTick(tick)
		amount := new(big.Int).SetUint64(uint64(random.Intn(5000) + 1))
		input = append(input, []any{left, amount.String(), limit.String()})
		requests = append(requests, LocalRequest{TokenIn: in, TokenOut: out, AmountIn: amount, PriceLimit: limit})
	}
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "requests.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join("..", "..", "..", "docs", "v2", "evidence", "P06", "pool-runner.cjs"), filepath.Dir(code), path)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pool EVM: %v %s", err, output)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) != len(requests) {
		t.Fatalf("EVM results=%d want=%d", len(lines), len(requests))
	}
	var reverts int
	for i, req := range requests {
		want := strings.TrimSpace(lines[i])
		result, err := engine.QuoteExactInput(context.Background(), req)
		if want == "revert" && err != nil {
			reverts++
			continue
		}
		if err != nil || want == "revert" {
			t.Fatalf("case %d: Go=%v EVM=%s", i, err, want)
		}
		body, err := hex.DecodeString(want)
		if err != nil || len(body) != 160 {
			t.Fatalf("case %d: invalid EVM response", i)
		}
		tick := big.NewInt(int64(result.FinalTick))
		if tick.Sign() < 0 {
			tick.Add(tick, new(big.Int).Lsh(big.NewInt(1), 256))
		}
		for j, num := range []*big.Int{result.InputConsumed, result.AmountOut, result.FinalPrice, tick, result.FinalLiquidity} {
			reference := new(big.Int).SetBytes(body[j*32 : (j+1)*32])
			if reference.Cmp(num) != 0 {
				t.Fatalf("case %d field %d: Go=%s EVM=%s", i, j, num, reference)
			}
		}
	}
	t.Logf("%d full pool cases, %d matching pool reverts", len(requests), reverts)
}
