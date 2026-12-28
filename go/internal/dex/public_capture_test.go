package dex

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

// TestAC09PublicAlgebraRuntimeCapture checks the captured runtime templates
// and immutable words. It cannot authenticate the header or prove origin.
func TestAC09PublicAlgebraRuntimeCapture(t *testing.T) {
	root := os.Getenv("TITANARB_AC09_PUBLIC_CAPTURE")
	if root == "" {
		t.Skip("public capture directory not supplied")
	}
	f, err := os.Open(filepath.Join(root, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	needed := map[int]bool{26: true, 138: true, 140: true, 141: true, 144: true, 146: true, 191: true, 193: true}
	values := map[int]string{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 65536), 8<<20)
	for sc.Scan() {
		var e struct {
			Kind   string `json:"kind"`
			Number int    `json:"number"`
			Status string `json:"status"`
			File   string `json:"response_file"`
			SHA    string `json:"sha256"`
		}
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatal(err)
		}
		if e.Kind != "result" || e.Status != "ok" || !needed[e.Number] {
			continue
		}
		b, err := os.ReadFile(filepath.Join(root, filepath.Base(e.File)))
		if err != nil {
			t.Fatal(err)
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != e.SHA {
			t.Fatal("capture checksum", e.Number)
		}
		var v struct {
			Result string `json:"result"`
		}
		if json.Unmarshal(b, &v) != nil {
			t.Fatal("invalid capture", e.Number)
		}
		values[e.Number] = v.Result
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	code := func(n int) []byte {
		t.Helper()
		b, err := hex.DecodeString(strings.TrimPrefix(values[n], "0x"))
		if err != nil || len(b) == 0 {
			t.Fatal("invalid code", n)
		}
		return b
	}
	factory, pool, operator := code(26), code(138), common.HexToAddress(values[144])
	if len(factory) != algebraIVRuntimes[0].size {
		t.Fatal("factory runtime length")
	}
	trust := AlgebraIVTrust{Factory: common.HexToAddress("0x1a3c9b1d2f0529d97f2afc5136cc23e58f1fd35b"),
		Deployer: common.BytesToAddress(factory[573:605]), Pool: common.HexToAddress("0x521aa84ab3fcc4c05cabac24dc3682339887b126"),
		Operator: operator, Token0: common.HexToAddress(values[140]), Token1: common.HexToAddress(values[141])}
	immutables := algebraIVImmutables(trust)
	for _, x := range []struct {
		name  string
		code  []byte
		index int
	}{
		{"factory", factory, 0}, {"deployer", code(191), 1}, {"pool", pool, 2}, {"operator", code(146), 3},
	} {
		hash, err := algebraIVCode(x.code, algebraIVRuntimes[x.index], immutables[x.index])
		if err != nil {
			t.Fatal(x.name, "runtime or immutable mismatch", err)
		}
		t.Logf("%s runtime=%s matches pinned normalized template", x.name, hash)
	}
	if common.HexToAddress(values[193]) != trust.Factory {
		t.Fatal("deployer factory storage mismatch")
	}
	t.Log("runtime and factory-slot comparison only; origin, storage proofs and canonical trust remain unverified")
}
