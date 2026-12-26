package replay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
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
	calls    atomic.Uint64
	options  CaptureOptions
	stats    AcquisitionStats
}

// CaptureOptions bounds the ordered commit window. A secondary, when set,
// independently checks the endpoints and every VerifyEvery-th height.
type CaptureOptions struct {
	Workers     int
	Window      int
	Secondary   Caller
	VerifyEvery uint64
}

type Read struct {
	Method string
	Params any
	Result any
}

type batchCaller interface {
	Batch(context.Context, []Read) []error
}

// NewCapture sets a hard per-invocation budget on logical RPC requests.
// The command uses the existing RPC pacing with transport retries disabled.
func NewCapture(c Caller, maxCalls uint64) (*Capture, error) {
	return NewParallelCapture(c, maxCalls, CaptureOptions{Workers: 1, Window: 1})
}

func NewParallelCapture(c Caller, maxCalls uint64, options CaptureOptions) (*Capture, error) {
	if c == nil || maxCalls == 0 {
		return nil, fmt.Errorf("RPC transport and positive request budget required")
	}
	if options.Workers < 1 || options.Window < options.Workers || options.Window > 256 ||
		(options.Secondary == nil) != (options.VerifyEvery == 0) {
		return nil, fmt.Errorf("invalid acquisition worker, window or verification settings")
	}
	return &Capture{caller: c, maxCalls: maxCalls, options: options}, nil
}

func (c *Capture) Calls() uint64 { return c.calls.Load() }

type RPCError struct {
	Method string
	Reason decisiontrace.Reason
	cause  error
}

func (e *RPCError) Error() string { return fmt.Sprintf("%s: %s", e.Method, e.Reason) }
func (e *RPCError) Unwrap() error { return e.cause }

func (c *Capture) call(ctx context.Context, method string, params any, result any) error {
	return c.callWith(ctx, c.caller, Read{method, params, result})
}

func (c *Capture) reserve(ctx context.Context, count uint64) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	for {
		used := c.calls.Load()
		if count > c.maxCalls-used {
			return ErrBudget
		}
		if c.calls.CompareAndSwap(used, used+count) {
			return nil
		}
	}
}

func (c *Capture) callWith(ctx context.Context, caller Caller, read Read) error {
	if err := c.reserve(ctx, 1); err != nil {
		return err
	}
	return classifyRead(read.Method, caller.Call(ctx, read.Method, read.Params, read.Result))
}

func (c *Capture) readBlockInputs(ctx context.Context, reads []Read, optional []bool) error {
	if caller, ok := c.caller.(batchCaller); ok && len(reads) > 1 {
		if err := c.reserve(ctx, uint64(len(reads))); err != nil {
			return err
		}
		results := caller.Batch(ctx, reads)
		if len(results) != len(reads) {
			return ErrInconsistent
		}
		for i, err := range results {
			if err = classifyRead(reads[i].Method, err); err != nil && !(optional[i] && errors.Is(err, ErrUnsupported)) {
				return err
			}
		}
		return nil
	}
	for i, read := range reads {
		if err := c.callWith(ctx, c.caller, read); err != nil && !(optional[i] && errors.Is(err, ErrUnsupported)) {
			return err
		}
	}
	return nil
}

func classifyRead(method string, err error) error {
	if errors.Is(err, ErrBudget) || errors.Is(err, ErrInconsistent) || errors.Is(err, ErrUnsupported) || errors.Is(err, context.Canceled) {
		return err
	}
	if err != nil {
		reason := rpc.DecisionReason(err, decisiontrace.RPCFailure)
		var remote *rpc.Error
		if reason != decisiontrace.Quota && reason != decisiontrace.Timeout && errors.As(err, &remote) {
			msg := strings.ToLower(remote.RPCMessage)
			if strings.Contains(msg, "not canonical") {
				return fmt.Errorf("%s: %w", method, ErrCanonical)
			}
			if remote.RPCCode == -32601 || remote.RPCCode == -32602 || (method == "eth_call" && strings.Contains(msg, "execution reverted")) ||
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
	return c.readHeader(ctx, c.caller, n)
}

func (c *Capture) readHeader(ctx context.Context, caller Caller, n uint64) (*rpcHeader, error) {
	var h *rpcHeader
	if err := c.callWith(ctx, caller, Read{"eth_getBlockByNumber", []any{hexutil.EncodeUint64(n), false}, &h}); err != nil {
		return nil, err
	}
	return validateHeader(n, h)
}

func validateHeader(n uint64, h *rpcHeader) (*rpcHeader, error) {
	if h == nil {
		return nil, fmt.Errorf("%w: block %d unavailable", ErrGap, n)
	}
	if uint64(h.Number) != n || h.Hash == (common.Hash{}) || h.Parent == (common.Hash{}) || h.ReceiptRoot == (common.Hash{}) ||
		h.Timestamp == 0 || uint64(h.Timestamp) > 253402300799 || h.Transactions == nil {
		return nil, fmt.Errorf("%w: invalid requested header %d", ErrInconsistent, n)
	}
	return h, nil
}

func (c *Capture) block(ctx context.Context, s *Store, n uint64) (record, error) {
	var r record
	var h *rpcHeader
	var err error
	if s.plan.FullBlocks {
		var raw json.RawMessage
		if err = c.call(ctx, "eth_getBlockByNumber", []any{hexutil.EncodeUint64(n), true}, &raw); err == nil {
			h, r.Header, r.Bodies, err = parseFullBlock(n, raw)
		}
	} else {
		h, err = c.header(ctx, n)
	}
	if err != nil {
		return record{}, err
	}
	ref := h.ref()
	if (n == s.plan.First.Number && ref.Anchor != s.plan.First) || (n == s.plan.Last.Number && ref.Anchor != s.plan.Last) {
		return record{}, fmt.Errorf("%w: block %d", ErrCanonical, n)
	}
	r.Ref, r.ReceiptRoot, r.Transactions = ref, h.ReceiptRoot, h.Transactions
	var got []types.Log
	var rawReceipts []json.RawMessage
	var receiptResult any = &r.Receipts
	if s.plan.Economics != nil && s.plan.Economics.ReceiptL1GasField != "" {
		receiptResult = &rawReceipts
	}
	reads := []Read{
		{"eth_getBlockReceipts", []any{h.Hash}, receiptResult},
		{"eth_getLogs", []any{map[string]any{"blockHash": h.Hash}}, &got},
	}
	// This cache is tied to one immutable hash and one acquisition attempt.
	// A later canonical check always goes to the provider.
	type stateKey struct {
		from common.Address
		to   common.Address
		data string
	}
	keyFor := func(query StateCall) stateKey {
		key := stateKey{to: query.To, data: string(query.Data)}
		if query.From != nil {
			key.from = *query.From
		}
		return key
	}
	type stateRead struct {
		index int
		value **hexutil.Bytes
	}
	state := make(map[stateKey]stateRead)
	optional := make([]bool, len(reads), len(reads)+len(s.plan.StateCalls))
	for _, query := range s.plan.StateCalls {
		key := keyFor(query)
		if entry, ok := state[key]; ok {
			optional[entry.index] = optional[entry.index] && query.Optional
			continue
		}
		value := new(*hexutil.Bytes)
		state[key] = stateRead{len(reads), value}
		optional = append(optional, query.Optional)
		call := map[string]any{"to": query.To, "data": query.Data}
		if query.From != nil {
			call["from"] = query.From
		}
		reads = append(reads, Read{"eth_call", []any{call,
			map[string]any{"blockHash": h.Hash, "requireCanonical": true}}, value})
	}
	if err := c.readBlockInputs(ctx, reads, optional); err != nil {
		return record{}, err
	}
	if rawReceipts != nil {
		r.Receipts = make(types.Receipts, len(rawReceipts))
		r.ReceiptL1Gas = make([]*hexutil.Uint64, len(rawReceipts))
		for i, raw := range rawReceipts {
			var fields map[string]json.RawMessage
			if json.Unmarshal(raw, &r.Receipts[i]) != nil || json.Unmarshal(raw, &fields) != nil {
				return record{}, ErrInconsistent
			}
			if value, ok := fields[s.plan.Economics.ReceiptL1GasField]; ok && json.Unmarshal(value, &r.ReceiptL1Gas[i]) != nil {
				return record{}, ErrInconsistent
			}
		}
	}
	if r.Receipts == nil {
		return record{}, fmt.Errorf("%w: null receipt response at %d", ErrGap, n)
	}
	want, err := r.verifiedLogs(s.plan.ReceiptFormat)
	if err != nil {
		return record{}, err
	}
	if s.plan.FullBlocks {
		if err := r.verifyBodies(s.plan.ReceiptFormat); err != nil {
			return record{}, err
		}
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
		value := *state[keyFor(query)].value
		if value == nil {
			if query.Optional {
				r.MissingState = append(r.MissingState, query.ID)
				continue
			}
			return record{}, fmt.Errorf("%w: null state response for %s", ErrUnsupported, query.ID)
		}
		r.State[query.ID] = *value
	}
	after, err := c.header(ctx, n)
	if err != nil {
		return record{}, err
	}
	if !sameHeader(h, after) {
		return record{}, fmt.Errorf("%w: changed during capture at %d", ErrCanonical, n)
	}
	if c.options.Secondary != nil && (n == s.plan.Last.Number || (n-s.plan.First.Number)%c.options.VerifyEvery == 0) {
		other, err := c.readHeader(ctx, c.options.Secondary, n)
		if err != nil {
			return record{}, err
		}
		if !sameHeader(h, other) {
			return record{}, fmt.Errorf("%w: secondary header at %d", ErrCanonical, n)
		}
	}
	return r, nil
}

func sameHeader(a, b *rpcHeader) bool {
	return a.ref() == b.ref() && a.ReceiptRoot == b.ReceiptRoot && slices.Equal(a.Transactions, b.Transactions)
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
	if c.options.Secondary != nil {
		var secondaryChain hexutil.Uint64
		if err := c.callWith(ctx, c.options.Secondary, Read{"eth_chainId", []any{}, &secondaryChain}); err != nil {
			return manifest, err
		}
		if uint64(secondaryChain) != s.plan.ChainID {
			return manifest, fmt.Errorf("%w: secondary chain ID", ErrCanonical)
		}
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
	if err := c.acquire(ctx, s, next, prior); err != nil {
		partial, verifyErr := s.Manifest()
		if len(partial.Gaps) > 0 {
			partial.Gaps[0].Reason = failureCode(err)
		}
		return partial, errors.Join(err, verifyErr)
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
