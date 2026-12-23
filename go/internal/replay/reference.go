package replay

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/pricing"
)

// View is a capability for one block-end snapshot. It carries no Store or RPC
// handle and never exposes later blocks. Data returned to an adapter is copied.
type View struct {
	block      BlockRef
	logs       []types.Log
	row        record
	chainID    uint64
	economics  *EconomicProfile
	stateCalls []StateCall
}

func (v View) Block() BlockRef { return v.block }
func (v View) Now() time.Time  { return v.block.Time }

func (v View) check(at Anchor) error {
	if at.Number > v.block.Number {
		return ErrFuture
	}
	if at != v.block.Anchor {
		return ErrUnsupported
	}
	return nil
}

func (v View) StateAt(at Anchor, id string) ([]byte, error) {
	if err := v.check(at); err != nil {
		return nil, err
	}
	value, ok := v.row.State[id]
	if !ok {
		return nil, fmt.Errorf("%w: state call %s", ErrUnsupported, id)
	}
	return slices.Clone(value), nil
}

func (v View) LogsAt(at Anchor) ([]types.Log, error) {
	if err := v.check(at); err != nil {
		return nil, err
	}
	logs := slices.Clone(v.logs)
	for i := range logs {
		logs[i].Topics = slices.Clone(logs[i].Topics)
		logs[i].Data = slices.Clone(logs[i].Data)
	}
	return logs, nil
}

// Walk advances simulated UTC only after validating the next canonical record.
// It refuses to start on partial coverage and never hands a cursor to a callback.
func (s *Store) Walk(ctx context.Context, visit func(View) error) error {
	manifest, err := s.Manifest()
	if err != nil {
		return err
	}
	return s.walk(ctx, manifest, visit)
}

func (s *Store) walk(ctx context.Context, manifest Manifest, visit func(View) error) error {
	if len(manifest.Gaps) > 0 {
		return ErrGap
	}
	var prior *BlockRef
	for n := s.plan.First.Number; n <= s.plan.Last.Number; n++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		row, _, err := s.read(n, prior)
		if err != nil {
			return err
		}
		logs, err := row.verifiedLogs(s.plan.ReceiptFormat)
		if err != nil {
			return err
		}
		if err := visit(View{block: row.Ref, logs: logs, row: row, chainID: s.plan.ChainID, economics: s.plan.Economics, stateCalls: s.plan.StateCalls}); err != nil {
			return err
		}
		prior = &row.Ref
	}
	return nil
}

type Domain struct {
	Route    string
	Asset    pricing.Asset
	Min, Max *big.Int
}

// Quote supplies evidence from an independent versioned adapter. Implementors
// receive only the current View. Aave fee arithmetic is delegated to P01.
type Quote struct {
	At              Anchor
	Out             *big.Int
	PremiumBPS      *big.Int
	Fee             pricing.RawAmount
	Native, Funding pricing.Rate
}

type Oracle interface {
	Version() string
	Quote(View, string, *big.Int) (Quote, error)
}

type Reference struct {
	Oracle             Oracle
	USDMin             pricing.USDMicros
	MaxPriceAge        time.Duration
	MaxSamplesPerBlock uint64
	Domains            []Domain
}

type Selection struct {
	Route  string `json:"route"`
	Amount string `json:"amount_raw"`
	Net    string `json:"net_raw"`
}

type ReferenceResult struct {
	Block BlockRef               `json:"block"`
	Best  []Selection            `json:"best_feasible"`
	Trace decisiontrace.Snapshot `json:"trace"`
}

// Run exhaustively evaluates the caller's small integer domains. It streams
// block results and makes no claim about unexplored routes or amounts.
func (r Reference) Run(ctx context.Context, store *Store, emit func(ReferenceResult) error) error {
	if r.Oracle == nil || r.Oracle.Version() != store.plan.AdapterVersion || r.USDMin <= 0 ||
		r.MaxPriceAge <= 0 || r.MaxSamplesPerBlock == 0 || r.MaxSamplesPerBlock > 100_000 || emit == nil {
		return fmt.Errorf("invalid bounded reference configuration or adapter version")
	}
	domains := slices.Clone(r.Domains)
	slices.SortFunc(domains, func(a, b Domain) int {
		if a.Route < b.Route {
			return -1
		}
		if a.Route > b.Route {
			return 1
		}
		return 0
	})
	budget := r.MaxSamplesPerBlock
	var last string
	for i, d := range domains {
		if !identifier.MatchString(d.Route) || d.Route == last || d.Min == nil || d.Max == nil ||
			d.Asset.ChainID <= 0 || uint64(d.Asset.ChainID) != store.plan.ChainID ||
			d.Min.Sign() <= 0 || d.Min.Cmp(d.Max) > 0 || d.Max.BitLen() > 256 {
			return fmt.Errorf("invalid reference domain")
		}
		count := new(big.Int).Add(new(big.Int).Sub(d.Max, d.Min), big.NewInt(1))
		if !count.IsUint64() || count.Uint64() > budget {
			return fmt.Errorf("reference domain exceeds sample budget")
		}
		budget -= count.Uint64()
		domains[i].Min, domains[i].Max = new(big.Int).Set(d.Min), new(big.Int).Set(d.Max)
		last = d.Route
	}
	if len(domains) == 0 {
		return fmt.Errorf("reference domains required")
	}
	manifest, err := store.Manifest()
	if err != nil {
		return err
	}
	scenario, err := json.Marshal(struct {
		Domains []Domain
		Floor   pricing.USDMicros
		MaxAge  time.Duration
	}{domains, r.USDMin, r.MaxPriceAge})
	if err != nil {
		return err
	}
	return store.walk(ctx, manifest, func(view View) error {
		id := fmt.Sprintf("%s:%s:%d", manifest.DataSHA256, checksum(scenario), view.block.Number)
		trace := decisiontrace.NewReplay(id, view.Now(), view.block.Number, min(int(r.MaxSamplesPerBlock), 512))
		trace.State(view.block.Number, true, "")
		traceCtx := decisiontrace.WithTrace(ctx, trace)
		result := ReferenceResult{Block: view.block, Best: []Selection{}}
		for _, d := range domains {
			var best, bestAmount *big.Int
			for amount := new(big.Int).Set(d.Min); amount.Cmp(d.Max) <= 0; amount.Add(amount, big.NewInt(1)) {
				if err := ctx.Err(); err != nil {
					return err
				}
				_, entry := decisiontrace.Begin(traceCtx, "reference", d.Route, amount.String(), 0, true)
				q, err := r.Oracle.Quote(view, d.Route, new(big.Int).Set(amount))
				if errors.Is(err, ErrFuture) {
					return err
				}
				if err != nil {
					if !errors.Is(err, ErrUnsupported) {
						return err
					}
					entry.Finish(decisiontrace.Deferred, decisiontrace.UnknownEconomics, false)
					continue
				}
				entry.Mark("quoted")
				if q.At.Number > view.block.Number || q.Native.UpdatedAt.After(view.Now()) || q.Funding.UpdatedAt.After(view.Now()) {
					return ErrFuture
				}
				if q.At != view.block.Anchor || q.Funding.Asset != d.Asset ||
					q.Native.Asset != (pricing.Asset{ChainID: d.Asset.ChainID, Decimals: 18}) {
					return fmt.Errorf("%w: quote provenance or asset chain", ErrInconsistent)
				}
				evaluation, slack, err := r.evaluate(view, q, amount)
				if err != nil {
					entry.Finish(decisiontrace.Deferred, decisiontrace.UnknownEconomics, false)
					continue
				}
				entry.Slack(slack)
				if !evaluation.Profitable {
					entry.Finish(decisiontrace.Rejected, decisiontrace.NetProfit, true)
					continue
				}
				entry.Finish(decisiontrace.Eligible, decisiontrace.OK, true)
				if best == nil || evaluation.ExpectedProfit.Cmp(best) > 0 {
					best, bestAmount = evaluation.ExpectedProfit, new(big.Int).Set(amount)
				}
			}
			if best != nil {
				result.Best = append(result.Best, Selection{d.Route, bestAmount.String(), best.String()})
			}
		}
		trace.End()
		result.Trace = trace.Snapshot(view.block.Number)
		return emit(result)
	})
}

func (r Reference) evaluate(view View, q Quote, amount *big.Int) (pricing.Result, string, error) {
	floor, err := r.USDMin.Raw(q.Funding, view.Now(), r.MaxPriceAge)
	if err != nil {
		return pricing.Result{}, "", err
	}
	cost, err := pricing.ConvertCost(q.Fee, q.Native, q.Funding, view.Now(), r.MaxPriceAge)
	if err != nil {
		return pricing.Result{}, "", err
	}
	terms, err := pricing.NewTerms(floor, cost, view.Now())
	if err != nil {
		return pricing.Result{}, "", err
	}
	premium, err := pricing.FundingPremium(amount, q.PremiumBPS)
	if err != nil {
		return pricing.Result{}, "", err
	}
	res, err := terms.Evaluate(amount, q.Out, premium)
	if err != nil {
		return pricing.Result{}, "", err
	}
	slack, err := pricing.ValueUSDMicros(new(big.Int).Sub(res.ExpectedProfit, floor.Units()), q.Funding, view.Now(), r.MaxPriceAge)
	if err != nil {
		return pricing.Result{}, "", err
	}
	return res, slack.String(), nil
}
