package replay

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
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
	row := record{Ref: response.ref(), ReceiptRoot: response.ReceiptRoot, Transactions: response.Transactions, Header: fullHeader, Bodies: bodies, Receipts: types.Receipts{&types.Receipt{Type: types.LegacyTxType}}}
	commitment, err := VerifyBlockTransactions(EVMReceipts, header.Hash(), raw)
	if err != nil || len(commitment.Transactions) != 1 || commitment.Transactions[0] != tx.Hash() {
		t.Fatalf("transaction commitment: %+v %v", commitment, err)
	}
	if _, err := VerifyBlockTransactions(EVMReceipts, testHash(1), raw); err == nil {
		t.Fatal("wrong expected block accepted")
	}
	if err := row.verifyBodies(EVMReceipts); err != nil {
		t.Fatal(err)
	}
	row.Receipts[0].Type = types.DynamicFeeTxType
	if err := row.verifyBodies(EVMReceipts); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("receipt type mismatch accepted: %v", err)
	}
	row.Receipts[0].Type = types.LegacyTxType
	body["value"] = json.RawMessage(`"0x4"`)
	row.Bodies[0], _ = json.Marshal(body)
	if err := row.verifyBodies(EVMReceipts); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("mutated body accepted at the same transaction hash: %v", err)
	}
	blk["transactions"], _ = json.Marshal([]any{body})
	forged, _ := json.Marshal(blk)
	if _, err := VerifyBlockTransactions(EVMReceipts, header.Hash(), forged); err == nil {
		t.Fatal("mutated transaction accepted")
	}
}

// The retained provider response verifies internal commitments only. The
// expected hash is not an independently authenticated finality checkpoint.
func TestAC09RetainedRecentCommitment(t *testing.T) {
	dir := os.Getenv("TITANARB_AC09_RECENT_CAPTURE")
	if dir == "" {
		t.Skip("retained recent capture not supplied")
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
		if err = json.Unmarshal(raw, &response); err != nil || len(response.Result) == 0 {
			t.Fatal("invalid capture", err)
		}
		return response.Result
	}
	hash := common.HexToHash("0xaac0a86db4e13700a1667e52105c212b2e19dddd66f1cbc5da9c6e058c97384b")
	block, err := VerifyBlockTransactions(NitroReceipts, hash, read("0004-quicknode.json"))
	if err != nil || block.Number != 537704251 || len(block.Transactions) != 5 {
		t.Fatal(block, err)
	}
	var receipts types.Receipts
	if err = json.Unmarshal(read("0005-quicknode.json"), &receipts); err != nil {
		t.Fatal(err)
	}
	logs := make([]types.Log, 0)
	for _, r := range receipts {
		if r == nil {
			t.Fatal("missing receipt")
		}
		for _, log := range r.Logs {
			if log == nil {
				t.Fatal("missing log")
			}
			logs = append(logs, *log)
		}
	}
	if len(logs) != 11 {
		t.Fatalf("logs=%d", len(logs))
	}
	if err = VerifyCommittedLogs(NitroReceipts, block, receipts, logs); err != nil {
		t.Fatal(err)
	}
	t.Logf("block=%d transactions=%d receipts=%d logs=%d", block.Number, len(block.Transactions), len(receipts), len(logs))
}

func TestNitroEnvelopeVectors(t *testing.T) {
	a, b := strings.Repeat("11", 20), strings.Repeat("22", 20)
	request, ticket := strings.Repeat("33", 32), strings.Repeat("44", 32)
	fixture := map[string]any{
		"chainId": "0xa4b1", "from": "0x" + a, "to": "0x" + b, "input": "0xabcd", "value": "0x7",
		"requestId": "0x" + request, "ticketId": "0x" + ticket, "nonce": "0x3", "maxFeePerGas": "0x4", "gas": "0x5",
		"refundTo": "0x" + a, "maxRefund": "0x8", "submissionFeeRefund": "0x9", "retryData": "0xabcd",
		"l1BaseFee": "0x1", "depositValue": "0x2", "retryTo": "0x" + b, "retryValue": "0x7", "beneficiary": "0x" + a, "maxSubmissionFee": "0x8",
	}
	for _, vector := range []struct {
		kind byte
		want string
	}{
		{0x64, "64f84f82a4b1a0" + request + "94" + a + "94" + b + "07"},
		{0x65, "65e082a4b194" + a + "030405800782abcd"},
		{0x66, "66f85482a4b1a0" + request + "94" + a + "040594" + b + "0782abcd"},
		{0x68, "68f86c82a4b10394" + a + "040594" + b + "0782abcda0" + ticket + "94" + a + "0809"},
		{0x69, "69f88182a4b1a0" + request + "94" + a + "0102040594" + b + "0794" + a + "0894" + b + "82abcd"},
		{0x6a, "6ac682a4b182abcd"},
	} {
		fixture["to"], fixture["refundTo"] = "0x"+b, "0x"+a
		if vector.kind == 0x65 {
			fixture["to"] = nil
		}
		if vector.kind == 0x69 {
			fixture["refundTo"] = "0x" + b
		}
		body, err := json.Marshal(fixture)
		if err != nil {
			t.Fatal(err)
		}
		got, err := transactionEnvelope(NitroReceipts, vector.kind, body)
		if err != nil || hex.EncodeToString(got) != vector.want {
			t.Fatalf("type %x envelope=%x want=%s err=%v", vector.kind, got, vector.want, err)
		}
		if _, err := transactionEnvelope(EVMReceipts, vector.kind, body); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("EVM codec accepted Nitro type %x: %v", vector.kind, err)
		}
	}
	for _, kind := range []byte{0x67, 0x78, 0xff} {
		if _, err := transactionEnvelope(NitroReceipts, kind, []byte(`{}`)); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("unsupported Nitro encoding %x: %v", kind, err)
		}
	}
	if _, err := transactionEnvelope(NitroReceipts, 0x6a, []byte(`{"chainId":"0xa4b1"}`)); !errors.Is(err, ErrInconsistent) {
		t.Fatalf("missing internal input accepted: %v", err)
	}
}
