package execution

import (
	"errors"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/registry"
)

// BindFunding is the compatibility boundary for the installed executor ABI.
// Other funding mechanisms require a separately qualified execution adapter.
func BindFunding(s *PlanSpec, source funding.Source, revision, routing common.Hash, repayment *big.Int) error {
	if s == nil || !source.Execution || source.Adapter != registry.AaveV3 || repayment == nil {
		return errors.New("unsupported funding execution adapter")
	}
	s.FundingProvider, s.FundingRevision, s.RoutingPolicy = source.ID, revision, routing
	s.FundingDeployment, s.FundingAdapter = source.Deployment, source.Adapter
	s.Aave = source.Deployment // legacy executor's immutable lender identity
	s.Repayment = new(big.Int).Set(repayment)
	return validateFundingBinding(*s)
}

func validateFundingBinding(s PlanSpec) error {
	if s.FundingProvider == (common.Hash{}) {
		if s.FundingRevision != (common.Hash{}) || s.RoutingPolicy != (common.Hash{}) ||
			s.FundingDeployment != (common.Address{}) || s.FundingAdapter != "" || s.Repayment != nil {
			return errors.New("partial funding execution binding")
		}
		return nil // legacy journal compatibility
	}
	if s.FundingRevision == (common.Hash{}) || s.RoutingPolicy == (common.Hash{}) ||
		s.FundingDeployment != s.Aave || s.FundingAdapter != registry.AaveV3 ||
		s.Repayment == nil || s.Request.Amount == nil || s.Repayment.Cmp(s.Request.Amount) < 0 || s.Repayment.BitLen() > 256 {
		return errors.New("unsupported funding execution binding")
	}
	return nil
}
