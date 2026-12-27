package dex

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethdb/memorydb"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/trie"
)

var ErrAlgebraIndependent = errors.New("independent Algebra evidence rejected")

// AlgebraIVTrust is local qualification configuration. Both hashes must come
// from an independently authenticated canonical history of the same chain.
// Origin predates pool and operator creation and follows factory/deployer setup.
// The trusted history must enforce ordinary EVM account and storage transitions
// and nondecreasing block timestamps throughout this interval.
type AlgebraIVTrust struct {
	ChainID                                           int64
	Deployment                                        string
	Origin, Block, Evidence                           common.Hash
	Generation                                        uint64
	Factory, Deployer, Pool, Operator, Token0, Token1 common.Address
}

// AlgebraIVAccount carries raw account proof nodes and a deduplicated union of
// the storage proof nodes for the required keys. RPC-reported values and storage
// roots are intentionally absent.
type AlgebraIVAccount struct {
	AccountNodes, StorageNodes [][]byte
}

type AlgebraIVProof struct {
	Origin, Anchor                                            *types.Header
	OriginFactory, OriginDeployer, AbsentPool, AbsentOperator AlgebraIVAccount
	Factory, Deployer, Pool, Operator                         AlgebraIVAccount
	FactoryCode, DeployerCode, PoolCode, OperatorCode         []byte
}

// AlgebraIVPoolState is authenticated block-end state, for comparison against
// the quote snapshot. Tick table and tick state use their separate witness.
type AlgebraIVPoolState struct {
	Price          common.Hash
	TickSpacing    int32
	FeeZto, FeeOtz uint16
}

type algebraIVRuntime struct {
	size   int
	digest string
}

var algebraIVRuntimes = [4]algebraIVRuntime{
	{14031, "9d6c3db2df81f1cdf7d624001d221562ef0d5cbdefcfd8d436c9974ee42b4d42"},
	{23853, "c2c2ac80a294fc78a3a1d4e6289a5fcda6c17691bf06a421af03f0784ca342ad"},
	{22689, "92822b5a01e8edeb16656dc5e306cec568558d8a0813784ef3373548650f9dfb"},
	{10127, "1484266b7356d41f76040a547bf1dfb3e79c22143d6094b7c363ec78b0810263"},
}

type algebraIVImmutable struct {
	address common.Address
	offsets []int
}

func algebraIVImmutables(t AlgebraIVTrust) [4][]algebraIVImmutable {
	return [4][]algebraIVImmutable{
		{{t.Deployer, []int{573, 2299, 2603}}},
		nil,
		{
			{t.Operator, []int{3509, 6077, 7626, 11582, 14102, 15692, 17578, 17784}},
			{t.Factory, []int{3233, 4016, 6382, 6686, 10559, 10869, 11435, 15108}},
			{t.Token0, []int{2596, 2845, 3041, 3738, 4274, 4951, 5724, 5790, 10309, 14655}},
			{t.Token1, []int{2685, 3003, 3820, 4475, 5018, 5670, 5844, 5902, 10362, 10629, 14997}},
		},
		{{t.Pool, []int{530, 733, 1021, 1967, 2426, 2541}}, {t.Factory, []int{1109, 1150}}},
	}
}

func algebraIVCode(code []byte, template algebraIVRuntime, immutables []algebraIVImmutable) (common.Hash, error) {
	if len(code) != template.size {
		return common.Hash{}, ErrAlgebraIndependent
	}
	normalized := bytes.Clone(code)
	for _, field := range immutables {
		word := common.BytesToHash(field.address[:])
		for _, offset := range field.offsets {
			if offset+32 > len(code) || !bytes.Equal(code[offset:offset+32], word[:]) {
				return common.Hash{}, ErrAlgebraIndependent
			}
			clear(normalized[offset : offset+32])
		}
	}
	digest := sha256.Sum256(normalized)
	if hex.EncodeToString(digest[:]) != template.digest {
		return common.Hash{}, ErrAlgebraIndependent
	}
	return crypto.Keccak256Hash(code), nil
}

func algebraIVDB(nodes [][]byte) (*memorydb.Database, error) {
	const maxNodes, maxBytes = 16384, 4 << 20
	if len(nodes) > maxNodes {
		return nil, ErrAlgebraIndependent
	}
	db := memorydb.New()
	size := 0
	for _, node := range nodes {
		size += len(node)
		if len(node) == 0 || len(node) > 4096 || size > maxBytes {
			return nil, ErrAlgebraIndependent
		}
		if err := db.Put(crypto.Keccak256(node), node); err != nil {
			return nil, err
		}
	}
	return db, nil
}

func algebraIVLeaf(root common.Hash, key []byte, db *memorydb.Database) ([]byte, error) {
	if root == types.EmptyRootHash {
		return nil, nil
	}
	return trie.VerifyProof(root, crypto.Keccak256(key), db)
}

func algebraIVAccount(root common.Hash, addr common.Address, p AlgebraIVAccount) (*types.StateAccount, error) {
	db, err := algebraIVDB(p.AccountNodes)
	if err != nil {
		return nil, err
	}
	leaf, err := algebraIVLeaf(root, addr[:], db)
	if err != nil || leaf == nil {
		return nil, err
	}
	var out types.StateAccount
	if err := rlp.DecodeBytes(leaf, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

type algebraIVStorage struct {
	root common.Hash
	db   *memorydb.Database
}

func (s algebraIVStorage) word(key common.Hash) (common.Hash, error) {
	leaf, err := algebraIVLeaf(s.root, key[:], s.db)
	if err != nil || leaf == nil {
		return common.Hash{}, err
	}
	var value []byte
	if err := rlp.DecodeBytes(leaf, &value); err != nil {
		return common.Hash{}, err
	}
	if len(value) == 0 || len(value) > 32 || value[0] == 0 {
		return common.Hash{}, ErrAlgebraIndependent
	}
	return common.BytesToHash(value), nil
}

func algebraIVKey(n uint64) (key common.Hash) {
	binary.BigEndian.PutUint64(key[24:], n)
	return
}

func algebraIVPairKey(t AlgebraIVTrust) common.Hash {
	a, b := common.BytesToHash(t.Token0[:]), common.BytesToHash(t.Token1[:])
	k := algebraIVKey(4)
	inner := crypto.Keccak256Hash(a[:], k[:])
	return crypto.Keccak256Hash(b[:], inner[:])
}

func algebraIVAddress(t AlgebraIVTrust) common.Address {
	a, b := common.BytesToHash(t.Token0[:]), common.BytesToHash(t.Token1[:])
	salt := crypto.Keccak256Hash(a[:], b[:])
	initHash := common.HexToHash("0x6c1bebd370ba84753516bc1393c0d0a6c645856da55f5393ac8ab3d6dbc861d3")
	return crypto.CreateAddress2(t.Deployer, salt, initHash[:])
}

// Solidity packs from the least significant byte, whereas trie words are in
// big-endian order.
func algebraIVField(w common.Hash, offset, width int) []byte {
	return w[32-offset-width : 32-offset]
}

func algebraIVSmall(w common.Hash, offset, width int) uint64 {
	var out [8]byte
	copy(out[8-width:], algebraIVField(w, offset, width))
	return binary.BigEndian.Uint64(out[:])
}

func algebraIVFee(w common.Hash) AlgebraV19FeeConfig {
	u := func(offset int) uint16 { return uint16(algebraIVSmall(w, offset, 2)) }
	v := func(offset int) uint32 { return uint32(algebraIVSmall(w, offset, 4)) }
	return AlgebraV19FeeConfig{Alpha1: u(0), Alpha2: u(2), Beta1: v(4), Beta2: v(8), Gamma1: u(12), Gamma2: u(14),
		VolumeBeta: v(16), VolumeGamma: u(20), BaseFee: u(22)}
}

func (s algebraIVStorage) observation(index uint16, expected AlgebraTimepoint) (uint32, error) {
	a, err := s.word(algebraIVKey(2 * uint64(index)))
	if err != nil {
		return 0, err
	}
	b, err := s.word(algebraIVKey(2*uint64(index) + 1))
	if err != nil {
		return 0, err
	}
	if !expected.Initialized {
		if a != (common.Hash{}) || b != (common.Hash{}) {
			return 0, ErrAlgebraIndependent
		}
		return 0, nil
	}
	equal := func(x *big.Int, field []byte) bool {
		return x != nil && x.Sign() >= 0 && x.BitLen() <= 8*len(field) && x.Cmp(new(big.Int).SetBytes(field)) == 0
	}
	if algebraIVSmall(a, 0, 1) != 1 || uint32(algebraIVSmall(a, 1, 4)) != expected.Timestamp ||
		algSigned(int64(algebraIVSmall(a, 5, 7)), 56) != expected.TickCumulative ||
		algSigned(int64(algebraIVSmall(b, 11, 3)), 24) != int64(expected.AverageTick) ||
		!equal(expected.SecondsPerLiquidity, algebraIVField(a, 12, 20)) ||
		!equal(expected.Volatility, algebraIVField(b, 0, 11)) || !equal(expected.Volume, algebraIVField(b, 14, 18)) {
		return 0, ErrAlgebraIndependent
	}
	return expected.Timestamp, nil
}

// PrepareIndependentAlgebra validates the whole submitted sparse transcript
// and produces the existing opaque witness. Verification is local and does
// not treat proof validity as canonicality of the supplied header.
func PrepareIndependentAlgebra(input AlgebraSparseInput, trust AlgebraIVTrust, proof AlgebraIVProof) (*AlgebraSparseWitness, AlgebraIVPoolState, error) {
	return prepareIndependentAlgebra(input, trust, proof, algebraIVRuntimes, algebraIVImmutables(trust))
}

func prepareIndependentAlgebra(input AlgebraSparseInput, t AlgebraIVTrust, p AlgebraIVProof, runtimes [4]algebraIVRuntime, immutables [4][]algebraIVImmutable) (*AlgebraSparseWitness, AlgebraIVPoolState, error) {
	var state AlgebraIVPoolState
	w, _, err := PrepareAlgebraSparse(input, func(in AlgebraSparseInput) error {
		var err error
		state, err = verifyAlgebraIV(in, t, p, runtimes, immutables)
		return err
	})
	return w, state, err
}

func verifyAlgebraIV(in AlgebraSparseInput, t AlgebraIVTrust, p AlgebraIVProof, runtimes [4]algebraIVRuntime, immutables [4][]algebraIVImmutable) (AlgebraIVPoolState, error) {
	var out AlgebraIVPoolState
	fail := func(stage string, err error) (AlgebraIVPoolState, error) {
		return AlgebraIVPoolState{}, fmt.Errorf("%w: %s: %v", ErrAlgebraIndependent, stage, err)
	}
	a := in.Anchor
	if t.ChainID != a.ChainID || t.Deployment != a.Deployment || t.Block != a.Block || t.Generation != a.Generation ||
		t.Evidence != in.Evidence || t.Pool != a.Pool || t.Operator != a.Operator || t.Factory == (common.Address{}) ||
		t.Deployer == (common.Address{}) || t.Token0 == (common.Address{}) || t.Pool == t.Operator ||
		bytes.Compare(t.Token0[:], t.Token1[:]) >= 0 || algebraIVAddress(t) != t.Pool {
		return fail("local identity", nil)
	}
	if p.Origin == nil || p.Anchor == nil || p.Origin.Number == nil || p.Anchor.Number == nil ||
		p.Origin.SanityCheck() != nil || p.Anchor.SanityCheck() != nil ||
		!p.Origin.Number.IsUint64() || !p.Anchor.Number.IsUint64() || p.Origin.Number.Cmp(p.Anchor.Number) >= 0 ||
		p.Origin.Hash() != t.Origin || p.Anchor.Hash() != t.Block || p.Origin.Time > p.Anchor.Time ||
		p.Anchor.Time-p.Origin.Time >= 1<<32 || uint32(p.Anchor.Time) != a.Timestamp {
		return fail("trusted headers or timestamp epoch", nil)
	}
	var codeHashes [4]common.Hash
	for i, code := range [][]byte{p.FactoryCode, p.DeployerCode, p.PoolCode, p.OperatorCode} {
		var err error
		codeHashes[i], err = algebraIVCode(code, runtimes[i], immutables[i])
		if err != nil {
			return fail("runtime or immutable", err)
		}
	}
	if codeHashes[2] != a.PoolRuntime || codeHashes[3] != a.OperatorRuntime {
		return fail("runtime anchor", nil)
	}
	for _, x := range []struct {
		addr  common.Address
		proof AlgebraIVAccount
	}{{t.Pool, p.AbsentPool}, {t.Operator, p.AbsentOperator}} {
		account, err := algebraIVAccount(p.Origin.Root, x.addr, x.proof)
		if err != nil || account != nil {
			return fail("pre-creation account absence", err)
		}
	}
	check := func(root common.Hash, addr common.Address, proof AlgebraIVAccount, code common.Hash) (algebraIVStorage, error) {
		account, err := algebraIVAccount(root, addr, proof)
		if err != nil {
			return algebraIVStorage{}, err
		}
		if account == nil || !bytes.Equal(account.CodeHash, code[:]) {
			return algebraIVStorage{}, ErrAlgebraIndependent
		}
		db, err := algebraIVDB(proof.StorageNodes)
		return algebraIVStorage{root: account.Root, db: db}, err
	}
	var pool, operator algebraIVStorage
	for i, x := range []struct {
		root                  common.Hash
		addr                  common.Address
		proof                 AlgebraIVAccount
		code                  int
		relationKey, relation common.Hash
	}{
		{p.Origin.Root, t.Factory, p.OriginFactory, 0, algebraIVPairKey(t), common.Hash{}},
		{p.Origin.Root, t.Deployer, p.OriginDeployer, 1, algebraIVKey(4), common.BytesToHash(t.Factory[:])},
		{p.Anchor.Root, t.Factory, p.Factory, 0, algebraIVPairKey(t), common.BytesToHash(t.Pool[:])},
		{p.Anchor.Root, t.Deployer, p.Deployer, 1, algebraIVKey(4), common.BytesToHash(t.Factory[:])},
		{p.Anchor.Root, t.Pool, p.Pool, 2, common.Hash{}, common.Hash{}},
		{p.Anchor.Root, t.Operator, p.Operator, 3, common.Hash{}, common.Hash{}},
	} {
		store, err := check(x.root, x.addr, x.proof, codeHashes[x.code])
		if err != nil {
			return fail("account or storage root", err)
		}
		switch i {
		case 4:
			pool = store
		case 5:
			operator = store
		default:
			value, err := store.word(x.relationKey)
			if err != nil || value != x.relation {
				return fail("factory/deployer association", err)
			}
		}
	}
	global, err := pool.word(algebraIVKey(2))
	if err != nil {
		return fail("pool global state", err)
	}
	out.Price = common.BytesToHash(algebraIVField(global, 0, 20))
	out.FeeZto = uint16(algebraIVSmall(global, 23, 2))
	out.FeeOtz = uint16(algebraIVSmall(global, 25, 2))
	if out.Price == (common.Hash{}) || algebraIVSmall(global, 31, 1) != 1 ||
		uint16(algebraIVSmall(global, 27, 2)) != a.Index || algSigned(int64(algebraIVSmall(global, 20, 3)), 24) != int64(a.Tick) {
		return fail("pool initialization or global state", nil)
	}
	liquidity, err := pool.word(algebraIVKey(3))
	if err != nil || !bytes.Equal(algebraIVField(liquidity, 0, 16), a.Liquidity[:]) ||
		!bytes.Equal(algebraIVField(liquidity, 16, 16), in.VolumeInBlock[:]) {
		return fail("liquidity or block-end volume", err)
	}
	params, err := pool.word(algebraIVKey(4))
	out.TickSpacing = int32(algSigned(int64(algebraIVSmall(params, 24, 3)), 24))
	if err != nil || common.BytesToAddress(algebraIVField(params, 4, 20)) != (common.Address{}) ||
		out.TickSpacing <= 0 || out.TickSpacing > 500 {
		return fail("unsupported incentive or tick spacing", err)
	}
	for i, expected := range []AlgebraV19FeeConfig{in.ConfigZto, in.ConfigOtz} {
		word, err := operator.word(algebraIVKey(131072 + uint64(i)))
		if err != nil || algebraIVFee(word) != expected || expected.Gamma1 == 0 || expected.Gamma2 == 0 ||
			expected.VolumeGamma == 0 || uint32(expected.Alpha1)+uint32(expected.Alpha2)+uint32(expected.BaseFee) > 65535 {
			return fail("directional fee configuration", err)
		}
	}
	for i, expected := range in.Slots {
		timestamp, err := operator.observation(i, expected)
		if err != nil || (expected.Initialized && uint64(a.Timestamp-timestamp) > p.Anchor.Time-p.Origin.Time) {
			return fail("observation proof or epoch", err)
		}
	}
	return out, nil
}
