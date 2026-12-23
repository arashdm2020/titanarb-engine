package replay

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/fees"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

func TestHistoricalEconomicCausalityAndUnknowns(t *testing.T) {
	clock := time.Date(2024, 9, 4, 0, 0, 0, 0, time.UTC)
	asset := HistoricalAsset{Address: common.HexToAddress("0x20"), Decimals: "token", Round: "price", FeedDecimals: "scale", Description: "label", Label: "TEST / USD"}
	profile := &EconomicProfile{Assets: []HistoricalAsset{asset}, MaxPriceAgeSec: 60, Sequencer: "seq", SequencerGraceSec: 60}
	word := func(x int64) []byte { return big.NewInt(x).FillBytes(make([]byte, 32)) }
	round := func(value, at int64) []byte {
		var result []byte
		for _, n := range []int64{10, value, at, at, 10} {
			result = append(result, word(n)...)
		}
		return result
	}
	label := append(append(word(32), word(int64(len(asset.Label)))...), []byte(asset.Label)...)
	label = append(label, make([]byte, 96-len(label))...)
	for _, c := range []struct {
		priceAge  int64
		price     int64
		seqAnswer int64
		missing   bool
		want      string
	}{
		{60, 82_000_000, 0, false, ""},
		{61, 82_000_000, 0, false, "stale_price"},
		{-1, 82_000_000, 0, false, "future_round"},
		{1, 0, 0, false, "nonpositive_price"},
		{1, 82_000_000, 1, false, "sequencer_unqualified"},
		{1, 82_000_000, 0, true, "missing_round"},
	} {
		state := map[string]hexutil.Bytes{"token": word(6), "scale": word(8), "label": label,
			"seq": round(c.seqAnswer, clock.Unix()-1000)}
		if !c.missing {
			state["price"] = round(c.price, clock.Unix()-c.priceAge)
		}
		v := View{block: BlockRef{Anchor: Anchor{100, testHash(100)}, Time: clock}, row: record{State: state}, chainID: 8453, economics: profile}
		out, err := v.EconomicsAt(v.block.Anchor)
		if err != nil || out.USD[0].Unknown != c.want {
			t.Fatalf("historical price age %d: %+v %v", c.priceAge, out, err)
		}
		got := out.USD[0].Rate
		if c.want == "" {
			if got == nil || got.Asset.ChainID != 8453 || got.Asset.Decimals != 6 || got.USDBound.Cmp(big.NewRat(82, 100)) != 0 {
				t.Fatalf("economic rate precision/identity: %+v", got)
			}
		} else if got != nil {
			t.Fatal("unknown observation exposed a usable rate")
		}
		if _, err := v.EconomicsAt(Anchor{101, testHash(101)}); !errors.Is(err, ErrFuture) {
			t.Fatalf("future economic snapshot: %v", err)
		}
	}
}

func TestHistoricalNitroRouteFeeUsesExactCapturedCall(t *testing.T) {
	input := NitroRouteFeeInput{From: common.HexToAddress("0x20"), Destination: common.HexToAddress("0x30"),
		Calldata: []byte{1, 2, 3, 4}, MultiplierBPS: 10000, FeeCapWei: big.NewInt(2)}
	address, err := dex.AddressWord(input.Destination.Hex())
	if err != nil {
		t.Fatal(err)
	}
	data, err := hexutil.Decode(dex.DynamicBytesCall("gasEstimateComponents(address,bool,bytes)", [][]byte{address, dex.BoolWord(false)}, input.Calldata))
	if err != nil {
		t.Fatal(err)
	}
	var output []byte
	for _, value := range []int64{1000, 100, 2, 1} {
		output = append(output, big.NewInt(value).FillBytes(make([]byte, 32))...)
	}
	at := Anchor{100, testHash(100)}
	from := input.From
	v := View{block: BlockRef{Anchor: at, Time: time.Unix(1725453737, 0).UTC()},
		row:        record{State: map[string]hexutil.Bytes{"route": output}},
		stateCalls: []StateCall{{ID: "route", To: common.HexToAddress(fees.NodeInterface), From: &from, Data: data, Source: "pinned-node-interface"}}}
	fee, err := v.NitroRouteFeeAt(context.Background(), at, input)
	if err != nil || fee.Calibrated || fee.L1Cost.Cmp(big.NewInt(200)) != 0 || fee.L2Cost.Cmp(big.NewInt(1800)) != 0 || !fee.Timestamp.Equal(v.Now()) {
		t.Fatalf("historical fee components: %+v %v", fee, err)
	}
	input.From = common.HexToAddress("0x21")
	if _, err := v.NitroRouteFeeAt(context.Background(), at, input); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("different call sender reused historical evidence: %v", err)
	}
	if _, err := v.NitroRouteFeeAt(context.Background(), Anchor{101, testHash(101)}, input); !errors.Is(err, ErrFuture) {
		t.Fatalf("future route fee accepted: %v", err)
	}
}

func TestOptionalStateRecordsUnsupportedButStopsOnTransportFailure(t *testing.T) {
	for _, unavailable := range []error{
		&rpc.Error{Kind: rpc.RPC, RPCCode: -32601, Err: errors.New("unavailable")},
		&rpc.Error{Kind: rpc.Network, Err: errors.New("transport interrupted")},
	} {
		f := newFixture(42161)
		f.plan.StateCalls[0].Optional = true
		f.before = func(method string, _ []any, _ any) (bool, error) {
			if method == "eth_call" {
				return true, unavailable
			}
			return false, nil
		}
		s, err := Create(t.TempDir(), f.plan)
		if err != nil {
			t.Fatal(err)
		}
		m, err := capture(t, f, 100, s)
		if unavailable.(*rpc.Error).Kind == rpc.Network {
			if err == nil || m.CapturedBlocks != 0 {
				t.Fatalf("transport failure became optional data: %v", err)
			}
			continue
		}
		if err != nil || m.CapturedBlocks != 3 {
			t.Fatalf("optional unsupported state prevented capture: %v", err)
		}
		if err := s.Walk(context.Background(), func(v View) error {
			_, err := v.StateAt(v.Block().Anchor, "fixture_quote")
			if !errors.Is(err, ErrUnsupported) || len(v.row.MissingState) != 1 {
				t.Fatalf("unsupported state was not recorded: %v", err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
}
