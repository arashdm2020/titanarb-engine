package replay

import (
	"bytes"
	"encoding/json"
	"math/big"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/trie"
)

// The Willow client separately verifies the signed anchor. This test binds
// the captured headers, transaction roots and BlockReq proof to one another.
// It does not establish L1 finality.
func TestBlockReqWillowParentWitness(t *testing.T) {
	proofPath, willow := os.Getenv("TITANARB_BLOCKREQ_PROOF"), os.Getenv("TITANARB_WILLOW_CAPTURE")
	if proofPath == "" || willow == "" {
		t.Skip("BlockReq and Willow captures required")
	}
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
	}
	readHeader := func(name string, number uint64, hash common.Hash) types.Header {
		t.Helper()
		var reply struct {
			Result struct {
				ChainID      hexutil.Uint64  `json:"chainId"`
				BlockNumber  hexutil.Uint64  `json:"blockNumber"`
				BlockHash    common.Hash     `json:"blockHash"`
				Header       hexutil.Bytes   `json:"header"`
				Transactions []hexutil.Bytes `json:"transactions"`
			} `json:"result"`
		}
		if err := json.Unmarshal(read(filepath.Join(willow, name)), &reply); err != nil {
			t.Fatal(err)
		}
		r := reply.Result
		var h types.Header
		if r.ChainID != 42161 || uint64(r.BlockNumber) != number || r.BlockHash != hash ||
			rlp.DecodeBytes(r.Header, &h) != nil || h.Hash() != hash ||
			h.Number == nil || !h.Number.IsUint64() || h.Number.Uint64() != number {
			t.Fatal("header identity mismatch")
		}
		txs := make(transactionEnvelopes, len(r.Transactions))
		for i := range r.Transactions {
			txs[i] = r.Transactions[i]
		}
		if types.DeriveSha(txs, trie.NewStackTrie(nil)) != h.TxHash {
			t.Fatal("transaction root mismatch")
		}
		return h
	}
	childHash := common.HexToHash("0xe7d3f489f5abe1f24834545ce0e6a01d6b0a2304a2c1c8da8920f92ec3b2a0af")
	parentHash := common.HexToHash("0x86c78c1dca5ebfa9bc5a809192363e9b4b7c179e27371e8e259ff1804923a9af")
	child := readHeader("target-proof.json", 537769803, childHash)
	parent := readHeader("parent-proof.json", 537769802, parentHash)
	if child.ParentHash != parentHash {
		t.Fatal("parent link mismatch")
	}
	var reply struct {
		Result struct {
			parentProof
			CodeHash common.Hash    `json:"codeHash"`
			Nonce    hexutil.Uint64 `json:"nonce"`
		} `json:"result"`
	}
	if err := json.Unmarshal(read(proofPath), &reply); err != nil {
		t.Fatal(err)
	}
	pool := common.HexToAddress("0xc31e54c7a869b9fcbecc14363cf510d1c41fa443")
	_, slots, err := verifyParentAccount(parent.Root, pool, reply.Result.parentProof)
	if err != nil || len(slots) != 2 {
		t.Fatal("parent account or storage proof", err)
	}
	for _, slot := range []common.Hash{{}, common.HexToHash("0x04")} {
		if _, ok := slots[slot]; !ok {
			t.Fatal("required slot missing", slot)
		}
	}
	leaf, err := verifiedLeaf(parent.Root, pool.Bytes(), reply.Result.AccountProof)
	if err != nil || leaf == nil {
		t.Fatal("missing account leaf", err)
	}
	var account types.StateAccount
	if err := rlp.DecodeBytes(leaf, &account); err != nil {
		t.Fatal(err)
	}
	if common.BytesToHash(account.CodeHash) != reply.Result.CodeHash || account.Nonce != uint64(reply.Result.Nonce) {
		t.Fatal("account metadata mismatch")
	}
	// A modified claimed storage value must fail against the same trie proof.
	bad := reply.Result.parentProof
	bad.StorageProof = append(bad.StorageProof[:0:0], bad.StorageProof...)
	v := hexutil.Big(*big.NewInt(1))
	bad.StorageProof[0].Value = &v
	if _, _, err := verifyParentAccount(parent.Root, pool, bad); err == nil {
		t.Fatal("tampered storage value accepted")
	}
	t.Logf("parent=%s stateRoot=%s slots=%d codeHash=%s", parentHash, parent.Root, len(slots), reply.Result.CodeHash)
}
