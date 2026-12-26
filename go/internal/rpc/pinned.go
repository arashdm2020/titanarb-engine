package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
)

type sharedQuota struct {
	mu             sync.Mutex
	limit, reserve int
	used           []time.Time
}

func (q *sharedQuota) allow(class RequestClass) bool {
	return q.check(class, true)
}

func (q *sharedQuota) check(class RequestClass, consume bool) bool {
	if q == nil || q.limit <= 0 {
		return true
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	now := time.Now()
	q.used = pruneRequestTimes(q.used, now.Add(-time.Minute))
	limit := q.limit
	if class != Critical {
		limit -= q.reserve
	}
	if len(q.used) >= limit {
		return false
	}
	if consume {
		q.used = append(q.used, now)
	}
	return true
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func parseRetryAfter(raw string, now time.Time) time.Duration {
	if sec, err := strconv.ParseUint(strings.TrimSpace(raw), 10, 32); err == nil {
		return time.Duration(sec) * time.Second
	}
	if at, err := http.ParseTime(raw); err == nil {
		return max(0, at.Sub(now))
	}
	return 0
}

func rpcApplicationKind(err *wireError) ErrorKind {
	m := strings.ToLower(err.Message)
	switch {
	case err.Code == 3 || strings.Contains(m, "execution reverted"):
		return Revert
	case strings.Contains(m, "not canonical") || strings.Contains(m, "canonical hash mismatch"):
		return Inconsistent
	case err.Code == -32601 || strings.Contains(m, "unsupported block selector") ||
		strings.Contains(m, "eip-1898 not supported") ||
		err.Code == -32602 && (strings.Contains(m, "cannot unmarshal object") || strings.Contains(m, "requirecanonical")):
		return Unsupported
	default:
		return RPC
	}
}

func (c *Client) recordCapability(p *providerState, method string, err error) {
	var typed *Error
	value := ErrorKind("supported")
	if err != nil {
		if !errors.As(err, &typed) || typed.Kind != Unsupported {
			return
		}
		value = Unsupported
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := p.capabilities[method]; exists || len(p.capabilities) < 32 {
		p.capabilities[method] = value
	}
}

type pinnedChainKey struct{}

func (c *Client) verifyProviderChain(ctx context.Context, p *providerState, metadata RequestMetadata, expected int64) error {
	class := requestClass(ctx)
	if !p.quota.allow(class) {
		return decisiontrace.WithReason(decisiontrace.Quota, errors.New("shared RPC account quota exhausted"))
	}
	decisiontrace.From(ctx).RPC(decisiontrace.RPCStage(ctx, metadata.Stage))
	c.recordRequest(p, "eth_chainId", class, metadata.Stage)
	var wire string
	const body = `{"jsonrpc":"2.0","id":1,"method":"eth_chainId","params":[]}`
	started := time.Now()
	endTransport := decisiontrace.Start(ctx, "rpc_transport", decisiontrace.Source(p.cfg.Name))
	err := c.callProvider(ctx, p, []byte(body), &wire)
	endTransport()
	c.recordCapability(p, "eth_chainId", err)
	if err == nil {
		id, parseErr := hexutil.DecodeUint64(wire)
		if parseErr != nil || id != uint64(expected) {
			err = &Error{Kind: Inconsistent, Err: errors.New("RPC provider chain identity mismatch")}
		}
	}
	if err != nil {
		var cool time.Duration
		if providerFailure(err) && ctx.Err() == nil {
			cool = c.recordFailure(p, err)
		}
		c.emitFailure(p, "eth_chainId", metadata, err, time.Since(started), cool)
		return err
	}
	c.recordSuccess(p, "eth_chainId", &wire)
	return nil
}

type pinnedFlight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	value   string
	err     error
}

// EthCallPinned shares only pending identical canonical reads. Results are
// never cached after completion. Each transport route verifies chain identity
// on the selected endpoint before sending its EIP-1898 read.
func (c *Client) EthCallPinned(ctx context.Context, chainID int64, hash common.Hash, call map[string]string) (string, error) {
	if chainID <= 0 || hash == (common.Hash{}) || len(call) == 0 {
		return "", &Error{Kind: Inconsistent, Err: errors.New("canonical RPC identity required")}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	params, err := json.Marshal([]any{call, map[string]any{"blockHash": hash, "requireCanonical": true}})
	if err != nil {
		return "", err
	}
	if len(params) > 128<<10 {
		return "", &Error{Kind: Unsupported, Err: errors.New("pinned call exceeds request byte limit")}
	}
	key := fmt.Sprintf("eth_call/%d/%s/%s", chainID, requestClass(ctx), params)
	c.mu.Lock()
	f := c.flights[key]
	if f == nil {
		if len(c.flights) >= 64 {
			c.mu.Unlock()
			return "", decisiontrace.WithReason(decisiontrace.Quota, errors.New("pinned read queue full"))
		}
		engineCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		f = &pinnedFlight{done: make(chan struct{}), cancel: cancel}
		if c.flights == nil {
			c.flights = make(map[string]*pinnedFlight)
		}
		c.flights[key] = f
		go func() {
			defer cancel()
			f.err = c.Call(context.WithValue(engineCtx, pinnedChainKey{}, chainID), "eth_call", json.RawMessage(params), &f.value)
			if f.err == nil {
				if _, e := hexutil.Decode(f.value); e != nil {
					f.err = &Error{Kind: Inconsistent, Err: errors.New("invalid pinned call result")}
					f.value = ""
				}
			}
			c.mu.Lock()
			if c.flights[key] == f {
				delete(c.flights, key)
			}
			close(f.done)
			c.mu.Unlock()
		}()
	} else {
		if f.waiters >= 64 {
			c.mu.Unlock()
			return "", decisiontrace.WithReason(decisiontrace.Quota, errors.New("pinned read waiter limit"))
		}
		defer decisiontrace.Start(ctx, "rpc_coalesced", "")()
	}
	f.waiters++
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		f.waiters--
		if f.waiters == 0 && c.flights[key] == f {
			delete(c.flights, key)
			f.cancel()
		}
		c.mu.Unlock()
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case <-f.done:
		if err := ctx.Err(); err != nil {
			return "", err
		}
		return f.value, f.err
	}
}

// VerifyCanonicalBlock requires the numbered block to match a trusted anchor.
func (c *Client) VerifyCanonicalBlock(ctx context.Context, chainID int64, height uint64, hash common.Hash) (Block, error) {
	if chainID <= 0 || hash == (common.Hash{}) {
		return Block{}, &Error{Kind: Inconsistent, Err: errors.New("canonical RPC identity required")}
	}
	number := hexutil.EncodeUint64(height)
	b, err := c.GetBlockByNumber(context.WithValue(ctx, pinnedChainKey{}, chainID), number)
	if err != nil {
		return Block{}, err
	}
	if b.Number != number || len(b.Hash) != 66 || !strings.EqualFold(b.Hash, hash.Hex()) {
		return Block{}, &Error{Kind: Inconsistent, Err: errors.New("canonical block anchor mismatch")}
	}
	return b, nil
}
