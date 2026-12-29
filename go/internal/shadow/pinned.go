package shadow

import (
	"encoding/hex"
	"errors"
	"math/big"
	"sort"

	"github.com/ethereum/go-ethereum/common"
)

// PinnedFrame is a separately captured V2 regression result. Revision must
// identify the exact tested source. The caller owns provenance verification.
type PinnedFrame struct {
	Revision                     string
	Chain                        int64
	Block, Policy, EconomicsHash common.Hash
	Complete                     bool
	Decisions                    []Decision
}

type PinnedComparison struct {
	Revision                                                                 string
	ReferenceCount, ObservedCount, Matched, Missing, Extra, Changed, Unknown int
	Complete                                                                 bool
	Differences                                                              []Difference
}

// ComparePinned checks exact route, asset, amount and expected net on the same
// frame. Partial results are never counted as missing or extra decisions.
func ComparePinned(r Report, p PinnedFrame) (PinnedComparison, error) {
	out := PinnedComparison{Revision: p.Revision, ReferenceCount: len(p.Decisions), ObservedCount: len(r.Decisions)}
	rev, err := hex.DecodeString(p.Revision)
	if err != nil || len(rev) != 20 || p.Chain <= 0 || p.Chain != r.Chain || p.Block == (common.Hash{}) || p.Block != r.Block ||
		p.Policy == (common.Hash{}) || p.Policy != r.Policy || p.EconomicsHash == (common.Hash{}) || p.EconomicsHash != r.EconomicsHash || len(p.Decisions) > 256 || len(r.Decisions) > 256 {
		return out, errors.New("pinned regression scope mismatch")
	}
	index := func(ds []Decision) (map[common.Hash]Decision, error) {
		m := make(map[common.Hash]Decision, len(ds))
		for _, d := range ds {
			if d.Route == (common.Hash{}) || d.Asset == (common.Address{}) {
				return nil, errors.New("missing decision identity")
			}
			if _, ok := m[d.Route]; ok {
				return nil, errors.New("duplicate decision route")
			}
			for _, raw := range []string{d.Amount, d.Net} {
				n, ok := new(big.Int).SetString(raw, 10)
				if !ok || n.Sign() <= 0 || n.BitLen() > 256 {
					return nil, errors.New("invalid decision amount")
				}
			}
			m[d.Route] = d
		}
		return m, nil
	}
	want, err := index(p.Decisions)
	if err != nil {
		return out, err
	}
	got, err := index(r.Decisions)
	if err != nil {
		return out, err
	}
	out.Complete = p.Complete && r.Complete
	for id, w := range want {
		g, ok := got[id]
		if !ok {
			if out.Complete {
				out.Missing++
				out.Differences = append(out.Differences, Difference{id.Hex(), "missing", w.Amount, ""})
			} else {
				out.Unknown++
			}
			continue
		}
		if w != g {
			out.Changed++
			out.Differences = append(out.Differences, Difference{id.Hex(), "decision", w.Amount + "/" + w.Net + "/" + w.Asset.Hex(), g.Amount + "/" + g.Net + "/" + g.Asset.Hex()})
		} else {
			out.Matched++
		}
	}
	for id := range got {
		if _, ok := want[id]; !ok {
			if out.Complete {
				out.Extra++
				out.Differences = append(out.Differences, Difference{id.Hex(), "extra", "", "eligible"})
			} else {
				out.Unknown++
			}
		}
	}
	sort.Slice(out.Differences, func(i, j int) bool { return out.Differences[i].Route < out.Differences[j].Route })
	return out, nil
}
