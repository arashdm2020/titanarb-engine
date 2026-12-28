package quotes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"
	"os"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/titanarb/titanarb-go/internal/dex"
)

// The fixture digest must be obtained independently from the canonical
// acquisition manifest. This test never fetches state or promotes a snapshot.
type pinnedQuoterFixture struct {
	State                    LocalState
	Algebra                  *AlgebraFeeWitness
	HeaderRLP, QuoterRuntime []byte
	Quoter                   common.Address
	QuoterCodeHash           common.Hash
	CanonicalEvidence        string
	Cases                    []struct {
		Request              LocalRequest
		BlockHash            common.Hash
		CallTo               common.Address
		CallData, ReturnData []byte
		Reverted             bool
	}
}

func TestPinnedDeployedQuoterWitness(t *testing.T) {
	path, expected := os.Getenv("TITANARB_P063_QUOTER_FIXTURE"), os.Getenv("TITANARB_P063_QUOTER_SHA256")
	if path == "" || expected == "" {
		t.Skip("independently qualified pinned Quoter fixture and SHA-256 required")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != expected {
		t.Fatal("fixture digest mismatch")
	}
	var f pinnedQuoterFixture
	if err = json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	var header types.Header
	if err = rlp.DecodeBytes(f.HeaderRLP, &header); err != nil {
		t.Fatal(err)
	}
	if header.Hash() != f.State.Block || f.Quoter == (common.Address{}) || len(f.QuoterRuntime) == 0 ||
		crypto.Keccak256Hash(f.QuoterRuntime) != f.QuoterCodeHash || f.CanonicalEvidence == "" || len(f.Cases) == 0 {
		t.Fatal("incomplete pinned deployment witness")
	}
	var quote func(context.Context, LocalRequest) (LocalResult, error)
	var algebra *LocalAlgebra
	if f.Algebra != nil {
		if f.Algebra.Timestamp != uint32(header.Time) {
			t.Fatal("Algebra timestamp is not the pinned block timestamp")
		}
		algebra, err = NewBoundedOfflineAlgebra(f.State, *f.Algebra)
		if err == nil {
			quote = algebra.QuoteExactInput
		}
	} else {
		var uni *Local
		uni, err = NewBoundedOfflineV3(f.State)
		if err == nil {
			quote = uni.QuoteExactInput
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	for i, c := range f.Cases {
		r := c.Request
		if c.BlockHash != f.State.Block || c.CallTo != f.Quoter || r.AmountIn == nil || r.AmountIn.Sign() <= 0 ||
			r.AmountIn.BitLen() > 255 || !common.IsHexAddress(r.TokenIn) || !common.IsHexAddress(r.TokenOut) {
			t.Fatalf("case %d: invalid pinned input", i)
		}
		limit := new(big.Int)
		if r.PriceLimit != nil {
			limit.Set(r.PriceLimit)
		}
		if limit.Sign() < 0 || limit.BitLen() > 160 {
			t.Fatalf("case %d: invalid price limit", i)
		}
		if limit.Sign() == 0 {
			// Both deployed Quoters interpret zero as the directional default.
			r.PriceLimit = nil
		}
		in, _ := dex.AddressWord(r.TokenIn)
		out, _ := dex.AddressWord(r.TokenOut)
		var call string
		if algebra != nil {
			call = dex.StaticCall("quoteExactInputSingle(address,address,uint256,uint160)",
				in, out, dex.UintWord(r.AmountIn), dex.UintWord(limit))
		} else {
			call = dex.StaticCall("quoteExactInputSingle((address,address,uint256,uint24,uint160))",
				in, out, dex.UintWord(r.AmountIn),
				dex.Uint64Word(uint64(f.State.Pool.Fee)), dex.UintWord(limit))
		}
		if call != "0x"+hex.EncodeToString(c.CallData) {
			t.Fatalf("case %d: calldata mismatch", i)
		}
		got, quoteErr := quote(context.Background(), r)
		if c.Reverted {
			if quoteErr == nil {
				t.Fatalf("case %d: expected revert", i)
			}
			continue
		}
		if quoteErr != nil {
			t.Fatalf("case %d: %v", i, quoteErr)
		}
		wantWords := 4
		if algebra != nil {
			wantWords = 2
		}
		if len(c.ReturnData) != 32*wantWords || got.AmountOut.Cmp(new(big.Int).SetBytes(c.ReturnData[:32])) != 0 {
			t.Fatalf("case %d: amount mismatch", i)
		}
		if algebra != nil {
			detail, e := algebra.QuoteDetailed(context.Background(), r)
			if e != nil || new(big.Int).SetUint64(uint64(detail.AppliedFee)).Cmp(new(big.Int).SetBytes(c.ReturnData[32:64])) != 0 {
				t.Fatalf("case %d: directional fee mismatch", i)
			}
		} else {
			count, countErr := quoterInitializedCount(f.State.Pool.TickState, *f.State.Pool.CurrentTick, got.FinalTick)
			if countErr != nil || got.FinalPrice.Cmp(new(big.Int).SetBytes(c.ReturnData[32:64])) != 0 ||
				new(big.Int).SetUint64(count).Cmp(new(big.Int).SetBytes(c.ReturnData[64:96])) != 0 {
				t.Fatalf("case %d: final price or initialized tick count mismatch: %v", i, countErr)
			}
		}
	}
}
