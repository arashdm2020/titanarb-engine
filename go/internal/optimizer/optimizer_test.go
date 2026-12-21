package optimizer

import (
	"context"
	"math/big"
	"testing"

	"github.com/titanarb/titanarb-go/internal/graph"
)

type curve struct{}

type feasibilityCurve struct{}

func (feasibilityCurve) Evaluate(_ context.Context, _ string, _ graph.Route, amount *big.Int) (Evaluation, error) {
	return Evaluation{Amount: amount, NetProfit: amount, Executable: amount.Int64() == 1}, nil
}

func TestInfeasibleProfitCannotDisplaceFeasibleSize(t *testing.T) {
	best, err := (Optimizer{Workers: 1}).Optimize(context.Background(), feasibilityCurve{}, "ARB", graph.Route{}, Range{Min: big.NewInt(1), Max: big.NewInt(2), Samples: 2})
	if err != nil || best.Amount == nil || best.Amount.Int64() != 1 {
		t.Fatalf("want feasible size 1, got %+v (%v)", best, err)
	}
	if best.AnalyticalAmount == nil || best.AnalyticalAmount.Int64() != 2 || best.AnalyticalNetProfit.Int64() != 2 {
		t.Fatalf("want infeasible maximum preserved for analytics: %+v", best)
	}
	best, err = (Optimizer{Workers: 1}).Optimize(context.Background(), feasibilityCurve{}, "ARB", graph.Route{}, Range{Min: big.NewInt(2), Max: big.NewInt(3), Samples: 2})
	if err == nil || best.Amount != nil || best.AnalyticalAmount == nil || best.AnalyticalAmount.Int64() != 3 {
		t.Fatalf("want analytics only, got %+v (%v)", best, err)
	}
}

func (curve) Evaluate(_ context.Context, _ string, _ graph.Route, amount *big.Int) (Evaluation, error) {
	// Best profit is intentionally the interior point, not the largest amount.
	d := new(big.Int).Sub(amount, big.NewInt(500))
	p := new(big.Int).Mul(d, d)
	p.Neg(p)
	p.Add(p, big.NewInt(1_000))
	return Evaluation{Amount: new(big.Int).Set(amount), NetProfit: p, Executable: true}, nil
}

func TestOptimizerSelectsBestNonLargestSize(t *testing.T) {
	got, err := (Optimizer{Workers: 3}).Optimize(context.Background(), curve{}, "ARB", graph.Route{Assets: []string{"ARB", "X", "ARB"}}, Range{Min: big.NewInt(100), Max: big.NewInt(900), Samples: 5})
	if err != nil {
		t.Fatal(err)
	}
	if got.Asset != "ARB" || got.Amount.Cmp(big.NewInt(500)) != 0 || got.NetProfit.Cmp(big.NewInt(1_000)) != 0 {
		t.Fatalf("unexpected optimum: %+v", got)
	}
}
