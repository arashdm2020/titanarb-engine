package fees

import (
	"errors"
	"math/big"
)

// OrderingPolicy is explicitly configured per chain. A priority bid is part
// of the EIP-1559 fee cap, never an additional charge on top of that cap.
type OrderingPolicy struct {
	Chain       int64
	Regime      string
	MaxPriority *big.Int
}

func (p OrderingPolicy) Bid(chain int64, base, feeCap, requested *big.Int) (*big.Int, error) {
	if p.Chain <= 0 || chain != p.Chain || p.Regime != "pga" && p.Regime != "eip1559" ||
		p.MaxPriority == nil || p.MaxPriority.Sign() < 0 || base == nil || feeCap == nil || requested == nil ||
		base.Sign() < 0 || feeCap.Cmp(base) < 0 || requested.Sign() < 0 || requested.Cmp(p.MaxPriority) > 0 ||
		feeCap.BitLen() > 256 || requested.BitLen() > 256 {
		return nil, errors.New("unqualified ordering policy or fee bid")
	}
	room := new(big.Int).Sub(feeCap, base)
	if requested.Cmp(room) < 0 {
		return new(big.Int).Set(requested), nil
	}
	return room, nil
}
