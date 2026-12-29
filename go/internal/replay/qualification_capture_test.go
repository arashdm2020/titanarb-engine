package replay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
)

// This verifies commitments relative to a captured header. It establishes
// neither Ethereum finality nor independent Nitro execution.
func TestQualificationCaptureCommitments(t *testing.T) {
	dir := os.Getenv("TITANARB_QUALIFICATION_CAPTURE")
	if dir == "" {
		t.Skip("qualification capture not supplied")
	}
	read := func(name string) json.RawMessage {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		var response struct {
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal(raw, &response); err != nil || len(response.Result) == 0 {
			t.Fatal("invalid response", err)
		}
		return response.Result
	}
	hash := common.HexToHash("0xe7d3f489f5abe1f24834545ce0e6a01d6b0a2304a2c1c8da8920f92ec3b2a0af")
	block, err := VerifyBlockTransactions(NitroReceipts, hash, read("0004.json"))
	if err != nil || block.Number != 537769803 {
		t.Fatal(block, err)
	}
	var header types.Header
	if err := json.Unmarshal(read("0004.json"), &header); err != nil || header.Hash() != hash {
		t.Fatal("header mismatch", err)
	}
	var receipts types.Receipts
	if err := json.Unmarshal(read("0005.json"), &receipts); err != nil {
		t.Fatal(err)
	}
	logs := make([]types.Log, 0)
	for _, receipt := range receipts {
		if receipt == nil {
			t.Fatal("missing receipt")
		}
		for _, log := range receipt.Logs {
			if log == nil {
				t.Fatal("missing log")
			}
			logs = append(logs, *log)
		}
	}
	if err := VerifyCommittedLogs(NitroReceipts, block, receipts, logs); err != nil {
		t.Fatal(err)
	}
	var proof parentProof
	if err := json.Unmarshal(read("0002.json"), &proof); err != nil {
		t.Fatal(err)
	}
	pool := common.HexToAddress("0xc31e54c7a869b9fcbecc14363cf510d1c41fa443")
	_, slots, err := verifyParentAccount(header.Root, pool, proof)
	if err != nil || len(slots) != 2 {
		t.Fatal("pool state proof", err)
	}
	for _, key := range []common.Hash{{}, common.HexToHash("0x04")} {
		if _, ok := slots[key]; !ok {
			t.Fatal("required storage slot missing", key)
		}
	}
	leaf, err := verifiedLeaf(header.Root, pool.Bytes(), proof.AccountProof)
	if err != nil || leaf == nil {
		t.Fatal("account missing", err)
	}
	var account types.StateAccount
	if err := rlp.DecodeBytes(leaf, &account); err != nil {
		t.Fatal(err)
	}
	var code hexutil.Bytes
	if err := json.Unmarshal(read("0006.json"), &code); err != nil || len(code) == 0 ||
		common.BytesToHash(account.CodeHash) != crypto.Keccak256Hash(code) {
		t.Fatal("pool code commitment mismatch", err)
	}
	t.Logf("block=%d transactions=%d receipts=%d logs=%d authenticated_pool_slots=%d",
		block.Number, len(block.Transactions), len(receipts), len(logs), len(slots))
}
