package shadow

import (
	"errors"
	"math/big"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/execution"
	"github.com/titanarb/titanarb-go/internal/market"
)

// Window records continuity of independently supplied observations. It never
// promotes a gate. Gaps and replacements restart the continuous interval.
type Window struct {
	mu                                                    sync.Mutex
	maxGap                                                time.Duration
	chain                                                 int64
	last                                                  market.StateAnchor
	start, end                                            time.Time
	observed, gaps, reorgs, duplicates, incomplete, drift uint64
}

// NewWindow takes the observation cadence bound from the applicable policy.
func NewWindow(maxGap time.Duration) (*Window, error) {
	if maxGap <= 0 {
		return nil, errors.New("positive observation gap required")
	}
	return &Window{maxGap: maxGap}, nil
}

type WindowSnapshot struct {
	Chain                                                 int64
	Last                                                  common.Hash
	Start, End                                            time.Time
	Continuous                                            time.Duration
	Observed, Gaps, Reorgs, Duplicates, Incomplete, Drift uint64
}

func (w *Window) Record(chain int64, head market.StateAnchor, at time.Time, r Report) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.maxGap <= 0 || chain <= 0 || head.Number == 0 || head.Hash == (common.Hash{}) || at.IsZero() || r.Chain != chain || r.Block != head.Hash ||
		(w.chain != 0 && w.chain != chain) || (!w.end.IsZero() && at.Before(w.end)) {
		return errors.New("invalid shadow observation identity or time")
	}
	if w.last.Hash == head.Hash && w.last.Number == head.Number {
		w.duplicates++
		return nil
	}
	w.observed++
	if w.last.Hash != (common.Hash{}) {
		if head.Number <= w.last.Number || (head.Number == w.last.Number+1 && head.Parent != w.last.Hash) {
			w.reorgs++
			w.start = time.Time{}
		} else if head.Number != w.last.Number+1 || at.Sub(w.end) > w.maxGap {
			w.gaps++
			w.start = time.Time{}
		}
	}
	if !r.Complete {
		w.incomplete++
		w.start = time.Time{}
	}
	if r.Missing+r.Extra+r.SizeDifferences+r.ProfitDifferences > 0 {
		w.drift++
	}
	if r.Complete && w.start.IsZero() {
		w.start = at
	}
	w.chain, w.last, w.end = chain, head, at
	return nil
}

func (w *Window) Snapshot() WindowSnapshot {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := WindowSnapshot{Chain: w.chain, Last: w.last.Hash, Start: w.start, End: w.end, Observed: w.observed,
		Gaps: w.gaps, Reorgs: w.reorgs, Duplicates: w.duplicates, Incomplete: w.incomplete, Drift: w.drift}
	if !w.start.IsZero() {
		s.Continuous = w.end.Sub(w.start)
	}
	return s
}

// CostError compares an existing verified settlement with its exact intent.
// The prediction and cap are native wei. No receipt is fetched here.
type CostError struct {
	SignedWei, AbsoluteWei *big.Int
	CapBreached            bool
}

type GasError struct {
	SignedUnits, AbsoluteUnits *big.Int
	CapBreached                bool
}

// CompareGas requires the receipt bound to the verified settlement. Arbitrum
// receipt gas includes the parent-chain gas component.
func CompareGas(intent execution.Intent, settlement execution.Settlement, receipt *types.Receipt, predicted, cap uint64) (GasError, error) {
	if receipt == nil || receipt.BlockNumber == nil || !receipt.BlockNumber.IsUint64() || receipt.BlockNumber.Uint64() != settlement.Number ||
		receipt.TxHash != settlement.Hash || receipt.BlockHash != settlement.Block || receipt.EffectiveGasPrice == nil || receipt.EffectiveGasPrice.Sign() <= 0 ||
		receipt.GasUsed == 0 || predicted == 0 || cap == 0 {
		return GasError{}, errors.New("unmatched gas receipt")
	}
	cost := new(big.Int).Mul(new(big.Int).SetUint64(receipt.GasUsed), receipt.EffectiveGasPrice)
	if _, err := CompareCost(intent, settlement, cost, cost); err != nil || settlement.NativeCost.Cmp(cost) != 0 {
		return GasError{}, errors.New("unverified gas receipt")
	}
	signed := new(big.Int).Sub(new(big.Int).SetUint64(receipt.GasUsed), new(big.Int).SetUint64(predicted))
	return GasError{signed, new(big.Int).Abs(signed), receipt.GasUsed > cap}, nil
}

func CompareCost(intent execution.Intent, receipt execution.Settlement, predicted, cap *big.Int) (CostError, error) {
	if intent.Hash == (common.Hash{}) || intent.Candidate == (common.Hash{}) || intent.Hash != receipt.Hash || intent.Candidate != receipt.Candidate ||
		intent.Spec.Chain <= 0 || intent.Spec.Chain != receipt.Chain || receipt.Block == (common.Hash{}) ||
		receipt.Number == 0 || !receipt.Canonical || !receipt.Confirmed || receipt.NativeCost == nil || predicted == nil || cap == nil {
		return CostError{}, errors.New("unmatched or unverified cost evidence")
	}
	for _, n := range []*big.Int{receipt.NativeCost, predicted, cap} {
		if n.Sign() < 0 || n.BitLen() > 256 {
			return CostError{}, errors.New("invalid native cost")
		}
	}
	signed := new(big.Int).Sub(receipt.NativeCost, predicted)
	return CostError{signed, new(big.Int).Abs(signed), receipt.NativeCost.Cmp(cap) > 0}, nil
}
