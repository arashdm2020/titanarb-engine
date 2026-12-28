// Package funding defines reviewed funding models and their evidence boundary.
package funding

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pricing"
	"github.com/titanarb/titanarb-go/internal/registry"
)

type Source struct {
	ID, ProviderID, Revision common.Hash
	Chain                    int64
	Deployment, Asset        common.Address
	Adapter, MinRaw, MaxRaw  string
	Execution                bool
}

func digest(v any) common.Hash {
	b, _ := json.Marshal(v)
	return common.Hash(sha256.Sum256(b))
}

func LegacySource(chain int64, deployment, asset common.Address) Source {
	p := digest(struct {
		Domain     string
		Chain      int64
		Deployment common.Address
	}{"funding-provider/1", chain, deployment})
	s := Source{Chain: chain, ProviderID: p, Deployment: deployment, Asset: asset, Adapter: registry.AaveV3, Execution: true}
	s.ID = digest(struct {
		Domain   string
		Provider common.Hash
		Asset    common.Address
	}{"funding-source/1", p, asset})
	return s
}

// Sources returns value-only descriptors. Disabled sources are absent and cannot
// be selected by discovery. A revision changes every source identity.
func Sources(c registry.FundingConfig) []Source {
	revision := digest(c)
	var out []Source
	for _, p := range c.Providers {
		if !p.Enabled || p.Quarantined {
			continue
		}
		dep := common.HexToAddress(p.Deployment)
		pid := digest(struct {
			Domain     string
			Chain      int64
			ID         string
			Deployment common.Address
			Adapter    string
		}{
			"funding-provider/1", c.Chain, p.ID, dep, p.Adapter})
		for _, a := range p.Assets {
			asset := common.HexToAddress(a.Address)
			s := Source{Chain: c.Chain, ProviderID: pid, Revision: revision, Deployment: dep, Asset: asset,
				Adapter: p.Adapter, MinRaw: a.MinRaw, MaxRaw: a.MaxRaw, Execution: p.ExecutionEnabled}
			s.ID = digest(struct {
				Domain             string
				Provider, Revision common.Hash
				Asset              common.Address
			}{"funding-source/2", pid, revision, asset})
			out = append(out, s)
		}
	}
	return out
}

// Evidence describes a particular canonical reserve and fee quote. The host
// must obtain it from a qualified source; configuration alone is insufficient.
type Evidence struct {
	Chain                                                          int64
	Provider, Asset                                                common.Address
	Source, Revision, Block, Policy, Provenance                    common.Hash
	Expires                                                        time.Time
	Verified, Active, Paused, FlashEnabled, CreditEnabled, Allowed bool
	DependenciesVerified                                           bool
	Amount, Available, PolicyCap, RiskCap                          *big.Int
	PremiumBPS                                                     uint16
	FlatFee                                                        *big.Int
	// Pools identifies state whose liquidity is consumed by this funding
	// operation. Shared trading liquidity is unsupported without a joint model.
	DependentPools []common.Address
}

type Quote struct{ Fee, Repayment *big.Int }

// Prefer orders feasible alternatives denominated in the same route funding
// asset. Callers must establish identical route, snapshot and policy first.
func Prefer(net *big.Int, id common.Hash, best *big.Int, bestID common.Hash) bool {
	return net != nil && (best == nil || net.Cmp(best) > 0 ||
		(net.Cmp(best) == 0 && bytes.Compare(id[:], bestID[:]) < 0))
}

// Adapter is a reviewed funding model. The fixture model cannot prepare a
// contract request. Other mechanisms need their own settlement semantics.
type Capabilities struct {
	Callback, AtomicRepayment, Execution bool
	Mechanism, Settlement                string
}
type Adapter interface {
	Quote(Evidence, *big.Int) (Quote, error)
	Capabilities() Capabilities
	ValidateAvailability(Evidence) bool
}
type flashAdapter struct{}

func (flashAdapter) Capabilities() Capabilities {
	return Capabilities{Callback: true, AtomicRepayment: true, Execution: true,
		Mechanism: "flash-loan", Settlement: "aave-v3-simple-callback"}
}
func (flashAdapter) ValidateAvailability(e Evidence) bool { return e.FlashEnabled }

type creditFixture struct{}

func (creditFixture) Capabilities() Capabilities {
	return Capabilities{Mechanism: "fixture-credit", Settlement: "offline-deferred"}
}
func (creditFixture) ValidateAvailability(e Evidence) bool { return e.CreditEnabled }
func (creditFixture) Quote(e Evidence, amount *big.Int) (Quote, error) {
	if amount == nil || amount.Sign() <= 0 || amount.BitLen() > 255 || e.FlatFee == nil ||
		e.FlatFee.Sign() < 0 || e.FlatFee.BitLen() > 256 || e.PremiumBPS > 10000 {
		return Quote{}, errors.New("invalid credit quote")
	}
	fee, err := pricing.FundingPremium(amount, big.NewInt(int64(e.PremiumBPS)))
	if err != nil {
		return Quote{}, err
	}
	fee.Add(fee, e.FlatFee)
	repay := new(big.Int).Add(amount, fee)
	if repay.BitLen() > 256 {
		return Quote{}, errors.New("credit repayment overflow")
	}
	return Quote{fee, repay}, nil
}
func (a flashAdapter) Quote(e Evidence, amount *big.Int) (Quote, error) {
	if amount == nil || amount.Sign() <= 0 || amount.BitLen() > 255 || e.PremiumBPS > 10000 {
		return Quote{}, errors.New("invalid funding amount")
	}
	fee, err := pricing.FundingPremium(amount, big.NewInt(int64(e.PremiumBPS)))
	if err != nil {
		return Quote{}, err
	}
	if e.FlatFee != nil && e.FlatFee.Sign() != 0 {
		return Quote{}, errors.New("unexpected Aave fee")
	}
	repay := new(big.Int).Add(amount, fee)
	if repay.BitLen() > 256 {
		return Quote{}, errors.New("funding repayment overflow")
	}
	return Quote{fee, repay}, nil
}
func Model(name string) (Adapter, bool) {
	switch name {
	case registry.AaveV3:
		return flashAdapter{}, true
	case registry.FixtureCredit:
		return creditFixture{}, true
	}
	return nil, false
}
func Validate(s Source, e Evidence, chain int64, block, policy common.Hash, now time.Time) error {
	m, ok := Model(s.Adapter)
	if !ok || chain <= 0 || block == (common.Hash{}) || policy == (common.Hash{}) ||
		s.ID == (common.Hash{}) || s.ProviderID == (common.Hash{}) ||
		s.Deployment == (common.Address{}) || s.Asset == (common.Address{}) || s.Chain != chain ||
		e.Chain != chain || e.Provider != s.Deployment || e.Asset != s.Asset ||
		((s.Revision != (common.Hash{}) || e.Source != (common.Hash{})) && e.Source != s.ID) || e.Revision != s.Revision ||
		e.Block != block || e.Policy != policy || e.Provenance == (common.Hash{}) ||
		!e.Verified || !e.Active || e.Paused || !m.ValidateAvailability(e) || !e.Allowed ||
		now.IsZero() || e.Expires.IsZero() || !now.Before(e.Expires) {
		return errors.New("invalid or stale funding evidence")
	}
	if s.Revision != (common.Hash{}) && !e.DependenciesVerified {
		return errors.New("funding state dependencies unverified")
	}
	for _, n := range []*big.Int{e.Available, e.PolicyCap, e.RiskCap} {
		if n == nil || n.Sign() <= 0 || n.BitLen() > 256 {
			return errors.New("invalid funding capacity")
		}
	}
	if len(e.DependentPools) > 64 {
		return errors.New("funding dependency limit")
	}
	seen := make(map[common.Address]bool, len(e.DependentPools))
	for _, p := range e.DependentPools {
		if p == (common.Address{}) || seen[p] {
			return errors.New("invalid funding dependency")
		}
		seen[p] = true
	}
	if s.Adapter == registry.FixtureCredit && e.Source != s.ID {
		return errors.New("fixture source not bound")
	}
	return nil
}

func Conflicts(s Source, e Evidence, pool common.Address) bool {
	if pool == s.Deployment {
		return true
	}
	for _, p := range e.DependentPools {
		if p == pool {
			return true
		}
	}
	return false
}
func Bounds(s Source, e Evidence, lo, hi *big.Int) (*big.Int, *big.Int, error) {
	if lo == nil || hi == nil || lo.Sign() <= 0 || hi.Cmp(lo) < 0 || hi.BitLen() > 256 {
		return nil, nil, errors.New("invalid funding interval")
	}
	l, h := new(big.Int).Set(lo), new(big.Int).Set(hi)
	for _, cap := range []*big.Int{e.Available, e.PolicyCap, e.RiskCap} {
		if cap == nil || cap.Sign() <= 0 {
			return nil, nil, errors.New("invalid funding capacity")
		}
		if h.Cmp(cap) > 0 {
			h.Set(cap)
		}
	}
	if s.MinRaw != "" {
		n, _ := new(big.Int).SetString(s.MinRaw, 10)
		if n == nil {
			return nil, nil, errors.New("invalid funding minimum")
		}
		if l.Cmp(n) < 0 {
			l.Set(n)
		}
	}
	if s.MaxRaw != "" {
		n, _ := new(big.Int).SetString(s.MaxRaw, 10)
		if n == nil {
			return nil, nil, errors.New("invalid funding maximum")
		}
		if h.Cmp(n) > 0 {
			h.Set(n)
		}
	}
	if h.Cmp(l) < 0 {
		return nil, nil, errors.New("empty funding interval")
	}
	return l, h, nil
}

// Prepare permits only the installed Aave executor. Registration of a model
// does not install a callback or authorize a transaction.
func Prepare(s Source, e Evidence, amount *big.Int, chain int64, block, policy common.Hash, now time.Time) (Quote, error) {
	m, ok := Model(s.Adapter)
	if !ok || !m.Capabilities().Execution || !s.Execution {
		return Quote{}, errors.New("funding execution unsupported")
	}
	if err := Validate(s, e, chain, block, policy, now); err != nil {
		return Quote{}, err
	}
	if _, _, err := Bounds(s, e, amount, amount); err != nil {
		return Quote{}, err
	}
	return m.Quote(e, amount)
}

// VerifySettlement checks the actual repayment against the plan's conservative
// obligation. The receipt verifier must also authenticate the executor, event
// and successful atomic transaction. No fixture model has settlement authority.
func VerifySettlement(adapter string, principal, limit, actual *big.Int) bool {
	return adapter == registry.AaveV3 && principal != nil && limit != nil && actual != nil &&
		principal.Sign() > 0 && actual.BitLen() <= 256 && actual.Cmp(principal) >= 0 && actual.Cmp(limit) <= 0
}
