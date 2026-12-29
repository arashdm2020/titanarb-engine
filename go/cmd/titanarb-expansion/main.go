// Command titanarb-expansion reviews local R-14 evidence. It has no network,
// configuration mutation or execution integration.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/titanarb/titanarb-go/internal/expansion"
)

func readJSON(path string, limit int64, dst any) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(b)) > limit {
		return nil, errors.New("local file unreadable or exceeds size limit")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(dst); err != nil {
		return nil, err
	}
	if err = d.Decode(new(any)); err != io.EOF {
		return nil, errors.New("trailing JSON data")
	}
	return b, nil
}

func loadArtifact(dir, id string) (expansion.Artifact, error) {
	var a expansion.Artifact
	decoded, err := hex.DecodeString(id)
	if err != nil || len(decoded) != sha256.Size || hex.EncodeToString(decoded) != id {
		return a, errors.New("invalid artifact digest")
	}
	raw, err := readJSON(filepath.Join(dir, id+".json"), 1<<20, &a)
	if err != nil {
		return a, err
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != id {
		return a, errors.New("artifact digest mismatch")
	}
	return a, nil
}

func run() error {
	input := flag.String("input", "", "local comparison JSON")
	dir := flag.String("artifacts", "", "directory of SHA-256 named JSON evidence files")
	scope := flag.Bool("scope", false, "print comparison scope for evidence binding")
	flag.Parse()
	if *input == "" || flag.NArg() != 0 {
		return errors.New("provide -input and optionally -artifacts or -scope")
	}
	var in expansion.Input
	if _, err := readJSON(*input, 64<<20, &in); err != nil {
		return err
	}
	if *scope {
		fmt.Println(expansion.Scope(in))
		return nil
	}
	var lookup expansion.Lookup
	if *dir != "" {
		lookup = func(id string) (expansion.Artifact, error) {
			return loadArtifact(*dir, id)
		}
	}
	r, err := expansion.Evaluate(in, lookup)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(r)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
