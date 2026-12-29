package market

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/registry"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

type StateAnchor struct {
	Number uint64
	Hash   common.Hash
	Parent common.Hash
}

type StateHeader struct {
	StateAnchor
	ReceiptRoot      common.Hash
	Transactions     []common.Hash
	TransactionTypes []uint8
}

// StateSource supplies validated canonical evidence. The client adapter keeps
// chain-specific receipt commitment rules outside the state machine.
type StateSource interface {
	Header(context.Context, common.Hash) (StateHeader, error)
	Verify(context.Context, StateHeader) error
	Logs(context.Context, StateHeader) ([]types.Log, error)
	Pool(context.Context, StateAnchor, pools.Pool, bool) (pools.Pool, error)
}

// StateTickSource is optional until the configured venue's pinned tick
// layout is qualified. A nil witness explicitly represents unavailable ticks.
type StateTickSource interface {
	Ticks(context.Context, StateAnchor, pools.Pool) (*pools.TickState, error)
}

type RPCStateSource struct {
	Client        *rpc.Client
	ChainID       int64
	ReceiptFormat string
}

func ParseStateHash(value string) (common.Hash, error) {
	var hash common.Hash
	if err := hash.UnmarshalText([]byte(value)); err != nil || hash == (common.Hash{}) {
		return common.Hash{}, errors.New("invalid canonical block hash")
	}
	return hash, nil
}

func stateHeader(b rpc.Block) (StateHeader, error) {
	n, numberErr := hexutil.DecodeUint64(b.Number)
	hash, hashErr := ParseStateHash(b.Hash)
	parent, parentErr := ParseStateHash(b.ParentHash)
	root, rootErr := ParseStateHash(b.ReceiptsRoot)
	if errors.Join(numberErr, hashErr, parentErr, rootErr) != nil || n == 0 || b.Transactions == nil || len(b.Transactions) > 65536 {
		return StateHeader{}, errors.New("invalid canonical block header")
	}
	h := StateHeader{StateAnchor: StateAnchor{n, hash, parent}, ReceiptRoot: root, Transactions: make([]common.Hash, len(b.Transactions))}
	for i, raw := range b.Transactions {
		tx, err := ParseStateHash(raw)
		if err != nil {
			return StateHeader{}, err
		}
		h.Transactions[i] = tx
	}
	return h, nil
}

func (s RPCStateSource) Header(ctx context.Context, hash common.Hash) (StateHeader, error) {
	var raw json.RawMessage
	if err := s.Client.Call(ctx, "eth_getBlockByHash", []any{hash, true}, &raw); err != nil {
		return StateHeader{}, err
	}
	b, err := replay.VerifyBlockTransactions(s.ReceiptFormat, hash, raw)
	if err != nil || b.Number == 0 {
		return StateHeader{}, errors.Join(errors.New("unverified block commitment"), err)
	}
	return StateHeader{StateAnchor: StateAnchor{b.Number, b.Hash, b.Parent}, ReceiptRoot: b.ReceiptRoot,
		Transactions: b.Transactions, TransactionTypes: b.TransactionTypes}, nil
}

func (s RPCStateSource) Verify(ctx context.Context, expected StateHeader) error {
	b, err := s.Client.VerifyCanonicalBlock(ctx, s.ChainID, expected.Number, expected.Hash)
	if err != nil {
		return err
	}
	verified, err := stateHeader(b)
	if err != nil {
		return err
	}
	if verified.StateAnchor != expected.StateAnchor || verified.ReceiptRoot != expected.ReceiptRoot ||
		!slices.Equal(verified.Transactions, expected.Transactions) {
		return errors.New("canonical block metadata disagreement")
	}
	return nil
}

func (s RPCStateSource) Logs(ctx context.Context, header StateHeader) ([]types.Log, error) {
	var receipts types.Receipts
	var logs []types.Log
	if err := s.Client.Call(ctx, "eth_getBlockReceipts", []any{header.Hash}, &receipts); err != nil {
		return nil, err
	}
	if err := s.Client.Call(ctx, "eth_getLogs", []any{map[string]any{"blockHash": header.Hash}}, &logs); err != nil {
		return nil, err
	}
	if len(logs) > 65536 {
		return nil, errors.New("canonical block log limit")
	}
	commitment := replay.BlockCommitment{Number: header.Number, Hash: header.Hash, Parent: header.Parent,
		ReceiptRoot: header.ReceiptRoot, Transactions: header.Transactions, TransactionTypes: header.TransactionTypes}
	if err := replay.VerifyCommittedLogs(s.ReceiptFormat, commitment, receipts, logs); err != nil {
		return nil, fmt.Errorf("block %d: %w", header.Number, err)
	}
	return logs, nil
}

func (s RPCStateSource) Pool(ctx context.Context, anchor StateAnchor, pool pools.Pool, first bool) (pools.Pool, error) {
	return pools.ReadPinnedCore(ctx, s.Client, s.ChainID, anchor.Hash, pool, first)
}

// Ticks supplies only the verified Uniswap V3 storage interface. Algebra
// requires its own qualified tick and fee witnesses and remains unavailable.
func (s RPCStateSource) Ticks(ctx context.Context, anchor StateAnchor, pool pools.Pool) (*pools.TickState, error) {
	if pool.ProtocolVersion() != registry.UniswapV3 {
		return nil, nil
	}
	return pools.ReadPinnedV3Ticks(ctx, s.Client, s.ChainID, anchor.Hash, pool, 1, 128)
}

func normalizePoolIdentity(pool pools.Pool) (pools.Pool, error) {
	if !common.IsHexAddress(pool.Address) || !common.IsHexAddress(pool.Token0) || !common.IsHexAddress(pool.Token1) ||
		common.HexToAddress(pool.Address) == (common.Address{}) || common.HexToAddress(pool.Token0) == (common.Address{}) ||
		common.HexToAddress(pool.Token1) == (common.Address{}) || strings.EqualFold(pool.Token0, pool.Token1) ||
		(pool.DEX != pools.UniswapV3 && pool.DEX != pools.CamelotV3) {
		return pools.Pool{}, errors.New("invalid canonical pool identity")
	}
	if pools.ProtocolFamily(pool.ProtocolVersion()) != pool.DEX ||
		(pool.DeploymentID != "" && (!common.IsHexAddress(pool.Factory) || common.HexToAddress(pool.Factory) == (common.Address{}))) {
		return pools.Pool{}, errors.New("invalid pool protocol identity")
	}
	return pools.Pool{Address: strings.ToLower(pool.Address), Token0: strings.ToLower(pool.Token0),
		Token1: strings.ToLower(pool.Token1), DEX: pool.DEX, Fee: pool.Fee, DeploymentID: pool.DeploymentID,
		Protocol: pool.Protocol, Factory: strings.ToLower(pool.Factory), MinLiquidityRaw: pool.MinLiquidityRaw,
		MetadataBound: pool.MetadataBound, ExecutionRestricted: pool.ExecutionRestricted,
		Token0Decimals: pool.Token0Decimals, Token1Decimals: pool.Token1Decimals}, nil
}

func samePoolIdentity(a, b pools.Pool) bool {
	return a.Address == b.Address && a.Token0 == b.Token0 && a.Token1 == b.Token1 && a.DEX == b.DEX && a.Fee == b.Fee &&
		a.DeploymentID == b.DeploymentID && a.Protocol == b.Protocol && strings.EqualFold(a.Factory, b.Factory) && a.MinLiquidityRaw == b.MinLiquidityRaw &&
		a.MetadataBound == b.MetadataBound && a.Token0Decimals == b.Token0Decimals && a.Token1Decimals == b.Token1Decimals &&
		a.ExecutionRestricted == b.ExecutionRestricted
}
