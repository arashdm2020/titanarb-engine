package replay

import (
	"encoding/json"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/core/types"
)

func TestVerifyUTCWindow(t *testing.T) {
	day := time.Date(2024, 9, 4, 0, 0, 0, 0, time.UTC)
	build := func(n int64, midnight time.Time, priorSecond int64) BoundaryWitness {
		previous := types.Header{Number: big.NewInt(n - 1), Time: uint64(midnight.Unix() + priorSecond), Difficulty: new(big.Int)}
		first := types.Header{Number: big.NewInt(n), Time: uint64(midnight.Unix()), Difficulty: new(big.Int), ParentHash: previous.Hash()}
		left, err := json.Marshal(&previous)
		if err != nil {
			t.Fatal(err)
		}
		right, err := json.Marshal(&first)
		if err != nil {
			t.Fatal(err)
		}
		return BoundaryWitness{midnight, left, right, left, right}
	}
	end := day.AddDate(0, 0, 1)
	a, z := build(120, day, -1), build(320, end, -1)
	if window, err := VerifyUTCWindow([]BoundaryWitness{a, z}); err != nil || window[0].First.Number != 120 || window[1].Previous.Number != 319 {
		t.Fatalf("valid midnight bracket: %+v %v", window, err)
	}
	if _, err := VerifyUTCWindow([]BoundaryWitness{build(120, day, 0), z}); !errors.Is(err, ErrCanonical) {
		t.Fatalf("previous header at midnight was accepted: %v", err)
	}
	mismatch := build(121, day, -1)
	a.SecondaryFirst = mismatch.First
	if _, err := VerifyUTCWindow([]BoundaryWitness{a, z}); !errors.Is(err, ErrCanonical) {
		t.Fatalf("provider disagreement accepted: %v", err)
	}
}
