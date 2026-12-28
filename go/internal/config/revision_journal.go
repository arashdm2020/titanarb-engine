package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"github.com/gofrs/flock"
)

// RevisionJournal stores reference-only configuration documents. The caller
// validates documents for its schema and must never pass resolved secrets.
type RevisionJournal struct {
	mu    sync.Mutex
	path  string
	state JournalState
}

type RevisionEvent struct {
	Digest string
	At     time.Time
}

type JournalState struct {
	Version          int
	Active, Previous []byte
	Audit            []RevisionEvent
}

type journalEnvelope struct {
	Checksum [32]byte
	Payload  json.RawMessage
}

func revisionEvent(raw []byte) RevisionEvent {
	sum := sha256.Sum256(raw)
	return RevisionEvent{hex.EncodeToString(sum[:]), time.Now().UTC()}
}

func readRevisionJournal(path string) (JournalState, error) {
	var s JournalState
	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, (4<<20)+1))
	if err != nil || len(raw) > 4<<20 {
		return s, errors.New("invalid revision journal size")
	}
	var env journalEnvelope
	if json.Unmarshal(raw, &env) != nil || sha256.Sum256(env.Payload) != env.Checksum ||
		json.Unmarshal(env.Payload, &s) != nil || s.Version != 1 || !json.Valid(s.Active) ||
		(len(s.Previous) != 0 && !json.Valid(s.Previous)) || len(s.Audit) > 128 {
		return JournalState{}, errors.New("invalid revision journal")
	}
	return s, nil
}

// OpenRevisionJournal uses the bootstrap document only when no journal exists.
// Corruption is an error and never silently falls back to bootstrap.
func OpenRevisionJournal(path string, bootstrap []byte) (*RevisionJournal, error) {
	if path == "" || !json.Valid(bootstrap) || len(bootstrap) > 1<<20 {
		return nil, errors.New("invalid revision bootstrap")
	}
	s, err := readRevisionJournal(path)
	if errors.Is(err, os.ErrNotExist) {
		s = JournalState{Version: 1, Active: bytes.Clone(bootstrap), Audit: []RevisionEvent{revisionEvent(bootstrap)}}
	} else if err != nil {
		return nil, err
	}
	return &RevisionJournal{path: path, state: s}, nil
}

// EnsurePersisted records the initial revision only after the caller has
// validated its runtime dependencies. A competing initializer must agree.
func (j *RevisionJournal) EnsurePersisted() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(j.path), 0700); err != nil {
		return err
	}
	lock := flock.New(j.path + ".lock")
	ok, err := lock.TryLock()
	if err != nil || !ok {
		return errors.New("revision journal locked")
	}
	defer lock.Unlock()
	s, err := readRevisionJournal(j.path)
	if errors.Is(err, os.ErrNotExist) {
		if len(j.state.Previous) != 0 {
			return errors.New("revision journal missing")
		}
		return writeRevisionJournal(j.path, j.state)
	}
	if err != nil {
		return err
	}
	if !bytes.Equal(s.Active, j.state.Active) || !bytes.Equal(s.Previous, j.state.Previous) {
		return errors.New("revision journal changed")
	}
	return nil
}

func (j *RevisionJournal) State() JournalState {
	j.mu.Lock()
	defer j.mu.Unlock()
	s := j.state
	s.Active, s.Previous = bytes.Clone(s.Active), bytes.Clone(s.Previous)
	s.Audit = append([]RevisionEvent(nil), s.Audit...)
	return s
}

// Commit atomically replaces the active/previous pair. The lock and comparison
// reject another process's intervening update. Call only after validation.
func (j *RevisionJournal) Commit(next []byte) error {
	if !json.Valid(next) || len(next) > 1<<20 {
		return errors.New("invalid revision")
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	dir := filepath.Dir(j.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	lock := flock.New(j.path + ".lock")
	ok, err := lock.TryLock()
	if err != nil || !ok {
		return errors.New("revision journal locked")
	}
	defer lock.Unlock()
	onDisk, err := readRevisionJournal(j.path)
	if err == nil && (!bytes.Equal(onDisk.Active, j.state.Active) || !bytes.Equal(onDisk.Previous, j.state.Previous)) {
		return errors.New("revision journal changed")
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if errors.Is(err, os.ErrNotExist) && len(j.state.Previous) != 0 {
		return errors.New("revision journal missing")
	}
	s := JournalState{Version: 1, Active: bytes.Clone(next), Previous: bytes.Clone(j.state.Active),
		Audit: append(append([]RevisionEvent(nil), j.state.Audit...), revisionEvent(next))}
	if len(s.Audit) > 128 {
		s.Audit = s.Audit[len(s.Audit)-128:]
	}
	if err := writeRevisionJournal(j.path, s); err != nil {
		return err
	}
	j.state = s
	return nil
}

// writeRevisionJournal is called with the journal's process lock held.
func writeRevisionJournal(path string, s JournalState) error {
	dir := filepath.Dir(path)
	payload, err := json.Marshal(s)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(journalEnvelope{sha256.Sum256(payload), payload})
	if err != nil || len(raw) > 4<<20 {
		return errors.New("revision journal capacity")
	}
	f, err := os.CreateTemp(dir, ".revision-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	_, err = f.Write(raw)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	// A failed directory sync leaves durability uncertain. Do not activate.
	if runtime.GOOS != "windows" {
		d, e := os.Open(dir)
		if e != nil {
			return e
		}
		if e = errors.Join(d.Sync(), d.Close()); e != nil {
			return e
		}
	}
	return nil
}
