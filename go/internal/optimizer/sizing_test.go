package optimizer

import (
	"context"
	"errors"
	"math/big"
	"math/rand"
	"sync"
	"testing"
)

type sizeFunc func(context.Context, *big.Int) (SizeValue, error)

func (f sizeFunc) EvaluateSize(ctx context.Context, x *big.Int) (SizeValue, error) { return f(ctx, x) }

// Independent integer economics for synthetic quote fixtures. The oracle
// enumerates the domain directly and has no access to solver candidates.
func fixtureValue(x, output, floor int64) SizeValue {
	gross := output - x
	premium := (x*5 + 9999) / 10000
	lower := output * 9950 / 10000
	net := lower - x - premium - 3
	return SizeValue{Amount: big.NewInt(x), Gross: big.NewInt(gross),
		Expected: big.NewInt(gross - premium - 3), Conservative: big.NewInt(net),
		Required: big.NewInt(x + premium + 3 + floor), EncodedFloor: big.NewInt(floor + 3),
		Feasible: net >= floor && net > 0}
}

func TestExhaustiveIndependentParity(t *testing.T) {
	rng := rand.New(rand.NewSource(80808))
	positive, found := 0, 0
	for fixture := 0; fixture < 300; fixture++ {
		n := int64(10 + rng.Intn(100))
		// Irregular, multi-peak, discontinuous output, including flat regions.
		outputs := make([]int64, n+1)
		for x := int64(1); x <= n; x++ {
			outputs[x] = max(int64(0), x+int64(rng.Intn(35))-10)
			if fixture%3 == 0 {
				outputs[x] = x / 2
			}
		}
		var want *SizeValue
		for x := int64(1); x <= n; x++ {
			v := fixtureValue(x, outputs[x], 5)
			if v.Feasible && (want == nil || v.Conservative.Cmp(want.Conservative) > 0) {
				w := v
				want = &w
			}
		}
		if want != nil {
			positive++
		}
		e := sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
			return fixtureValue(x.Int64(), outputs[x.Int64()], 5), nil
		})
		r := SizeRequest{Min: big.NewInt(1), Max: big.NewInt(n), Floor: big.NewInt(5), MaxEvaluations: int(n) + 1, Cycle: NewSizeBudget(n + 1), Current: func() bool { return true }}
		got := SolveSize(context.Background(), e, r)
		if got.Status != "complete" || got.Qualification != "discrete_global" {
			t.Fatalf("fixture %d: %+v", fixture, got)
		}
		if want == nil {
			if got.Best != nil {
				t.Fatal("false positive")
			}
			continue
		}
		if got.Best == nil || got.Best.Amount.Cmp(want.Amount) != 0 || got.Best.Conservative.Cmp(want.Conservative) != 0 {
			t.Fatalf("fixture %d: got %+v want %+v", fixture, got.Best, want)
		}
		found++
	}
	t.Logf("seed=80808 fixtures=300 reference-positive=%d recovered=%d", positive, found)
}

func TestBoundViolationAndFinalRepricing(t *testing.T) {
	r := SizeRequest{Min: big.NewInt(1), Max: big.NewInt(100), Floor: big.NewInt(5), MaxEvaluations: 8,
		Cycle: NewSizeBudget(8), Current: func() bool { return true },
		Bound: &SpotBound{Rate: big.NewRat(1, 1), Cost: big.NewInt(3), PremiumBPS: 5, SlippageBPS: 50}}
	e := sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		return fixtureValue(x.Int64(), 3*x.Int64(), 5), nil
	})
	got := SolveSize(context.Background(), e, r)
	if got.Status != "invalid_bound" || got.Best != nil {
		t.Fatal(got)
	}
	r.Bound = nil
	r.Max = big.NewInt(3)
	r.Cycle = NewSizeBudget(8)
	count := 0
	e = sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		count++
		v := fixtureValue(x.Int64(), 20*x.Int64(), 5)
		if count == 4 {
			v.Conservative.Add(v.Conservative, big.NewInt(1))
		}
		return v, nil
	})
	got = SolveSize(context.Background(), e, r)
	if got.Status != "verification_failed" || got.Best != nil {
		t.Fatal(got)
	}
}

func TestDenseReferenceGap(t *testing.T) {
	const maxX int64 = 1000000
	output := func(x int64) int64 { return 2*x - x*x/maxX }
	e := sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		return fixtureValue(x.Int64(), output(x.Int64()), 5), nil
	})
	// Independent dense scan and unit refinement, not a global certificate.
	var ref *SizeValue
	visit := func(x int64) {
		if x < 1 || x > maxX {
			return
		}
		v := fixtureValue(x, output(x), 5)
		if v.Feasible && (ref == nil || v.Conservative.Cmp(ref.Conservative) > 0 ||
			(v.Conservative.Cmp(ref.Conservative) == 0 && v.Amount.Cmp(ref.Amount) < 0)) {
			w := v
			ref = &w
		}
	}
	for x := int64(1); x <= maxX; x += 1000 {
		visit(x)
	}
	visit(maxX)
	center := ref.Amount.Int64()
	for x := center - 1000; x <= center+1000; x++ {
		visit(x)
	}
	got := SolveSize(context.Background(), e, SizeRequest{Min: big.NewInt(1), Max: big.NewInt(maxX),
		Floor: big.NewInt(5), MaxEvaluations: 96, Cycle: NewSizeBudget(96), Current: func() bool { return true }})
	if got.Best == nil || !got.Best.Feasible || got.Qualification != "best_found" {
		t.Fatalf("%+v", got)
	}
	gap := new(big.Int).Sub(ref.Conservative, got.Best.Conservative)
	t.Logf("domain=1..%d reference=dense step 1000 + +/-1000 refinement ref=%s at %s hybrid=%s at %s signed_gap=%s evaluations=%d",
		maxX, ref.Conservative, ref.Amount, got.Best.Conservative, got.Best.Amount, gap, got.Evaluations)
}

func TestSpotBoundAndAlternateSize(t *testing.T) {
	e := sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		n := x.Int64()
		return fixtureValue(n, 2*n, 5), nil
	})
	r := SizeRequest{Min: big.NewInt(1), Max: big.NewInt(100000), Seed: big.NewInt(1), Floor: big.NewInt(5),
		MaxEvaluations: 128, Cycle: NewSizeBudget(128), Current: func() bool { return true },
		Bound: &SpotBound{Rate: big.NewRat(2, 1), PremiumBPS: 5, SlippageBPS: 50, Cost: big.NewInt(3)}}
	got := SolveSize(context.Background(), e, r)
	if got.Best == nil || got.Best.Amount.Int64() != 100000 || got.Qualification != "discrete_global" || got.Strategy != "spot_bound" {
		t.Fatalf("bound result %+v", got)
	}
	// A losing initial size cannot eliminate the whole route.
	e = sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		n := x.Int64()
		y := n - 1
		if n >= 40 && n <= 60 {
			y = n + 30
		}
		return fixtureValue(n, y, 5), nil
	})
	r = SizeRequest{Min: big.NewInt(1), Max: big.NewInt(100), Seed: big.NewInt(1), Floor: big.NewInt(5),
		MaxEvaluations: 100, Cycle: NewSizeBudget(100), Current: func() bool { return true }}
	got = SolveSize(context.Background(), e, r)
	if got.Best == nil || got.Best.Amount.Int64() < 40 || got.Best.Amount.Int64() > 60 {
		t.Fatalf("alternate not found %+v", got)
	}
}

func TestSizeLimitsAndInvalidation(t *testing.T) {
	r := SizeRequest{Min: big.NewInt(1), Max: big.NewInt(1000000), Floor: big.NewInt(5), MaxEvaluations: 8,
		Cycle: NewSizeBudget(8), Current: func() bool { return true }}
	e := sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		return fixtureValue(x.Int64(), 2*x.Int64(), 5), nil
	})
	got := SolveSize(context.Background(), e, r)
	if got.Status != "budget_exhausted" || got.Qualification != "best_found" || got.Best == nil || got.Evaluations > 8 {
		t.Fatalf("%+v", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got = SolveSize(ctx, e, r)
	if got.Status != "cancelled" || got.Best != nil {
		t.Fatal(got)
	}
	current := true
	r.Current = func() bool { return current }
	r.Cycle = NewSizeBudget(8)
	e = sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		current = false
		return fixtureValue(x.Int64(), 2*x.Int64(), 5), nil
	})
	got = SolveSize(context.Background(), e, r)
	if got.Status != "superseded" || got.Best != nil {
		t.Fatal(got)
	}
	r.Current = func() bool { return true }
	r.Cycle = NewSizeBudget(8)
	e = sizeFunc(func(context.Context, *big.Int) (SizeValue, error) { return SizeValue{}, errors.New("missing state") })
	got = SolveSize(context.Background(), e, r)
	if got.Status != "evaluation_failed" || got.Best != nil {
		t.Fatal(got)
	}
}

func TestSharedBudgetConcurrent(t *testing.T) {
	b := NewSizeBudget(37)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b.take() {
			}
		}()
	}
	wg.Wait()
	if b.Used() != 37 {
		t.Fatal(b.Used())
	}
}

func TestExpectedValueConditional(t *testing.T) {
	in := EVInputs{Inclusion: big.NewRat(1, 2), Survival: big.NewRat(1, 2), Success: big.NewRat(1, 2),
		SuccessNet: big.NewInt(100), FailureCost: big.NewInt(10), NonInclusionCost: big.NewInt(2), OrderingCost: big.NewInt(1),
		Provenance: "synthetic-scenario"}
	v, err := ExpectedValue(in)
	// 100/8 - 30/8 - 1 - 1 = 27/4
	if err != nil || v.Raw.Cmp(big.NewRat(27, 4)) != 0 || !v.AnalysisOnly {
		t.Fatalf("%+v %v", v, err)
	}
	in.Survival = nil
	if _, err = ExpectedValue(in); err == nil {
		t.Fatal("unknown probability accepted")
	}
}

func BenchmarkSolveSize(b *testing.B) {
	e := sizeFunc(func(_ context.Context, x *big.Int) (SizeValue, error) {
		return fixtureValue(x.Int64(), 2*x.Int64(), 5), nil
	})
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		r := SizeRequest{Min: big.NewInt(1), Max: big.NewInt(100000), Floor: big.NewInt(5), MaxEvaluations: 128,
			Cycle: NewSizeBudget(128), Current: func() bool { return true },
			Bound: &SpotBound{Rate: big.NewRat(2, 1), PremiumBPS: 5, SlippageBPS: 50, Cost: big.NewInt(3)}}
		SolveSize(context.Background(), e, r)
	}
}
