package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"

	"github.com/titanarb/titanarb-go/internal/config"
)

// Stop latches are separate from mutable policy revisions. A failed stop
// write leaves the in-memory stop engaged; a failed resume never releases it.
type stopLatches struct {
	Global bool
	Chains map[string]bool
}

func openStopLatches(path string) (*config.RevisionJournal, stopLatches, error) {
	var s stopLatches
	j, err := config.OpenRevisionJournal(path, []byte(`{"Global":false,"Chains":{}}`))
	if err != nil {
		return nil, s, err
	}
	d := json.NewDecoder(bytes.NewReader(j.State().Active))
	d.DisallowUnknownFields()
	if d.Decode(&s) != nil || s.Chains == nil || len(s.Chains) > 1024 {
		return nil, s, errors.New("invalid stop journal")
	}
	for k := range s.Chains {
		id, err := strconv.ParseInt(k, 10, 64)
		if err != nil || id <= 0 || strconv.FormatInt(id, 10) != k {
			return nil, s, errors.New("invalid stop scope")
		}
	}
	if err = j.EnsurePersisted(); err != nil {
		return nil, s, err
	}
	return j, s, nil
}

// changeStop serializes control operations with worker activation. Stops take
// effect before disk IO. Resumes take effect only after a durable write.
func (c *chainControls) changeStop(chain int64, stop bool, action func() error) error {
	c.stopMu.Lock()
	defer c.stopMu.Unlock()
	next := stopLatches{Global: c.latches.Global, Chains: make(map[string]bool, len(c.latches.Chains))}
	for k, v := range c.latches.Chains {
		next.Chains[k] = v
	}
	if chain == 0 {
		next.Global = stop
	} else if stop {
		next.Chains[strconv.FormatInt(chain, 10)] = true
	} else {
		delete(next.Chains, strconv.FormatInt(chain, 10))
	}
	if stop {
		if err := action(); err != nil {
			return err
		}
		c.latches = next
	}
	raw, err := json.Marshal(next)
	if err != nil || c.stopJournal == nil {
		return errors.New("stop journal unavailable")
	}
	if err = c.stopJournal.Commit(raw); err != nil {
		return err
	}
	if !stop {
		c.latches = next
		return action()
	}
	return nil
}

func (c *chainControls) startHeld(s *supervisor, id int64) (<-chan bool, error) {
	c.stopMu.Lock()
	defer c.stopMu.Unlock()
	return s.start(id, c.latches.Chains[strconv.FormatInt(id, 10)])
}
