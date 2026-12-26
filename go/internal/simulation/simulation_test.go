package simulation

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"time"

	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/fees"
	"math/big"
	"testing"

	"github.com/titanarb/titanarb-go/internal/rpc"
)

func TestP04ScreeningEstimatePreservesContractRevert(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"error":{"code":3,"message":"execution reverted","data":"0x12345678"}}`)
	}))
	defer server.Close()
	c := rpc.New(server.URL, time.Second, 2, nil)
	_, err := Estimate(context.Background(), c, fees.New(c, "", "", 10_000), "0x1", "0x2", []byte{1, 2, 3, 4}, 10_000)
	var remote *rpc.Error
	if !errors.As(err, &remote) || string(remote.RPCData) != `"0x12345678"` || calls.Load() != 1 ||
		rpc.DecisionReason(err, decisiontrace.UnknownGas) != decisiontrace.SimulationRevert {
		t.Fatalf("estimate err=%v calls=%d", err, calls.Load())
	}
}

type fakeClient struct {
	called, estimated bool
	err               error
}

func (f *fakeClient) EthCall(context.Context, map[string]string) (string, error) {
	f.called = true
	return "0x", f.err
}
func (f *fakeClient) EstimateGas(context.Context, rpc.CallMessage) (uint64, error) {
	f.estimated = true
	return 1, f.err
}
func (f *fakeClient) GasPrice(context.Context) (*big.Int, error) { return big.NewInt(1), nil }
func TestCallFailurePreventsEstimate(t *testing.T) {
	f := &fakeClient{err: errors.New("revert")}
	_, err := Simulate(context.Background(), f, nil, "0x1", "0x2", []byte{1, 2, 3, 4}, 10_000)
	if err == nil || f.estimated {
		t.Fatal("estimate must not run after eth_call failure")
	}
}
