package replay

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// TestAC09PublicBlockCapture reuses the production commitment verifier on
// captured read-only responses. It establishes internal commitments only.
func TestAC09PublicBlockCapture(t *testing.T) {
	root := os.Getenv("TITANARB_AC09_PUBLIC_CAPTURE")
	if root == "" {
		t.Skip("public capture directory not supplied")
	}
	f, err := os.Open(filepath.Join(root, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	type event struct {
		Kind   string `json:"kind"`
		Number int    `json:"number"`
		Status string `json:"status"`
		File   string `json:"response_file"`
		SHA    string `json:"sha256"`
	}
	responses := map[int]json.RawMessage{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 65536), 8<<20)
	for sc.Scan() {
		var e event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.Kind != "result" || e.Status != "ok" || e.Number < 79 || e.Number > 83 {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.Base(e.File)))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != e.SHA {
			t.Fatal("capture checksum", e.Number)
		}
		var wire struct {
			Result json.RawMessage `json:"result"`
		}
		if err = json.Unmarshal(b, &wire); err != nil {
			t.Fatal(err)
		}
		responses[e.Number] = wire.Result
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	var h types.Header
	var body struct {
		Transactions []json.RawMessage `json:"transactions"`
	}
	if json.Unmarshal(responses[79], &h) != nil || h.Number == nil || json.Unmarshal(responses[79], &body) != nil {
		t.Fatal("invalid header/body")
	}
	if h.Number.Uint64() != 250000000 || h.Hash() != common.HexToHash("0xa1cd445b4d96c115e590864242aee208ee240accd93ef147fab4a655080f5de5") {
		t.Fatal("unexpected header")
	}
	r := record{Ref: BlockRef{Anchor: Anchor{h.Number.Uint64(), h.Hash()}, Parent: h.ParentHash, Time: time.Unix(int64(h.Time), 0).UTC()}, ReceiptRoot: h.ReceiptHash, Header: responses[79], Bodies: body.Transactions}
	if err := json.Unmarshal(responses[80], &r.Receipts); err != nil {
		t.Fatal(err)
	}
	for _, b := range body.Transactions {
		var x struct{ Hash common.Hash }
		if json.Unmarshal(b, &x) != nil {
			t.Fatal("transaction")
		}
		r.Transactions = append(r.Transactions, x.Hash)
	}
	if err := r.verifyBodies(NitroReceipts); err != nil {
		t.Fatal(err)
	}
	logs, err := r.verifiedLogs(NitroReceipts)
	if err != nil {
		t.Fatal(err)
	}
	var filtered []types.Log
	if err = json.Unmarshal(responses[81], &filtered); err != nil || len(filtered) != 1 {
		t.Fatal("filtered logs", err)
	}
	var want []types.Log
	for _, l := range logs {
		if l.Address == filtered[0].Address {
			want = append(want, l)
		}
	}
	if err := reconcileBlockLogs(want, filtered); err != nil {
		t.Fatal(err)
	}
	var tx struct{ Hash, BlockHash common.Hash }
	var receipt types.Receipt
	if json.Unmarshal(responses[82], &tx) != nil || json.Unmarshal(responses[83], &receipt) != nil ||
		tx.Hash != r.Transactions[29] || tx.BlockHash != h.Hash() || receipt.TxHash != tx.Hash ||
		receipt.BlockHash != h.Hash() || receipt.TransactionIndex != 29 || receipt.Status != r.Receipts[29].Status {
		t.Fatal("transaction/receipt identity")
	}
	t.Logf("verified %d transaction bodies, %d receipts and %d logs; filtered log and index 29 match", len(r.Bodies), len(r.Receipts), len(logs))
}
