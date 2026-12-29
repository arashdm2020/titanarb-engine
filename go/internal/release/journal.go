package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/gofrs/flock"
)

type journal struct {
	path string
	lock *flock.Flock
}
type journalData struct {
	Version          int
	Policy, Approval common.Hash
	Stopped          bool
	Entries          map[common.Hash]reservation
}
type envelope struct {
	Digest  common.Hash
	Payload json.RawMessage
}

func clonePolicy(p Policy) Policy {
	b, _ := json.Marshal(p)
	var out Policy
	_ = json.Unmarshal(b, &out)
	return out
}

func open(path string, owner ed25519.PublicKey, p Policy, psig []byte, a Approval, asig []byte, build string, v Verifier, create bool) (*Guard, error) {
	ph, ah, err := verify(owner, p, psig, a, asig, build)
	if err != nil {
		return nil, err
	}
	if path == "" || v == nil || p.MaxCanaryPlans > 4096 {
		return nil, errors.New("release journal or verifier unavailable")
	}
	if create {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, err
		}
	}
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLock()
	if err != nil || !ok {
		return nil, errors.New("release journal locked or unavailable")
	}
	fail := func(err error) (*Guard, error) { _ = lock.Unlock(); return nil, err }
	g := &Guard{policy: clonePolicy(p), approval: a, hash: ph, approvalHash: ah, verify: v,
		journal: &journal{path, lock}, entries: make(map[common.Hash]reservation), now: time.Now}
	if create {
		b, err := g.encode()
		if err != nil {
			return fail(err)
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return fail(err)
		}
		_, err = f.Write(b)
		if err == nil {
			err = f.Sync()
		}
		err = errors.Join(err, f.Close())
		if err != nil {
			return fail(err)
		}
		if err = syncDir(filepath.Dir(path)); err != nil {
			return fail(err)
		}
		return g, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return fail(err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > 8<<20 {
		return fail(errors.New("release journal capacity"))
	}
	var env envelope
	var data journalData
	raw, err := io.ReadAll(io.LimitReader(f, (8<<20)+1))
	if err != nil || len(raw) > 8<<20 || json.Unmarshal(raw, &env) != nil || common.Hash(sha256.Sum256(env.Payload)) != env.Digest ||
		json.Unmarshal(env.Payload, &data) != nil || data.Version != 1 || data.Policy != ph || data.Approval != ah ||
		data.Entries == nil || uint64(len(data.Entries)) > p.MaxCanaryPlans {
		return fail(errors.New("release journal identity or integrity mismatch"))
	}
	var submissions uint64
	for id, e := range data.Entries {
		_, w := number(e.Wei)
		_, u := number(e.USD)
		_, dw := time.Parse(time.DateOnly, e.Day)
		if id == (common.Hash{}) || !w || !u || dw != nil || e.CreatedAt.IsZero() || e.CreatedAt.UTC().Format(time.DateOnly) != e.Day || e.Submissions > p.MaxSubmissions-submissions {
			return fail(errors.New("invalid release journal entry"))
		}
		submissions += e.Submissions
		if e.Settled {
			valid := func(s string) bool { _, ok := number(s); return s == "0" || ok }
			_, netOK := signedNumber(e.NetUSD)
			if _, err := time.Parse(time.DateOnly, e.LossDay); err != nil || !valid(e.LossWei) || !valid(e.LossUSD) || !netOK ||
				e.CheckedAt.IsZero() || (e.NoSend && (e.Success || e.Receipt != (common.Hash{}) || e.Block != (common.Hash{}))) ||
				(!e.NoSend && (e.Receipt == (common.Hash{}) || e.Block == (common.Hash{}))) {
				return fail(errors.New("invalid settled budget"))
			}
		}
	}
	g.entries, g.stopped = data.Entries, data.Stopped
	return g, nil
}

func (g *Guard) encode() ([]byte, error) {
	b, err := json.Marshal(journalData{1, g.hash, g.approvalHash, g.stopped, g.entries})
	if err != nil {
		return nil, err
	}
	return json.Marshal(envelope{common.Hash(sha256.Sum256(b)), b})
}
func syncDir(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	d, err := os.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

// persist is called with the guard locked. A failed write permanently closes
// admission for this process, including failures after the rename.
func (g *Guard) persist() error {
	b, err := g.encode()
	if err != nil || len(b) > 8<<20 {
		g.failed = true
		return errors.New("release journal capacity")
	}
	f, err := os.CreateTemp(filepath.Dir(g.journal.path), ".release-*")
	if err != nil {
		g.failed = true
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(b)
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(name, g.journal.path)
	}
	if err == nil {
		err = syncDir(filepath.Dir(g.journal.path))
	}
	if err != nil {
		g.failed = true
	}
	return err
}
func (g *Guard) Close() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil
	}
	g.closed = true
	return g.journal.lock.Unlock()
}
