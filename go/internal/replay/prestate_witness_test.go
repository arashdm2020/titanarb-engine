package replay

import (
	"encoding/json"
	"fmt"
	"math/big"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethdb/memorydb"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/trie"
)

type parentProof struct {
	Address      common.Address  `json:"address"`
	Balance      *hexutil.Big    `json:"balance"`
	AccountProof []hexutil.Bytes `json:"accountProof"`
	StorageHash  common.Hash     `json:"storageHash"`
	StorageProof []struct {
		Key   string          `json:"key"`
		Value *hexutil.Big    `json:"value"`
		Proof []hexutil.Bytes `json:"proof"`
	} `json:"storageProof"`
}

func verifiedLeaf(root common.Hash, key []byte, nodes []hexutil.Bytes) ([]byte, error) {
	if root == types.EmptyRootHash && len(nodes) == 0 {
		return nil, nil
	}
	db := memorydb.New()
	for _, node := range nodes {
		if err := db.Put(crypto.Keccak256(node), node); err != nil {
			return nil, err
		}
	}
	return trie.VerifyProof(root, crypto.Keccak256(key), db)
}

func verifyParentAccount(root common.Hash, address common.Address, p parentProof) (*big.Int, map[common.Hash]*big.Int, error) {
	if p.Address != address || p.Balance == nil {
		return nil, nil, fmt.Errorf("invalid account identity or missing balance")
	}
	leaf, err := verifiedLeaf(root, address.Bytes(), p.AccountProof)
	if err != nil {
		return nil, nil, err
	}
	balance := new(big.Int)
	storageRoot := types.EmptyRootHash
	if leaf != nil {
		var account types.StateAccount
		if err = rlp.DecodeBytes(leaf, &account); err != nil {
			return nil, nil, err
		}
		balance, storageRoot = account.Balance.ToBig(), account.Root
	}
	if balance.Cmp(p.Balance.ToInt()) != 0 || storageRoot != p.StorageHash {
		return nil, nil, fmt.Errorf("account proof does not match response")
	}
	slots := make(map[common.Hash]*big.Int)
	for _, proof := range p.StorageProof {
		key, ok := new(big.Int).SetString(strings.TrimPrefix(proof.Key, "0x"), 16)
		if !ok || key.Sign() < 0 || key.BitLen() > 256 || proof.Value == nil {
			return nil, nil, fmt.Errorf("invalid storage slot or value")
		}
		slot := common.BigToHash(key)
		if _, duplicate := slots[slot]; duplicate {
			return nil, nil, fmt.Errorf("duplicate storage proof")
		}
		value, err := verifiedLeaf(storageRoot, slot.Bytes(), proof.Proof)
		if err != nil {
			return nil, nil, err
		}
		var decoded []byte
		if value != nil {
			if err := rlp.DecodeBytes(value, &decoded); err != nil {
				return nil, nil, err
			}
		}
		raw := new(big.Int).SetBytes(decoded)
		if raw.Cmp(proof.Value.ToInt()) != 0 {
			return nil, nil, fmt.Errorf("storage proof does not match response")
		}
		slots[slot] = raw
	}
	return balance, slots, nil
}

func classifyParentComparison(parent, traced *big.Int) string {
	if parent == nil || traced == nil {
		return "unverified_missing_value"
	}
	if parent.Cmp(traced) != 0 {
		return "dependent_or_trace_discrepancy"
	}
	return "unverified_parent_match_prior_writes_unknown"
}

func TestParentMatchDoesNotQualifyTransactionPrestate(t *testing.T) {
	for _, tt := range []struct {
		parent, trace *big.Int
		want          string
	}{
		{big.NewInt(4), big.NewInt(4), "unverified_parent_match_prior_writes_unknown"},
		{big.NewInt(4), big.NewInt(5), "dependent_or_trace_discrepancy"},
		{nil, big.NewInt(0), "unverified_missing_value"},
	} {
		if got := classifyParentComparison(tt.parent, tt.trace); got != tt.want {
			t.Errorf("got %q, want %q", got, tt.want)
		}
	}
}

func TestParentProofRejectsMissingNonemptyTrie(t *testing.T) {
	address := common.HexToAddress("0x10")
	proof := parentProof{Address: address, Balance: (*hexutil.Big)(big.NewInt(0)), StorageHash: types.EmptyRootHash}
	if _, _, err := verifyParentAccount(common.HexToHash("0x1234"), address, proof); err == nil {
		t.Fatal("proof accepted for a nonempty root without nodes")
	}
	if balance, _, err := verifyParentAccount(types.EmptyRootHash, address, proof); err != nil || balance.Sign() != 0 {
		t.Fatalf("valid empty-trie exclusion rejected: %v", err)
	}
	proof.Balance = (*hexutil.Big)(big.NewInt(1))
	if _, _, err := verifyParentAccount(types.EmptyRootHash, address, proof); err == nil {
		t.Fatal("fabricated nonzero balance accepted for empty trie")
	}
}

// TestCapturedParentWitness reads the untracked sanitized RPC capture offline.
// The trusted parent hash comes from the earlier canonical P03-A manifest.
func TestCapturedParentWitness(t *testing.T) {
	file := os.Getenv("TITANARB_PRESTATE_EVIDENCE_FILE")
	if file == "" {
		t.Skip("set TITANARB_PRESTATE_EVIDENCE_FILE to the local witness capture")
	}
	var input struct {
		CanonicalParent common.Hash     `json:"canonical_parent"`
		CanonicalBlock  common.Hash     `json:"canonical_block"`
		Transaction     common.Hash     `json:"transaction"`
		Index           int             `json:"transaction_index"`
		ParentHeader    json.RawMessage `json:"parent_header"`
		TargetHeader    json.RawMessage `json:"target_header"`
		Accounts        map[common.Address]struct {
			Proof        *parentProof                   `json:"parent_proof"`
			BalanceRead  *hexutil.Big                   `json:"parent_balance_read"`
			StorageReads map[common.Hash]*hexutil.Bytes `json:"parent_storage_reads"`
			Trace        struct {
				Balance *hexutil.Big                `json:"balance"`
				Storage map[common.Hash]common.Hash `json:"storage"`
			} `json:"trace"`
		} `json:"accounts"`
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile("../../../docs/v2/evidence/P03-A/arbitrum-public-probe.manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.First == nil || input.CanonicalBlock != manifest.First.Hash || input.CanonicalParent != manifest.First.Parent {
		t.Fatal("witness does not match historical manifest")
	}
	var header types.Header
	if err := json.Unmarshal(input.ParentHeader, &header); err != nil {
		t.Fatal(err)
	}
	if header.Hash() != manifest.First.Parent {
		t.Fatal("parent state root could not be tied to the canonical parent header hash")
	}
	var target struct {
		Transactions []common.Hash `json:"transactions"`
	}
	var targetHeader types.Header
	if err := json.Unmarshal(input.TargetHeader, &target); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(input.TargetHeader, &targetHeader); err != nil {
		t.Fatal(err)
	}
	if targetHeader.Hash() != manifest.First.Hash || targetHeader.ParentHash != header.Hash() ||
		input.Index != 29 || len(target.Transactions) != 30 || target.Transactions[input.Index] != input.Transaction ||
		input.Transaction != common.HexToHash("0x3d4aeff2a3a0adba8f2d1551a6fd4faf182439dffa7b1db70fa9b0febda35cab") {
		t.Fatal("capture does not identify the declared historical transaction")
	}
	slotCount := 0
	for _, item := range input.Accounts {
		slotCount += len(item.Trace.Storage)
	}
	if len(input.Accounts) != 9 || slotCount != 11 {
		t.Fatalf("capture coverage changed: %d accounts and %d slots", len(input.Accounts), slotCount)
	}
	addresses := make([]common.Address, 0, len(input.Accounts))
	for addr := range input.Accounts {
		addresses = append(addresses, addr)
	}
	slices.SortFunc(addresses, func(a, b common.Address) int { return a.Cmp(b) })
	for _, addr := range addresses {
		item := input.Accounts[addr]
		parentSlots := make(map[common.Hash]*big.Int)
		var parentBalance, traceBalance *big.Int
		source := "hash_pinned_rpc"
		if item.Proof != nil {
			source = "verified_parent_proof"
			parentBalance, parentSlots, err = verifyParentAccount(header.Root, addr, *item.Proof)
			if err != nil {
				t.Fatalf("account %s: %v", addr, err)
			}
		} else {
			if item.BalanceRead != nil {
				parentBalance = item.BalanceRead.ToInt()
			}
			for key, value := range item.StorageReads {
				if value != nil && len(*value) == 32 {
					parentSlots[key] = new(big.Int).SetBytes(*value)
				}
			}
		}
		if item.Trace.Balance != nil {
			traceBalance = item.Trace.Balance.ToInt()
		}
		t.Logf("%s balance %s %s", addr, source, classifyParentComparison(parentBalance, traceBalance))
		slots := make([]common.Hash, 0, len(item.Trace.Storage))
		for slot := range item.Trace.Storage {
			slots = append(slots, slot)
		}
		slices.SortFunc(slots, func(a, b common.Hash) int { return a.Cmp(b) })
		for _, slot := range slots {
			t.Logf("%s storage %s %s %s", addr, slot, source, classifyParentComparison(parentSlots[slot], item.Trace.Storage[slot].Big()))
		}
	}
}
