package market

import (
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/quotes"
)

// OfflineV3Quote binds a fixture engine to one complete canonical snapshot.
func (s MarketSnapshot) OfflineV3Quote(pool, protocol string, reference common.Hash) (*quotes.Local, error) {
	if !s.Status.ExecutableReady() {
		return nil, quotes.ErrLocalIncomplete
	}
	return s.offlineQuote(pool, protocol, reference, quotes.NewOfflineV3)
}

// BoundedOfflineV3Quote evaluates a verified interval without granting market
// snapshot execution readiness.
func (s MarketSnapshot) BoundedOfflineV3Quote(pool, protocol string, reference common.Hash) (*quotes.Local, error) {
	return s.offlineQuote(pool, protocol, reference, quotes.NewBoundedOfflineV3)
}

func (s MarketSnapshot) offlineQuote(pool, protocol string, reference common.Hash, build func(quotes.LocalState) (*quotes.Local, error)) (*quotes.Local, error) {
	state, err := s.offlineQuoteState(pool, protocol, reference)
	if err != nil {
		return nil, err
	}
	return build(state)
}

// BoundedOfflineAlgebraQuote binds an Algebra fee witness to a verified
// snapshot. This is an offline quote factory with no execution authority.
func (s MarketSnapshot) BoundedOfflineAlgebraQuote(pool string, witness quotes.AlgebraFeeWitness) (*quotes.LocalAlgebra, error) {
	state, err := s.offlineQuoteState(pool, quotes.AlgebraV19Directional, quotes.AlgebraV19ReferenceHash())
	if err != nil {
		return nil, err
	}
	return quotes.NewBoundedOfflineAlgebra(state, witness)
}

func (s MarketSnapshot) offlineQuoteState(pool, protocol string, reference common.Hash) (quotes.LocalState, error) {
	if !s.Status.Verified || s.Status.Quarantined || s.Status.Applied.Hash != s.Status.Observed.Hash ||
		s.Status.Applied.Number != s.Status.Observed.Number {
		return quotes.LocalState{}, quotes.ErrLocalIncomplete
	}
	for _, p := range s.Pools {
		if strings.EqualFold(p.Address, pool) && p.LastVerifiedBlock == s.Status.Applied.Number {
			return quotes.LocalState{ChainID: s.ChainID, Deployment: s.Deployment,
				Block: s.Status.Applied.Hash, Generation: s.Generation, ProtocolVersion: protocol, ReferenceHash: reference,
				Verified: s.Status.Verified, Pool: p}, nil
		}
	}
	return quotes.LocalState{}, quotes.ErrLocalIncomplete
}
