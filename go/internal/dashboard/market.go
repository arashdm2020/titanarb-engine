// Package dashboard formats bounded, human-readable operator messages. It has
// no market, signer, or transport authority.
package dashboard

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/metrics"
	"github.com/titanarb/titanarb-go/internal/operations"
)

// MarketSnapshot deliberately separates operator-facing presentation from the
// detailed JSONL records. Fields are emitted in a fixed order to make Telegram
// summaries scannable rather than raw map dumps.
type MarketSnapshot struct {
	Status, RiskProfile, WSS string
	ActivePools, Cycles      uint64
	RouteCacheReady          bool
	ReconciliationPending    bool
	ReconcileUnitsDone       int
	ReconcileUnitsTotal      int
	SyncLagBlocks            uint64
	NoQuoteReason            string
	BestCycle, BestNet       string
	ClosestNearMiss          string
	Metrics                  metrics.Snapshot
	Decision                 decisiontrace.Snapshot
	Ledger                   operations.LedgerStats
}

func FormatMarket(s MarketSnapshot) string {
	status := nonEmpty(s.Status, "ONLINE")
	risk := nonEmpty(s.RiskProfile, "BALANCED")
	wss := nonEmpty(s.WSS, "UNKNOWN")
	bestCycle := nonEmpty(s.BestCycle, "No candidate passed the preliminary threshold")
	bestNet := nonEmpty(s.BestNet, "n/a")
	nearMiss := nonEmpty(s.ClosestNearMiss, "n/a")
	noQuoteReason := nonEmpty(s.NoQuoteReason, "n/a")
	lines := []string{
		"📊 TITANARB — MARKET",
		fmt.Sprintf("🟢 Status: %s", status),
		"🌐 Network: Arbitrum One",
		fmt.Sprintf("🧠 Risk: %s", risk),
		"",
		"📈 Market",
		fmt.Sprintf("💧 Active pools (committed): %d", s.ActivePools),
		fmt.Sprintf("🧭 Cycles available (committed): %d", s.Cycles),
		fmt.Sprintf("🔎 Routes evaluated (runtime total): %d", s.Metrics.RoutesEvaluated),
		fmt.Sprintf("💱 Quotes (runtime total): %d", s.Metrics.Quotes),
		fmt.Sprintf("🧾 Last cycle: %d routes · %d RPC calls", s.Metrics.CycleLatency.RoutesEvaluated, s.Metrics.CycleLatency.RPCCalls),
		fmt.Sprintf("🗃️ Route cache ready: %t", s.RouteCacheReady),
		fmt.Sprintf("♻️ Reconciliation: %d/%d", s.ReconcileUnitsDone, s.ReconcileUnitsTotal),
		fmt.Sprintf("📦 Sync lag: %d blocks", s.SyncLagBlocks),
		fmt.Sprintf("🚫 No-quote reason: %s", noQuoteReason),
		"",
		"⚡ Engine latency",
		fmt.Sprintf("⏱ Cycle: %d ms (p95 %d ms)", s.Metrics.CycleLatency.DurationMS, s.Metrics.P95CycleMS),
		fmt.Sprintf("🚦 Start delay: %d ms", s.Metrics.CycleLatency.BlockToStartMS),
		fmt.Sprintf("💱 Evaluation window: %d ms", s.Metrics.CycleLatency.QuoteDurationMS),
		fmt.Sprintf("🧮 Optimizer: %d ms", s.Metrics.CycleLatency.OptimizerMS),
		fmt.Sprintf("📦 Block lag: %d (max %d)", s.Metrics.CycleLatency.LagBlocks, s.Metrics.MaxLagBlocks),
		fmt.Sprintf("♻️ Routes refreshed: %d", s.Metrics.CycleLatency.RoutesRecomputed),
		fmt.Sprintf("💾 Routes reused: %d", s.Metrics.CycleLatency.RoutesReused),
		fmt.Sprintf("🔀 Blocks coalesced: %d", s.Metrics.BlocksCoalesced),
		fmt.Sprintf("⚙️ Throughput: %.1f routes/s · %.1f quotes/s", s.Metrics.RoutesPerSecond, s.Metrics.QuotesPerSecond),
		"",
		"🏆 Best observed cycle",
		fmt.Sprintf("🔁 %s", bestCycle),
		fmt.Sprintf("💵 Expected net: %s", bestNet),
		fmt.Sprintf("📉 Closest near-miss: %s", nearMiss),
		"",
		fmt.Sprintf("🚀 Trades: %d", s.Metrics.TransactionsBroadcast),
		fmt.Sprintf("🔌 WSS: %s", wss),
	}
	if s.Decision.ID != "" {
		lines = append(lines, "")
		lines = append(lines, decisionSummary(s.Decision, s.Ledger)...)
	}
	return strings.Join(lines, "\n")
}

func decisionSummary(trace decisiontrace.Snapshot, ledger operations.LedgerStats) []string {
	reasons := make([]decisiontrace.Reason, 0, len(trace.Total.Reasons))
	for reason := range trace.Total.Reasons {
		if reason != decisiontrace.OK {
			reasons = append(reasons, reason)
		}
	}
	sort.Slice(reasons, func(i, j int) bool {
		a, b := trace.Total.Reasons[reasons[i]], trace.Total.Reasons[reasons[j]]
		return a > b || a == b && reasons[i] < reasons[j]
	})
	var labels []string
	for _, reason := range reasons[:min(3, len(reasons))] {
		labels = append(labels, fmt.Sprintf("%s %d", reason, trace.Total.Reasons[reason]))
	}
	mode := "empty"
	if trace.Active {
		mode = "active"
	}
	var stage string
	var largest time.Duration
	for _, name := range []string{"producer_dispatch", "scheduler_queue", "state_application", "quoting", "economics", "optimization", "simulation", "rpc_queue", "rpc_transport", "rpc_backoff"} {
		if elapsed := trace.WallNS[name]; elapsed > largest {
			stage, largest = name, elapsed
		}
	}
	return []string{
		fmt.Sprintf("Decision trace: %s · %d attempted / %d economics completed", mode, trace.Total.Attempted, trace.Total.Completed),
		fmt.Sprintf("Heads: observed %d · latest %d · applied %d · ready %t", trace.ObservedHead, trace.LatestHead, trace.AppliedState, trace.StateReady),
		fmt.Sprintf("Outcomes: %d rejected · %d deferred · %d cancelled", trace.Total.Outcomes[decisiontrace.Rejected], trace.Total.Outcomes[decisiontrace.Deferred], trace.Total.Outcomes[decisiontrace.Cancelled]),
		fmt.Sprintf("Initial economic screening: %d pricing RPCs · %d gas RPCs",
			trace.RPCRequests["screen_economic_price"], trace.RPCRequests["screen_economic_gas"]),
		fmt.Sprintf("Top reasons: %s", nonEmpty(strings.Join(labels, ", "), nonEmpty(string(trace.CycleReason), "n/a"))),
		fmt.Sprintf("Largest measured span: %s %s · RPC queue %s / transport %s",
			nonEmpty(stage, "n/a"), largest.Round(time.Millisecond),
			trace.WallNS["rpc_queue"].Round(time.Millisecond), trace.WallNS["rpc_transport"].Round(time.Millisecond)),
		fmt.Sprintf("Ledger loss: %d detail rows · %d spans · %d dropped traces · %d write failures",
			trace.Total.DetailsLost, trace.Total.SpanOverflow, ledger.Dropped.Traces, ledger.WriteFailed.Traces),
	}
}
func nonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
