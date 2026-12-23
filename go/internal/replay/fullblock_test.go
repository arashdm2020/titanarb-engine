package replay

import (
	"encoding/json"
	"errors"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/trie"
)

func TestFullEVMBlockBindsTransactionBody(t *testing.T) {
	address := common.HexToAddress("0x1234")
	tx := types.NewTx(&types.LegacyTx{
		To: &address, Gas: 21000, Value: big.NewInt(2), GasPrice: big.NewInt(3),
	})
	header := types.Header{
		Number: big.NewInt(42), ParentHash: testHash(41), ReceiptHash: testHash(99),
		Time: 1725453737, Difficulty: new(big.Int),
		TxHash: types.DeriveSha(types.Transactions{tx}, trie.NewStackTrie(nil)),
	}
	marshalObject := func(value any) map[string]json.RawMessage {
		t.Helper()
		raw, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(raw, &obj); err != nil {
			t.Fatal(err)
		}
		return obj
	}
	body := marshalObject(tx)
	body["blockHash"], _ = json.Marshal(header.Hash())
	body["blockNumber"], body["transactionIndex"] = json.RawMessage(`"0x2a"`), json.RawMessage(`"0x0"`)
	blk := marshalObject(&header)
	blk["transactions"], _ = json.Marshal([]any{body})
	raw, _ := json.Marshal(blk)
	response, fullHeader, bodies, err := parseFullBlock(42, raw)
	if err != nil {
		t.Fatal(err)
	}
	row := record{Ref: response.ref(), ReceiptRoot: response.ReceiptRoot, Transactions: response.Transactions, Header: fullHeader, Bodies: bodies}
	if err := row.verifyBodies(EVMReceipts); err != nil {
		t.Fatal(err)
	}
	body["value"] = json.RawMessage(`"0x4"`)
	row.Bodies[0], _ = json.Marshal(body)
	if err := row.verifyBodies(EVMReceipts); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("mutated body accepted at the same transaction hash: %v", err)
	}
}
