// Package websocket exposes read-only new-head events with reconnect support.
package websocket

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/ethereum/go-ethereum/common"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/titanarb/titanarb-go/internal/logger"
	"github.com/titanarb/titanarb-go/internal/metrics"
)

type NewBlockEvent struct {
	Number     string
	Hash       string
	Timestamp  string
	ObservedAt time.Time
	Provider   string
}
type Client struct {
	url        string
	endpoints  []Endpoint
	active     int
	log        *logger.Logger
	metrics    *metrics.Metrics
	validate   func(context.Context, *websocket.Conn) error
	connected  atomic.Bool
	observer   func(string, map[string]any)
	observerMu sync.RWMutex
	mu         sync.Mutex
	states     []endpointState
	lastBlock  uint64
	lastHash   string
}

type endpointState struct {
	failures                   int
	cooldownUntil              time.Time
	attempts, successes, heads uint64
}

type Endpoint struct {
	Name string
	URL  string
}

func New(url string, log *logger.Logger, m *metrics.Metrics) *Client {
	return NewManaged([]Endpoint{{Name: "primary", URL: url}}, log, m)
}

func NewManaged(endpoints []Endpoint, log *logger.Logger, m *metrics.Metrics) *Client {
	client := &Client{log: log, metrics: m}
	for _, endpoint := range endpoints {
		if endpoint.URL == "" {
			continue
		}
		if endpoint.Name == "" {
			endpoint.Name = "provider"
		}
		client.endpoints = append(client.endpoints, endpoint)
		client.states = append(client.states, endpointState{})
	}
	if len(client.endpoints) > 0 {
		client.url = client.endpoints[0].URL
	}
	return client
}
func (c *Client) Connected() bool { return c.connected.Load() }
func (c *Client) ActiveProvider() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.endpoints) == 0 {
		return ""
	}
	return c.endpoints[c.active].Name
}

// SetObserver installs an optional non-critical event observer. The websocket
// stream never depends on it; callers must make their observer fail-open.
func (c *Client) SetObserver(observer func(string, map[string]any)) {
	c.observerMu.Lock()
	c.observer = observer
	c.observerMu.Unlock()
}
func (c *Client) emit(event string, fields map[string]any) {
	c.observerMu.RLock()
	observer := c.observer
	c.observerMu.RUnlock()
	if observer != nil {
		observer(event, fields)
	}
}

// Start runs until ctx cancellation. It never emits trade signals and never sends transactions.
func (c *Client) Start(ctx context.Context) <-chan NewBlockEvent {
	events := make(chan NewBlockEvent, 16)
	go func() {
		defer close(events)
		delay := time.Second
		reconnecting := false
		for {
			if ctx.Err() != nil {
				return
			}
			if reconnecting {
				c.log.Event(logger.Info, "wss_reconnecting", "websocket", "reconnecting", map[string]any{"provider": c.ActiveProvider()})
				c.emit("wss_reconnecting", map[string]any{"provider": c.ActiveProvider()})
			}
			endpoint, wait := c.nextEndpoint()
			if endpoint.URL == "" {
				return
			}
			if wait > 0 {
				if !sleep(ctx, wait) {
					return
				}
				continue
			}
			conn, _, err := websocket.DefaultDialer.DialContext(ctx, endpoint.URL, nil)
			if err != nil {
				c.markFailed("connect")
				if !sleep(ctx, delay) {
					return
				}
				delay = next(delay)
				reconnecting = true
				continue
			}
			if c.validate != nil {
				if err := c.validate(ctx, conn); err != nil {
					_ = conn.Close()
					c.markFailed("identity")
					if !sleep(ctx, delay) {
						return
					}
					delay = next(delay)
					continue
				}
			}
			subscription, err := subscribe(ctx, conn)
			if err != nil {
				_ = conn.Close()
				c.markFailed("subscribe")
				if !sleep(ctx, delay) {
					return
				}
				delay = next(delay)
				reconnecting = true
				continue
			}
			if reconnecting {
				c.metrics.IncWSSReconnects()
				c.log.Event(logger.Info, "wss_connected", "websocket", "connection restored", map[string]any{"provider": c.ActiveProvider()})
				c.emit("wss_reconnected", map[string]any{"provider": c.ActiveProvider()})
			} else {
				c.log.Event(logger.Info, "wss_connected", "websocket", "connected", map[string]any{"provider": c.ActiveProvider()})
				c.emit("wss_connected", map[string]any{"provider": c.ActiveProvider()})
			}
			c.connected.Store(true)
			c.markSuccess()
			reconnecting = false
			delay = time.Second
			err = c.read(ctx, conn, subscription, events)
			c.connected.Store(false)
			_ = conn.Close()
			if ctx.Err() != nil {
				return
			}
			c.metrics.IncWSSDisconnects()
			c.log.Event(logger.Warn, "wss_disconnected", "websocket", "connection lost; polling fallback remains available", map[string]any{"provider": c.ActiveProvider()})
			c.emit("wss_disconnected", map[string]any{"http_fallback": "active", "provider": c.ActiveProvider()})
			c.markFailed("disconnect")
			reconnecting = true
		}
	}()
	return events
}

func (c *Client) nextEndpoint() (Endpoint, time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.endpoints) == 0 {
		return Endpoint{}, 0
	}
	now := time.Now()
	var earliest time.Time
	for i := range c.endpoints {
		idx := (c.active + i) % len(c.endpoints)
		at := c.states[idx].cooldownUntil
		if !now.Before(at) {
			c.active = idx
			c.url = c.endpoints[idx].URL
			c.states[idx].attempts++
			return c.endpoints[idx], 0
		}
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	return c.endpoints[c.active], earliest.Sub(now)
}

func (c *Client) markFailed(reason string) {
	c.mu.Lock()
	if len(c.endpoints) > 0 {
		s := &c.states[c.active]
		s.failures++
		d := time.Second << min(s.failures-1, 4)
		if d > 30*time.Second {
			d = 30 * time.Second
		}
		s.cooldownUntil = time.Now().Add(d)
	}
	if len(c.endpoints) < 2 {
		c.mu.Unlock()
		return
	}
	from := c.endpoints[c.active]
	fromIndex := c.active
	now := time.Now()
	nextIndex := fromIndex
	for i := 1; i <= len(c.endpoints); i++ {
		idx := (fromIndex + i) % len(c.endpoints)
		if now.After(c.states[idx].cooldownUntil) {
			nextIndex = idx
			break
		}
	}
	if nextIndex == fromIndex {
		c.mu.Unlock()
		return
	}
	c.active = nextIndex
	to := c.endpoints[c.active]
	c.url = to.URL
	c.mu.Unlock()
	c.log.Event(logger.Warn, "wss_failover", "websocket", "switching websocket provider", map[string]any{"from": from.Name, "to": to.Name, "reason": reason})
	c.emit("wss_failover", map[string]any{"from": from.Name, "to": to.Name, "reason": reason})
}
func (c *Client) markSuccess() {
	c.mu.Lock()
	if len(c.states) > 0 {
		s := &c.states[c.active]
		s.successes++
		s.failures = 0
		s.cooldownUntil = time.Time{}
	}
	c.mu.Unlock()
}
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
func subscribe(ctx context.Context, conn *websocket.Conn) (string, error) {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline := time.Now().Add(5 * time.Second)
	conn.SetReadLimit(1 << 20)
	_ = conn.SetWriteDeadline(deadline)
	_ = conn.SetReadDeadline(deadline)
	if err := conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "eth_subscribe", "params": []any{"newHeads"}}); err != nil {
		return "", err
	}
	var response struct {
		ID     int       `json:"id"`
		Result string    `json:"result"`
		Error  *struct{} `json:"error"`
	}
	if err := conn.ReadJSON(&response); err != nil {
		return "", err
	}
	if response.ID != 1 || response.Result == "" || response.Error != nil {
		return "", errors.New("invalid newHeads subscription acknowledgement")
	}
	_ = conn.SetReadDeadline(time.Time{})
	return response.Result, nil
}

// CheckSubscription establishes that a replacement supports newHeads before
// activation. Closing the probe connection releases the temporary subscription.
func CheckSubscription(ctx context.Context, conn *websocket.Conn) error {
	_, err := subscribe(ctx, conn)
	return err
}
func (c *Client) read(ctx context.Context, conn *websocket.Conn, subscription string, out chan<- NewBlockEvent) error {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	defer func() { cancel(); _ = conn.Close(); <-done }()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	received := make(chan error, 1)
	go func() {
		defer close(done)
		for {
			var msg struct {
				Method string `json:"method"`
				Params struct {
					Subscription string `json:"subscription"`
					Result       struct {
						Number    string `json:"number"`
						Hash      string `json:"hash"`
						Timestamp string `json:"timestamp"`
					} `json:"result"`
				} `json:"params"`
			}
			if err := conn.ReadJSON(&msg); err != nil {
				received <- err
				return
			}
			if msg.Method == "eth_subscription" && msg.Params.Subscription == subscription {
				n, err := strconv.ParseUint(msg.Params.Result.Number, 0, 64)
				if err != nil {
					continue
				}
				if msg.Params.Result.Hash == "" {
					continue
				}
				c.mu.Lock()
				if n < c.lastBlock || (n == c.lastBlock && msg.Params.Result.Hash == c.lastHash) {
					c.mu.Unlock()
					continue
				}
				c.lastBlock = n
				c.lastHash = msg.Params.Result.Hash
				if len(c.states) > 0 {
					c.states[c.active].heads++
				}
				c.mu.Unlock()
				select {
				case out <- NewBlockEvent{Number: msg.Params.Result.Number, Hash: msg.Params.Result.Hash,
					Timestamp: msg.Params.Result.Timestamp, ObservedAt: time.Now(), Provider: c.ActiveProvider()}:
					c.metrics.IncBlocks()
				case <-ctx.Done():
					received <- ctx.Err()
					return
				}
			}
		}
	}()
	for {
		select {
		case err := <-received:
			return err
		case <-ctx.Done():
			return ctx.Err()
		case <-ping.C:
			if err := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)); err != nil {
				return err
			}
		}
	}
}
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
func next(d time.Duration) time.Duration {
	if d >= 30*time.Second {
		return 30 * time.Second
	}
	return d * 2
}

// StartReloadable replaces subscriptions as a unit. The caller must reconcile
// missed heads through canonical HTTP backfill after each replacement.
func StartReloadable(ctx context.Context, endpoints func() []Endpoint, changes <-chan struct{}, log *logger.Logger, m *metrics.Metrics, validate func(context.Context, *websocket.Conn) error) <-chan NewBlockEvent {
	out := make(chan NewBlockEvent, 16)
	go func() {
		defer close(out)
		for ctx.Err() == nil {
			run, cancel := context.WithCancel(ctx)
			client := NewManaged(endpoints(), log, m)
			client.validate = validate
			events := client.Start(run)
			restart := false
			for !restart {
				select {
				case <-ctx.Done():
					cancel()
					if events != nil {
						for range events {
						}
					}
					return
				case <-changes:
					restart = true
				case e, ok := <-events:
					if !ok {
						events = nil
						continue
					}
					select {
					case out <- e:
					case <-run.Done():
					case <-changes:
						restart = true
					}
				}
			}
			cancel()
			if events != nil {
				for range events {
				}
			}
		}
	}()
	return out
}

// CheckIdentity verifies the socket's chain and head against a trusted witness
// before subscribing. The subscription's subsequent blocks still require
// canonical HTTP verification and gap recovery by the consumer.
func CheckIdentity(ctx context.Context, conn *websocket.Conn, chain int64, verify func(context.Context, uint64, common.Hash) error) error {
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	deadline := time.Now().Add(5 * time.Second)
	_ = conn.SetReadDeadline(deadline)
	_ = conn.SetWriteDeadline(deadline)
	call := func(id int, method string, params []any, result any) error {
		if err := conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": id, "method": method, "params": params}); err != nil {
			return err
		}
		var reply struct {
			ID     int             `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  json.RawMessage `json:"error"`
		}
		if err := conn.ReadJSON(&reply); err != nil {
			return err
		}
		if reply.ID != id || len(reply.Error) > 0 && string(reply.Error) != "null" {
			return errors.New("invalid socket response")
		}
		return json.Unmarshal(reply.Result, result)
	}
	var id string
	if err := call(1, "eth_chainId", []any{}, &id); err != nil {
		return err
	}
	n, err := strconv.ParseUint(strings.TrimPrefix(id, "0x"), 16, 64)
	if err != nil || n != uint64(chain) {
		return errors.New("socket chain mismatch")
	}
	var block struct {
		Number string `json:"number"`
		Hash   string `json:"hash"`
	}
	if err := call(2, "eth_getBlockByNumber", []any{"latest", false}, &block); err != nil {
		return err
	}
	height, err := strconv.ParseUint(strings.TrimPrefix(block.Number, "0x"), 16, 64)
	if err != nil || !common.IsHexHash(block.Hash) || verify == nil {
		return errors.New("invalid socket head")
	}
	if err = verify(ctx, height, common.HexToHash(block.Hash)); err != nil {
		return err
	}
	_ = conn.SetReadDeadline(time.Time{})
	_ = conn.SetWriteDeadline(time.Time{})
	return nil
}
