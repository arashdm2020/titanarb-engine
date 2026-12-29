package replay

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/trie"
)

func parseFullBlock(n uint64, raw json.RawMessage) (*rpcHeader, json.RawMessage, []json.RawMessage, error) {
	var block *struct {
		rpcHeader
		Bodies []json.RawMessage `json:"transactions"`
	}
	if err := json.Unmarshal(raw, &block); err != nil {
		return nil, nil, nil, ErrInconsistent
	}
	if block == nil {
		return nil, nil, nil, ErrGap
	}
	if block.Bodies == nil {
		return nil, nil, nil, ErrGap
	}
	block.Transactions = make([]common.Hash, len(block.Bodies))
	for i, body := range block.Bodies {
		var tx struct{ Hash common.Hash }
		if err := json.Unmarshal(body, &tx); err != nil || tx.Hash == (common.Hash{}) {
			return nil, nil, nil, ErrInconsistent
		}
		block.Transactions[i] = tx.Hash
	}
	h, err := validateHeader(n, &block.rpcHeader)
	if err != nil {
		return nil, nil, nil, err
	}
	var canonical types.Header
	if err := json.Unmarshal(raw, &canonical); err != nil || canonical.Hash() != h.Hash {
		return nil, nil, nil, fmt.Errorf("%w: full header commitment at %d", ErrInconsistent, n)
	}
	header, err := json.Marshal(&canonical)
	return h, header, block.Bodies, err
}

func (r record) verifyBodies(format string) error {
	return r.verifyTransactionBodies(format, true)
}

func (r record) verifyTransactionBodies(format string, checkReceipts bool) error {
	var header types.Header
	if err := json.Unmarshal(r.Header, &header); err != nil || header.Number == nil || !header.Number.IsUint64() ||
		header.Number.Uint64() != r.Ref.Number || header.Hash() != r.Ref.Hash || header.ParentHash != r.Ref.Parent ||
		header.Time != uint64(r.Ref.Time.Unix()) || header.ReceiptHash != r.ReceiptRoot || len(r.Bodies) != len(r.Transactions) {
		return fmt.Errorf("%w: full block evidence at %d", ErrInconsistent, r.Ref.Number)
	}
	txs := make(transactionEnvelopes, len(r.Bodies))
	for i, body := range r.Bodies {
		var binding struct {
			Hash             common.Hash
			BlockHash        common.Hash
			BlockNumber      *hexutil.Uint64
			TransactionIndex *hexutil.Uint64
			Type             *hexutil.Uint64
		}
		if err := json.Unmarshal(body, &binding); err != nil || binding.Hash != r.Transactions[i] ||
			binding.BlockHash != r.Ref.Hash || binding.BlockNumber == nil || uint64(*binding.BlockNumber) != r.Ref.Number ||
			binding.TransactionIndex == nil || uint64(*binding.TransactionIndex) != uint64(i) || binding.Type == nil {
			return fmt.Errorf("%w: body identity at %d/%d", ErrInconsistent, r.Ref.Number, i)
		}
		typeID := uint64(*binding.Type)
		if typeID > 255 {
			return fmt.Errorf("%w: transaction type at %d/%d", ErrUnsupported, r.Ref.Number, i)
		}
		payload, err := transactionEnvelope(format, byte(typeID), body)
		if err != nil {
			return fmt.Errorf("transaction %d/%d: %w", r.Ref.Number, i, err)
		}
		if crypto.Keccak256Hash(payload) != binding.Hash {
			return fmt.Errorf("%w: transaction hash at %d/%d", ErrInconsistent, r.Ref.Number, i)
		}
		if checkReceipts && (len(r.Receipts) != len(r.Bodies) || r.Receipts[i] == nil || r.Receipts[i].Type != byte(typeID)) {
			return fmt.Errorf("%w: transaction/receipt type at %d/%d", ErrInconsistent, r.Ref.Number, i)
		}
		txs[i] = payload
	}
	if types.DeriveSha(txs, trie.NewStackTrie(nil)) != header.TxHash {
		return fmt.Errorf("%w: transaction root at %d", ErrInconsistent, r.Ref.Number)
	}
	return nil
}

// BlockCommitment binds the complete ordered transaction list and receipt
// root to a header whose RLP hash was checked against the requested hash.
// It does not establish consensus finality or canonical ancestry.
type BlockCommitment struct {
	Number                    uint64
	Hash, Parent, ReceiptRoot common.Hash
	Transactions              []common.Hash
	TransactionTypes          []uint8
}

func VerifyBlockTransactions(format string, expected common.Hash, raw json.RawMessage) (BlockCommitment, error) {
	var out BlockCommitment
	if (format != EVMReceipts && format != NitroReceipts) || expected == (common.Hash{}) {
		return out, ErrUnsupported
	}
	var identity struct {
		Number *hexutil.Uint64 `json:"number"`
	}
	if json.Unmarshal(raw, &identity) != nil || identity.Number == nil {
		return out, ErrInconsistent
	}
	n := uint64(*identity.Number)
	h, header, bodies, err := parseFullBlock(n, raw)
	if err != nil {
		return out, err
	}
	if h.Hash != expected || len(bodies) > 65536 {
		return out, ErrInconsistent
	}
	r := record{Ref: h.ref(), ReceiptRoot: h.ReceiptRoot, Transactions: h.Transactions, Header: header, Bodies: bodies}
	if err := r.verifyTransactionBodies(format, false); err != nil {
		return out, err
	}
	out = BlockCommitment{Number: n, Hash: h.Hash, Parent: h.Parent, ReceiptRoot: h.ReceiptRoot,
		Transactions: h.Transactions, TransactionTypes: make([]uint8, len(bodies))}
	for i, body := range bodies {
		var b struct {
			Type *hexutil.Uint64 `json:"type"`
		}
		if json.Unmarshal(body, &b) != nil || b.Type == nil || uint64(*b.Type) > 255 {
			return BlockCommitment{}, ErrInconsistent
		}
		out.TransactionTypes[i] = uint8(*b.Type)
	}
	return out, nil
}

// VerifyCommittedLogs additionally checks transaction/receipt type alignment.
func VerifyCommittedLogs(format string, block BlockCommitment, receipts types.Receipts, logs []types.Log) error {
	if len(block.Transactions) != len(block.TransactionTypes) || len(receipts) != len(block.TransactionTypes) {
		return ErrInconsistent
	}
	for i, r := range receipts {
		if r == nil || r.Type != block.TransactionTypes[i] {
			return ErrInconsistent
		}
	}
	return VerifyBlockLogs(format, block.Number, block.Hash, block.ReceiptRoot, block.Transactions, receipts, logs)
}

type transactionEnvelopes [][]byte

func (t transactionEnvelopes) Len() int                           { return len(t) }
func (t transactionEnvelopes) EncodeIndex(i int, w *bytes.Buffer) { w.Write(t[i]) }

func transactionEnvelope(format string, kind byte, body json.RawMessage) ([]byte, error) {
	if kind > types.SetCodeTxType {
		if format != NitroReceipts {
			return nil, ErrUnsupported
		}
		return nitroBody(kind, body)
	}
	var tx types.Transaction
	if err := json.Unmarshal(body, &tx); err != nil || tx.Type() != kind {
		return nil, ErrInconsistent
	}
	return tx.WithoutBlobTxSidecar().MarshalBinary()
}
