package replay

import (
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rlp"
)

// Nitro's typed envelopes commit the type byte followed by the RLP list of
// consensus fields. Field order follows OffchainLabs/go-ethereum@260bc5dcbd5a.
// The Classic 0x78 wrapper has an externally supplied hash and is excluded.
func nitroBody(kind byte, raw json.RawMessage) ([]byte, error) {
	var tx struct {
		ChainID, Value, MaxFeePerGas, GasPrice     *hexutil.Big
		MaxRefund, SubmissionFeeRefund, L1BaseFee  *hexutil.Big
		DepositValue, RetryValue, MaxSubmissionFee *hexutil.Big
		Nonce, Gas                                 *hexutil.Uint64
		From, To, RefundTo, RetryTo, Beneficiary   *common.Address
		RequestID, TicketID                        *common.Hash
		Input, RetryData                           *hexutil.Bytes
	}
	if err := json.Unmarshal(raw, &tx); err != nil {
		return nil, ErrInconsistent
	}
	if kind == 0x78 || !nitroReceiptType(kind) {
		return nil, fmt.Errorf("%w: Nitro body type 0x%x", ErrUnsupported, kind)
	}
	if tx.ChainID == nil || tx.ChainID.ToInt().Sign() <= 0 {
		return nil, ErrInconsistent
	}
	chain := tx.ChainID.ToInt()
	if kind == 0x6a {
		if tx.Input == nil {
			return nil, ErrInconsistent
		}
		return encodeNitro(kind, chain, []byte(*tx.Input))
	}
	if tx.From == nil {
		return nil, ErrInconsistent
	}
	from := *tx.From
	if kind == 0x64 {
		if tx.RequestID == nil || tx.To == nil || tx.Value == nil {
			return nil, ErrInconsistent
		}
		return encodeNitro(kind, chain, *tx.RequestID, from, *tx.To, tx.Value.ToInt())
	}
	fee := tx.MaxFeePerGas
	if kind == 0x65 && tx.GasPrice != nil && tx.GasPrice.ToInt().Sign() > 0 {
		if fee != nil && fee.ToInt().Cmp(tx.GasPrice.ToInt()) != 0 {
			return nil, ErrInconsistent
		}
		fee = tx.GasPrice
	}
	if fee == nil || tx.Gas == nil {
		return nil, ErrInconsistent
	}
	cap, gas := fee.ToInt(), uint64(*tx.Gas)
	if kind == 0x69 {
		if tx.RequestID == nil || tx.L1BaseFee == nil || tx.DepositValue == nil || tx.RetryValue == nil ||
			tx.Beneficiary == nil || tx.MaxSubmissionFee == nil || tx.RefundTo == nil || tx.RetryData == nil {
			return nil, ErrInconsistent
		}
		return encodeNitro(kind, chain, *tx.RequestID, from, tx.L1BaseFee.ToInt(), tx.DepositValue.ToInt(),
			cap, gas, nullableAddress(tx.RetryTo), tx.RetryValue.ToInt(), *tx.Beneficiary, tx.MaxSubmissionFee.ToInt(), *tx.RefundTo, []byte(*tx.RetryData))
	}
	if tx.Value == nil || tx.Input == nil {
		return nil, ErrInconsistent
	}
	to, value, input := nullableAddress(tx.To), tx.Value.ToInt(), []byte(*tx.Input)
	switch kind {
	case 0x65:
		if tx.Nonce == nil {
			return nil, ErrInconsistent
		}
		return encodeNitro(kind, chain, from, uint64(*tx.Nonce), cap, gas, to, value, input)
	case 0x66:
		if tx.RequestID == nil {
			return nil, ErrInconsistent
		}
		return encodeNitro(kind, chain, *tx.RequestID, from, cap, gas, to, value, input)
	case 0x68:
		if tx.Nonce == nil || tx.TicketID == nil || tx.RefundTo == nil || tx.MaxRefund == nil || tx.SubmissionFeeRefund == nil {
			return nil, ErrInconsistent
		}
		return encodeNitro(kind, chain, uint64(*tx.Nonce), from, cap, gas, to, value, input,
			*tx.TicketID, *tx.RefundTo, tx.MaxRefund.ToInt(), tx.SubmissionFeeRefund.ToInt())
	default:
		return nil, ErrUnsupported
	}
}

func nullableAddress(address *common.Address) []byte {
	if address == nil {
		return nil
	}
	return address.Bytes()
}

func encodeNitro(kind byte, values ...any) ([]byte, error) {
	for _, value := range values {
		if n, ok := value.(*big.Int); ok && (n.Sign() < 0 || n.BitLen() > 256) {
			return nil, ErrInconsistent
		}
	}
	payload, err := rlp.EncodeToBytes(values)
	if err != nil {
		return nil, ErrInconsistent
	}
	return append([]byte{kind}, payload...), nil
}
