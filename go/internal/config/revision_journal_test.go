package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestRevisionJournalRestartRollbackAndConflict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	initial := []byte("{ \"value\": 1 }")
	a, err := OpenRevisionJournal(path, initial)
	if err != nil {
		t.Fatal(err)
	}
	if err = a.EnsurePersisted(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenRevisionJournal(path, []byte("{\"value\":99}"))
	if err != nil || !bytes.Equal(reopened.State().Active, initial) {
		t.Fatal("bootstrap activation did not survive restart", err)
	}
	stale, err := OpenRevisionJournal(path, initial)
	if err != nil {
		t.Fatal(err)
	}
	next := []byte("{\"value\":2}")
	if err = a.Commit(next); err != nil {
		t.Fatal(err)
	}
	if stale.Commit([]byte("{\"value\":3}")) == nil {
		t.Fatal("stale writer accepted")
	}
	b, err := OpenRevisionJournal(path, initial)
	if err != nil {
		t.Fatal(err)
	}
	s := b.State()
	if !bytes.Equal(s.Active, next) || !bytes.Equal(s.Previous, initial) || len(s.Audit) != 2 {
		t.Fatal("restart lost revisions")
	}
	if err = b.Commit(s.Previous); err != nil {
		t.Fatal(err)
	}
	c, err := OpenRevisionJournal(path, initial)
	if err != nil {
		t.Fatal(err)
	}
	if s = c.State(); !bytes.Equal(s.Active, initial) || !bytes.Equal(s.Previous, next) || len(s.Audit) != 3 {
		t.Fatal("rollback lost revisions")
	}
	if err = os.WriteFile(path, []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = OpenRevisionJournal(path, initial); err == nil {
		t.Fatal("corrupt journal accepted")
	}
}
