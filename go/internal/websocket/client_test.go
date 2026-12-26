package websocket

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/titanarb/titanarb-go/internal/logger"
	"github.com/titanarb/titanarb-go/internal/metrics"
)

func TestConnectDisconnectReconnect(t *testing.T) {
	var connections atomic.Int32
	up := websocket.Upgrader{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var subscribe map[string]any
		if conn.ReadJSON(&subscribe) != nil {
			return
		}
		n := connections.Add(1)
		_ = conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "sub"})
		number, hash := "0x1", "0xabc"
		if n > 1 {
			hash = "0xdef"
		}
		_ = conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "eth_subscription", "params": map[string]any{"subscription": "sub", "result": map[string]string{"number": number, "hash": hash, "timestamp": number}}})
		if n == 1 {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}))
	defer server.Close()
	url := "ws" + strings.TrimPrefix(server.URL, "http")
	m := metrics.New()
	client := New(url, logger.New(false, io.Discard), m)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	events := client.Start(ctx)
	for _, hash := range []string{"0xabc", "0xdef"} {
		select {
		case head := <-events:
			if head.Number != "0x1" || head.Hash != hash || head.ObservedAt.IsZero() {
				t.Fatalf("same-height head observation: %+v", head)
			}
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %+v", hash, m.Snapshot())
		}
	}
	if m.Snapshot().WSSDisconnects < 1 || m.Snapshot().WSSReconnects < 1 {
		t.Fatalf("missing reconnect metrics: %+v", m.Snapshot())
	}
}

func TestOrderedWSSFailoverSequence(t *testing.T) {
	client := NewManaged([]Endpoint{
		{Name: "alchemy_1_wss", URL: "ws://a1"},
		{Name: "alchemy_2_wss", URL: "ws://a2"},
		{Name: "alchemy_3_wss", URL: "ws://a3"},
		{Name: "quicknode_wss", URL: "ws://qn"},
		{Name: "chainstack_wss", URL: "ws://cs"},
		{Name: "arbitrum_official_wss", URL: "ws://official"},
	}, logger.New(false, io.Discard), metrics.New())
	for _, want := range []string{"alchemy_1_wss", "alchemy_2_wss", "alchemy_3_wss", "quicknode_wss", "chainstack_wss", "arbitrum_official_wss"} {
		if got := client.ActiveProvider(); got != want {
			t.Fatalf("active=%s want=%s", got, want)
		}
		client.markFailed("test")
	}
}

func TestCooldownProviderSkippedAndActiveIsSticky(t *testing.T) {
	client := NewManaged([]Endpoint{{Name: "alchemy_1_wss", URL: "ws://a1"}, {Name: "alchemy_2_wss", URL: "ws://a2"}, {Name: "quicknode_wss", URL: "ws://q"}}, logger.New(false, io.Discard), metrics.New())
	client.states[1].cooldownUntil = time.Now().Add(time.Minute)
	if client.ActiveProvider() != "alchemy_1_wss" {
		t.Fatal("active provider not sticky")
	}
	client.markFailed("test")
	if client.ActiveProvider() != "quicknode_wss" {
		t.Fatalf("cooldown provider selected: %s", client.ActiveProvider())
	}
	client.markSuccess()
	if client.ActiveProvider() != "quicknode_wss" {
		t.Fatal("recovered higher priority provider preempted active")
	}
}

func TestWSSFailoverUsesSecondaryWithoutDuplicateSubscriptions(t *testing.T) {
	primary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer primary.Close()
	var subscriptions atomic.Int32
	up := websocket.Upgrader{}
	secondary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var subscribe map[string]any
		if conn.ReadJSON(&subscribe) != nil {
			return
		}
		subscriptions.Add(1)
		_ = conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "result": "sub"})
		_ = conn.WriteJSON(map[string]any{"jsonrpc": "2.0", "method": "eth_subscription", "params": map[string]any{"subscription": "sub", "result": map[string]string{"number": "0x2", "hash": "0xdef", "timestamp": "0x2"}}})
		time.Sleep(150 * time.Millisecond)
	}))
	defer secondary.Close()
	primaryURL := "ws" + strings.TrimPrefix(primary.URL, "http")
	secondaryURL := "ws" + strings.TrimPrefix(secondary.URL, "http")
	m := metrics.New()
	client := NewManaged([]Endpoint{{Name: "quicknode", URL: primaryURL}, {Name: "chainstack", URL: secondaryURL}}, logger.New(false, io.Discard), m)
	var failovers atomic.Int32
	client.SetObserver(func(event string, _ map[string]any) {
		if event == "wss_failover" {
			failovers.Add(1)
		}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	events := client.Start(ctx)
	select {
	case event := <-events:
		if event.Number != "0x2" {
			t.Fatalf("unexpected event: %+v", event)
		}
	case <-ctx.Done():
		t.Fatal("secondary WSS did not deliver newHeads")
	}
	if client.ActiveProvider() != "chainstack" || failovers.Load() == 0 {
		t.Fatalf("WSS failover mismatch provider=%s failovers=%d", client.ActiveProvider(), failovers.Load())
	}
	if subscriptions.Load() != 1 {
		t.Fatalf("duplicate WSS subscriptions: %d", subscriptions.Load())
	}
}
