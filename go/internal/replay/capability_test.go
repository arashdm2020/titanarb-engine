package replay

import (
	"context"
	"errors"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

func TestProbeCapabilities(t *testing.T) {
	for _, tt := range []struct {
		name   string
		chain  uint64
		fault  string
		budget uint64
		want   string
	}{
		{"second EVM chain", 8453, "", 32, "verified"},
		{"chain mismatch", 42161, "chain", 32, "chain_mismatch"},
		{"canonical mismatch", 42161, "hash", 32, "canonical_mismatch"},
		{"pruned state", 42161, "pruned", 32, "historical_state_unavailable"},
		{"unsupported parameters", 42161, "params", 32, "unsupported_parameters"},
		{"unsupported tracer", 42161, "method", 32, "unsupported_method"},
		{"inconsistent state", 42161, "inconsistent", 32, "inconsistent_state"},
		{"budget", 42161, "", 2, "budget_exhausted"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(tt.chain)
			old, current := f.headers[100], f.headers[102]
			m := Manifest{Plan: f.plan, First: refPointer(old.ref()), Last: refPointer(old.ref()), CapturedBlocks: 1}
			m.Plan.Last = m.Plan.First
			recent := current.ref().Anchor
			token := common.HexToAddress("0x10")
			pool := common.HexToAddress("0x20")
			oldValue, currentValue := hexutil.Bytes{7}, hexutil.Bytes{8}
			slot, value := testHash(2), testHash(3)
			plan := CapabilityPlan{Manifest: m, Recent: &recent, Token: StateCall{To: token, Data: hexutil.Bytes{1, 2, 3, 4}}, Decimals: 18,
				Pool:           StateCall{To: pool, Data: hexutil.Bytes{4, 3, 2, 1}},
				PoolReferences: []StateReference{{old.ref().Anchor, oldValue, "independent-fixture"}, {recent, currentValue, "independent-fixture"}},
				Prestate:       &PrestateReference{old.Transactions[0], pool, slot, value, "independent-fixture"}}
			f.before = func(method string, args []any, out any) (bool, error) {
				switch method {
				case "eth_chainId":
					if tt.fault == "chain" {
						return true, copyRPC(out, hexutil.Uint64(1))
					}
				case "eth_getBlockByNumber":
					if tt.fault == "hash" {
						wrong := *old
						wrong.Hash = testHash(999)
						return true, copyRPC(out, &wrong)
					}
				case "eth_getBlockByHash":
					for _, h := range f.headers {
						if h.Hash == args[0] {
							return true, copyRPC(out, h)
						}
					}
				case "eth_call":
					pinned := false
					historical := args[1] == "0x64"
					if selector, ok := args[1].(map[string]any); ok {
						pinned = selector["requireCanonical"] == true
						historical = selector["blockHash"] == old.Hash
					}
					if historical && tt.fault == "pruned" {
						return true, &rpc.Error{Kind: rpc.RPC, RPCCode: -32000, RPCMessage: "historical state is not available", Err: errors.New("mock")}
					}
					if pinned && tt.fault == "params" {
						return true, &rpc.Error{Kind: rpc.RPC, RPCCode: -32602, Err: errors.New("mock")}
					}
					if args[0].(map[string]any)["to"] == token {
						data := make(hexutil.Bytes, 32)
						data[31] = 18
						return true, copyRPC(out, data)
					}
					if !pinned && tt.fault == "inconsistent" {
						return true, copyRPC(out, hexutil.Bytes{9})
					}
					if historical {
						return true, copyRPC(out, oldValue)
					}
					return true, copyRPC(out, currentValue)
				case "debug_traceTransaction":
					if tt.fault == "method" {
						return true, &rpc.Error{Kind: rpc.RPC, RPCCode: -32601, Err: errors.New("mock")}
					}
					return true, copyRPC(out, map[common.Address]any{pool: map[string]any{"storage": map[common.Hash]common.Hash{slot: value}}})
				}
				return false, nil
			}
			result, err := ProbeCapabilities(context.Background(), f, "fixture", tt.budget, plan)
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, row := range result.Checks {
				found = found || row.Status == tt.want
			}
			if !found || result.Requests > tt.budget {
				t.Fatalf("missing classification or exceeded budget: %+v", result)
			}
			if tt.fault == "" && tt.budget == 32 && (!result.CanonicalState || !result.PrestateVerified) {
				t.Fatalf("portable positive fixture: %+v", result)
			}
			if tt.fault != "" && tt.fault != "method" && result.CanonicalState {
				t.Fatalf("qualified inconsistent state")
			}
		})
	}
}

func refPointer(ref BlockRef) *BlockRef { return &ref }

func TestCapabilityTransportClassification(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&rpc.Error{Kind: rpc.HTTP, HTTPStatus: 429, Err: errors.New("mock")}, "rate_limited"},
		{&rpc.Error{Kind: rpc.HTTP, HTTPStatus: 403, RPCCode: -32602, Err: errors.New("mock")}, "access_denied"},
		{context.DeadlineExceeded, "timeout"},
		{&rpc.Error{Kind: rpc.Network, Err: errors.New("mock")}, "transport_failure"},
	} {
		if got := capabilityStatus(tc.err); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
}
