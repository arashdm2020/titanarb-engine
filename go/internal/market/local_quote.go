package market

import (
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/quotes"
)

// OfflineV3Quote binds a fixture engine to one complete canonical snapshot.
func (s MarketSnapshot) OfflineV3Quote(pool, protocol string, reference common.Hash) (*quotes.Local, error) {
	if !s.Status.ExecutableReady() || s.Status.Applied.Hash != s.Status.Observed.Hash ||
		s.Status.Applied.Number != s.Status.Observed.Number {
		return nil, quotes.ErrLocalIncomplete
	}
	for _, p := range s.Pools {
		if strings.EqualFold(p.Address, pool) && p.LastVerifiedBlock == s.Status.Applied.Number {
			return quotes.NewOfflineV3(quotes.LocalState{ChainID: s.ChainID, Deployment: s.Deployment,
				Block: s.Status.Applied.Hash, Generation: s.Generation, ProtocolVersion: protocol, ReferenceHash: reference,
				Verified: s.Status.Verified, Pool: p})
		}
	}
	return nil, quotes.ErrLocalIncomplete
}
