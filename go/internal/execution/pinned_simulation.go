package execution

import (
	"bytes"
	"context"
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

type PinnedCaller interface {
	EthCallPinned(context.Context, int64, common.Hash, map[string]string) (string, error)
}

// PinnedSimulator executes the exact unsigned transaction semantics against
// the candidate's canonical hash. An unsupported selector fails closed.
type PinnedSimulator struct{ Caller PinnedCaller }

func (s PinnedSimulator) Simulate(ctx context.Context, p PlanSpec, tx *types.Transaction) error {
	if s.Caller == nil || tx == nil || tx.To() == nil || tx.Type() != types.DynamicFeeTxType ||
		tx.ChainId().Cmp(big.NewInt(p.Chain)) != 0 || *tx.To() != p.Destination || tx.Value().Sign() != 0 ||
		p.FeeCap == nil || p.TipCap == nil || tx.Gas() != p.Gas ||
		tx.GasFeeCap().Cmp(p.FeeCap) != 0 || tx.GasTipCap().Cmp(p.TipCap) != 0 {
		return errors.New("invalid simulation transaction")
	}
	data, err := p.Request.Calldata()
	if err != nil || !bytes.Equal(data, tx.Data()) {
		return errors.New("simulation calldata differs from intent")
	}
	call := map[string]string{"from": p.Signer.Hex(), "to": tx.To().Hex(), "data": hexutil.Encode(tx.Data()),
		"value": hexutil.EncodeBig(tx.Value()), "gas": hexutil.EncodeUint64(tx.Gas()),
		"nonce": hexutil.EncodeUint64(tx.Nonce()), "type": "0x2",
		"maxFeePerGas": hexutil.EncodeBig(tx.GasFeeCap()), "maxPriorityFeePerGas": hexutil.EncodeBig(tx.GasTipCap())}
	_, err = s.Caller.EthCallPinned(ctx, p.Chain, p.Block, call)
	return err
}
