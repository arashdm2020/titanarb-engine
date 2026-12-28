package market

import (
	"errors"
	"math/big"
	"slices"

	"github.com/titanarb/titanarb-go/internal/funding"
	"github.com/titanarb/titanarb-go/internal/routes"
)

func ownFunding(e funding.Evidence) funding.Evidence {
	e.Amount = boundedInt(e.Amount)
	e.Available = boundedInt(e.Available)
	e.PolicyCap = boundedInt(e.PolicyCap)
	e.RiskCap = boundedInt(e.RiskCap)
	e.FlatFee = boundedInt(e.FlatFee)
	e.DependentPools = slices.Clone(e.DependentPools)
	return e
}

// A source index is meaningful only in this immutable view. Check the
// candidate hash as well, so reordered or foreign policies cannot substitute it.
func (v *DiscoveryView) fundingSource(c routes.Candidate) (funding.Source, bool) {
	var s funding.Source
	if v.policy.Sources == nil {
		s = funding.LegacySource(v.ref.Chain, v.policy.AavePool, c.Funding)
	} else {
		if uint64(c.SourceIndex) >= uint64(len(v.policy.Sources)) {
			return s, false
		}
		s = v.policy.Sources[c.SourceIndex]
	}
	return s, s.Asset == c.Funding && c.ID == routes.FundingCandidateID(c.RouteID, s.ID)
}

func (f *offlineFrame) fundingEvidence(c routes.Candidate) (funding.Source, funding.Evidence, error) {
	s, ok := f.view.fundingSource(c)
	if !ok {
		return s, funding.Evidence{}, errors.New("funding identity mismatch")
	}
	if f.view.policy.Sources == nil {
		v, ok := f.economics.Funding[c.Funding]
		if !ok {
			return s, funding.Evidence{}, errors.New("funding unavailable")
		}
		return s, funding.Evidence{Chain: s.Chain, Provider: s.Deployment, Asset: s.Asset, Source: s.ID,
			Amount: v.Amount, Available: v.Available, RiskCap: v.RiskCap, PolicyCap: v.RiskCap, PremiumBPS: v.PremiumBPS}, nil
	}
	e, ok := f.economics.FundingQuotes[s.ID]
	if !ok || e.Source != s.ID || funding.Validate(s, e, f.view.ref.Chain, f.view.ref.Block, f.economics.RiskVersion, f.economics.Now) != nil {
		return s, e, errors.New("funding evidence unavailable")
	}
	return s, e, nil
}

func equalAmount(a, b *big.Int) bool { return a != nil && b != nil && a.Cmp(b) == 0 }
