package replay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/trie"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

type fixture struct {
	plan     Plan
	headers  map[uint64]*rpcHeader
	receipts map[common.Hash]types.Receipts
	logs     map[common.Hash][]types.Log
	before   func(string, []any, any) (bool, error)
}

func testHash(n uint64) common.Hash { return common.BigToHash(new(big.Int).SetUint64(n)) }

func newFixture(chain uint64) *fixture {
	const first = 100
	f := &fixture{headers: make(map[uint64]*rpcHeader), receipts: make(map[common.Hash]types.Receipts), logs: make(map[common.Hash][]types.Log)}
	last := first + 2
	f.plan = Plan{Schema: SchemaVersion, ChainID: chain, Provider: "mock", Provenance: "portable_fixture",
		ProtocolVersion: "evm-fixture-1", AdapterVersion: "reference-1", ReceiptFormat: EVMReceipts,
		First: Anchor{first, testHash(chain*1000 + first)}, Last: Anchor{uint64(last), testHash(chain*1000 + uint64(last))},
		StateCalls: []StateCall{{ID: "fixture_quote", To: common.HexToAddress("0x10"), Data: hexutil.Bytes{1, 2, 3, 4}}},
	}
	if chain == 42161 {
		f.plan.ReceiptFormat = NitroReceipts
	}
	midnight := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	timestamps := []time.Time{midnight.Add(-time.Second), midnight, midnight.Add(24 * time.Hour)}
	for i, at := range timestamps {
		n := uint64(first + i)
		hash, tx := testHash(chain*1000+n), testHash(chain*1000+n+100)
		log := types.Log{Address: common.HexToAddress("0x10"), Topics: []common.Hash{testHash(7)}, Data: []byte{7},
			BlockNumber: n, BlockHash: hash, TxHash: tx}
		receipt := &types.Receipt{Type: types.DynamicFeeTxType, Status: types.ReceiptStatusSuccessful, CumulativeGasUsed: 21_000,
			Logs: []*types.Log{&log}, TxHash: tx, BlockHash: hash, BlockNumber: new(big.Int).SetUint64(n)}
		receipt.Bloom = types.CreateBloom(receipt)
		rs := types.Receipts{receipt}
		f.headers[n] = &rpcHeader{Number: hexutil.Uint64(n), Hash: hash, Parent: testHash(chain*1000 + n - 1),
			Timestamp: hexutil.Uint64(at.Unix()), ReceiptRoot: types.DeriveSha(rs, trie.NewStackTrie(nil)), Transactions: []common.Hash{tx}}
		f.receipts[hash], f.logs[hash] = rs, []types.Log{log}
	}
	return f
}

func copyRPC(out, in any) error {
	data, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (f *fixture) Call(_ context.Context, method string, params any, out any) error {
	args := params.([]any)
	if f.before != nil {
		if handled, err := f.before(method, args, out); handled || err != nil {
			return err
		}
	}
	switch method {
	case "eth_chainId":
		return copyRPC(out, hexutil.Uint64(f.plan.ChainID))
	case "eth_getBlockByNumber":
		n, err := hexutil.DecodeUint64(args[0].(string))
		if err != nil {
			return err
		}
		return copyRPC(out, f.headers[n])
	case "eth_getBlockReceipts":
		return copyRPC(out, f.receipts[args[0].(common.Hash)])
	case "eth_getLogs":
		query := args[0].(map[string]any)
		if len(query) != 1 {
			return errors.New("unbound log request")
		}
		return copyRPC(out, f.logs[query["blockHash"].(common.Hash)])
	case "eth_call":
		at := args[1].(map[string]any)
		if at["requireCanonical"] != true || len(at) != 2 || f.receipts[at["blockHash"].(common.Hash)] == nil {
			return errors.New("unbound state request")
		}
		return copyRPC(out, hexutil.Bytes{120})
	default:
		return fmt.Errorf("unexpected method %s", method)
	}
}

func capture(t *testing.T, c Caller, max uint64, s *Store) (Manifest, error) {
	t.Helper()
	job, err := NewCapture(c, max)
	if err != nil {
		t.Fatal(err)
	}
	return job.Run(context.Background(), s)
}

func TestCancelledCaptureKeepsImmutableCheckpoint(t *testing.T) {
	f := newFixture(8453)
	s, err := Create(t.TempDir(), f.plan)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := f.plan.First.Number
	f.before = func(method string, args []any, _ any) (bool, error) {
		if method == "eth_getBlockByNumber" && args[0] == hexutil.EncodeUint64(first+1) {
			cancel()
		}
		return false, nil
	}
	captureJob, err := NewCapture(f, 20)
	if err != nil {
		t.Fatal(err)
	}
	m, err := captureJob.Run(ctx, s)
	if !errors.Is(err, context.Canceled) || m.CapturedBlocks != 1 || captureJob.Calls() != 7 {
		t.Fatalf("cancellation did not stop at the checkpoint: blocks=%d calls=%d err=%v", m.CapturedBlocks, captureJob.Calls(), err)
	}
	row, digest, err := s.read(first, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.put(row); err != nil {
		t.Fatalf("idempotent duplicate rejected: %v", err)
	}
	row.State["fixture_quote"] = hexutil.Bytes{99}
	if err := s.put(row); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("conflicting duplicate: %v", err)
	}
	if _, after, err := s.read(first, nil); after != digest || err != nil {
		t.Fatalf("duplicate rewrote the checkpoint: %s %v", after, err)
	}
	f.before = nil
	if m, err := capture(t, f, 20, s); err != nil || m.CapturedBlocks != 3 || len(m.Gaps) != 0 {
		t.Fatalf("resume after cancellation: blocks=%d gaps=%v err=%v", m.CapturedBlocks, m.Gaps, err)
	}
}

func TestPortableDeterministicCaptureResumeAndReplay(t *testing.T) {
	for _, chain := range []uint64{42161, 8453} {
		t.Run(fmt.Sprint(chain), func(t *testing.T) {
			f := newFixture(chain)
			s, err := Create(t.TempDir(), f.plan)
			if err != nil {
				t.Fatal(err)
			}
			m, err := capture(t, f, 8, s)
			if !errors.Is(err, ErrBudget) || m.CapturedBlocks != 1 || len(m.Gaps) != 1 || m.Gaps[0].First != 101 {
				t.Fatalf("interrupted manifest %+v err=%v", m, err)
			}
			if err := s.Walk(context.Background(), func(View) error {
				t.Fatal("incomplete dataset entered decision loop")
				return nil
			}); !errors.Is(err, ErrGap) {
				t.Fatalf("incomplete dataset: %v", err)
			}
			if err := os.WriteFile(filepath.Join(s.dir, ".replay-interrupted"), []byte("{"), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err = Open(s.dir)
			if err != nil {
				t.Fatal(err)
			}
			resumed, err := capture(t, f, 20, s)
			if err != nil || resumed.CapturedBlocks != 3 || len(resumed.Gaps) != 0 || resumed.CompleteUTCDays != 1 ||
				resumed.Last.Time.Format(time.RFC3339) != "2025-01-03T00:00:00Z" {
				t.Fatalf("resumed manifest %+v err=%v", resumed, err)
			}
			fresh, err := Create(t.TempDir(), f.plan)
			if err != nil {
				t.Fatal(err)
			}
			other, err := capture(t, f, 20, fresh)
			if err != nil || resumed.DataSHA256 != other.DataSHA256 {
				t.Fatalf("resumed checksum differs: %+v %v", other, err)
			}
			asset := pricing.Asset{ChainID: int64(chain), Address: common.HexToAddress("0x10")}
			r := Reference{Oracle: fixtureOracle{asset: asset}, USDMin: 1_000_000, MaxPriceAge: time.Minute, MaxSamplesPerBlock: 4,
				Domains: []Domain{{Route: "supported", Asset: asset, Min: big.NewInt(20), Max: big.NewInt(21)},
					{Route: "unsupported", Asset: asset, Min: big.NewInt(20), Max: big.NewInt(20)}},
			}
			replayOnce := func(store *Store) []ReferenceResult {
				var output []ReferenceResult
				if err := r.Run(context.Background(), store, func(res ReferenceResult) error {
					output = append(output, res)
					return nil
				}); err != nil {
					t.Fatal(err)
				}
				return output
			}
			a, b := replayOnce(s), replayOnce(fresh)
			if len(a) != 3 || !reflect.DeepEqual(a, b) || !reflect.DeepEqual(a, replayOnce(s)) {
				t.Fatal("reference output differs after resume or repeated replay")
			}
			for _, row := range a {
				if !reflect.DeepEqual(row.Best, []Selection{{"supported", "20", "99"}}) ||
					row.Trace.Total.Terminal != 3 || row.Trace.Total.Reasons[decisiontrace.UnknownEconomics] != 1 ||
					row.Trace.ElapsedNS != 0 || !row.Trace.ObservedAt.Equal(row.Block.Time) {
					t.Fatalf("unexpected reference evidence: %+v", row)
				}
			}
			if err := s.Walk(context.Background(), func(v View) error {
				future := Anchor{v.Block().Number + 1, testHash(999)}
				if _, err := v.StateAt(future, "fixture_quote"); !errors.Is(err, ErrFuture) {
					t.Fatalf("future state: %v", err)
				}
				if _, err := v.LogsAt(future); !errors.Is(err, ErrFuture) {
					t.Fatalf("future logs: %v", err)
				}
				if _, err := v.StateAt(Anchor{v.Block().Number, testHash(999)}, "fixture_quote"); !errors.Is(err, ErrUnsupported) {
					t.Fatalf("wrong hash: %v", err)
				}
				x, err := v.StateAt(v.Block().Anchor, "fixture_quote")
				if err != nil {
					return err
				}
				x[0] = 0
				y, _ := v.StateAt(v.Block().Anchor, "fixture_quote")
				if y[0] != 120 {
					t.Fatal("view state escaped by alias")
				}
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			r.Oracle = fixtureOracle{asset: asset, future: true}
			if err := r.Run(context.Background(), s, func(ReferenceResult) error { t.Fatal("future quote emitted"); return nil }); !errors.Is(err, ErrFuture) {
				t.Fatalf("future price: %v", err)
			}
		})
	}
}

type fixtureOracle struct {
	asset  pricing.Asset
	future bool
}

func (fixtureOracle) Version() string { return "reference-1" }

func (o fixtureOracle) Quote(v View, route string, _ *big.Int) (Quote, error) {
	key := "fixture_quote"
	if route == "unsupported" {
		key = "uncaptured"
	}
	raw, err := v.StateAt(v.Block().Anchor, key)
	if err != nil {
		return Quote{}, err
	}
	native := pricing.Asset{ChainID: o.asset.ChainID, Decimals: 18}
	fee, err := pricing.NewRawAmount(native, big.NewInt(1))
	if err != nil {
		return Quote{}, err
	}
	updated := v.Now()
	if o.future {
		updated = updated.Add(time.Second)
	}
	return Quote{At: v.Block().Anchor, Out: new(big.Int).SetBytes(raw), PremiumBPS: big.NewInt(0), Fee: fee,
		Native:  pricing.Rate{Asset: native, USDBound: big.NewRat(1, 1), UpdatedAt: updated},
		Funding: pricing.Rate{Asset: o.asset, USDBound: big.NewRat(1, 1), UpdatedAt: v.Now()}}, nil
}

func TestBadHistoryDoesNotAdvanceCheckpoint(t *testing.T) {
	for _, tc := range []struct {
		name   string
		want   error
		mutate func(*fixture, string, []any, any) (bool, error)
	}{
		{"missing block", ErrGap, func(_ *fixture, m string, args []any, out any) (bool, error) {
			if m == "eth_getBlockByNumber" && args[0] == "0x65" {
				return true, copyRPC(out, nil)
			}
			return false, nil
		}},
		{"missing log", ErrGap, func(f *fixture, m string, args []any, out any) (bool, error) {
			if m == "eth_getLogs" && args[0].(map[string]any)["blockHash"] == f.headers[101].Hash {
				return true, copyRPC(out, []types.Log{})
			}
			return false, nil
		}},
		{"wrong log identity", ErrInconsistent, func(f *fixture, m string, args []any, out any) (bool, error) {
			if m == "eth_getLogs" && args[0].(map[string]any)["blockHash"] == f.headers[101].Hash {
				log := f.logs[f.headers[101].Hash][0]
				log.BlockHash = testHash(999)
				return true, copyRPC(out, []types.Log{log})
			}
			return false, nil
		}},
		{"wrong receipt commitment", ErrInconsistent, func(f *fixture, m string, args []any, out any) (bool, error) {
			if m == "eth_getBlockReceipts" && args[0] == f.headers[101].Hash {
				r := *f.receipts[f.headers[101].Hash][0]
				r.Status = types.ReceiptStatusFailed
				return true, copyRPC(out, types.Receipts{&r})
			}
			return false, nil
		}},
		{"unsupported state", ErrUnsupported, func(f *fixture, m string, args []any, out any) (bool, error) {
			if m == "eth_call" && args[1].(map[string]any)["blockHash"] == f.headers[101].Hash {
				return true, &rpc.Error{Kind: rpc.RPC, RPCCode: -32602, Err: errors.New("mock")}
			}
			return false, nil
		}},
		{"reorg while reading state", ErrCanonical, func(f *fixture, m string, args []any, out any) (bool, error) {
			if m == "eth_call" && args[1].(map[string]any)["blockHash"] == f.headers[101].Hash {
				f.headers[101].Hash = testHash(999)
			}
			return false, nil
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(42161)
			f.before = func(m string, args []any, out any) (bool, error) { return tc.mutate(f, m, args, out) }
			s, err := Create(t.TempDir(), f.plan)
			if err != nil {
				t.Fatal(err)
			}
			manifest, err := capture(t, f, 30, s)
			if !errors.Is(err, tc.want) || manifest.CapturedBlocks != 1 || len(manifest.Gaps) != 1 || manifest.Gaps[0].First != 101 {
				t.Fatalf("invalid capture advanced: %+v %v", manifest, err)
			}
		})
	}
}

func TestMissingMiddleAndReorgedResumeAnchor(t *testing.T) {
	f := newFixture(42161)
	s, err := Create(t.TempDir(), f.plan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := capture(t, f, 6, s); !errors.Is(err, ErrBudget) {
		t.Fatalf("capture interruption: %v", err)
	}
	original := f.headers[100].Hash
	f.headers[100].Hash = testHash(999)
	if m, err := capture(t, f, 20, s); !errors.Is(err, ErrCanonical) || m.CapturedBlocks != 1 {
		t.Fatalf("resume reorg accepted: %+v %v", m, err)
	}
	f.headers[100].Hash = original
	if _, err := capture(t, f, 20, s); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.path(101)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Manifest(); !errors.Is(err, ErrGap) {
		t.Fatalf("missing middle block ignored: %v", err)
	}
}

func TestRPC429AndTimeout(t *testing.T) {
	for _, reason := range []decisiontrace.Reason{decisiontrace.Quota, decisiontrace.Timeout} {
		t.Run(string(reason), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if reason == decisiontrace.Quota {
					http.Error(w, "rate limit fixture", http.StatusTooManyRequests)
					return
				}
				select {
				case <-r.Context().Done():
				case <-time.After(100 * time.Millisecond):
				}
			}))
			defer server.Close()
			timeout := time.Second
			if reason == decisiontrace.Timeout {
				timeout = 40 * time.Millisecond
			}
			client := rpc.New(server.URL, timeout, 0, nil)
			s, err := Create(t.TempDir(), newFixture(42161).plan)
			if err != nil {
				t.Fatal(err)
			}
			_, err = capture(t, client, 2, s)
			var rpcErr *RPCError
			if !errors.As(err, &rpcErr) || rpcErr.Reason != reason {
				t.Fatalf("RPC classification: %v", err)
			}
		})
	}
}
