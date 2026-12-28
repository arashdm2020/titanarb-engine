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
	"strconv"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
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
	for i := 0; i < 8192; i++ {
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
	assertPoolReference(t, engine, requests, lines)
}

func assertPoolReference(t *testing.T, engine *Local, requests []LocalRequest, lines []string) {
	t.Helper()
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

func TestBoundedV3PoolReferences(t *testing.T) {
	code := os.Getenv("TITANARB_P06_REFERENCE_HEX")
	if code == "" {
		t.Skip("set TITANARB_P06_REFERENCE_HEX in the upstream reference directory")
	}
	for _, tier := range []struct {
		fee     uint32
		spacing int
	}{{100, 1}, {500, 10}, {3000, 60}, {10000, 200}} {
		t.Run(strconv.Itoa(tier.spacing), func(t *testing.T) {
			state := localFixture()
			state.Pool.Fee = tier.fee
			// Exercise the registry's explicit protocol identity against the
			// same independently executed Solidity pool reference.
			state.Pool.DeploymentID = "fixture-v3"
			state.Pool.Protocol = UniswapV3CoreV100
			state.Pool.Factory = "0x0000000000000000000000000000000000000010"
			state.Pool.MetadataBound = true
			s := tier.spacing
			ticks := []int{-3 * s, -2 * s, -s, s, 2 * s, 3 * s}
			var swaps [][]any
			var requests []LocalRequest
			add := func(left bool, distance int, amount int64) {
				in, out := state.Pool.Token1, state.Pool.Token0
				if left {
					in, out = out, in
					distance = -distance
				}
				price, _ := dex.SqrtRatioAtTick(distance)
				raw := big.NewInt(amount)
				swaps = append(swaps, []any{left, raw.String(), price.String()})
				requests = append(requests, LocalRequest{TokenIn: in, TokenOut: out, PriceLimit: price, AmountIn: raw})
			}
			for _, left := range []bool{false, true} {
				for _, distance := range []int{0, 1, s, 2 * s, 3 * s, 4 * s, 256 * s, 257 * s} {
					for _, amount := range []int64{0, 1, 25, 10000000} {
						add(left, distance, amount)
					}
				}
			}
			random := rand.New(rand.NewSource(int64(60611 + s)))
			for i := 0; i < 256; i++ {
				add(random.Intn(2) == 0, 1+random.Intn(300*s), 1+random.Int63n(10000))
			}
			raw, err := json.Marshal(map[string]any{"fee": tier.fee, "spacing": s, "firstWord": -2, "words": 4, "ticks": ticks, "swaps": swaps})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "requests.json")
			if err = os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("node", filepath.Join("..", "..", "..", "docs", "v2", "evidence", "P06", "pool-runner.cjs"), filepath.Dir(code), path)
			body, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("pool EVM: %v %s", err, body)
			}
			lines := strings.Split(strings.TrimSpace(string(body)), "\n")
			var evidence struct{ Words, Ticks []string }
			if err := json.Unmarshal([]byte(lines[0]), &evidence); err != nil || len(evidence.Words) != 4 || len(evidence.Ticks) != len(ticks) {
				t.Fatalf("invalid EVM witness %q: %v", lines[0], err)
			}
			witness := &pools.TickState{Hash: state.Block, Spacing: s, FirstWord: -2}
			for _, word := range evidence.Words {
				value, err := hex.DecodeString(word)
				if err != nil || len(value) != 32 {
					t.Fatal("invalid bitmap word", word)
				}
				witness.Words = append(witness.Words, common.BytesToHash(value))
			}
			for i, record := range evidence.Ticks {
				value, err := hex.DecodeString(record)
				if err != nil || len(value) != 64 {
					t.Fatal("invalid tick", record)
				}
				witness.Ticks = append(witness.Ticks, pools.InitializedTick{Index: ticks[i], LiquidityGross: dex.WordUint(value[:32]), LiquidityNet: dex.WordInt(value[32:])})
			}
			state.Pool.TickState = witness
			engine, err := NewBoundedOfflineV3(state)
			if err != nil {
				t.Fatal(err)
			}
			assertPoolReference(t, engine, requests, lines[1:])
		})
	}
}
