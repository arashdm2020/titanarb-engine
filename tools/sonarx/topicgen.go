// Command topicgen reproduces topics.json using the repository's go-ethereum dependency.
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/ethereum/go-ethereum/crypto"
)

func main() {
	in := flag.String("in", "../tools/sonarx/events.json", "signature file")
	out := flag.String("out", "../tools/sonarx/topics.json", "topic file")
	check := flag.Bool("check", false, "compare without writing")
	flag.Parse()
	raw, err := os.ReadFile(*in)
	must(err)
	var spec struct {
		Signatures []string `json:"signatures"`
	}
	must(json.Unmarshal(raw, &spec))
	topics := make(map[string]string, len(spec.Signatures))
	for _, signature := range spec.Signatures {
		key := crypto.Keccak256Hash([]byte(signature)).Hex()
		if _, exists := topics[key]; exists {
			panic("duplicate topic")
		}
		topics[key] = signature
	}
	if topics["0xc42079f94a6350d7e6235f29174924f928cc2ac818eb64fed8004e115fbcca67"] != "Swap(address,address,int256,int256,uint160,uint128,int24)" {
		panic("swap topic mismatch")
	}
	data, err := json.MarshalIndent(topics, "", "  ")
	must(err)
	data = append(data, '\n')
	if *check {
		existing, err := os.ReadFile(*out)
		must(err)
		if !bytes.Equal(existing, data) {
			panic("topic table mismatch")
		}
		return
	}
	must(os.WriteFile(*out, data, 0644))
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
