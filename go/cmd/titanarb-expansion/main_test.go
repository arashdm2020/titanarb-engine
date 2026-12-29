package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestLocalArtifactIdentity(t *testing.T) {
	dir := t.TempDir()
	data := []byte(`{"Kind":"rollback","Scope":"example","Result":"pass","Reference":"local"}`)
	sum := sha256.Sum256(data)
	id := hex.EncodeToString(sum[:])
	path := filepath.Join(dir, id+".json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	a, err := loadArtifact(dir, id)
	if err != nil || a.Kind != "rollback" {
		t.Fatal(a, err)
	}
	if err = os.WriteFile(path, append(data, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = loadArtifact(dir, id); err == nil {
		t.Fatal("modified artifact accepted")
	}
	if _, err = loadArtifact(dir, "../outside"); err == nil {
		t.Fatal("invalid digest accepted")
	}
}

func TestRejectTrailingJSONAndOversize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.json")
	if err := os.WriteFile(path, []byte(`{}{}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readJSON(path, 100, new(map[string]string)); err == nil {
		t.Fatal("trailing data accepted")
	}
	if _, err := readJSON(path, 2, new(map[string]string)); err == nil {
		t.Fatal("oversize accepted")
	}
}
