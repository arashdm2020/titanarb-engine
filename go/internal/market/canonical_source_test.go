package market

import (
	"context"
	"encoding/json"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

func TestRPCStateHeaderRejectsUncommittedMetadata(t *testing.T) {
	hash, parent := fixtureHash(9), fixtureHash(8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1,
			"result": rpc.Block{Number: "0x1", Hash: hash.Hex(), ParentHash: parent.Hex(),
				ReceiptsRoot: types.EmptyReceiptsHash.Hex(), Transactions: []string{}}})
	}))
	defer server.Close()
	s := RPCStateSource{Client: rpc.New(server.URL, time.Second, 0, nil), ChainID: 998, ReceiptFormat: replay.EVMReceipts}
	if _, err := s.Header(context.Background(), hash); err == nil {
		t.Fatal("provider-reported hash accepted without a committed header")
	}
}

func TestP05RPCPinnedSourceCanonicalCommitments(t *testing.T) {
	parentHash := fixtureHash(100)
	makeHeader := func(n int64, parent common.Hash) *types.Header {
		return &types.Header{Number: big.NewInt(n), ParentHash: parent, UncleHash: types.EmptyUncleHash,
			TxHash: types.EmptyTxsHash, ReceiptHash: types.EmptyReceiptsHash, Difficulty: new(big.Int),
			GasLimit: 30_000_000, Time: uint64(n), Root: fixtureHash(99)}
	}
	firstHeader := makeHeader(1, parentHash)
	secondHeader := makeHeader(2, firstHeader.Hash())
	firstHash, secondHash := firstHeader.Hash(), secondHeader.Hash()
	full := func(h *types.Header) map[string]json.RawMessage {
		raw, err := json.Marshal(h)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]json.RawMessage
		if err = json.Unmarshal(raw, &out); err != nil {
			t.Fatal(err)
		}
		out["hash"], _ = json.Marshal(h.Hash())
		out["transactions"] = json.RawMessage(`[]`)
		return out
	}
	block := func(number string, hash, parent string) rpc.Block {
		return rpc.Block{Number: number, Hash: hash, ParentHash: parent, ReceiptsRoot: types.EmptyReceiptsHash.Hex(), Transactions: []string{}}
	}
	first, second := block("0x1", firstHash.Hex(), parentHash.Hex()), block("0x2", secondHash.Hex(), firstHash.Hex())
	var requests, chainChecks, pinned atomic.Int32
	var falseLog, wrongChain atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		var req struct {
			Method string
			Params []json.RawMessage
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad request", 400)
			return
		}
		var result any
		switch req.Method {
		case "eth_chainId":
			chainChecks.Add(1)
			result = "0x3e6"
			if wrongChain.Load() {
				result = "0x1"
			}
		case "eth_getBlockByHash", "eth_getBlockByNumber":
			var key string
			var expanded bool
			_ = json.Unmarshal(req.Params[0], &key)
			_ = json.Unmarshal(req.Params[1], &expanded)
			switch key {
			case first.Hash, first.Number:
				result = first
				if expanded {
					result = full(firstHeader)
				}
			case second.Hash, second.Number:
				result = second
				if expanded {
					result = full(secondHeader)
				}
			default:
				t.Error("unexpected block selector", key)
			}
		case "eth_getBlockReceipts":
			result = []types.Receipt{}
		case "eth_getLogs":
			var selector map[string]string
			_ = json.Unmarshal(req.Params[0], &selector)
			if selector["blockHash"] != first.Hash && selector["blockHash"] != second.Hash {
				t.Error("logs were not hash-pinned")
			}
			result = []types.Log{}
			if falseLog.Load() {
				result = []types.Log{{BlockHash: secondHash}}
			}
		case "eth_call":
			pinned.Add(1)
			var call map[string]string
			var selector struct {
				BlockHash        string
				RequireCanonical bool
			}
			_ = json.Unmarshal(req.Params[0], &call)
			_ = json.Unmarshal(req.Params[1], &selector)
			if (selector.BlockHash != first.Hash && selector.BlockHash != second.Hash) || !selector.RequireCanonical {
				t.Error("pool state was not hash-pinned")
			}
			values := map[string]uint64{dex.StaticCall("token0()"): 2, dex.StaticCall("token1()"): 3, dex.StaticCall("fee()"): 3000,
				dex.StaticCall("liquidity()"): 20, dex.StaticCall("slot0()"): 10}
			value, ok := values[call["data"]]
			if call["data"] == dex.StaticCall("tickSpacing()") {
				value, ok = 200, true
			}
			if strings.HasPrefix(call["data"], dex.StaticCall("tickBitmap(int16)")) {
				value, ok = 0, true
			}
			if !ok {
				t.Error("unexpected state method")
			}
			result = fmt.Sprintf("0x%064x", value)
			if call["data"] == dex.StaticCall("slot0()") {
				result = fmt.Sprintf("0x%064x%064x", value, 0)
			}
		default:
			t.Error("unexpected method", req.Method)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "result": result})
	}))
	defer server.Close()
	source := RPCStateSource{Client: rpc.New(server.URL, time.Second, 0, nil), ChainID: 998, ReceiptFormat: replay.EVMReceipts}
	s := openFixtureState(t, filepath.Join(t.TempDir(), "state.json"), source)
	applyFixture(t, s, HeadObservation{Number: 1, Hash: firstHash})
	if requests.Load() != 23 || chainChecks.Load() != 10 || pinned.Load() != 9 {
		t.Fatalf("bootstrap requests=%d chain=%d pinned=%d", requests.Load(), chainChecks.Load(), pinned.Load())
	}
	next := HeadObservation{Number: 2, Hash: secondHash}
	falseLog.Store(true)
	s.Observe(next)
	if _, err := s.Advance(context.Background(), []pools.Pool{fixturePool}); err == nil || !s.Status().Quarantined {
		t.Fatal("uncommitted log accepted")
	}
	falseLog.Store(false)
	wrongChain.Store(true)
	s.Observe(next)
	if _, err := s.Advance(context.Background(), []pools.Pool{fixturePool}); err == nil || s.Status().Applied.Hash != firstHash {
		t.Fatal("wrong chain accepted")
	}
	wrongChain.Store(false)
	before := requests.Load()
	got := applyFixture(t, s, next)
	if requests.Load()-before != 13 || pinned.Load() != 13 || got.Pools[0].LastVerifiedBlock != 2 {
		t.Fatalf("pinned refresh requests=%d pinned=%d", requests.Load()-before, pinned.Load())
	}
}
