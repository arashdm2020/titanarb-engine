package dex

import (
	"bufio"
	"errors"
	"io"
	"math/big"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/ethereum/go-ethereum/crypto"
)

func TestV3SolidityReference(t *testing.T) {
	path := os.Getenv("TITANARB_P06_REFERENCE_HEX")
	if path == "" {
		t.Skip("set TITANARB_P06_REFERENCE_HEX to the compiled upstream Solidity harness")
	}
	n := 1_000_000
	if raw := os.Getenv("TITANARB_P06_CASES"); raw != "" {
		var err error
		n, err = strconv.Atoi(raw)
		if err != nil || n < 1 {
			t.Fatal("invalid case count")
		}
	}
	reversions := runSolidityReference(t, path, 164, func(visit referenceVisitor) { walkReference(n, visit) })
	t.Logf("seed 60601 tested %d exact-input swap steps, %d matching reverts, 2055 tick ratios", n, reversions)
}

type referenceVisitor func(int, []byte, func() ([]*big.Int, error))

func runSolidityReference(t *testing.T, path string, width int, walk func(referenceVisitor)) int {
	t.Helper()
	dir := t.TempDir()
	input, err := os.Create(filepath.Join(dir, "input.bin"))
	if err != nil {
		t.Fatal(err)
	}
	writer := bufio.NewWriterSize(input, 1<<20)
	emit := func(record []byte) {
		if _, err := writer.Write(record); err != nil {
			t.Fatal(err)
		}
	}
	walk(func(_ int, input []byte, _ func() ([]*big.Int, error)) { emit(input) })
	if err := errors.Join(writer.Flush(), input.Close()); err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(dir, "output.bin")
	cmd := exec.Command("node", filepath.Join("..", "..", "..", "docs", "v2", "evidence", "P06", "reference-runner.cjs"), path, input.Name(), outPath, strconv.Itoa(width))
	if detail, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Solidity EVM: %v %s", err, detail)
	}
	out, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	reader := bufio.NewReaderSize(out, 1<<20)
	var reversions int
	walk(func(index int, input []byte, evaluate func() ([]*big.Int, error)) {
		var wire [129]byte
		if _, err := io.ReadFull(reader, wire[:]); err != nil {
			t.Fatalf("case %d: %v", index, err)
		}
		got, err := evaluate()
		if err != nil && wire[0] == 1 {
			reversions++
			return
		}
		if err != nil || wire[0] != 0 {
			t.Fatalf("case=%d Go=%v EVM=%d inputs=%x", index, err, wire[0], input)
		}
		for i, value := range got {
			want := wire[1+i*32 : 33+i*32]
			if value.Cmp(new(big.Int).SetBytes(want)) != 0 {
				t.Fatalf("case=%d field=%d Go=%s EVM=%x inputs=%x", index, i, value, want, input)
			}
		}
	})
	if _, err := reader.ReadByte(); err != io.EOF {
		t.Fatalf("extra EVM responses: %v", err)
	}
	return reversions
}

func walkReference(n int, visit func(int, []byte, func() ([]*big.Int, error))) {
	ratioSelector := crypto.Keccak256([]byte("ratio(int24)"))[:4]
	stepSelector := crypto.Keccak256([]byte("step(uint160,uint160,uint128,int256,uint24)"))[:4]
	random := rand.New(rand.NewSource(60601))
	ticks := []int{MinV3Tick, MinV3Tick + 1, -1, 0, 1, MaxV3Tick - 1, MaxV3Tick}
	for i := 0; i < 2048; i++ {
		ticks = append(ticks, random.Intn(MaxV3Tick-MinV3Tick+1)+MinV3Tick)
	}
	prices := make([]*big.Int, len(ticks))
	for i, tick := range ticks {
		input := make([]byte, 164)
		copy(input, ratioSelector)
		word := big.NewInt(int64(tick))
		if tick < 0 {
			word.Add(word, new(big.Int).Lsh(big.NewInt(1), 256))
		}
		word.FillBytes(input[4:36])
		prices[i], _ = SqrtRatioAtTick(tick)
		visit(-i-1, input, func() ([]*big.Int, error) { return []*big.Int{prices[i]}, nil })
	}
	for i := 0; i < n; i++ {
		price, target := prices[random.Intn(len(prices))], prices[random.Intn(len(prices))]
		liquidity := new(big.Int).SetUint64(random.Uint64())
		amount := new(big.Int).SetUint64(random.Uint64())
		if i%13 == 0 {
			amount.Lsh(amount, uint(i%192))
		}
		if i%17 == 0 {
			liquidity.Lsh(liquidity, uint(i%65))
		}
		if i%19 == 0 {
			liquidity.SetInt64(0)
		}
		if i%23 == 0 {
			amount.SetInt64(1)
		}
		if i%29 == 0 {
			amount.SetInt64(0)
		}
		fee := []uint32{0, 100, 500, 3000, 10000, 999999}[i%6]
		input := make([]byte, 164)
		copy(input, stepSelector)
		for j, num := range []*big.Int{price, target, liquidity, amount, big.NewInt(int64(fee))} {
			num.FillBytes(input[4+j*32 : 36+j*32])
		}
		visit(i, input, func() ([]*big.Int, error) {
			r, err := ComputeV3Step(price, target, liquidity, amount, fee)
			return []*big.Int{r.Price, r.Input, r.Output, r.Fee}, err
		})
	}
}
