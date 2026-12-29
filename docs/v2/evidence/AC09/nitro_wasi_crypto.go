// AC09 helper. Build against the pinned OffchainLabs go-ethereum module.
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/ethereum/go-ethereum/crypto"
)

func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}
	b, err := io.ReadAll(io.LimitReader(os.Stdin, 32<<20+1))
	if err != nil || len(b) > 32<<20 {
		os.Exit(2)
	}
	switch os.Args[1] {
	case "hash":
		_, err = os.Stdout.Write(crypto.Keccak256(b))
	case "recover":
		if len(b) != 97 {
			os.Exit(2)
		}
		status := byte(0)
		if b[96] > 3 {
			status = 3
		}
		var pub []byte
		if status == 0 {
			pub, err = crypto.Ecrecover(b[:32], b[32:])
			if err != nil {
				status = 4
				err = nil
			}
		}
		_, err = os.Stdout.Write(append([]byte{status}, pub...))
	default:
		fmt.Fprintln(os.Stderr, "unknown operation")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
