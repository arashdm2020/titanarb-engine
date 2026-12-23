package replay

import (
	"encoding/json"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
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
	var txs types.Transactions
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
		// Preserve chain-specific bodies verbatim. Their trie requires a
		// transaction codec alongside the configured receipt codec.
		if format == EVMReceipts {
			var tx types.Transaction
			if err := json.Unmarshal(body, &tx); err != nil || tx.Hash() != binding.Hash {
				return fmt.Errorf("%w: EVM transaction commitment at %d/%d", ErrInconsistent, r.Ref.Number, i)
			}
			txs = append(txs, &tx)
		}
	}
	if format == EVMReceipts && types.DeriveSha(txs, trie.NewStackTrie(nil)) != header.TxHash {
		return fmt.Errorf("%w: transaction root at %d", ErrInconsistent, r.Ref.Number)
	}
	return nil
}
