package main

import (
	"encoding/json"
	"fmt"
	"github.com/ethereum/go-ethereum/accounts/abi/abigen"
	"os"
	"sort"
)

func main() {
	b, e := os.ReadFile(os.Args[1])
	if e != nil {
		panic(e)
	}
	var cs map[string]json.RawMessage
	if e = json.Unmarshal(b, &cs); e != nil {
		panic(e)
	}
	names := make([]string, 0, len(cs))
	for n := range cs {
		names = append(names, n)
	}
	sort.Strings(names)
	abis := make([]string, len(names))
	bins := make([]string, len(names))
	for i, n := range names {
		abis[i] = string(cs[n])
	}
	code, e := abigen.Bind(names, abis, bins, nil, "precompilesgen", nil, nil)
	if e != nil {
		panic(e)
	}
	if e = os.MkdirAll(os.Args[2], 0755); e != nil {
		panic(e)
	}
	if e = os.WriteFile(os.Args[2]+"/precompilesgen.go", []byte(code), 0644); e != nil {
		panic(e)
	}
	fmt.Println("Generated", len(names), "bindings")
}
