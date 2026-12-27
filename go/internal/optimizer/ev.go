package optimizer

import (
	"errors"
	"math/big"
	"strings"
)

// EVInputs uses conditional probabilities: Survival given inclusion, and
// Success given inclusion and survival. FailureCost is the total cost of an
// included non-success, NonInclusionCost applies only outside inclusion.
// OrderingCost is a separate unconditional cost, excluded from the others.
type EVInputs struct {
	Inclusion, Survival, Success                            *big.Rat
	SuccessNet, FailureCost, NonInclusionCost, OrderingCost *big.Int
	Calibration                                             string
	Provenance                                              string
}

type EVResult struct {
	Raw          *big.Rat
	AnalysisOnly bool
	Provenance   string
	Calibration  string
}

// ExpectedValue is informational and cannot authorize a trade.
func ExpectedValue(in EVInputs) (EVResult, error) {
	if in.Provenance == "" || len(in.Provenance) > 96 || len(in.Calibration) > 96 ||
		strings.Contains(in.Provenance, "://") || strings.Contains(in.Calibration, "://") {
		return EVResult{}, errors.New("missing or invalid probability provenance")
	}
	for _, p := range []*big.Rat{in.Inclusion, in.Survival, in.Success} {
		if p == nil || p.Sign() < 0 || p.Cmp(big.NewRat(1, 1)) > 0 || p.Num().BitLen() > 256 || p.Denom().BitLen() > 256 {
			return EVResult{}, errors.New("invalid or unknown conditional probability")
		}
	}
	if in.SuccessNet == nil || in.FailureCost == nil || in.NonInclusionCost == nil || in.OrderingCost == nil ||
		in.FailureCost.Sign() < 0 || in.NonInclusionCost.Sign() < 0 || in.OrderingCost.Sign() < 0 {
		return EVResult{}, errors.New("invalid or unknown outcome costs")
	}
	win := new(big.Rat).Mul(in.Inclusion, in.Survival)
	win.Mul(win, in.Success)
	fail := new(big.Rat).Sub(in.Inclusion, win)
	none := new(big.Rat).Sub(big.NewRat(1, 1), in.Inclusion)
	value := new(big.Rat).Mul(win, new(big.Rat).SetInt(in.SuccessNet))
	value.Sub(value, new(big.Rat).Mul(fail, new(big.Rat).SetInt(in.FailureCost)))
	value.Sub(value, new(big.Rat).Mul(none, new(big.Rat).SetInt(in.NonInclusionCost)))
	value.Sub(value, new(big.Rat).SetInt(in.OrderingCost))
	// Even calibrated EV is not a substitute for hard feasibility checks.
	return EVResult{Raw: value, AnalysisOnly: true, Provenance: in.Provenance, Calibration: in.Calibration}, nil
}
