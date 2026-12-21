package replay

import (
	"bytes"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/trie"
)

const (
	EVMReceipts   = "evm-receipts-v1"
	NitroReceipts = "arbitrum-nitro-receipts-v1"
)

func receiptRoot(format string, receipts types.Receipts) (common.Hash, error) {
	for _, receipt := range receipts {
		if receipt.Type <= types.SetCodeTxType {
			continue
		}
		if format != NitroReceipts || !nitroReceiptType(receipt.Type) {
			return common.Hash{}, fmt.Errorf("%w: receipt type 0x%x for %s", ErrUnsupported, receipt.Type, format)
		}
	}
	var list types.DerivableList = receipts
	if format == NitroReceipts {
		list = nitroReceipts(receipts)
	}
	return types.DeriveSha(list, trie.NewStackTrie(nil)), nil
}

func nitroReceiptType(txType uint8) bool {
	switch txType {
	case 0x64, 0x65, 0x66, 0x68, 0x69, 0x6a, 0x78:
		return true
	default:
		return false
	}
}

// Nitro-specific receipts use the same RLP payload as legacy EVM receipts.
// The Nitro legacy wrapper (0x78) commits without a type prefix.
type nitroReceipts types.Receipts

func (r nitroReceipts) Len() int { return len(r) }
func (r nitroReceipts) EncodeIndex(i int, w *bytes.Buffer) {
	receipt := r[i]
	if receipt.Type <= types.SetCodeTxType {
		types.Receipts(r).EncodeIndex(i, w)
		return
	}
	if receipt.Type != 0x78 {
		w.WriteByte(receipt.Type)
	}
	payload := *receipt
	payload.Type = types.LegacyTxType
	types.Receipts{&payload}.EncodeIndex(0, w)
}
