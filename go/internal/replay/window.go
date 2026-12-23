package replay

import (
	"encoding/json"
	"fmt"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

type BoundaryWitness struct {
	UTC               time.Time       `json:"utc"`
	Previous          json.RawMessage `json:"previous"`
	First             json.RawMessage `json:"first"`
	SecondaryPrevious json.RawMessage `json:"secondary_previous"`
	SecondaryFirst    json.RawMessage `json:"secondary_first"`
}

type UTCBoundary struct {
	UTC      time.Time `json:"utc"`
	Previous BlockRef  `json:"previous"`
	First    BlockRef  `json:"first"`
}

// VerifyUTCWindow reconciles two canonical number lookups for each adjacent
// bracket. The first header at/after each midnight is inclusive, except the
// last bracket's first header, which witnesses the exclusive end.
func VerifyUTCWindow(witnesses []BoundaryWitness) ([]UTCBoundary, error) {
	if len(witnesses) < 2 {
		return nil, fmt.Errorf("%w: UTC window boundaries", ErrGap)
	}
	result := make([]UTCBoundary, 0, len(witnesses))
	for i, witness := range witnesses {
		utc := witness.UTC.UTC()
		_, offset := witness.UTC.Zone()
		if offset != 0 || utc.IsZero() || !utc.Equal(utc.Truncate(24*time.Hour)) || (i > 0 && !utc.Equal(result[i-1].UTC.AddDate(0, 0, 1))) {
			return nil, fmt.Errorf("%w: nonconsecutive UTC midnights", ErrInconsistent)
		}
		var refs [4]BlockRef
		for j, raw := range []json.RawMessage{witness.Previous, witness.First, witness.SecondaryPrevious, witness.SecondaryFirst} {
			ref, err := canonicalUTCHeader(raw)
			if err != nil {
				return nil, fmt.Errorf("boundary %s: %w", utc.Format(time.DateOnly), err)
			}
			refs[j] = ref
		}
		left, right := refs[0], refs[1]
		if left != refs[2] || right != refs[3] || left.Number == ^uint64(0) || left.Number+1 != right.Number || right.Parent != left.Hash ||
			!left.Time.Before(utc) || right.Time.Before(utc) || (i > 0 && left.Number < result[i-1].First.Number) {
			return nil, fmt.Errorf("%w: UTC boundary %s", ErrCanonical, utc.Format(time.DateOnly))
		}
		result = append(result, UTCBoundary{UTC: utc, Previous: left, First: right})
	}
	return result, nil
}

func canonicalUTCHeader(raw json.RawMessage) (BlockRef, error) {
	var wire struct{ Hash common.Hash }
	var header types.Header
	if err := json.Unmarshal(raw, &wire); err != nil || wire.Hash == (common.Hash{}) {
		return BlockRef{}, ErrGap
	}
	if err := json.Unmarshal(raw, &header); err != nil || header.Number == nil || !header.Number.IsUint64() ||
		header.Time == 0 || header.Time > 253402300799 || header.Hash() != wire.Hash {
		return BlockRef{}, ErrInconsistent
	}
	return BlockRef{Anchor: Anchor{header.Number.Uint64(), wire.Hash}, Parent: header.ParentHash, Time: time.Unix(int64(header.Time), 0).UTC()}, nil
}
