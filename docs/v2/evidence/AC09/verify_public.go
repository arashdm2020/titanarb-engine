package main

// Offline verification of AC09 public captures. Run from go/ with the local toolchain.
import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethdb/memorydb"
	"github.com/ethereum/go-ethereum/rlp"
	"github.com/ethereum/go-ethereum/trie"
)

type event struct {
	Kind     string            `json:"kind"`
	Number   int               `json:"number"`
	Provider string            `json:"provider"`
	Method   string            `json:"method"`
	Params   []json.RawMessage `json:"params"`
	BlockRef string            `json:"block_reference"`
	Status   string            `json:"status"`
	File     string            `json:"response_file"`
	SHA      string            `json:"sha256"`
}
type nitro types.Receipts

func (r nitro) Len() int { return len(r) }
func (r nitro) EncodeIndex(i int, b *bytes.Buffer) {
	x := r[i]
	if x.Type <= types.SetCodeTxType {
		types.Receipts(r).EncodeIndex(i, b)
		return
	}
	switch x.Type {
	case 0x64, 0x65, 0x66, 0x68, 0x69, 0x6a:
		b.WriteByte(x.Type)
	case 0x78:
	default:
		panic("unsupported Nitro receipt type")
	}
	y := *x
	y.Type = types.LegacyTxType
	types.Receipts{&y}.EncodeIndex(0, b)
}
func proof(root common.Hash, key []byte, nodes []string) ([]byte, error) {
	db := memorydb.New()
	for _, s := range nodes {
		b, e := hex.DecodeString(strings.TrimPrefix(s, "0x"))
		if e != nil {
			return nil, e
		}
		if e = db.Put(crypto.Keccak256(b), b); e != nil {
			return nil, e
		}
	}
	return trie.VerifyProof(root, key, db)
}
func verifyProof(raw json.RawMessage, root common.Hash, params []json.RawMessage) (int, error) {
	var p struct {
		Address      common.Address `json:"address"`
		AccountProof []string       `json:"accountProof"`
		StorageHash  common.Hash    `json:"storageHash"`
		CodeHash     common.Hash    `json:"codeHash"`
		StorageProof []struct {
			Key   string   `json:"key"`
			Value string   `json:"value"`
			Proof []string `json:"proof"`
		} `json:"storageProof"`
	}
	if e := json.Unmarshal(raw, &p); e != nil {
		return 0, e
	}
	if len(params) != 3 {
		return 0, fmt.Errorf("invalid proof request")
	}
	var address common.Address
	var keys []string
	if json.Unmarshal(params[0], &address) != nil || json.Unmarshal(params[1], &keys) != nil || address != p.Address || len(keys) != len(p.StorageProof) {
		return 0, fmt.Errorf("proof request mismatch")
	}
	requested := map[string]bool{}
	for _, k := range keys {
		n, ok := new(big.Int).SetString(strings.TrimPrefix(k, "0x"), 16)
		if !ok || n.Sign() < 0 || n.BitLen() > 256 || requested[n.String()] {
			return 0, fmt.Errorf("invalid requested slot")
		}
		requested[n.String()] = true
	}
	leaf, e := proof(root, crypto.Keccak256(p.Address.Bytes()), p.AccountProof)
	if e != nil {
		return 0, e
	}
	if leaf == nil {
		return 0, fmt.Errorf("account absent")
	}
	var a types.StateAccount
	if e = rlp.DecodeBytes(leaf, &a); e != nil {
		return 0, e
	}
	if a.Root != p.StorageHash || !bytes.Equal(a.CodeHash, p.CodeHash.Bytes()) {
		return 0, fmt.Errorf("account roots disagree")
	}
	for _, s := range p.StorageProof {
		key, ok := new(big.Int).SetString(strings.TrimPrefix(s.Key, "0x"), 16)
		if !ok || key.BitLen() > 256 {
			return 0, fmt.Errorf("bad key")
		}
		if !requested[key.String()] {
			return 0, fmt.Errorf("unexpected or repeated slot")
		}
		delete(requested, key.String())
		v, e := proof(a.Root, crypto.Keccak256(common.LeftPadBytes(key.Bytes(), 32)), s.Proof)
		if e != nil {
			return 0, e
		}
		var value []byte
		if v != nil {
			if e = rlp.DecodeBytes(v, &value); e != nil {
				return 0, e
			}
		}
		want, ok := new(big.Int).SetString(strings.TrimPrefix(s.Value, "0x"), 16)
		if !ok || new(big.Int).SetBytes(value).Cmp(want) != 0 {
			return 0, fmt.Errorf("storage value mismatch")
		}
	}
	return len(p.StorageProof), nil
}
func main() {
	root := flag.String("root", "", "capture directory")
	selectors := flag.Bool("selectors", false, "print ABI selectors")
	flag.Parse()
	if *selectors {
		for _, s := range flag.Args() {
			fmt.Printf("%s 0x%x\n", s, crypto.Keccak256([]byte(s))[:4])
		}
		return
	}
	f, e := os.Open(filepath.Join(*root, "events.jsonl"))
	if e != nil {
		panic(e)
	}
	defer f.Close()
	var events []event
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 65536), 8<<20)
	for sc.Scan() {
		var v event
		if e = json.Unmarshal(sc.Bytes(), &v); e != nil {
			panic(e)
		}
		events = append(events, v)
	}
	if e = sc.Err(); e != nil {
		panic(e)
	}
	attempts := map[int]event{}
	headers := map[common.Hash]*types.Header{}
	txHashes := map[common.Hash][]common.Hash{}
	receipts := map[common.Hash]types.Receipts{}
	type response struct {
		ev  event
		raw json.RawMessage
	}
	var results []response
	for _, v := range events {
		if v.Kind == "attempt" {
			attempts[v.Number] = v
			continue
		}
		if v.Kind != "result" || v.Status != "ok" {
			continue
		}
		a := attempts[v.Number]
		b, e := os.ReadFile(filepath.Join(*root, v.File))
		if e != nil {
			panic(e)
		}
		if fmt.Sprintf("%x", sha256.Sum256(b)) != v.SHA {
			panic("response checksum mismatch")
		}
		var wire struct {
			Result json.RawMessage `json:"result"`
		}
		if e = json.Unmarshal(b, &wire); e != nil {
			panic(e)
		}
		if a.Method == "eth_getBlockByNumber" || a.Method == "eth_getBlockByHash" {
			var h types.Header
			var advertised struct{ Hash common.Hash }
			if json.Unmarshal(wire.Result, &h) != nil || json.Unmarshal(wire.Result, &advertised) != nil || h.Hash() != advertised.Hash {
				fmt.Printf("%d %s HEADER_MISMATCH\n", v.Number, v.Provider)
				continue
			}
			headers[h.Hash()] = &h
			var body struct {
				Transactions []common.Hash `json:"transactions"`
			}
			if json.Unmarshal(wire.Result, &body) == nil {
				txHashes[h.Hash()] = body.Transactions
			}
			fmt.Printf("%d %s HEADER_HASH_OK number=%s hash=%s\n", v.Number, v.Provider, h.Number, h.Hash())
		}
		results = append(results, response{a, wire.Result})
	}
	for _, r := range results {
		switch r.ev.Method {
		case "eth_getBlockReceipts":
			hash := common.HexToHash(r.ev.BlockRef)
			h := headers[hash]
			if h == nil {
				fmt.Printf("%d RECEIPTS_NO_HEADER\n", r.ev.Number)
				continue
			}
			var rs types.Receipts
			if json.Unmarshal(r.raw, &rs) != nil {
				fmt.Printf("%d RECEIPTS_PARSE_FAILED\n", r.ev.Number)
				continue
			}
			valid := true
			for _, x := range rs {
				if x == nil || !(x.Type <= types.SetCodeTxType || x.Type == 0x64 || x.Type == 0x65 || x.Type == 0x66 || x.Type == 0x68 || x.Type == 0x69 || x.Type == 0x6a || x.Type == 0x78) {
					valid = false
				}
			}
			if !valid {
				fmt.Printf("%d RECEIPTS_UNSUPPORTED_TYPE\n", r.ev.Number)
				continue
			}
			got := types.DeriveSha(nitro(rs), trie.NewStackTrie(nil))
			matched := got == h.ReceiptHash
			fmt.Printf("%d RECEIPT_ROOT_MATCH=%t count=%d\n", r.ev.Number, matched, len(rs))
			if matched {
				hashes := txHashes[hash]
				consistent := len(hashes) == len(rs)
				if consistent {
					for i, x := range rs {
						if x.TxHash != hashes[i] || x.TransactionIndex != uint(i) || x.BlockHash != hash {
							consistent = false
						}
					}
				}
				fmt.Printf("%d RECEIPT_METADATA_MATCH=%t\n", r.ev.Number, consistent)
				if consistent {
					receipts[hash] = rs
				}
			}
		case "eth_getLogs":
			hash := common.HexToHash(r.ev.BlockRef)
			rs, ok := receipts[hash]
			if !ok || len(r.ev.Params) != 1 {
				fmt.Printf("%d LOGS_NO_VERIFIED_RECEIPTS\n", r.ev.Number)
				continue
			}
			var filter struct {
				Address common.Address `json:"address"`
			}
			var actual []*types.Log
			if json.Unmarshal(r.ev.Params[0], &filter) != nil || json.Unmarshal(r.raw, &actual) != nil {
				fmt.Printf("%d LOGS_PARSE_FAILED\n", r.ev.Number)
				continue
			}
			var expected []*types.Log
			for _, x := range rs {
				for _, l := range x.Logs {
					if l.Address == filter.Address {
						expected = append(expected, l)
					}
				}
			}
			same := len(expected) == len(actual)
			if same {
				for i, l := range expected {
					a := actual[i]
					if a == nil || l.Address != a.Address || !reflect.DeepEqual(l.Topics, a.Topics) || !bytes.Equal(l.Data, a.Data) || l.TxHash != a.TxHash || l.TxIndex != a.TxIndex || l.BlockHash != a.BlockHash || l.Index != a.Index || a.Removed {
						same = false
					}
				}
			}
			fmt.Printf("%d LOG_RECONCILIATION=%t count=%d\n", r.ev.Number, same, len(actual))
		case "eth_getCode":
			var code string
			if json.Unmarshal(r.raw, &code) == nil {
				b, e := hex.DecodeString(strings.TrimPrefix(code, "0x"))
				if e == nil {
					fmt.Printf("%d CODE_BYTES=%d KECCAK=%s\n", r.ev.Number, len(b), crypto.Keccak256Hash(b))
				}
			}
		case "eth_getProof":
			h := headers[common.HexToHash(r.ev.BlockRef)]
			if h == nil {
				fmt.Printf("%d PROOF_NO_HEADER\n", r.ev.Number)
				continue
			}
			n, e := verifyProof(r.raw, h.Root, r.ev.Params)
			fmt.Printf("%d PROOF_VALID=%t slots=%d\n", r.ev.Number, e == nil, n)
		}
	}
}
