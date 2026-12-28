package runtimev2

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/titanarb/titanarb-go/internal/config"
)

func TestRuntimeConfigurationRestartAndRollback(t *testing.T) {
	primary, replacement, witness := mockRPC(t, 8453), mockRPC(t, 8453), mockRPC(t, 8453)
	inconsistent := mockRPCWithHash(t, 8453, 101)
	refs := map[string]string{"a": primary.URL, "b": replacement.URL, "w": witness.URL, "bad": inconsistent.URL}
	resolve := func(ref string) (string, error) {
		if v := refs[ref]; v != "" {
			return v, nil
		}
		return "", errors.New("unknown reference")
	}
	p, _ := config.ResolveChainProfile(8453, "evm-receipts-v1")
	makeRaw := func(ref string) []byte {
		b, err := json.Marshal(config.RuntimeConfig{Schema: 1, Chain: p, WitnessRef: "w",
			Providers: []config.ProviderProfile{{Name: "rpc", SecretRef: ref, ChainID: 8453, RequestsPerSecond: 100, TimeoutMillis: 1000, Enabled: true}}})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	dir := t.TempDir()
	initial, next := makeRaw("a"), makeRaw("b")
	r, err := NewRuntimeContext(ctx, initial, dir, "fixture", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Update(ctx, "token", next); err != nil {
		t.Fatal(err)
	}
	if r.Update(ctx, "wrong", initial) == nil || r.Update(ctx, "token", []byte("{}")) == nil || r.Update(ctx, "token", makeRaw("bad")) == nil {
		t.Fatal("invalid update")
	}
	r, err = NewRuntimeContext(ctx, initial, dir, "fixture", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	active, _ := r.Inspect("token")
	history, _ := r.InspectHistory("token")
	if !bytes.Equal(active, next) || len(history) != 2 {
		t.Fatal("restart lost active revision")
	}
	if err = r.Rollback(ctx, "token"); err != nil {
		t.Fatal(err)
	}
	r, err = NewRuntimeContext(ctx, next, dir, "fixture", "token", resolve)
	if err != nil {
		t.Fatal(err)
	}
	active, _ = r.Inspect("token")
	if !bytes.Equal(active, initial) {
		t.Fatal("restart lost rollback")
	}
}
