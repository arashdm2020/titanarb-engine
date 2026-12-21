package runtimeconfig

import (
	"sync"
	"testing"
)

func TestConcurrentSettingsUpdatesPreserveBothValues(t *testing.T) {
	m, err := Open(t.TempDir()+"/settings.json", Defaults(Balanced))
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, update := range [][2]string{{"slippage_bps", "111"}, {"min_profit_usd", "0.876543"}} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := m.Set(update[0], update[1]); err != nil {
				t.Error(err)
			}
		}()
	}
	close(start)
	wg.Wait()
	got := m.Snapshot()
	if got.SlippageBPS != 111 || got.MinProfitUSD != "0.876543" {
		t.Fatalf("lost setting update: %+v", got)
	}
}

func TestRejectInvalidNumbers(t *testing.T) {
	m, err := Open("", Defaults(Balanced))
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range [][2]string{{"slippage_bps", "1.5"}, {"optimizer_depth", "5.5"}, {"route_search_depth", "18446744073709551616"}, {"slippage_bps", "-1"}, {"min_profit_usd", "NaN"}, {"min_profit_usd", "Inf"}, {"liquidity_utilization", "NaN"}, {"volatility_weight", "6"}} {
		if _, err := m.Set(invalid[0], invalid[1]); err == nil {
			t.Errorf("accepted %s=%s", invalid[0], invalid[1])
		}
	}
}

func TestProfileAndCustomValuesPersistWithoutEnvChanges(t *testing.T) {
	path := t.TempDir() + "/runtime_config.json"
	m, err := Open(path, Defaults(Balanced))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := m.SetProfile(Aggressive); err != nil || got.Profile != Aggressive {
		t.Fatalf("profile=%+v err=%v", got, err)
	}
	if got, err := m.Set("slippage_bps", "120"); err != nil || got.Profile != Custom || got.SlippageBPS != 120 {
		t.Fatalf("settings=%+v err=%v", got, err)
	}
	reopened, err := Open(path, Defaults(Balanced))
	if err != nil || reopened.Snapshot().SlippageBPS != 120 || reopened.Snapshot().Profile != Custom {
		t.Fatalf("persisted=%+v err=%v", reopened.Snapshot(), err)
	}
}

func TestUnsafeRuntimeSettingIsRejected(t *testing.T) {
	m, err := Open("", Defaults(Balanced))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Set("route_search_depth", "5"); err == nil {
		t.Fatal("expected max-hop rejection")
	}
}

func TestCustomProfileKeepsValidatedValues(t *testing.T) {
	m, err := Open("", Defaults(Balanced))
	if err != nil {
		t.Fatal(err)
	}
	updated, err := m.SetProfile(Custom)
	if err != nil || updated.Profile != Custom || updated.MinProfitUSD != Defaults(Balanced).MinProfitUSD {
		t.Fatalf("custom profile=%+v err=%v", updated, err)
	}
}
