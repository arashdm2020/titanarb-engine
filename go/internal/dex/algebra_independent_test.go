package dex

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"testing"
	"unsafe"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethdb/memorydb"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/trie"
	"github.com/holiman/uint256"
)

type algebraIVFixture struct {
	in         AlgebraSparseInput
	trust      AlgebraIVTrust
	proof      AlgebraIVProof
	runtimes   [4]algebraIVRuntime
	immutables [4][]algebraIVImmutable
}

func ivNodes(t testing.TB, tr *trie.Trie, keys ...[]byte) [][]byte {
	t.Helper()
	db := memorydb.New()
	for _, k := range keys {
		if err := tr.Prove(crypto.Keccak256(k), db); err != nil {
			t.Fatal(err)
		}
	}
	it := db.NewIterator(nil, nil)
	defer it.Release()
	var nodes [][]byte
	for it.Next() {
		nodes = append(nodes, append([]byte(nil), it.Value()...))
	}
	if err := it.Error(); err != nil {
		t.Fatal(err)
	}
	return nodes
}

func ivStorageTrie(t testing.TB, words map[common.Hash]common.Hash) (*trie.Trie, [][]byte) {
	t.Helper()
	tr := trie.NewEmpty(nil)
	keys := make([][]byte, 0, len(words))
	for key, value := range words {
		keys = append(keys, key.Bytes())
		if value == (common.Hash{}) {
			continue
		}
		raw, err := rlp.EncodeToBytes(new(big.Int).SetBytes(value[:]).Bytes())
		if err != nil {
			t.Fatal(err)
		}
		tr.MustUpdate(crypto.Keccak256(key[:]), raw)
	}
	return tr, ivNodes(t, tr, keys...)
}

func ivAccount(t testing.TB, tr *trie.Trie, address common.Address, root common.Hash, code []byte) {
	t.Helper()
	raw, err := rlp.EncodeToBytes(&types.StateAccount{Nonce: 1, Balance: new(uint256.Int), Root: root, CodeHash: crypto.Keccak256(code)})
	if err != nil {
		t.Fatal(err)
	}
	tr.MustUpdate(crypto.Keccak256(address[:]), raw)
}

func ivPut(w *common.Hash, offset, width int, value uint64) {
	for i := 0; i < width; i++ {
		w[31-offset-i] = byte(value)
		value >>= 8
	}
}

func ivFixture(t testing.TB, artifact string, slots int, invalidInitialization, invalidOrigin bool) algebraIVFixture {
	t.Helper()
	trust := AlgebraIVTrust{ChainID: 42161, Deployment: "offline", Generation: 3, Evidence: common.Hash{7},
		Factory: common.Address{1}, Deployer: common.Address{2}, Operator: common.Address{3}, Token0: common.Address{4}, Token1: common.Address{5}}
	trust.Pool = algebraIVAddress(trust)
	code := [4][]byte{{0x00, 1}, {0x00, 2}, {0x00, 3}, {0x00, 4}}
	var runtimes [4]algebraIVRuntime
	var immutables [4][]algebraIVImmutable
	if artifact != "" {
		body, err := os.ReadFile(artifact)
		if err != nil {
			t.Fatal(err)
		}
		var artifacts map[string]struct{ Runtime string }
		if err := json.Unmarshal(body, &artifacts); err != nil {
			t.Fatal(err)
		}
		immutables = algebraIVImmutables(trust)
		for i, name := range []string{"AlgebraFactory", "AlgebraPoolDeployer", "AlgebraPool", "DataStorageOperator"} {
			code[i], err = hex.DecodeString(artifacts[name].Runtime)
			if err != nil {
				t.Fatal(err)
			}
			for _, field := range immutables[i] {
				for _, offset := range field.offsets {
					copy(code[i][offset+12:offset+32], field.address[:])
				}
			}
		}
		runtimes = algebraIVRuntimes
	} else {
		for i, c := range code {
			digest := sha256.Sum256(c)
			runtimes[i] = algebraIVRuntime{len(c), hex.EncodeToString(digest[:])}
		}
	}
	in := AlgebraSparseInput{Anchor: AlgebraSparseAnchor{ChainID: trust.ChainID, Deployment: trust.Deployment, Generation: trust.Generation,
		Pool: trust.Pool, Operator: trust.Operator, PoolRuntime: crypto.Keccak256Hash(code[2]), OperatorRuntime: crypto.Keccak256Hash(code[3]),
		Timestamp: 50, Tick: -3, Index: uint16(slots - 1)}, Evidence: trust.Evidence, Slots: make(map[uint16]AlgebraTimepoint)}
	in.Anchor.Liquidity[15] = 25
	in.VolumeInBlock[15] = 9
	words := make(map[common.Hash]common.Hash)
	for i := 0; i < slots; i++ {
		timestamp := uint32(0) - uint32(slots-i)
		point := AlgebraTimepoint{true, timestamp, -3 * int64(i), big.NewInt(4), big.NewInt(7), big.NewInt(9), -3}
		in.Slots[uint16(i)] = point
		var a, b common.Hash
		ivPut(&a, 0, 1, 1)
		ivPut(&a, 1, 4, uint64(timestamp))
		ivPut(&a, 5, 7, uint64(point.TickCumulative))
		ivPut(&a, 12, 8, 4)
		ivPut(&b, 0, 8, 7)
		ivPut(&b, 11, 3, ^uint64(2))
		ivPut(&b, 14, 8, 9)
		words[algebraIVKey(uint64(2*i))], words[algebraIVKey(uint64(2*i+1))] = a, b
	}
	in.Slots[uint16(slots)] = AlgebraTimepoint{}
	words[algebraIVKey(uint64(2*slots))], words[algebraIVKey(uint64(2*slots+1))] = common.Hash{}, common.Hash{}
	in.ConfigZto = AlgebraV19FeeConfig{Gamma1: 1, Gamma2: 2, VolumeGamma: 3, BaseFee: 120}
	in.ConfigOtz = AlgebraV19FeeConfig{Gamma1: 4, Gamma2: 5, VolumeGamma: 6, BaseFee: 810}
	for i, c := range []AlgebraV19FeeConfig{in.ConfigZto, in.ConfigOtz} {
		var w common.Hash
		for offset, value := range map[int]uint16{12: c.Gamma1, 14: c.Gamma2, 20: c.VolumeGamma, 22: c.BaseFee} {
			ivPut(&w, offset, 2, uint64(value))
		}
		words[algebraIVKey(131072+uint64(i))] = w
	}
	var global, liquidity, params common.Hash
	if !invalidInitialization {
		ivPut(&global, 12, 1, 1)
	}
	ivPut(&global, 20, 3, ^uint64(2))
	ivPut(&global, 23, 2, 100)
	ivPut(&global, 25, 2, 200)
	ivPut(&global, 27, 2, uint64(in.Anchor.Index))
	ivPut(&global, 31, 1, 1)
	ivPut(&liquidity, 0, 1, 25)
	ivPut(&liquidity, 16, 1, 9)
	ivPut(&params, 24, 3, 60)
	poolStore, poolNodes := ivStorageTrie(t, map[common.Hash]common.Hash{algebraIVKey(2): global, algebraIVKey(3): liquidity, algebraIVKey(4): params})
	operatorStore, opNodes := ivStorageTrie(t, words)
	factoryStore, factoryNodes := ivStorageTrie(t, map[common.Hash]common.Hash{algebraIVPairKey(trust): common.BytesToHash(trust.Pool[:])})
	deployerStore, deployerNodes := ivStorageTrie(t, map[common.Hash]common.Hash{algebraIVKey(4): common.BytesToHash(trust.Factory[:])})
	origin, anchor := trie.NewEmpty(nil), trie.NewEmpty(nil)
	ivAccount(t, origin, trust.Factory, types.EmptyRootHash, code[0])
	ivAccount(t, origin, trust.Deployer, deployerStore.Hash(), code[1])
	if invalidOrigin {
		ivAccount(t, origin, trust.Pool, types.EmptyRootHash, code[2])
	}
	ivAccount(t, anchor, trust.Factory, factoryStore.Hash(), code[0])
	ivAccount(t, anchor, trust.Deployer, deployerStore.Hash(), code[1])
	ivAccount(t, anchor, trust.Pool, poolStore.Hash(), code[2])
	ivAccount(t, anchor, trust.Operator, operatorStore.Hash(), code[3])
	originHeader := &types.Header{Number: big.NewInt(7), Time: 1<<32 - 100, Root: origin.Hash()}
	anchorHeader := &types.Header{Number: big.NewInt(9), Time: 1<<32 + 50, Root: anchor.Hash()}
	trust.Origin, trust.Block = originHeader.Hash(), anchorHeader.Hash()
	in.Anchor.Block = trust.Block
	p := AlgebraIVProof{Origin: originHeader, Anchor: anchorHeader, FactoryCode: code[0], DeployerCode: code[1], PoolCode: code[2], OperatorCode: code[3],
		OriginFactory:  AlgebraIVAccount{ivNodes(t, origin, trust.Factory[:]), nil},
		OriginDeployer: AlgebraIVAccount{ivNodes(t, origin, trust.Deployer[:]), deployerNodes},
		AbsentPool:     AlgebraIVAccount{ivNodes(t, origin, trust.Pool[:]), nil},
		AbsentOperator: AlgebraIVAccount{ivNodes(t, origin, trust.Operator[:]), nil},
		Factory:        AlgebraIVAccount{ivNodes(t, anchor, trust.Factory[:]), factoryNodes},
		Deployer:       AlgebraIVAccount{ivNodes(t, anchor, trust.Deployer[:]), deployerNodes},
		Pool:           AlgebraIVAccount{ivNodes(t, anchor, trust.Pool[:]), poolNodes},
		Operator:       AlgebraIVAccount{ivNodes(t, anchor, trust.Operator[:]), opNodes},
	}
	return algebraIVFixture{in, trust, p, runtimes, immutables}
}

func (f algebraIVFixture) verify() (*AlgebraSparseWitness, AlgebraIVPoolState, error) {
	return prepareIndependentAlgebra(f.in, f.trust, f.proof, f.runtimes, f.immutables)
}

func TestAlgebraIndependentProof(t *testing.T) {
	f := ivFixture(t, "", 68, false, false)
	w, state, err := f.verify()
	if err != nil {
		t.Fatal(err)
	}
	z, o, index, err := w.Fees(f.in.Anchor, ^uint32(0), state.FeeZto, state.FeeOtz)
	if err != nil || z != 120 || o != 810 || index != 68 || state.TickSpacing != 60 {
		t.Fatalf("fees %d %d index %d params %+v: %v", z, o, index, state, err)
	}
	same := ivFixture(t, "", 68, false, false)
	same.proof.Anchor.Time = 1<<32 - 1
	same.trust.Block = same.proof.Anchor.Hash()
	same.in.Anchor.Block, same.in.Anchor.Timestamp = same.trust.Block, ^uint32(0)
	w, state, err = same.verify()
	if err != nil {
		t.Fatal(err)
	}
	z, o, index, err = w.Fees(same.in.Anchor, ^uint32(0), state.FeeZto, state.FeeOtz)
	if err != nil || z != 100 || o != 200 || index != 67 {
		t.Fatalf("same-timestamp fees %d %d index %d: %v", z, o, index, err)
	}
	for name, mutate := range map[string]func(*algebraIVFixture){
		"wrong header root": func(f *algebraIVFixture) { f.proof.Anchor.Root[0] ^= 1 },
		"trusted header with mismatched proof root": func(f *algebraIVFixture) {
			f.proof.Anchor.Root = f.proof.Origin.Root
			f.trust.Block = f.proof.Anchor.Hash()
			f.in.Anchor.Block = f.trust.Block
		},
		"reorg":                      func(f *algebraIVFixture) { f.proof.Anchor.ParentHash[0] ^= 1 },
		"wrong generation":           func(f *algebraIVFixture) { f.in.Anchor.Generation++ },
		"expired timestamp epoch":    func(f *algebraIVFixture) { f.proof.Origin.Time = 0; f.trust.Origin = f.proof.Origin.Hash() },
		"unsupported runtime opcode": func(f *algebraIVFixture) { f.proof.PoolCode[0] = 0xf4 },
		"truncated proof":            func(f *algebraIVFixture) { f.proof.Operator.StorageNodes = nil },
		"corrupt proof": func(f *algebraIVFixture) {
			for _, node := range f.proof.Operator.StorageNodes {
				node[0] ^= 1
			}
		},
		"wrong account proof":    func(f *algebraIVFixture) { f.proof.Operator.AccountNodes = f.proof.Pool.AccountNodes },
		"wrong storage proof":    func(f *algebraIVFixture) { f.proof.Operator.StorageNodes = f.proof.Pool.StorageNodes },
		"fabricated volume":      func(f *algebraIVFixture) { f.in.VolumeInBlock[15]++ },
		"fabricated config":      func(f *algebraIVFixture) { f.in.ConfigOtz.Gamma1++ },
		"fabricated observation": func(f *algebraIVFixture) { p := f.in.Slots[10]; p.Volume = big.NewInt(99); f.in.Slots[10] = p },
		"missing dependency":     func(f *algebraIVFixture) { delete(f.in.Slots, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			fixture := ivFixture(t, "", 68, false, false)
			mutate(&fixture)
			if w, _, err := fixture.verify(); err == nil || w != nil {
				t.Fatal("unverified witness accepted")
			}
		})
	}
	for _, flags := range [][2]bool{{true, false}, {false, true}} {
		if w, _, err := ivFixture(t, "", 1, flags[0], flags[1]).verify(); err == nil || w != nil {
			t.Fatal("invalid origin or initialization accepted")
		}
	}
}

func TestAlgebraIndependentPinnedRuntime(t *testing.T) {
	artifact := os.Getenv("TITANARB_P063_IV_RUNTIMES")
	if artifact == "" {
		t.Skip("set TITANARB_P063_IV_RUNTIMES to compile-runtime.cjs output")
	}
	f := ivFixture(t, artifact, 68, false, false)
	if _, _, err := PrepareIndependentAlgebra(f.in, f.trust, f.proof); err != nil {
		t.Fatal(err)
	}
	f.proof.OperatorCode[530+31] ^= 1
	if _, _, err := PrepareIndependentAlgebra(f.in, f.trust, f.proof); err == nil {
		t.Fatal("wrong immutable accepted")
	}
}

func BenchmarkAlgebraIndependentProof(b *testing.B) {
	f := ivFixture(b, os.Getenv("TITANARB_P063_IV_RUNTIMES"), 68, false, false)
	proofBytes := 0
	for _, p := range []AlgebraIVAccount{f.proof.OriginFactory, f.proof.OriginDeployer, f.proof.AbsentPool, f.proof.AbsentOperator,
		f.proof.Factory, f.proof.Deployer, f.proof.Pool, f.proof.Operator} {
		for _, nodes := range [][][]byte{p.AccountNodes, p.StorageNodes} {
			for _, node := range nodes {
				proofBytes += len(node)
			}
		}
	}
	b.ReportAllocs()
	for b.Loop() {
		if _, _, err := f.verify(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(proofBytes), "proof-bytes")
	b.ReportMetric(float64(unsafe.Sizeof(AlgebraSparseWitness{})+uintptr(len(f.in.Anchor.Deployment))), "retained-witness-B")
}
