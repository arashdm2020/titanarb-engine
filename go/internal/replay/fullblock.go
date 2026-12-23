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
		if len(r.Receipts) != len(r.Bodies) || r.Receipts[i] == nil || r.Receipts[i].Type != byte(typeID) {
			return fmt.Errorf("%w: transaction/receipt type at %d/%d", ErrInconsistent, r.Ref.Number, i)
		}
		txs[i] = payload
	}
	if types.DeriveSha(txs, trie.NewStackTrie(nil)) != header.TxHash {
		return fmt.Errorf("%w: transaction root at %d", ErrInconsistent, r.Ref.Number)
	}
	return nil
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
