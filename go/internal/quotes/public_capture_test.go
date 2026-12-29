package quotes

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/dex"
	"github.com/titanarb/titanarb-go/internal/pools"
)

// TestAC09PublicQuoteCapture compares the offline local quote with captured
// public Quoter responses. Capture integrity does not authenticate the chain
// or the deployment. This test never makes network requests.
func TestAC09PublicQuoteCapture(t *testing.T) {
	root := os.Getenv("TITANARB_AC09_PUBLIC_CAPTURE")
	if root == "" {
		t.Skip("public capture directory not supplied")
	}
	type event struct {
		Kind      string            `json:"kind"`
		Number    int               `json:"number"`
		Method    string            `json:"method"`
		Provider  string            `json:"provider"`
		Params    []json.RawMessage `json:"params"`
		Reference string            `json:"block_reference"`
		Purpose   string            `json:"purpose"`
		Status    string            `json:"status"`
		File      string            `json:"response_file"`
		SHA       string            `json:"sha256"`
	}
	f, err := os.Open(filepath.Join(root, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	attempts := map[int]event{}
	additionalAttempts := 0
	type capture struct {
		event
		value string
	}
	var records []capture
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 65536), 8<<20)
	for sc.Scan() {
		var e event
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.Kind == "attempt" {
			attempts[e.Number] = e
			if e.Provider == "nodeflare-keyed" && strings.HasPrefix(e.Purpose, "additional quoter ") {
				additionalAttempts++
			}
			continue
		}
		if e.Kind != "result" || e.Status != "ok" {
			continue
		}
		a := attempts[e.Number]
		if a.Method != "eth_call" {
			continue
		}
		if a.Provider != "drpc-public" && !(a.Provider == "nodeflare-keyed" && strings.HasPrefix(a.Purpose, "additional quoter ")) && !(a.Provider == "nodeflare" &&
			(a.Purpose == "bounded parity adjacent bitmap word -1" || strings.HasPrefix(a.Purpose, "adjacent tick ") || strings.HasPrefix(a.Purpose, "crossing quoter "))) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.Base(e.File)))
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != e.SHA {
			t.Fatal("capture checksum", e.Number, err)
		}
		var response struct {
			Result string `json:"result"`
		}
		if err := json.Unmarshal(data, &response); err != nil {
			t.Fatal(err)
		}
		records = append(records, capture{a, response.Result})
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	// Select the specific bounded sample by its recorded purpose and hash.
	var hash string
	for _, r := range records {
		if r.Purpose == "candidate bitmap" {
			hash = r.Reference
		}
	}
	if len(hash) != 66 {
		t.Fatal("missing bounded sample")
	}
	values := map[string][]string{}
	for _, r := range records {
		if r.Reference == hash {
			values[r.Purpose] = append(values[r.Purpose], r.value)
		}
	}
	one := func(name string) string {
		t.Helper()
		if len(values[name]) != 1 {
			t.Fatalf("%s: expected one response", name)
		}
		return values[name][0]
	}
	num := func(s string) *big.Int {
		t.Helper()
		n, ok := new(big.Int).SetString(strings.TrimPrefix(s, "0x"), 16)
		if !ok {
			t.Fatalf("invalid integer %q", s)
		}
		return n
	}
	words := func(s string) []*big.Int {
		t.Helper()
		s = strings.TrimPrefix(s, "0x")
		if len(s)%64 != 0 {
			t.Fatal("invalid ABI words")
		}
		var out []*big.Int
		for len(s) > 0 {
			out = append(out, num(s[:64]))
			s = s[64:]
		}
		return out
	}
	addr := func(s string) string { return common.BigToAddress(num(s)).Hex() }
	signed := func(n *big.Int) *big.Int {
		v := new(big.Int).Set(n)
		if v.Bit(255) == 1 {
			v.Sub(v, new(big.Int).Lsh(big.NewInt(1), 256))
		}
		return v
	}
	slot := words(one("candidate slot0"))
	if len(slot) != 7 {
		t.Fatal("invalid slot0")
	}
	tick := int32(signed(slot[1]).Int64())
	spacing := int(num(one("candidate spacing")).Int64())
	if spacing <= 0 {
		t.Fatal("invalid spacing")
	}
	compressed := int(tick) / spacing
	if int(tick) < 0 && int(tick)%spacing != 0 {
		compressed--
	}
	word := compressed >> 8
	bitmap := common.BigToHash(num(one("candidate bitmap")))
	adjacent := common.BigToHash(num(one("bounded parity adjacent bitmap word -1")))
	var ticks []pools.InitializedTick
	for _, scope := range []struct {
		word   int
		bitmap common.Hash
		prefix string
	}{
		{word - 1, adjacent, "adjacent tick "}, {word, bitmap, "candidate tick "},
	} {
		for bit := 0; bit < 256; bit++ {
			if scope.bitmap.Big().Bit(bit) == 0 {
				continue
			}
			index := (scope.word*256 + bit) * spacing
			w := words(one(scope.prefix + strconv.Itoa(index)))
			if len(w) != 8 || w[7].Cmp(big.NewInt(1)) != 0 {
				t.Fatal("invalid initialized tick", index)
			}
			ticks = append(ticks, pools.InitializedTick{Index: index, LiquidityGross: w[0], LiquidityNet: signed(w[1])})
		}
	}
	var poolAddr string
	f2, err := os.Open(filepath.Join(root, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f2.Close()
	// The factory response is the first call for this exact sample.
	sc = bufio.NewScanner(f2)
	sc.Buffer(make([]byte, 65536), 8<<20)
	for sc.Scan() {
		var e event
		if json.Unmarshal(sc.Bytes(), &e) != nil {
			t.Fatal("invalid ledger")
		}
		if e.Kind == "result" && e.Status == "ok" && attempts[e.Number].Reference == hash && attempts[e.Number].Purpose == "factory pool 100" {
			b, err := os.ReadFile(filepath.Join(root, filepath.Base(e.File)))
			if err != nil {
				t.Fatal(err)
			}
			if fmt.Sprintf("%x", sha256.Sum256(b)) != e.SHA {
				t.Fatal("factory checksum")
			}
			var v struct {
				Result string `json:"result"`
			}
			if json.Unmarshal(b, &v) != nil {
				t.Fatal("factory response")
			}
			poolAddr = addr(v.Result)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if poolAddr == "" {
		t.Fatal("missing factory mapping")
	}
	fee := uint32(100)
	block := common.HexToHash(hash)
	p := pools.Pool{Address: poolAddr, Token0: addr(one("candidate token0")), Token1: addr(one("candidate token1")), DEX: pools.UniswapV3, Fee: fee, ChainID: 42161, CurrentTick: &tick, SqrtPriceX96: slot[0], Liquidity: num(one("candidate liquidity")), LastVerifiedBlock: 1, VerifiedAt: time.Unix(1, 0), VerifiedHash: block, TickState: &pools.TickState{Hash: block, Spacing: spacing, FirstWord: word - 1, Words: []common.Hash{adjacent, bitmap}, Ticks: ticks}}
	// Bind returned values to the recorded call targets, calldata and selector.
	for _, r := range records {
		if r.Reference != hash {
			continue
		}
		if len(r.Params) != 2 {
			t.Fatal("invalid call parameters")
		}
		var call struct {
			To   string `json:"to"`
			Data string `json:"data"`
		}
		var pin struct {
			Hash      string `json:"blockHash"`
			Canonical bool   `json:"requireCanonical"`
		}
		if json.Unmarshal(r.Params[0], &call) != nil || json.Unmarshal(r.Params[1], &pin) != nil || !strings.EqualFold(pin.Hash, hash) || !pin.Canonical {
			t.Fatal("unpinned call", r.Purpose)
		}
		target, data := poolAddr, ""
		switch r.Purpose {
		case "factory pool 100":
			target = "0x1f98431c8ad98523631ae4a59f267346ea31f984"
			a, _ := dex.AddressWord("0xaf88d065e77c8cc2239327c5edb3a432268e5831")
			b, _ := dex.AddressWord("0xff970a61a04b1ca14834a43f5de4533ebddb5cc8")
			data = dex.StaticCall("getPool(address,address,uint24)", a, b, dex.Uint64Word(100))
		case "candidate slot0":
			data = dex.StaticCall("slot0()")
		case "candidate spacing":
			data = dex.StaticCall("tickSpacing()")
		case "candidate bitmap":
			data = dex.StaticCall("tickBitmap(int16)", signedWord(word))
		case "bounded parity adjacent bitmap word -1":
			data = dex.StaticCall("tickBitmap(int16)", signedWord(word-1))
		case "candidate liquidity":
			data = dex.StaticCall("liquidity()")
		case "candidate token0":
			data = dex.StaticCall("token0()")
		case "candidate token1":
			data = dex.StaticCall("token1()")
		case "input decimals":
			continue
		default:
			if strings.HasPrefix(r.Purpose, "candidate tick ") || strings.HasPrefix(r.Purpose, "adjacent tick ") {
				index, err := strconv.Atoi(strings.Fields(r.Purpose)[2])
				if err != nil {
					t.Fatal(err)
				}
				data = dex.StaticCall("ticks(int24)", signedWord(index))
			} else if strings.HasPrefix(r.Purpose, "candidate quoter ") || strings.HasPrefix(r.Purpose, "crossing quoter ") || strings.HasPrefix(r.Purpose, "additional quoter ") {
				parts := strings.Fields(r.Purpose)
				if len(parts) != 4 {
					t.Fatal("invalid quote purpose")
				}
				amount, ok := new(big.Int).SetString(parts[3], 10)
				if !ok {
					t.Fatal("invalid amount")
				}
				out := p.Token1
				if strings.EqualFold(parts[2], p.Token1) {
					out = p.Token0
				}
				a, e := dex.AddressWord(parts[2])
				if e != nil {
					t.Fatal(e)
				}
				b, e := dex.AddressWord(out)
				if e != nil {
					t.Fatal(e)
				}
				target = "0x61ffe014ba17989e743c5f6cb21bf9697530b21e"
				data = dex.StaticCall("quoteExactInputSingle((address,address,uint256,uint24,uint160))", a, b, dex.UintWord(amount), dex.Uint64Word(100), dex.Uint64Word(0))
			} else {
				t.Fatalf("unexpected call %s", r.Purpose)
			}
		}
		if !strings.EqualFold(call.To, target) || !strings.EqualFold(call.Data, data) {
			t.Fatalf("call binding mismatch %s", r.Purpose)
		}
	}
	q, err := NewBoundedOfflineV3(LocalState{ChainID: 42161, Deployment: "offline-public-capture", Block: block, Generation: 1, ProtocolVersion: UniswapV3CoreV100, ReferenceHash: UniswapV3ReferenceHash(), Verified: true, Pool: p})
	if err != nil {
		t.Fatal(err)
	}
	count, unsupported, additional := 0, 0, 0
	for _, r := range records {
		if r.Reference != hash || !(strings.HasPrefix(r.Purpose, "candidate quoter ") || strings.HasPrefix(r.Purpose, "crossing quoter ") || strings.HasPrefix(r.Purpose, "additional quoter ")) {
			continue
		}
		parts := strings.Fields(r.Purpose)
		if len(parts) != 4 {
			t.Fatal("invalid quote purpose")
		}
		amount, ok := new(big.Int).SetString(parts[3], 10)
		if !ok {
			t.Fatal("invalid amount")
		}
		in := parts[2]
		out := p.Token1
		if strings.EqualFold(in, p.Token1) {
			out = p.Token0
		}
		got, err := q.QuoteExactInput(context.Background(), LocalRequest{TokenIn: in, TokenOut: out, AmountIn: amount})
		if err != nil {
			// These larger samples leave the two-word witness. They are
			// fail-closed cases and are never counted as parity comparisons.
			if strings.HasPrefix(r.Purpose, "crossing quoter ") && errors.Is(err, ErrLocalIncomplete) &&
				!(strings.EqualFold(in, p.Token0) && amount.Cmp(big.NewInt(10000000000)) == 0) {
				t.Logf("%s: unsupported beyond witness", r.Purpose)
				unsupported++
				continue
			}
			t.Fatalf("%s: %v", r.Purpose, err)
		}
		want := words(r.value)
		crossed, err := quoterInitializedCount(p.TickState, tick, got.FinalTick)
		if err != nil {
			t.Fatal(err)
		}
		if len(want) != 4 || got.AmountOut.Cmp(want[0]) != 0 || got.FinalPrice.Cmp(want[1]) != 0 || new(big.Int).SetUint64(crossed).Cmp(want[2]) != 0 {
			t.Fatalf("quote mismatch %s: local out=%s price=%s crossings=%d; quoter=%v", r.Purpose, got.AmountOut, got.FinalPrice, got.TickCrossings, want)
		}
		t.Logf("%s output=%s finalPrice=%s initializedCrossings=%d", r.Purpose, got.AmountOut, got.FinalPrice, got.TickCrossings)
		if strings.HasPrefix(r.Purpose, "additional quoter ") {
			additional++
		} else {
			count++
		}
	}
	if (additionalAttempts != 0 && additionalAttempts != 6) || additional != additionalAttempts {
		t.Fatalf("additional comparisons %d of %d attempts", additional, additionalAttempts)
	}
	if count != 3 || unsupported != 3 {
		t.Fatalf("expected 3 comparisons and 3 unsupported cases, got %d and %d", count, unsupported)
	}
}

func signedWord(n int) []byte {
	v := big.NewInt(int64(n))
	if n < 0 {
		v.Add(v, new(big.Int).Lsh(big.NewInt(1), 256))
	}
	return dex.UintWord(v)
}

func TestQuoterInitializedCountBoundaries(t *testing.T) {
	var bitmap common.Hash
	bitmap[31] = 3 // ticks 0 and 1
	s := &pools.TickState{Spacing: 1, FirstWord: 0, Words: []common.Hash{bitmap}}
	for _, tc := range []struct {
		before, after int32
		want          uint64
	}{
		{0, 0, 1}, {0, 1, 1}, {1, 0, 1}, {1, 1, 1},
	} {
		got, err := quoterInitializedCount(s, tc.before, tc.after)
		if err != nil || got != tc.want {
			t.Fatalf("%+v: got %d, %v", tc, got, err)
		}
	}
	if _, err := quoterInitializedCount(s, -1, 0); err == nil {
		t.Fatal("missing word accepted")
	}
}

// quoterInitializedCount follows Uniswap/v3-periphery PoolTicksCounter.
// Its inclusive bitmap count can differ from actual swap-loop crossings
// when the before and after ticks are identical.
func quoterInitializedCount(s *pools.TickState, before, after int32) (uint64, error) {
	if s == nil || s.Spacing <= 0 {
		return 0, fmt.Errorf("missing tick state")
	}
	position := func(t int32) (int, int) {
		compressed := int(t) / s.Spacing // Solidity signed division truncates toward zero.
		return compressed >> 8, int(uint8(compressed % 256))
	}
	bw, bb := position(before)
	aw, ab := position(after)
	set := func(word, bit int) (bool, error) {
		i := word - s.FirstWord
		if i < 0 || i >= len(s.Words) {
			return false, fmt.Errorf("quoter count outside witness")
		}
		return s.Words[i][31-bit/8]&(byte(1)<<uint(bit%8)) != 0, nil
	}
	bs, err := set(bw, bb)
	if err != nil {
		return 0, err
	}
	as, err := set(aw, ab)
	if err != nil {
		return 0, err
	}
	lw, lb, hw, hb := bw, bb, aw, ab
	if lw > hw || lw == hw && lb > hb {
		lw, lb, hw, hb = hw, hb, lw, lb
	}
	var count uint64
	for w := lw; w <= hw; w++ {
		lo, hi := 0, 255
		if w == lw {
			lo = lb
		}
		if w == hw {
			hi = hb
		}
		for bit := lo; bit <= hi; bit++ {
			v, e := set(w, bit)
			if e != nil {
				return 0, e
			}
			if v {
				count++
			}
		}
	}
	if as && int(after)%s.Spacing == 0 && before > after {
		if count == 0 {
			return 0, fmt.Errorf("invalid count")
		}
		count--
	}
	if bs && int(before)%s.Spacing == 0 && before < after {
		if count == 0 {
			return 0, fmt.Errorf("invalid count")
		}
		count--
	}
	return count, nil
}
