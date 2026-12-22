package replay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/rpc"
)

type StateReference struct {
	Anchor Anchor        `json:"anchor"`
	Value  hexutil.Bytes `json:"value"`
	Source string        `json:"source"`
}

type PrestateReference struct {
	Transaction common.Hash    `json:"transaction"`
	Account     common.Address `json:"account"`
	Slot        common.Hash    `json:"slot"`
	Value       common.Hash    `json:"value"`
	Source      string         `json:"source"`
}

type CapabilityPlan struct {
	Manifest       Manifest           `json:"manifest"`
	Recent         *Anchor            `json:"recent,omitempty"` // otherwise sample finalized
	Token          StateCall          `json:"token"`
	Decimals       uint8              `json:"decimals"`
	Pool           StateCall          `json:"pool"`
	PoolReferences []StateReference   `json:"pool_references,omitempty"`
	Prestate       *PrestateReference `json:"prestate_reference,omitempty"`
}

type CapabilityCheck struct {
	Name       string  `json:"name"`
	Method     string  `json:"method,omitempty"`
	Status     string  `json:"status"`
	Millis     float64 `json:"ms,omitempty"`
	RPCCode    int     `json:"rpc_code,omitempty"`
	HTTPStatus int     `json:"http_status,omitempty"`
	SHA256     string  `json:"sha256,omitempty"`
}

type CapabilityReport struct {
	Provider            string            `json:"provider"`
	ChainID             uint64            `json:"chain_id"`
	Historical          BlockRef          `json:"historical"`
	Recent              BlockRef          `json:"recent"`
	Requests            uint64            `json:"requests"`
	Budget              uint64            `json:"budget"`
	Checks              []CapabilityCheck `json:"checks"`
	CanonicalState      bool              `json:"canonical_state_verified"`
	PrestateVerified    bool              `json:"prestate_verified"`
	PrestateTransaction common.Hash       `json:"prestate_transaction"`
}

type capabilityProbe struct {
	c      Caller
	report CapabilityReport
	step   string
}

func capabilityStatus(err error) string {
	if err == nil {
		return "ok"
	}
	if errors.Is(err, ErrBudget) {
		return "budget_exhausted"
	}
	reason := rpc.DecisionReason(err, "")
	switch reason {
	case decisiontrace.Quota:
		return "rate_limited"
	case decisiontrace.Timeout:
		return "timeout"
	case decisiontrace.ContextCancelled:
		return "cancelled"
	}
	var remote *rpc.Error
	if errors.As(err, &remote) {
		msg := strings.ToLower(remote.RPCMessage)
		switch {
		case remote.HTTPStatus == 401 || remote.HTTPStatus == 403:
			return "access_denied"
		case strings.Contains(msg, "not canonical"):
			return "canonical_mismatch"
		case strings.Contains(msg, "missing trie node"), strings.Contains(msg, "historical state"), strings.Contains(msg, "pruned"), strings.Contains(msg, "state is not available"):
			return "historical_state_unavailable"
		case remote.RPCCode == -32601:
			return "unsupported_method"
		case remote.RPCCode == -32602:
			return "unsupported_parameters"
		case remote.Kind == rpc.Network || remote.HTTPStatus >= 500:
			return "transport_failure"
		}
	}
	return "rpc_failure"
}

func (p *capabilityProbe) note(name, status string) {
	p.report.Checks = append(p.report.Checks, CapabilityCheck{Name: name, Status: status})
}

// Call meters actual dispatches. RPC messages and endpoint URLs never enter the matrix.
func (p *capabilityProbe) Call(ctx context.Context, method string, params any, out any) error {
	if err := ctx.Err(); err != nil {
		p.note(p.step+"."+method, capabilityStatus(err))
		return err
	}
	if p.report.Requests >= p.report.Budget {
		p.note(p.step+"."+method, "budget_exhausted")
		return ErrBudget
	}
	p.report.Requests++
	start := time.Now()
	err := p.c.Call(ctx, method, params, out)
	row := CapabilityCheck{Name: p.step, Method: method, Status: capabilityStatus(err), Millis: float64(time.Since(start)) / float64(time.Millisecond)}
	var remote *rpc.Error
	if errors.As(err, &remote) {
		row.RPCCode, row.HTTPStatus = remote.RPCCode, remote.HTTPStatus
	}
	p.report.Checks = append(p.report.Checks, row)
	return err
}

func ProbeCapabilities(ctx context.Context, caller Caller, label string, budget uint64, plan CapabilityPlan) (CapabilityReport, error) {
	if caller == nil || !identifier.MatchString(label) || budget == 0 || plan.Token.To == (common.Address{}) ||
		plan.Pool.To == (common.Address{}) || len(plan.Token.Data) < 4 || len(plan.Pool.Data) < 4 ||
		plan.Manifest.CapturedBlocks != 1 || plan.Manifest.First == nil || plan.Manifest.Last == nil ||
		*plan.Manifest.First != *plan.Manifest.Last || plan.Manifest.Plan.First != plan.Manifest.First.Anchor ||
		plan.Manifest.Plan.Last != plan.Manifest.First.Anchor || len(plan.Manifest.Gaps) != 0 {
		return CapabilityReport{}, fmt.Errorf("invalid capability plan or single-block manifest")
	}
	if err := plan.Manifest.Plan.validate(); err != nil {
		return CapabilityReport{}, err
	}
	p := &capabilityProbe{c: caller, report: CapabilityReport{Provider: label, Budget: budget}}
	ctx = rpc.WithRequestClass(ctx, rpc.Background)
	capture, _ := NewCapture(p, budget)
	var chain hexutil.Uint64
	p.step = "identity"
	if p.Call(ctx, "eth_chainId", []any{}, &chain) != nil {
		return p.report, nil
	}
	p.report.ChainID = uint64(chain)
	if uint64(chain) != plan.Manifest.Plan.ChainID {
		p.note("identity", "chain_mismatch")
		return p.report, nil
	}
	p.step = "historical_header"
	old, err := capture.header(ctx, plan.Manifest.First.Number)
	if err != nil {
		return p.report, nil
	}
	if old.ref() != *plan.Manifest.First {
		p.note("historical_header", "canonical_mismatch")
		return p.report, nil
	}
	p.report.Historical = old.ref()
	p.step = "historical_receipts_logs"
	logPlan := plan.Manifest.Plan
	logPlan.StateCalls = nil
	_, err = capture.block(ctx, &Store{plan: logPlan}, uint64(old.Number), nil)
	if err == nil {
		p.note(p.step, "verified")
	} else {
		p.note(p.step, failureCode(err))
	}
	var recent *rpcHeader
	p.step = "recent_header"
	if plan.Recent != nil {
		recent, err = capture.header(ctx, plan.Recent.Number)
		if err == nil && recent.ref().Anchor != *plan.Recent {
			p.note(p.step, "canonical_mismatch")
			recent = nil
		}
	} else {
		_ = p.Call(ctx, "eth_getBlockByNumber", []any{"finalized", false}, &recent)
	}
	p.prestate(ctx, capture, old, plan.Prestate)
	var recentOK bool
	var recentPool []byte
	if recent != nil && recent.Number > old.Number && recent.Hash != (common.Hash{}) && recent.Timestamp > old.Timestamp {
		p.report.Recent = recent.ref()
		recentOK, recentPool = p.state(ctx, capture, "recent", recent, plan)
	}
	oldOK, oldPool := p.state(ctx, capture, "historical", old, plan)
	p.report.CanonicalState = oldOK && recentOK && !bytes.Equal(oldPool, recentPool)
	return p.report, nil
}

func (p *capabilityProbe) confirm(ctx context.Context, c *Capture, tag string, h *rpcHeader) bool {
	p.step = tag + "_canonical_recheck"
	after, err := c.header(ctx, uint64(h.Number))
	if err != nil {
		return false
	}
	if after.ref() != h.ref() || after.ReceiptRoot != h.ReceiptRoot || !slices.Equal(after.Transactions, h.Transactions) {
		p.note(p.step, "canonical_mismatch")
		return false
	}
	return true
}

func (p *capabilityProbe) state(ctx context.Context, c *Capture, tag string, h *rpcHeader, plan CapabilityPlan) (bool, []byte) {
	p.step = tag + "_header_by_hash"
	var byHash *rpcHeader
	err := p.Call(ctx, "eth_getBlockByHash", []any{h.Hash, false}, &byHash)
	headerOK := err == nil && byHash != nil && byHash.ref() == h.ref() && byHash.ReceiptRoot == h.ReceiptRoot && slices.Equal(byHash.Transactions, h.Transactions)
	if err == nil && !headerOK {
		p.note(p.step, "canonical_mismatch")
	}
	var pool []byte
	qualified := headerOK
	modes := []struct {
		name     string
		selector any
	}{
		{"number", hexutil.EncodeUint64(uint64(h.Number))},
		{"hash", map[string]any{"blockHash": h.Hash}},
		{"require_canonical", map[string]any{"blockHash": h.Hash, "requireCanonical": true}},
	}
	for i, query := range []StateCall{plan.Token, plan.Pool} {
		var values [][]byte
		var canonical []byte
		for _, mode := range modes {
			kind := []string{"token", "pool"}[i]
			p.step = tag + "_" + kind + "_" + mode.name
			var data *hexutil.Bytes
			if p.Call(ctx, "eth_call", []any{map[string]any{"to": query.To, "data": query.Data}, mode.selector}, &data) != nil {
				continue
			}
			if data == nil || len(*data) == 0 {
				p.report.Checks[len(p.report.Checks)-1].Status = "invalid_response"
				continue
			}
			p.report.Checks[len(p.report.Checks)-1].SHA256 = checksum(*data)
			values = append(values, *data)
			if mode.name == "require_canonical" {
				canonical = *data
			}
		}
		valid := canonical != nil
		for _, value := range values {
			if valid && !bytes.Equal(canonical, value) {
				p.note(tag+"_state_agreement", "inconsistent_state")
				valid = false
			}
		}
		if i == 0 {
			valid = valid && len(canonical) == 32 && new(big.Int).SetBytes(canonical).Cmp(big.NewInt(int64(plan.Decimals))) == 0
			if canonical != nil && !valid {
				p.note(tag+"_token", "reference_mismatch")
			}
		} else {
			match := false
			for _, ref := range plan.PoolReferences {
				if ref.Anchor == h.ref().Anchor && identifier.MatchString(ref.Source) && len(ref.Value) > 0 {
					match = bytes.Equal(ref.Value, canonical)
					break
				}
			}
			if !match {
				p.note(tag+"_pool", "independent_match_unavailable")
			}
			pool = canonical
			valid = valid && match
		}
		qualified = qualified && valid
	}
	return p.confirm(ctx, c, tag, h) && qualified, pool
}

func (p *capabilityProbe) prestate(ctx context.Context, c *Capture, h *rpcHeader, ref *PrestateReference) {
	tx := common.Hash{}
	if len(h.Transactions) > 0 {
		tx = h.Transactions[len(h.Transactions)-1]
	}
	if ref != nil {
		tx = ref.Transaction
	}
	if tx == (common.Hash{}) || !slices.Contains(h.Transactions, tx) {
		p.note("transaction_prestate", "transaction_unavailable")
		return
	}
	p.report.PrestateTransaction = tx
	p.step = "transaction_prestate"
	var trace map[common.Address]struct {
		Storage map[common.Hash]common.Hash `json:"storage"`
	}
	if p.Call(ctx, "debug_traceTransaction", []any{tx, map[string]any{"tracer": "prestateTracer", "timeout": "3s"}}, &trace) != nil {
		return
	}
	if len(trace) == 0 {
		p.note(p.step, "invalid_response")
		return
	}
	raw, _ := json.Marshal(trace)
	p.report.Checks[len(p.report.Checks)-1].SHA256 = checksum(raw)
	if ref == nil || !identifier.MatchString(ref.Source) {
		p.note(p.step, "independent_match_unavailable")
		return
	}
	value, ok := trace[ref.Account].Storage[ref.Slot]
	p.report.PrestateVerified = ok && value == ref.Value && p.confirm(ctx, c, "prestate", h)
	if !p.report.PrestateVerified {
		p.note("transaction_prestate", "reference_mismatch")
	}
}
