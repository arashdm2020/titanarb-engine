// Package shadow compares signer-free V2 planning with independently supplied
// reference results. It has no execution, signing, or submission interface.
package shadow

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/market"
	"github.com/titanarb/titanarb-go/internal/optimizer"
	"github.com/titanarb/titanarb-go/internal/pools"
	"github.com/titanarb/titanarb-go/internal/replay"
	"github.com/titanarb/titanarb-go/internal/runtimev2"
)

// ReferenceFrame binds a reference to the same policy and economic inputs.
// The caller must establish Source and the asset mapping independently. Complete
// asserts coverage only of the documented reference domain, never the market.
type ReferenceFrame struct {
	Result                                         replay.ReferenceResult
	Chain                                          int64
	Policy, RiskVersion, GasVersion, EconomicsHash common.Hash
	Source                                         string
	Complete                                       bool
	Assets                                         map[common.Hash]common.Address
}

type Limits struct{ Candidates, Evaluations, Cycles int }

// EconomicsHash identifies the exact supplied input frame, including prices,
// funding, costs and timestamps. It does not authenticate those inputs.
func EconomicsHash(e market.OfflineEconomics) (common.Hash, error) {
	b, err := json.Marshal(e)
	if err != nil {
		return common.Hash{}, err
	}
	return common.Hash(sha256.Sum256(b)), nil
}

// Planner deliberately excludes all execution capabilities. Use a dedicated
// engine backed by local evidence; injected sources are responsible for I/O.
type Planner interface {
	Ingest(context.Context, market.HeadObservation, []pools.Pool, common.Hash, market.OfflineEconomics) error
	PlanCycle(context.Context, int, *optimizer.SizeBudget) (runtimev2.Cycle, error)
}

type Difference struct{ Route, Kind, Reference, Observed string }

// Decision is a read-only projection of an eligible plan.
type Decision struct {
	Route       common.Hash
	Asset       common.Address
	Amount, Net string
}
type Distribution struct {
	Count         int
	P50, P95, P99 time.Duration
}
type Report struct {
	Chain                                                                                                  int64
	Block                                                                                                  common.Hash
	Policy, EconomicsHash                                                                                  common.Hash
	ReferenceSource                                                                                        string
	ReferenceEligible, ObservedPlans, Matched, Missing, Extra, Unknown, SizeDifferences, ProfitDifferences int
	Cycles, Deferred, Rejected, ScreeningRPC, TraceLoss, Attempted, Completed                              uint64
	Complete                                                                                               bool
	Differences                                                                                            []Difference
	Decisions                                                                                              []Decision
	Stages                                                                                                 map[string]Distribution
}

// CycleSummary contains no plan or signing material. It is an observation of
// one incremental cycle, not a completed reference comparison.
type CycleSummary struct {
	Block                                                              common.Hash
	Chain                                                              int64
	Indexed, Pending, Unresolved, Evaluated, Plans, Deferred, Rejected int
	Attempted, Completed, DetailLoss, SpanLoss, ScreeningRPC           uint64
	EnumerationComplete, StateBlocked, ReferenceCompared               bool
}

func Summarize(c runtimev2.Cycle) CycleSummary {
	d := c.Discovery
	s := CycleSummary{Block: d.Ref.Block, Chain: d.Ref.Chain, Indexed: d.Indexed, Pending: d.Pending,
		Unresolved: d.Unresolved, Evaluated: d.Evaluated, Plans: len(c.Plans), Deferred: c.Deferred,
		Rejected: c.Rejected, Attempted: d.Trace.Total.Attempted, Completed: d.Trace.Total.Completed,
		DetailLoss: d.Trace.Total.DetailsLost, SpanLoss: d.Trace.Total.SpanOverflow,
		EnumerationComplete: d.EnumerationComplete, StateBlocked: d.StateBlocked}
	for _, n := range d.Trace.RPCRequests {
		s.ScreeningRPC += n
	}
	return s
}

// Run consumes one publication on a dedicated offline engine. It never returns
// plans. Repeated bounded cycles account for incremental discovery and issued
// plans. Incomplete work cannot be interpreted as a negative decision.
func Run(ctx context.Context, engine Planner, p runtimev2.Publication, ref ReferenceFrame, limits Limits) (Report, error) {
	r := Report{Chain: ref.Chain, Block: p.Head.Hash, ReferenceSource: ref.Source, Stages: make(map[string]Distribution)}
	if engine == nil || limits.Candidates < 1 || limits.Candidates > 256 || limits.Evaluations < 2 || limits.Evaluations > 100000 || limits.Cycles < 1 || limits.Cycles > 4096 || p.Head.Hash == (common.Hash{}) {
		return r, errors.New("invalid shadow limits or publication")
	}
	if ref.Chain <= 0 || ref.Source == "" || decisiontrace.Source(ref.Source) != ref.Source || len(ref.Assets) > 100000 || len(ref.Result.Best) > len(ref.Assets) || ref.Policy == (common.Hash{}) || ref.Policy != p.Policy ||
		ref.RiskVersion == (common.Hash{}) || ref.RiskVersion != p.Economics.RiskVersion || ref.GasVersion == (common.Hash{}) || ref.GasVersion != p.Economics.GasVersion ||
		ref.Result.Block.Hash != p.Head.Hash || ref.Result.Block.Number != p.Head.Number || ref.Result.Trace.ObservedHead != p.Head.Number {
		return r, errors.New("reference identity or economic scope mismatch")
	}
	economics, err := EconomicsHash(p.Economics)
	if err != nil || ref.EconomicsHash == (common.Hash{}) || ref.EconomicsHash != economics {
		return r, errors.New("reference economic frame mismatch")
	}
	r.Policy, r.EconomicsHash = ref.Policy, economics
	expected := make(map[common.Hash]replay.Selection)
	for _, s := range ref.Result.Best {
		if len(s.Route) < 2 || s.Route[:2] != "0x" {
			return r, errors.New("reference route must be a V2 route hash")
		}
		raw, err := hex.DecodeString(s.Route[2:])
		if err != nil || len(raw) != common.HashLength {
			return r, errors.New("reference route must be a V2 route hash")
		}
		id := common.HexToHash(s.Route)
		if id == (common.Hash{}) || expected[id].Route != "" {
			return r, errors.New("duplicate or empty reference route")
		}
		if _, ok := ref.Assets[id]; !ok {
			return r, errors.New("reference asset mapping missing")
		}
		for _, v := range []string{s.Amount, s.Net} {
			n, ok := new(big.Int).SetString(v, 10)
			if !ok || n.Sign() <= 0 || n.BitLen() > 256 {
				return r, errors.New("invalid reference amount or net")
			}
		}
		expected[id] = s
	}
	r.ReferenceEligible = len(expected)
	if err := engine.Ingest(ctx, p.Head, p.Pools, p.Policy, p.Economics); err != nil {
		return r, err
	}
	seen := make(map[common.Hash]execution.PlanSpec)
	stages := make(map[string][]time.Duration)
	stageSamples := 0
	for i := 0; i < limits.Cycles; i++ {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		trace := decisiontrace.NewAt(time.Now(), p.Head.Number, "shadow", 4096)
		cycle, err := engine.PlanCycle(decisiontrace.WithTrace(ctx, trace), limits.Candidates, optimizer.NewSizeBudget(int64(limits.Evaluations)))
		trace.End()
		timing := trace.Snapshot(p.Head.Number)
		r.Cycles++
		r.Deferred += uint64(max(0, cycle.Deferred))
		r.Rejected += uint64(max(0, cycle.Rejected))
		r.Attempted += cycle.Discovery.Trace.Total.Attempted
		r.Completed += cycle.Discovery.Trace.Total.Completed
		if cycle.Discovery.Ref.Chain != ref.Chain || cycle.Discovery.Ref.Block != p.Head.Hash || cycle.Discovery.Ref.Policy != ref.Policy {
			return r, errors.New("discovery identity mismatch")
		}
		r.ScreeningRPC += uint64(max(0, cycle.Discovery.LocalRPC))
		for _, n := range timing.RPCRequests {
			r.ScreeningRPC += n
		}
		for _, t := range []decisiontrace.Snapshot{timing, cycle.Discovery.Trace} {
			r.TraceLoss += t.Total.DetailsLost + t.Total.SpanOverflow
			for _, span := range t.Spans {
				if span.EndNS >= span.StartNS {
					if stageSamples >= 65536 {
						r.TraceLoss++
						continue
					}
					stages[span.Stage] = append(stages[span.Stage], span.EndNS-span.StartNS)
					stageSamples++
				}
			}
		}
		stages["planning_cycle"] = append(stages["planning_cycle"], timing.ElapsedNS)
		if err != nil {
			r.Stages = distributions(stages)
			return r, err
		}
		for _, plan := range cycle.Plans {
			if plan == nil {
				return r, errors.New("nil plan")
			}
			s := plan.Spec()
			if s.Chain != ref.Chain || s.Block != p.Head.Hash || s.BlockNumber != p.Head.Number || s.RoutingPolicy != ref.Policy || s.RiskVersion != ref.RiskVersion || s.GasVersion != ref.GasVersion {
				return r, errors.New("plan identity or economic scope mismatch")
			}
			if _, ok := seen[s.Route]; ok {
				return r, errors.New("duplicate planned route")
			}
			seen[s.Route] = s
			if len(seen) > 256 {
				return r, errors.New("shadow plan capacity exceeded")
			}
		}
		d := cycle.Discovery
		if d.EnumerationComplete && !d.CapacityBlocked && !d.StateBlocked && !d.Overloaded && d.Pending == 0 && d.Unresolved == 0 && cycle.Deferred == 0 {
			t := ref.Result.Trace
			r.Complete = ref.Complete && t.Version > 0 && t.ID != "" && t.Total.Attempted > 0 && t.Total.Completed == t.Total.Attempted && t.Total.Terminal == t.Total.Started && t.Total.Outcomes[decisiontrace.Deferred] == 0 && t.Total.Outcomes[decisiontrace.Cancelled] == 0 && t.Total.DetailsLost == 0 && t.Total.SpanOverflow == 0 && r.TraceLoss == 0 && r.ScreeningRPC == 0
			break
		}
	}
	r.Stages = distributions(stages)
	r.ObservedPlans = len(seen)
	for id, p := range seen {
		d := Decision{Route: id, Asset: p.Funding}
		if p.Request.Amount != nil {
			d.Amount = p.Request.Amount.String()
		}
		if p.Expected != nil {
			d.Net = p.Expected.String()
		}
		r.Decisions = append(r.Decisions, d)
	}
	sort.Slice(r.Decisions, func(i, j int) bool { return r.Decisions[i].Route.Hex() < r.Decisions[j].Route.Hex() })
	for id, s := range expected {
		p, ok := seen[id]
		if !ok {
			if r.Complete {
				r.Missing++
				r.Differences = append(r.Differences, Difference{id.Hex(), "missing", s.Amount, ""})
			} else {
				r.Unknown++
			}
			continue
		}
		if p.Funding != ref.Assets[id] {
			r.Unknown++
			r.Differences = append(r.Differences, Difference{id.Hex(), "asset_mismatch", ref.Assets[id].Hex(), p.Funding.Hex()})
			continue
		}
		r.Matched++
		if p.Request.Amount == nil || p.Request.Amount.String() != s.Amount {
			r.SizeDifferences++
			r.Differences = append(r.Differences, Difference{id.Hex(), "size", s.Amount, fmt.Sprint(p.Request.Amount)})
			continue
		}
		if p.Expected == nil || p.Expected.String() != s.Net {
			r.ProfitDifferences++
			r.Differences = append(r.Differences, Difference{id.Hex(), "expected_net", s.Net, fmt.Sprint(p.Expected)})
		}
	}
	for id := range seen {
		if _, ok := expected[id]; !ok {
			_, inDomain := ref.Assets[id]
			if r.Complete && inDomain {
				r.Extra++
				r.Differences = append(r.Differences, Difference{id.Hex(), "extra", "", "eligible"})
			} else {
				r.Unknown++
			}
		}
	}
	sort.Slice(r.Differences, func(i, j int) bool { return r.Differences[i].Route < r.Differences[j].Route })
	return r, nil
}

func distributions(samples map[string][]time.Duration) map[string]Distribution {
	out := make(map[string]Distribution, len(samples))
	for stage, values := range samples {
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		if len(values) == 0 {
			continue
		}
		q := func(percent int) time.Duration { return values[(len(values)*percent+99)/100-1] }
		out[stage] = Distribution{len(values), q(50), q(95), q(99)}
	}
	return out
}
