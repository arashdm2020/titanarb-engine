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
	"reflect"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
)

func TestAlgebraV19PublishedPoolAddress(t *testing.T) {
	deployer := common.HexToAddress("0x6Dd3FB9653B10e806650F107C3B5A0a6fF974F65")
	weth := common.HexToAddress("0x82aF49447D8a07e3bd95BD0d56f35241523fBab1")
	usdt := common.HexToAddress("0xFd086bC7CD5C481DCC9C85ebE478A1C0b69FCbb9")
	salt := crypto.Keccak256Hash(common.LeftPadBytes(weth.Bytes(), 32), common.LeftPadBytes(usdt.Bytes(), 32))
	if address := crypto.CreateAddress2(deployer, salt, AlgebraV19ReferenceHash().Bytes()); address != common.HexToAddress("0x7CcCBA38E2D959fe135e79AEBB57CCb27B128358") {
		t.Fatal(address)
	}
}

func TestAlgebraV19PoolReference(t *testing.T) {
	artifact, toolDir := os.Getenv("TITANARB_P062_ARTIFACT"), os.Getenv("TITANARB_P062_NODE_TOOLS")
	if artifact == "" || toolDir == "" {
		t.Skip("set TITANARB_P062_ARTIFACT and TITANARB_P062_NODE_TOOLS")
	}
	var inputs [][]any
	var quotes []struct {
		left          bool
		amount, price *big.Int
		seconds       int
	}
	add := func(left bool, tick int, amount *big.Int, seconds int) {
		price, _ := dex.SqrtRatioAtTick(tick)
		inputs = append(inputs, []any{left, amount.String(), price.String(), seconds})
		quotes = append(quotes, struct {
			left          bool
			amount, price *big.Int
			seconds       int
		}{left, amount, price, seconds})
	}
	maxAmount := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 255), big.NewInt(1))
	for _, seconds := range []int{0, 30, 3600, 86399, 86400} {
		for _, left := range []bool{false, true} {
			for _, distance := range []int{1, 24, 60, 120, 180, 256, 340} {
				tick := distance
				if left {
					tick = -tick
				}
				for _, amount := range []*big.Int{big.NewInt(0), big.NewInt(1), big.NewInt(150), big.NewInt(2_000_000), maxAmount} {
					add(left, tick, amount, seconds)
				}
			}
		}
	}
	random := rand.New(rand.NewSource(60622))
	for i := 0; i < 4096; i++ {
		left := random.Intn(2) == 0
		tick := 60 + random.Intn(300)
		if left {
			tick = -tick
		}
		seconds := random.Intn(4000)
		if i%4 == 0 {
			seconds = []int{86399, 86400, 86401, 172800}[(i/4)%4]
		}
		add(left, tick, big.NewInt(1+random.Int63n(600_000)), seconds)
	}
	raw, err := json.Marshal(inputs)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "requests.json")
	if err = os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("node", filepath.Join("..", "..", "..", "docs", "v2", "evidence", "P06.2", "pool-runner.cjs"), toolDir, artifact, file)
	output, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Algebra EVM: %v %s", err, output)
	}
	lines := strings.Split(strings.TrimSpace(string(output)), "\n")
	if len(lines) != len(quotes)+1 {
		t.Fatalf("unexpected pool response count %d", len(lines))
	}
	var snap struct {
		Pool, Operator, Liquidity, InBlockVolume string
		Pre, Words, Old                          []string
		Ticks                                    [][]string
		TickIndexes                              []int
		Zto, Otz                                 []uint64
	}
	if err := json.Unmarshal([]byte(lines[0]), &snap); err != nil {
		t.Fatal(err)
	}
	u := func(s string) *big.Int {
		t.Helper()
		value, ok := new(big.Int).SetString(s, 16)
		if !ok {
			t.Fatalf("invalid EVM integer %q", s)
		}
		return value
	}
	signed := func(s string) *big.Int {
		value, err := hex.DecodeString(s)
		if err != nil || len(value) != 32 {
			t.Fatal("invalid signed value", s)
		}
		return dex.WordInt(value)
	}
	config := func(w []uint64) dex.AlgebraV19FeeConfig {
		return dex.AlgebraV19FeeConfig{Alpha1: uint16(w[0]), Alpha2: uint16(w[1]), Beta1: uint32(w[2]), Beta2: uint32(w[3]),
			Gamma1: uint16(w[4]), Gamma2: uint16(w[5]), VolumeBeta: uint32(w[6]), VolumeGamma: uint16(w[7]), BaseFee: uint16(w[8])}
	}
	state := localFixture()
	state.ProtocolVersion, state.ReferenceHash = AlgebraV19Directional, AlgebraV19ReferenceHash()
	state.Pool.DEX, state.Pool.Address = pools.CamelotV3, snap.Pool
	state.Pool.DeploymentID = "fixture-algebra"
	state.Pool.Protocol = AlgebraV19Directional
	state.Pool.Factory = "0x0000000000000000000000000000000000000020"
	state.Pool.MetadataBound = true
	state.Pool.SqrtPriceX96, state.Pool.Liquidity = u(snap.Pre[0]), u(snap.Liquidity)
	tick := int32(signed(snap.Pre[1]).Int64())
	state.Pool.CurrentTick = &tick
	witness := &pools.TickState{Hash: state.Block, Spacing: 1, FirstWord: -2}
	for _, word := range snap.Words {
		witness.Words = append(witness.Words, common.HexToHash(word))
	}
	for i, data := range snap.Ticks {
		witness.Ticks = append(witness.Ticks, pools.InitializedTick{Index: snap.TickIndexes[i], LiquidityGross: u(data[0]), LiquidityNet: signed(data[1])})
	}
	state.Pool.TickState = witness
	base := AlgebraFeeWitness{ChainID: state.ChainID, Deployment: state.Deployment, Block: state.Block, Generation: state.Generation,
		Pool: common.HexToAddress(snap.Pool), Operator: common.HexToAddress(snap.Operator),
		Verified: true, Unlocked: true, LastInitialized: true, LastTimestamp: uint32(u(snap.Old[1]).Uint64()), TickSpacing: 60,
		FeeZto: uint16(u(snap.Pre[2]).Uint64()), FeeOtz: uint16(u(snap.Pre[3]).Uint64()), TimepointIndex: uint16(u(snap.Pre[4]).Uint64())}
	var reverts, updates, directional int
	for i, item := range quotes {
		req := LocalRequest{TokenIn: state.Pool.Token1, TokenOut: state.Pool.Token0, AmountIn: item.amount, PriceLimit: item.price}
		if item.left {
			req.TokenIn, req.TokenOut = req.TokenOut, req.TokenIn
		}
		w := base
		line := strings.TrimSpace(lines[i+1])
		w.Timestamp = w.LastTimestamp + uint32(item.seconds)
		w.History = &AlgebraObservationHistory{
			ChainID: w.ChainID, Deployment: w.Deployment, Block: w.Block, Generation: w.Generation,
			Pool: w.Pool, Operator: w.Operator, Verified: true,
			Ring: dex.AlgebraRing{Index: w.TimepointIndex, Points: []dex.AlgebraTimepoint{{
				Initialized: true, Timestamp: w.LastTimestamp, TickCumulative: signed(snap.Old[2]).Int64(),
				SecondsPerLiquidity: u(snap.Old[3]), Volatility: u(snap.Old[4]),
				AverageTick: int32(signed(snap.Old[5]).Int64()), Volume: u(snap.Old[6]),
			}}},
			VolumeInBlock: u(snap.InBlockVolume), ConfigZto: config(snap.Zto), ConfigOtz: config(snap.Otz),
		}
		if line == "revert" {
			// Invalid amount or limit is checked by the kernel on the same
			// verified state. No post-write evidence exists on a revert.
			w.Timestamp = w.LastTimestamp
			q, err := NewBoundedOfflineAlgebra(state, w)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = q.QuoteDetailed(context.Background(), req); err == nil {
				t.Fatalf("case %d upstream reverted, Go accepted", i)
			}
			if _, err = sparseQuoteFixture(t, state, w).QuoteDetailed(context.Background(), req); err == nil {
				t.Fatalf("case %d upstream reverted, sparse quote accepted", i)
			}
			reverts++
			continue
		}
		var ref struct {
			Result, State, End []string
			Liquidity          string
		}
		if err := json.Unmarshal([]byte(line), &ref); err != nil {
			t.Fatal(err)
		}
		if item.seconds != 0 {
			updates++
		}
		q, err := NewBoundedOfflineAlgebra(state, w)
		if err != nil {
			t.Fatalf("case %d admission: %v", i, err)
		}
		got, err := q.QuoteDetailed(context.Background(), req)
		if err != nil {
			t.Fatalf("case %d quote: %v", i, err)
		}
		sparse, err := sparseQuoteFixture(t, state, w).QuoteDetailed(context.Background(), req)
		if err != nil || !reflect.DeepEqual(sparse, got) {
			t.Fatalf("case %d sparse/full quote difference: %v", i, err)
		}
		obs, err := dex.AlgebraReplayObservation(w.History.Ring, w.Timestamp, *state.Pool.CurrentTick,
			state.Pool.Liquidity, w.History.VolumeInBlock)
		if err != nil || len(ref.End) != 7 {
			t.Fatalf("case %d observation: %v", i, err)
		}
		end := obs.End
		endValues := []*big.Int{new(big.Int).SetUint64(uint64(end.Timestamp)), big.NewInt(end.TickCumulative),
			end.SecondsPerLiquidity, end.Volatility, big.NewInt(int64(end.AverageTick)), end.Volume}
		for j, value := range endValues {
			want := u(ref.End[j+1])
			if j == 1 || j == 4 {
				want = signed(ref.End[j+1])
			}
			if value.Cmp(want) != 0 {
				t.Fatalf("case %d observation field %d: Go=%v EVM=%v", i, j, value, want)
			}
		}
		actual := []*big.Int{got.InputConsumed, got.AmountOut, got.FinalPrice, big.NewInt(int64(got.FinalTick)), got.FinalLiquidity,
			big.NewInt(int64(got.FeeZto)), big.NewInt(int64(got.FeeOtz)), big.NewInt(int64(got.TimepointIndex))}
		want := []*big.Int{u(ref.Result[0]), u(ref.Result[1]), u(ref.State[0]), signed(ref.State[1]), u(ref.Liquidity), u(ref.State[2]), u(ref.State[3]), u(ref.State[4])}
		for j, value := range actual {
			if value.Cmp(want[j]) != 0 {
				t.Fatalf("case %d field %d: Go=%v EVM=%v", i, j, value, want[j])
			}
		}
		if got.FeeZto != got.FeeOtz {
			directional++
		}
	}
	t.Logf("%d full pool cases, %d matching reverts, %d successful observation transitions, %d successful directional fee states", len(quotes), reverts, updates, directional)
}
