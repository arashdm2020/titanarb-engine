package optimizer

import (
	"context"
	"errors"
	"math/big"
	"sort"
	"sync/atomic"
)

// Sizing is an offline, integer-only search. A quote establishes the economics
// of that amount only; it never grants execution permission.
type SizeValue struct {
	Amount, Gross, Expected, Conservative, Required, EncodedFloor *big.Int
	Feasible                                                      bool
	Reason                                                        string
}

type SizeEvaluator interface {
	EvaluateSize(context.Context, *big.Int) (SizeValue, error)
}

// AmountFailure denotes a known amount-specific infeasibility. Other errors
// leave the domain unknown and stop the search.
type AmountFailure struct{ Reason string }

func (e *AmountFailure) Error() string { return e.Reason }

type SizeBudget struct {
	limit int64
	used  atomic.Int64
}

func NewSizeBudget(limit int64) *SizeBudget { return &SizeBudget{limit: limit} }
func (b *SizeBudget) Used() int64           { return b.used.Load() }
func (b *SizeBudget) Limit() int64          { return b.limit }
func (b *SizeBudget) take() bool {
	if b == nil {
		return false
	}
	for {
		n := b.used.Load()
		if n >= b.limit || n < 0 {
			return false
		}
		if b.used.CompareAndSwap(n, n+1) {
			return true
		}
	}
}

// SpotBound is a continuous upper bound on the final fee-inclusive output
// per raw input unit. It is valid only for a separately established route
// class with distinct pools, adverse-only price movement and fixed costs.
type SpotBound struct {
	Rate                    *big.Rat
	PremiumBPS, SlippageBPS uint16
	Cost                    *big.Int
}

func (b *SpotBound) upper(lo, hi *big.Int) *big.Int {
	if b == nil || b.Rate == nil || b.Rate.Sign() < 0 || b.Rate.Num().BitLen() > 2048 ||
		b.Rate.Denom().BitLen() > 2048 || b.Cost == nil || b.Cost.BitLen() > 256 ||
		b.Cost.Sign() < 0 || b.PremiumBPS > 10000 || b.SlippageBPS >= 10000 {
		return nil
	}
	slope := new(big.Rat).Mul(b.Rate, big.NewRat(int64(10000-b.SlippageBPS), 10000))
	slope.Sub(slope, big.NewRat(int64(10000)+int64(b.PremiumBPS), 10000))
	x := hi
	if slope.Sign() < 0 {
		x = lo
	}
	u := new(big.Rat).Mul(slope, new(big.Rat).SetInt(x))
	u.Sub(u, new(big.Rat).SetInt(b.Cost))
	return new(big.Int).Div(u.Num(), u.Denom())
}

type SizeRequest struct {
	Min, Max, Seed, Floor *big.Int
	MaxEvaluations        int
	Cycle                 *SizeBudget
	Bound                 *SpotBound
	// Current must check the complete snapshot and economic-frame identity.
	Current func() bool
}
type SizeResult struct {
	Best                            *SizeValue
	Analytical                      *SizeValue
	Evaluations                     int
	Strategy, Status, Qualification string
	Upper                           *big.Int
}

func copySize(v SizeValue) *SizeValue {
	cp := func(x *big.Int) *big.Int {
		if x == nil {
			return nil
		}
		return new(big.Int).Set(x)
	}
	v.Amount, v.Gross, v.Expected, v.Conservative = cp(v.Amount), cp(v.Gross), cp(v.Expected), cp(v.Conservative)
	v.Required, v.EncodedFloor = cp(v.Required), cp(v.EncodedFloor)
	return &v
}
func sizeBetter(a *SizeValue, b *SizeValue) bool {
	return b == nil || a.Conservative.Cmp(b.Conservative) > 0 ||
		(a.Conservative.Cmp(b.Conservative) == 0 && a.Amount.Cmp(b.Amount) < 0)
}

// SolveSize reserves one evaluation for a fresh final verification. Exhaustive
// search and sound spot-bound pruning can certify a discrete optimum. The
// multiscale fallback never certifies an unvisited integer.
func SolveSize(ctx context.Context, e SizeEvaluator, r SizeRequest) SizeResult {
	out := SizeResult{Status: "invalid", Qualification: "none"}
	if e == nil || r.Min == nil || r.Max == nil || r.Floor == nil || r.Current == nil ||
		r.Min.Sign() <= 0 || r.Max.Cmp(r.Min) < 0 || r.Max.BitLen() > 255 || r.Floor.Sign() <= 0 ||
		r.MaxEvaluations < 2 || r.MaxEvaluations > 2048 || r.Cycle == nil {
		return out
	}
	check := func() bool {
		if ctx.Err() != nil {
			out.Status = "cancelled"
			return false
		}
		if !r.Current() {
			out.Status = "superseded"
			return false
		}
		return true
	}
	if !check() {
		return out
	}
	cache := make(map[string]*SizeValue, r.MaxEvaluations)
	stop := false
	eval := func(x *big.Int, final bool) *SizeValue {
		key := x.String()
		if !final {
			if v, ok := cache[key]; ok {
				return v
			}
		}
		if !check() {
			stop = true
			return nil
		}
		limit := r.MaxEvaluations - 1
		if final {
			limit++
		}
		if out.Evaluations >= limit || !r.Cycle.take() {
			out.Status, stop = "budget_exhausted", true
			return nil
		}
		out.Evaluations++
		v, err := e.EvaluateSize(ctx, new(big.Int).Set(x))
		if !check() {
			stop = true
			return nil
		}
		if err != nil {
			var amount *AmountFailure
			if !errors.As(err, &amount) {
				out.Status, stop = "evaluation_failed", true
				return nil
			}
			if final {
				out.Status, stop = "verification_failed", true
			}
			if !final {
				cache[key] = nil
			}
			return nil
		}
		if v.Amount == nil || v.Amount.Cmp(x) != 0 || v.Conservative == nil || v.Expected == nil ||
			v.Gross == nil || v.Required == nil || v.EncodedFloor == nil ||
			(v.Feasible && v.Conservative.Cmp(r.Floor) < 0) {
			out.Status, stop = "invalid_evaluation", true
			return nil
		}
		if bound := r.Bound.upper(x, x); bound != nil && v.Conservative.Cmp(bound) > 0 {
			out.Status, stop = "invalid_bound", true
			return nil
		}
		owned := copySize(v)
		if !final {
			cache[key] = owned
			if sizeBetter(owned, out.Analytical) {
				out.Analytical = owned
			}
			if owned.Feasible && sizeBetter(owned, out.Best) {
				out.Best = owned
			}
		}
		return owned
	}
	width := new(big.Int).Sub(r.Max, r.Min)
	width.Add(width, big.NewInt(1))
	if width.Cmp(big.NewInt(int64(r.MaxEvaluations-1))) <= 0 {
		out.Strategy = "exhaustive"
		for x := new(big.Int).Set(r.Min); x.Cmp(r.Max) <= 0 && !stop; x.Add(x, big.NewInt(1)) {
			eval(x, false)
		}
		if !stop {
			out.Qualification = "discrete_global"
			out.Status = "complete"
		}
	} else if upper := r.Bound.upper(r.Min, r.Max); upper != nil {
		out.Strategy = "spot_bound"
		out.Upper = upper
		// Warm the boundaries before refining intervals when budget permits.
		if r.MaxEvaluations > 2 {
			eval(r.Max, false)
		}
		if r.MaxEvaluations > 3 && !stop {
			eval(r.Min, false)
		}
		type interval struct{ lo, hi *big.Int }
		stack := []interval{{new(big.Int).Set(r.Min), new(big.Int).Set(r.Max)}}
		for len(stack) > 0 && !stop {
			i := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			u := r.Bound.upper(i.lo, i.hi)
			if u.Cmp(r.Floor) < 0 && out.Best == nil {
				continue
			}
			if out.Best != nil {
				cmp := u.Cmp(out.Best.Conservative)
				if cmp < 0 || (cmp == 0 && i.lo.Cmp(out.Best.Amount) >= 0) {
					continue
				}
			}
			mid := new(big.Int).Add(i.lo, i.hi)
			mid.Rsh(mid, 1)
			eval(mid, false)
			var left, right *interval
			if mid.Cmp(i.lo) > 0 {
				left = &interval{i.lo, new(big.Int).Sub(mid, big.NewInt(1))}
			}
			if mid.Cmp(i.hi) < 0 {
				right = &interval{new(big.Int).Add(mid, big.NewInt(1)), i.hi}
			}
			// Visit the side with the larger certified bound first.
			if left != nil && right != nil && r.Bound.upper(left.lo, left.hi).Cmp(r.Bound.upper(right.lo, right.hi)) > 0 {
				left, right = right, left
			}
			if left != nil {
				stack = append(stack, *left)
			}
			if right != nil {
				stack = append(stack, *right)
			}
		}
		if !stop {
			out.Qualification, out.Status = "discrete_global", "complete"
			if out.Best != nil {
				out.Upper = new(big.Int).Set(out.Best.Conservative)
			}
		}
	} else {
		out.Strategy, out.Qualification = "multiscale", "best_found"
		points := make([]*big.Int, 0, r.MaxEvaluations)
		add := func(x *big.Int) {
			if stop || x == nil || x.Cmp(r.Min) < 0 || x.Cmp(r.Max) > 0 {
				return
			}
			if _, ok := cache[x.String()]; ok {
				return
			}
			eval(x, false)
			if _, ok := cache[x.String()]; ok {
				points = append(points, new(big.Int).Set(x))
			}
		}
		// Reserve part of the budget for refinement after geometric coverage.
		add(r.Min)
		add(r.Max)
		add(r.Seed)
		for x := new(big.Int).Set(r.Min); !stop && len(cache) < (r.MaxEvaluations-1)/2 && x.Cmp(r.Max) < 0; {
			x = new(big.Int).Lsh(x, 1)
			add(x)
		}
		for !stop && len(cache) < r.MaxEvaluations-1 {
			sort.Slice(points, func(i, j int) bool { return points[i].Cmp(points[j]) < 0 })
			var pick, gap, score *big.Int
			for i := 1; i < len(points); i++ {
				d := new(big.Int).Sub(points[i], points[i-1])
				if d.Cmp(big.NewInt(1)) <= 0 {
					continue
				}
				a, b := cache[points[i-1].String()], cache[points[i].String()]
				var s *big.Int
				if a != nil {
					s = a.Conservative
				}
				if b != nil && (s == nil || b.Conservative.Cmp(s) > 0) {
					s = b.Conservative
				}
				// Alternate wide intervals and promising neighborhoods.
				prefer := len(points)%3 != 0
				better := pick == nil
				if !better && prefer && s != nil && (score == nil || s.Cmp(score) > 0) {
					better = true
				}
				if !better && (!prefer || (s == nil && score == nil) || (s != nil && score != nil && s.Cmp(score) == 0)) && d.Cmp(gap) > 0 {
					better = true
				}
				if better {
					pick = new(big.Int).Add(points[i-1], points[i])
					pick.Rsh(pick, 1)
					gap, score = d, s
				}
			}
			if pick == nil {
				break
			}
			add(pick)
		}
		if !stop {
			out.Status = "budget_exhausted"
		}
	}
	// Search exhaustion is not a failure of already evaluated amounts. The
	// reserved final check still needs a cycle token.
	if out.Status == "budget_exhausted" {
		stop = false
		out.Qualification = "best_found"
	}
	if out.Best != nil && !stop {
		v := eval(out.Best.Amount, true)
		if v == nil || !v.Feasible || v.Conservative.Cmp(out.Best.Conservative) != 0 ||
			v.Expected.Cmp(out.Best.Expected) != 0 || v.Gross.Cmp(out.Best.Gross) != 0 || v.Required.Cmp(out.Best.Required) != 0 ||
			v.EncodedFloor.Cmp(out.Best.EncodedFloor) != 0 {
			if !stop {
				out.Status = "verification_failed"
			}
			out.Best, out.Qualification = nil, "none"
		} else {
			out.Best = v
		}
	}
	if !check() {
		stop = true
	}
	if stop {
		out.Best, out.Analytical, out.Upper, out.Qualification = nil, nil, nil, "none"
	}
	return out
}
