package replay

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

// Caller is the existing RPC transport. The capture code sends only the
// fixed read methods below and never exposes this interface to replay code.
type Caller interface {
	Call(context.Context, string, any, any) error
}

type Capture struct {
	caller   Caller
	maxCalls uint64
	calls    uint64
}

// NewCapture sets a hard per-invocation budget on logical RPC requests.
// The command uses the existing RPC pacing with transport retries disabled.
func NewCapture(c Caller, maxCalls uint64) (*Capture, error) {
	if c == nil || maxCalls == 0 {
		return nil, fmt.Errorf("RPC transport and positive request budget required")
	}
	return &Capture{caller: c, maxCalls: maxCalls}, nil
}

func (c *Capture) Calls() uint64 { return c.calls }

type RPCError struct {
	Method string
	Reason decisiontrace.Reason
	cause  error
}

func (e *RPCError) Error() string { return fmt.Sprintf("%s: %s", e.Method, e.Reason) }
func (e *RPCError) Unwrap() error { return e.cause }

func (c *Capture) call(ctx context.Context, method string, params any, result any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.calls >= c.maxCalls {
		return ErrBudget
	}
	c.calls++
	if err := c.caller.Call(ctx, method, params, result); err != nil {
		reason := rpc.DecisionReason(err, decisiontrace.RPCFailure)
		var remote *rpc.Error
		if reason == decisiontrace.RPCFailure && errors.As(err, &remote) {
			msg := strings.ToLower(remote.RPCMessage)
			if strings.Contains(msg, "not canonical") {
				return fmt.Errorf("%s: %w", method, ErrCanonical)
			}
			if remote.RPCCode == -32601 || remote.RPCCode == -32602 ||
				strings.Contains(msg, "missing trie node") || strings.Contains(msg, "historical state") ||
				strings.Contains(msg, "state is not available") || strings.Contains(msg, "pruned") {
				return fmt.Errorf("%s: %w", method, ErrUnsupported)
			}
		}
		return &RPCError{Method: method, Reason: reason, cause: err}
	}
	return nil
}

type rpcHeader struct {
	Number       hexutil.Uint64 `json:"number"`
	Hash         common.Hash    `json:"hash"`
	Parent       common.Hash    `json:"parentHash"`
	Timestamp    hexutil.Uint64 `json:"timestamp"`
	ReceiptRoot  common.Hash    `json:"receiptsRoot"`
	Transactions []common.Hash  `json:"transactions"`
}

func (h *rpcHeader) ref() BlockRef {
	return BlockRef{Anchor: Anchor{uint64(h.Number), h.Hash}, Parent: h.Parent, Time: time.Unix(int64(h.Timestamp), 0).UTC()}
}

func (c *Capture) header(ctx context.Context, n uint64) (*rpcHeader, error) {
	var h *rpcHeader
	if err := c.call(ctx, "eth_getBlockByNumber", []any{hexutil.EncodeUint64(n), false}, &h); err != nil {
		return nil, err
	}
	if h == nil {
		return nil, fmt.Errorf("%w: block %d unavailable", ErrGap, n)
	}
	if uint64(h.Number) != n || h.Hash == (common.Hash{}) || h.Parent == (common.Hash{}) || h.ReceiptRoot == (common.Hash{}) ||
		h.Timestamp == 0 || uint64(h.Timestamp) > 253402300799 || h.Transactions == nil {
		return nil, fmt.Errorf("%w: invalid requested header %d", ErrInconsistent, n)
	}
	return h, nil
}

func (c *Capture) block(ctx context.Context, s *Store, n uint64, prior *BlockRef) (record, error) {
	h, err := c.header(ctx, n)
	if err != nil {
		return record{}, err
	}
	ref := h.ref()
	if (n == s.plan.First.Number && ref.Anchor != s.plan.First) || (n == s.plan.Last.Number && ref.Anchor != s.plan.Last) ||
		(prior != nil && (ref.Parent != prior.Hash || ref.Time.Before(prior.Time))) {
		return record{}, fmt.Errorf("%w: block %d", ErrCanonical, n)
	}
	r := record{Ref: ref, ReceiptRoot: h.ReceiptRoot, Transactions: h.Transactions}
	if err := c.call(ctx, "eth_getBlockReceipts", []any{h.Hash}, &r.Receipts); err != nil {
		return record{}, err
	}
	if r.Receipts == nil {
		return record{}, fmt.Errorf("%w: null receipt response at %d", ErrGap, n)
	}
	want, err := r.verifiedLogs(s.plan.ReceiptFormat)
	if err != nil {
		return record{}, err
	}
	var got []types.Log
	if err := c.call(ctx, "eth_getLogs", []any{map[string]any{"blockHash": h.Hash}}, &got); err != nil {
		return record{}, err
	}
	if got == nil || len(want) != len(got) {
		return record{}, fmt.Errorf("%w: log count at %d", ErrGap, n)
	}
	for i, log := range got {
		expected := want[i]
		if log.BlockHash != expected.BlockHash || log.BlockNumber != expected.BlockNumber || log.Index != expected.Index ||
			log.TxHash != expected.TxHash || log.TxIndex != expected.TxIndex || log.Address != expected.Address ||
			log.Removed || !bytes.Equal(log.Data, expected.Data) || !slices.Equal(log.Topics, expected.Topics) {
			return record{}, fmt.Errorf("%w: block log %d/%d", ErrInconsistent, n, i)
		}
	}
	if len(s.plan.StateCalls) > 0 {
		r.State = make(map[string]hexutil.Bytes, len(s.plan.StateCalls))
	}
	for _, query := range s.plan.StateCalls {
		var value *hexutil.Bytes
		if err := c.call(ctx, "eth_call", []any{map[string]any{"to": query.To, "data": query.Data},
			map[string]any{"blockHash": h.Hash, "requireCanonical": true}}, &value); err != nil {
			return record{}, err
		}
		if value == nil {
			return record{}, fmt.Errorf("%w: null state response for %s", ErrUnsupported, query.ID)
		}
		r.State[query.ID] = *value
	}
	after, err := c.header(ctx, n)
	if err != nil {
		return record{}, err
	}
	if h.ref() != after.ref() || h.ReceiptRoot != after.ReceiptRoot || !slices.Equal(h.Transactions, after.Transactions) {
		return record{}, fmt.Errorf("%w: changed during capture at %d", ErrCanonical, n)
	}
	return r, nil
}

// Run resumes from the longest verified contiguous prefix, including after a
// crash between records. It never advances past a failed block.
func (c *Capture) Run(ctx context.Context, s *Store) (Manifest, error) {
	ctx = rpc.WithRequestClass(ctx, rpc.Background)
	ctx = rpc.WithRequestMetadata(ctx, "historical_capture", s.plan.First.Number)
	manifest, err := s.Manifest()
	if err != nil {
		return manifest, err
	}
	var chain hexutil.Uint64
	if err := c.call(ctx, "eth_chainId", []any{}, &chain); err != nil {
		return manifest, err
	}
	if uint64(chain) != s.plan.ChainID {
		return manifest, fmt.Errorf("%w: chain ID", ErrCanonical)
	}
	next := s.plan.First.Number
	prior := manifest.Last
	if prior != nil {
		h, err := c.header(ctx, prior.Number)
		if err != nil {
			return manifest, err
		}
		if h.ref() != *prior {
			return manifest, fmt.Errorf("%w: resume block %d", ErrCanonical, prior.Number)
		}
		next = prior.Number + 1
	}
	for n := next; n <= s.plan.Last.Number; n++ {
		r, err := c.block(ctx, s, n, prior)
		if err == nil {
			err = s.put(r)
		}
		if err != nil {
			partial, verifyErr := s.Manifest()
			if len(partial.Gaps) > 0 {
				partial.Gaps[0].Reason = failureCode(err)
			}
			return partial, errors.Join(err, verifyErr)
		}
		prior = &r.Ref
	}
	return s.Manifest()
}

func failureCode(err error) string {
	switch {
	case errors.Is(err, ErrGap):
		return "MISSING_BLOCK_OR_LOGS"
	case errors.Is(err, ErrCanonical):
		return "CANONICAL_MISMATCH"
	case errors.Is(err, ErrInconsistent):
		return "INCONSISTENT_RESPONSE"
	case errors.Is(err, ErrUnsupported):
		return "UNSUPPORTED_HISTORY"
	case errors.Is(err, ErrBudget):
		return "REQUEST_BUDGET"
	}
	var rpcErr *RPCError
	if errors.As(err, &rpcErr) {
		return string(rpcErr.Reason)
	}
	return string(decisiontrace.ErrorReason(err, "CAPTURE_FAILED"))
}
