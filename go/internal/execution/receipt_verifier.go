package execution

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"slices"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

type ReceiptRPC interface {
	Call(context.Context, string, any, any) error
	ChainID(context.Context) (int64, error)
	BlockNumber(context.Context) (uint64, error)
	GetBlockByNumber(context.Context, string) (rpc.Block, error)
	VerifyCanonicalBlock(context.Context, int64, uint64, common.Hash) (rpc.Block, error)
}

// LossValuer converts actual native costs and realized funding-asset profit
// using independently qualified historical prices. No quote profit is used.
type LossValuer interface {
	Loss(context.Context, PlanSpec, *big.Int, *big.Int) (*big.Int, error)
}
type RPCReceiptVerifier struct {
	RPC           ReceiptRPC
	ReceiptFormat string
	Confirmations uint64
	Valuer        LossValuer
	// Explicitly permits only a reviewed gasUsed * effectiveGasPrice model.
	GasIncludesAllFees bool
}

func (v RPCReceiptVerifier) VerifyReceipt(ctx context.Context, i Intent) (Settlement, error) {
	var out Settlement
	s := i.Spec
	if v.RPC == nil || v.Valuer == nil || !v.GasIncludesAllFees || v.Confirmations == 0 ||
		i.Hash == (common.Hash{}) || s.Chain <= 0 {
		return out, errors.New("receipt verification policy unavailable")
	}
	chain, err := v.RPC.ChainID(ctx)
	if err != nil || chain != s.Chain {
		return out, errors.New("receipt chain mismatch")
	}
	out = Settlement{Hash: i.Hash, Candidate: i.Candidate, Chain: s.Chain, Nonce: i.Nonce, Destination: s.Destination}
	if i.ReceiptBlock != (common.Hash{}) && i.ReceiptNumber > 0 {
		b, err := v.RPC.GetBlockByNumber(ctx, hexutil.EncodeUint64(i.ReceiptNumber))
		if err != nil {
			return Settlement{}, err
		}
		if b.Number != hexutil.EncodeUint64(i.ReceiptNumber) || len(b.Hash) != 66 {
			return Settlement{}, errors.New("invalid canonical block")
		}
		if common.HexToHash(b.Hash) != i.ReceiptBlock {
			out.Block, out.Number = i.ReceiptBlock, i.ReceiptNumber
			return out, nil
		}
	}
	var receipt *types.Receipt
	if err = v.RPC.Call(ctx, "eth_getTransactionReceipt", []any{i.Hash}, &receipt); err != nil || receipt == nil {
		return Settlement{}, errors.Join(errors.New("receipt unavailable"), err)
	}
	if receipt.TxHash != i.Hash || receipt.BlockNumber == nil || !receipt.BlockNumber.IsUint64() ||
		receipt.BlockHash == (common.Hash{}) || receipt.EffectiveGasPrice == nil || receipt.EffectiveGasPrice.Sign() <= 0 ||
		receipt.GasUsed == 0 || receipt.Status > 1 {
		return Settlement{}, errors.New("invalid receipt")
	}
	number := receipt.BlockNumber.Uint64()
	block, err := v.RPC.VerifyCanonicalBlock(ctx, s.Chain, number, receipt.BlockHash)
	if err != nil {
		return Settlement{}, err
	}
	if int(receipt.TransactionIndex) >= len(block.Transactions) || common.HexToHash(block.Transactions[receipt.TransactionIndex]) != i.Hash {
		return Settlement{}, errors.New("receipt transaction not in canonical block")
	}
	var tx *types.Transaction
	if err = v.RPC.Call(ctx, "eth_getTransactionByHash", []any{i.Hash}, &tx); err != nil || tx == nil {
		return Settlement{}, errors.Join(errors.New("transaction unavailable"), err)
	}
	plan, err := NewPlan(s)
	if err != nil || plan.ID() != i.ID {
		return Settlement{}, errors.New("invalid persisted plan")
	}
	want := plan.unsigned(i.Nonce)
	signer := types.LatestSignerForChainID(big.NewInt(s.Chain))
	sender, err := types.Sender(signer, tx)
	if err != nil || sender != s.Signer || tx.Hash() != i.Hash || signer.Hash(tx) != signer.Hash(want) ||
		receipt.GasUsed > tx.Gas() || receipt.EffectiveGasPrice.Cmp(tx.GasFeeCap()) > 0 {
		return Settlement{}, errors.New("transaction differs from authorized request")
	}
	// Verify the receipt and its logs against the canonical receipt commitment.
	root := common.HexToHash(block.ReceiptsRoot)
	txs := make([]common.Hash, len(block.Transactions))
	for j, h := range block.Transactions {
		if len(h) != 66 {
			return Settlement{}, errors.New("invalid block transaction hash")
		}
		txs[j] = common.HexToHash(h)
	}
	var receipts types.Receipts
	var logs []types.Log
	if err = v.RPC.Call(ctx, "eth_getBlockReceipts", []any{receipt.BlockHash}, &receipts); err != nil {
		return Settlement{}, err
	}
	if err = v.RPC.Call(ctx, "eth_getLogs", []any{map[string]any{"blockHash": receipt.BlockHash}}, &logs); err != nil {
		return Settlement{}, err
	}
	var rawBlock json.RawMessage
	if err = v.RPC.Call(ctx, "eth_getBlockByHash", []any{receipt.BlockHash, true}, &rawBlock); err != nil {
		return Settlement{}, err
	}
	commitment, err := replay.VerifyBlockTransactions(v.ReceiptFormat, receipt.BlockHash, rawBlock)
	if err != nil || commitment.Number != number || commitment.ReceiptRoot != root || !slices.Equal(commitment.Transactions, txs) {
		return Settlement{}, errors.Join(errors.New("unverified block transaction commitment"), err)
	}
	if err = replay.VerifyCommittedLogs(v.ReceiptFormat, commitment, receipts, logs); err != nil {
		return Settlement{}, err
	}
	if int(receipt.TransactionIndex) >= len(receipts) || receipts[receipt.TransactionIndex].TxHash != i.Hash {
		return Settlement{}, errors.New("committed receipt missing")
	}
	committed := receipts[receipt.TransactionIndex]
	if committed.Status != receipt.Status || committed.GasUsed != receipt.GasUsed {
		return Settlement{}, errors.New("receipt disagreement")
	}
	var previous uint64
	if receipt.TransactionIndex > 0 {
		previous = receipts[receipt.TransactionIndex-1].CumulativeGasUsed
	}
	if committed.CumulativeGasUsed < previous || committed.CumulativeGasUsed-previous != committed.GasUsed {
		return Settlement{}, errors.New("invalid receipt gas accounting")
	}
	base, err := hexutil.DecodeBig(block.BaseFeePerGas)
	if err != nil {
		return Settlement{}, errors.New("missing canonical base fee")
	}
	effective := new(big.Int).Add(base, tx.GasTipCap())
	if effective.Cmp(tx.GasFeeCap()) > 0 {
		effective.Set(tx.GasFeeCap())
	}
	if receipt.EffectiveGasPrice.Cmp(effective) != 0 {
		return Settlement{}, errors.New("effective gas price mismatch")
	}
	profit := new(big.Int)
	eventOK := false
	if committed.Status == types.ReceiptStatusSuccessful {
		event := executorABI.Events["ArbitrageExecuted"]
		for _, log := range committed.Logs {
			if log.Address != s.Destination || len(log.Topics) != 2 || log.Topics[0] != event.ID ||
				common.BytesToAddress(log.Topics[1].Bytes()) != s.Funding {
				continue
			}
			values, err := event.Inputs.NonIndexed().Unpack(log.Data)
			if err != nil || len(values) != 5 || eventOK {
				return Settlement{}, errors.New("invalid execution event")
			}
			amount, a := values[0].(*big.Int)
			premium, b := values[1].(*big.Int)
			final, c := values[2].(*big.Int)
			p, d := values[3].(*big.Int)
			hops, f := values[4].(*big.Int)
			if !a || !b || !c || !d || !f || amount.Cmp(s.Request.Amount) != 0 || hops.Uint64() != uint64(len(s.Request.Steps)) ||
				final.Cmp(new(big.Int).Add(new(big.Int).Add(amount, premium), p)) != 0 || p.Cmp(s.Request.MinProfit) < 0 {
				return Settlement{}, errors.New("execution settlement mismatch")
			}
			profit.Set(p)
			out.Repaid = new(big.Int).Add(amount, premium)
			eventOK = true
		}
		if !eventOK {
			return Settlement{}, errors.New("execution event missing")
		}
	}
	cost := new(big.Int).Mul(new(big.Int).SetUint64(committed.GasUsed), receipt.EffectiveGasPrice)
	loss, err := v.Valuer.Loss(ctx, s, profit, cost)
	if err != nil {
		return Settlement{}, err
	}
	head, err := v.RPC.BlockNumber(ctx)
	if err != nil {
		return Settlement{}, err
	}
	out.Block, out.Number, out.Canonical = receipt.BlockHash, number, true
	out.Confirmed = head >= number && head-number >= v.Confirmations-1
	out.Success, out.ExecutionEvent = committed.Status == types.ReceiptStatusSuccessful, eventOK
	out.NativeCost, out.RealizedProfit, out.LossWei = cost, profit, loss
	return out, nil
}
