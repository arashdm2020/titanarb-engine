// Build against the pinned OffchainLabs go-ethereum module. This creates only
// an intentionally incomplete replay input from the retained AC09 capture.
package main

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rlp"
)

func result(dir, name string, dst any) {
	b, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		panic(err)
	}
	var response struct{ Result json.RawMessage }
	if err = json.Unmarshal(b, &response); err != nil {
		panic(err)
	}
	if err = json.Unmarshal(response.Result, dst); err != nil {
		panic(err)
	}
}
func unhex(s string) []byte {
	b, err := hex.DecodeString(strings.TrimPrefix(s, "0x"))
	if err != nil {
		panic(err)
	}
	return b
}
func main() {
	if len(os.Args) != 3 {
		panic("usage: fixture capture-dir output")
	}
	dir := os.Args[1]
	var parent, target types.Header
	result(dir, "0003-quicknode.json", &parent)
	result(dir, "0004-quicknode.json", &target)
	if target.ParentHash != parent.Hash() {
		panic("parent linkage")
	}
	var proof struct {
		AccountProof []string
		CodeHash     string
		StorageProof []struct{ Proof []string }
	}
	result(dir, "0002-quicknode.json", &proof)
	var code string
	result(dir, "0006-quicknode.json", &code)
	if crypto.Keccak256Hash(unhex(code)).Hex() != proof.CodeHash {
		panic("code hash")
	}
	nodes := map[string]string{}
	add := func(b []byte) { nodes[hex.EncodeToString(crypto.Keccak256(b))] = hex.EncodeToString(b) }
	encoded, err := rlp.EncodeToBytes(&parent)
	if err != nil {
		panic(err)
	}
	add(encoded)
	for _, n := range proof.AccountProof {
		add(unhex(n))
	}
	for _, slot := range proof.StorageProof {
		for _, n := range slot.Proof {
			add(unhex(n))
		}
	}
	add(unhex(code))
	if _, ok := nodes[hex.EncodeToString(parent.Root[:])]; !ok {
		panic("missing parent root")
	}
	extra := types.DeserializeHeaderExtraInformation(&parent)
	// Inbox position zero is a test placeholder. No inbox data is supplied.
	out := map[string]any{
		"parentHash": hex.EncodeToString(parent.Hash().Bytes()), "targetHash": hex.EncodeToString(target.Hash().Bytes()),
		"sendRoot": hex.EncodeToString(extra.SendRoot[:]), "inboxPosition": "0",
		"positionWithinMessage": "0", "preimages": nodes,
		"inbox": map[string]string{}, "delayedInbox": map[string]string{},
	}
	b, err := json.Marshal(out)
	if err != nil {
		panic(err)
	}
	if err = os.WriteFile(os.Args[2], b, 0600); err != nil {
		panic(err)
	}
	fmt.Printf("Incomplete negative fixture: %d preimages; no inbox messages\n", len(nodes))
}
