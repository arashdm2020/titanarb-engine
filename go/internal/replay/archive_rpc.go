package replay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/rpc"
	"golang.org/x/sync/semaphore"
)

// ArchiveProfile applies only to read-only acquisition. Empty Methods allows
// all supported reads. Empty BatchMethods disables batching for this provider.
type ArchiveProfile struct {
	Name, Endpoint        string
	Methods, BatchMethods []string
	ItemsPerSecond, Batch int
	Connections, InFlight int
	MaxResponseBytes      int64
	Timeout               time.Duration
	RateLimitRetries      int
}

type ArchiveBudget struct {
	limit uint64
	used  atomic.Uint64
}

func NewArchiveBudget(limit uint64) *ArchiveBudget { return &ArchiveBudget{limit: limit} }

func (b *ArchiveBudget) charge(items uint64) bool {
	for {
		used := b.used.Load()
		if items > b.limit-used {
			return false
		}
		if b.used.CompareAndSwap(used, used+items) {
			return true
		}
	}
}

type ArchiveRPC struct {
	providers []*archiveEndpoint
}

type archiveEndpoint struct {
	profile ArchiveProfile
	budget  *ArchiveBudget
	client  *http.Client
	conn    *semaphore.Weighted
	items   *semaphore.Weighted

	mu       sync.Mutex
	starts   []time.Time
	cooldown time.Time
	strikes  int
	stats    ArchiveStats
	latency  [2048]int64
}

type ArchiveStats struct {
	Provider        string `json:"provider"`
	HTTPRequests    uint64 `json:"http_requests"`
	RPCItems        uint64 `json:"rpc_items"`
	ResponseBytes   uint64 `json:"response_bytes"`
	RateLimits      uint64 `json:"rate_limits"`
	TransportErrors uint64 `json:"transport_errors"`
	ResponseErrors  uint64 `json:"response_errors"`
	Canceled        uint64 `json:"canceled"`
	QueueNS         int64  `json:"queue_ns"`
	ServiceNS       int64  `json:"service_ns"`
	DecodeNS        int64  `json:"decode_ns"`
	LatencySamples  int    `json:"latency_samples"`
	P50NS           int64  `json:"p50_ns"`
	P95NS           int64  `json:"p95_ns"`
	P99NS           int64  `json:"p99_ns"`
}

func NewArchiveRPC(b *ArchiveBudget, profiles ...ArchiveProfile) (*ArchiveRPC, error) {
	if b == nil || b.limit == 0 || len(profiles) == 0 {
		return nil, fmt.Errorf("positive archive budget and provider profiles required")
	}
	a := &ArchiveRPC{}
	seen := make(map[string]bool)
	endpoints := make(map[string]bool)
	for _, profile := range profiles {
		u, err := url.Parse(profile.Endpoint)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") ||
			!identifier.MatchString(profile.Name) || seen[profile.Name] || endpoints[profile.Endpoint] || profile.Timeout <= 0 ||
			profile.ItemsPerSecond < 1 || profile.ItemsPerSecond > 100_000 || profile.Connections < 1 || profile.Connections > 256 ||
			profile.Batch < 1 || profile.Batch > min(64, profile.ItemsPerSecond) || profile.InFlight < profile.Batch ||
			profile.InFlight > 4096 || profile.MaxResponseBytes < 1 || profile.MaxResponseBytes > 64<<20 ||
			profile.RateLimitRetries < 0 || profile.RateLimitRetries > 3 {
			return nil, fmt.Errorf("invalid archive provider profile")
		}
		seen[profile.Name] = true
		endpoints[profile.Endpoint] = true
		profile.Methods = slices.Clone(profile.Methods)
		profile.BatchMethods = slices.Clone(profile.BatchMethods)
		a.providers = append(a.providers, &archiveEndpoint{
			profile: profile, budget: b,
			client: &http.Client{Timeout: profile.Timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
			conn:   semaphore.NewWeighted(int64(profile.Connections)), items: semaphore.NewWeighted(int64(profile.InFlight)),
			stats: ArchiveStats{Provider: profile.Name},
		})
	}
	return a, nil
}

func (a *ArchiveRPC) provider(method string) *archiveEndpoint {
	switch method {
	case "eth_chainId", "eth_getBlockByNumber", "eth_getBlockReceipts", "eth_getLogs", "eth_call":
	default:
		return nil
	}
	for _, p := range a.providers {
		if len(p.profile.Methods) == 0 || slices.Contains(p.profile.Methods, method) {
			return p
		}
	}
	return nil
}

func (a *ArchiveRPC) ForProvider(name string) *ArchiveRPC {
	for _, p := range a.providers {
		if p.profile.Name == name {
			return &ArchiveRPC{providers: []*archiveEndpoint{p}}
		}
	}
	return nil
}

func (a *ArchiveRPC) Call(ctx context.Context, method string, params any, result any) error {
	return a.Batch(ctx, []Read{{method, params, result}})[0]
}

func (a *ArchiveRPC) Batch(ctx context.Context, reads []Read) []error {
	result := make([]error, len(reads))
	for begin := 0; begin < len(reads); {
		first := reads[begin]
		p := a.provider(first.Method)
		if p == nil {
			result[begin] = ErrUnsupported
			begin++
			continue
		}
		end := begin + 1
		if slices.Contains(p.profile.BatchMethods, first.Method) {
			for end < len(reads) && end-begin < p.profile.Batch && a.provider(reads[end].Method) == p &&
				slices.Contains(p.profile.BatchMethods, reads[end].Method) {
				end++
			}
		}
		p.dispatch(ctx, reads[begin:end], result[begin:end])
		begin = end
	}
	return result
}

func (p *archiveEndpoint) dispatch(ctx context.Context, reads []Read, result []error) {
	copy(result, p.exchange(ctx, reads))
	for i, read := range reads {
		for attempt := 0; attempt < p.profile.RateLimitRetries && isRateLimit(result[i]); attempt++ {
			result[i] = p.exchange(ctx, []Read{read})[0]
		}
	}
}

func isRateLimit(err error) bool {
	return rpc.DecisionReason(err, decisiontrace.RPCFailure) == decisiontrace.Quota
}

func (p *archiveEndpoint) wait(ctx context.Context, count int) error {
	for {
		p.mu.Lock()
		now := time.Now()
		first := 0
		for first < len(p.starts) && !p.starts[first].Add(time.Second).After(now) {
			first++
		}
		p.starts = p.starts[first:]
		ready := p.cooldown
		if over := len(p.starts) + count - p.profile.ItemsPerSecond; over > 0 {
			ready = later(ready, p.starts[over-1].Add(time.Second))
		}
		if !ready.After(now) && ctx.Err() == nil {
			for i := 0; i < count; i++ {
				p.starts = append(p.starts, now)
			}
			p.mu.Unlock()
			return nil
		}
		p.mu.Unlock()
		timer := time.NewTimer(time.Until(ready))
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		}
	}
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

type archiveRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int    `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

type archiveResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      int             `json:"id"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func (p *archiveEndpoint) exchange(ctx context.Context, reads []Read) (result []error) {
	result = make([]error, len(reads))
	fail := func(err error) []error {
		for i := range result {
			result[i] = err
		}
		return result
	}
	requests := make([]archiveRequest, len(reads))
	for i, read := range reads {
		requests[i] = archiveRequest{"2.0", i + 1, read.Method, read.Params}
	}
	var payload any = requests
	if len(reads) == 1 {
		payload = requests[0]
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fail(ErrInconsistent)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.profile.Endpoint, bytes.NewReader(body))
	if err != nil {
		return fail(ErrInconsistent)
	}
	req.Header.Set("Content-Type", "application/json")
	req.GetBody = nil // Avoid implicit POST replays by the HTTP transport.
	queued := time.Now()
	if err := p.items.Acquire(ctx, int64(len(reads))); err != nil {
		return fail(err)
	}
	defer p.items.Release(int64(len(reads)))
	if err := p.conn.Acquire(ctx, 1); err != nil {
		return fail(err)
	}
	defer p.conn.Release(1)
	if err := p.wait(ctx, len(reads)); err != nil {
		return fail(err)
	}
	if !p.budget.charge(uint64(len(reads))) {
		return fail(ErrBudget)
	}
	started := time.Now()
	var received int
	var transportError bool
	var retryAfter time.Duration
	var responseRead time.Time
	defer func() {
		p.record(queued, started, responseRead, received, transportError, retryAfter, result)
	}()
	resp, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		transportError = true
		kind := rpc.Network
		if errors.Is(err, context.DeadlineExceeded) {
			kind = rpc.Timeout
		}
		return fail(&rpc.Error{Kind: kind, Err: errors.New("archive request transport failure")})
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		if resp.StatusCode == http.StatusTooManyRequests {
			retryAfter = retryDelay(resp.Header.Get("Retry-After"))
		}
		return fail(&rpc.Error{Kind: rpc.HTTP, HTTPStatus: resp.StatusCode, Err: fmt.Errorf("archive HTTP status %d", resp.StatusCode)})
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, p.profile.MaxResponseBytes+1))
	responseRead = time.Now()
	received = len(raw)
	if err != nil {
		if ctx.Err() != nil {
			return fail(ctx.Err())
		}
		transportError = true
		kind := rpc.Network
		if errors.Is(err, context.DeadlineExceeded) {
			kind = rpc.Timeout
		}
		return fail(&rpc.Error{Kind: kind, Err: errors.New("archive response interrupted")})
	}
	if int64(received) > p.profile.MaxResponseBytes {
		return fail(fmt.Errorf("%w: archive response limit", ErrInconsistent))
	}
	var replies []archiveResponse
	if len(reads) == 1 {
		replies = make([]archiveResponse, 1)
		err = json.Unmarshal(raw, &replies[0])
	} else {
		err = json.Unmarshal(raw, &replies)
	}
	if err != nil {
		return fail(ErrInconsistent)
	}
	seen := make([]bool, len(reads))
	for _, reply := range replies {
		i := reply.ID - 1
		if reply.JSONRPC != "2.0" || i < 0 || i >= len(reads) || seen[i] || (reply.Result == nil) == (reply.Error == nil) {
			return fail(ErrInconsistent)
		}
		seen[i] = true
		if reply.Error != nil {
			result[i] = &rpc.Error{Kind: rpc.RPC, RPCCode: reply.Error.Code, RPCMessage: reply.Error.Message, Err: fmt.Errorf("archive RPC code %d", reply.Error.Code)}
			continue
		}
		if err := json.Unmarshal(reply.Result, reads[i].Result); err != nil {
			result[i] = ErrInconsistent
		}
	}
	for i, ok := range seen {
		if !ok {
			result[i] = ErrInconsistent
		}
	}
	return result
}

func retryDelay(value string) time.Duration {
	if seconds, err := strconv.ParseInt(value, 10, 64); err == nil && seconds >= 0 && seconds <= int64((1<<63-1)/time.Second) {
		return time.Duration(seconds) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(at))
	}
	return 0
}

func (p *archiveEndpoint) record(queued, started, responseRead time.Time, received int, transportError bool, retryAfter time.Duration, result []error) {
	var decode int64
	if responseRead.IsZero() {
		responseRead = time.Now()
	} else {
		decode = time.Since(responseRead).Nanoseconds()
	}
	service := responseRead.Sub(started).Nanoseconds()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.latency[p.stats.HTTPRequests%uint64(len(p.latency))] = service
	p.stats.HTTPRequests++
	p.stats.RPCItems += uint64(len(result))
	p.stats.ResponseBytes += uint64(received)
	p.stats.QueueNS += started.Sub(queued).Nanoseconds()
	p.stats.ServiceNS += service
	p.stats.DecodeNS += decode
	limited := false
	for _, err := range result {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			p.stats.Canceled++
		} else if isRateLimit(err) {
			limited = true
		} else if err != nil && !transportError {
			p.stats.ResponseErrors++
		}
	}
	if transportError {
		p.stats.TransportErrors++
	}
	if limited {
		p.stats.RateLimits++
		p.strikes = min(6, p.strikes+1)
		p.cooldown = later(p.cooldown, time.Now().Add(max(time.Second<<uint(p.strikes-1), retryAfter)))
	} else if !transportError && !p.cooldown.After(time.Now()) {
		p.strikes = max(0, p.strikes-1)
	}
}

func (a *ArchiveRPC) Stats() []ArchiveStats {
	stats := make([]ArchiveStats, 0, len(a.providers))
	for _, p := range a.providers {
		p.mu.Lock()
		s := p.stats
		latency := slices.Clone(p.latency[:min(s.HTTPRequests, uint64(len(p.latency)))])
		p.mu.Unlock()
		s.LatencySamples = len(latency)
		if len(latency) > 0 {
			slices.Sort(latency)
			s.P50NS = latency[(50*len(latency)+99)/100-1]
			s.P95NS = latency[(95*len(latency)+99)/100-1]
			s.P99NS = latency[(99*len(latency)+99)/100-1]
		}
		stats = append(stats, s)
	}
	return stats
}
