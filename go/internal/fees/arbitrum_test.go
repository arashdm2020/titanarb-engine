package fees

import (
	"context"
	"encoding/hex"
	"github.com/titanarb/titanarb-go/internal/dex"
	"math/big"
	"testing"
)

type fake struct{ responses map[string]string }

func (f fake) EthCall(_ context.Context, c map[string]string) (string, error) {
	return f.responses[c["to"]+"|"+c["data"]], nil
}
func words(v ...int64) string {
	r := "0x"
	for _, x := range v {
		r += hex.EncodeToString(dex.UintWord(big.NewInt(x)))
	}
	return r
}
func TestParityFormula(t *testing.T) {
	gas := "0x000000000000000000000000000000000000006C"
	feed := "0x0000000000000000000000000000000000000001"
	dead, _ := dex.AddressWord(feeDestination)
	payload := []byte{1, 2, 3}
	node := dex.DynamicBytesCall("gasEstimateComponents(address,bool,bytes)", [][]byte{dead, dex.BoolWord(false)}, payload)
	f := fake{map[string]string{gas + "|" + dex.StaticCall("getPricesInWei()"): words(10, 0, 0, 0, 0, 2), NodeInterface + "|" + node: words(0, 3, 4, 0), feed + "|" + dex.StaticCall("decimals()"): words(8), feed + "|" + dex.StaticCall("latestRoundData()"): words(1, 200000000000, 0, 0, 1)}}
	e, err := New(f, gas, feed, 1000).Estimate(context.Background(), 5, payload)
	if err != nil {
		t.Fatal(err)
	}
	if e.L2Cost.Cmp(big.NewInt(20)) != 0 || e.L1Cost.Cmp(big.NewInt(12)) != 0 || e.TotalWei.Cmp(big.NewInt(35)) != 0 {
		t.Fatalf("%+v", e)
	}
}

func TestRouteFeeDoesNotCountParentOrPriorityTwice(t *testing.T) {
	from := "0x0000000000000000000000000000000000000001"
	to := "0x0000000000000000000000000000000000000002"
	destination, _ := dex.AddressWord(to)
	payload := []byte{1, 2, 3, 4}
	node := dex.DynamicBytesCall("gasEstimateComponents(address,bool,bytes)", [][]byte{destination, dex.BoolWord(false)}, payload)
	f := fake{map[string]string{NodeInterface + "|" + node: words(100, 30, 2, 7)}}
	estimate, err := New(f, "", "", 1000).EstimateRoute(context.Background(), from, to, payload, 110, 12000, big.NewInt(3))
	if err != nil {
		t.Fatal(err)
	}
	if estimate.L2Cost.Int64() != 140 || estimate.L1Cost.Int64() != 60 ||
		estimate.GasLimit != 132 || estimate.FeeCap.Int64() != 4 ||
		estimate.TotalWei.Int64() != 528 || estimate.SafetyMarginWei.Int64() != 328 || estimate.Calibrated {
		t.Fatalf("unexpected route cost %+v", estimate)
	}
	for _, invalid := range []string{words(0, 0, 2, 7), words(100, 101, 2, 7), words(100, 30, 4, 7)} {
		f.responses[NodeInterface+"|"+node] = invalid
		if _, err := New(f, "", "", 1000).EstimateRoute(context.Background(), from, to, payload, 110, 12000, big.NewInt(3)); err == nil {
			t.Fatalf("accepted invalid route gas components")
		}
	}
}
