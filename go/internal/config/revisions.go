package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"sync"
)

type ProviderProfile struct {
	Name              string `json:"name"`
	SecretRef         string `json:"secret_ref"`
	ChainID           int64  `json:"chain_id"`
	Priority          int    `json:"priority"`
	RequestsPerSecond int    `json:"requests_per_second"`
	TimeoutMillis     int    `json:"timeout_millis"`
	Enabled           bool   `json:"enabled"`
}
type RuntimeConfig struct {
	Schema    int               `json:"schema"`
	Chain     ChainProfile      `json:"chain"`
	Providers []ProviderProfile `json:"providers"`
}

func ParseRuntimeConfig(raw []byte) (RuntimeConfig, error) {
	var c RuntimeConfig
	if len(raw) > 1<<20 {
		return c, fmt.Errorf("configuration too large")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&c); err != nil {
		return c, err
	}
	if err := d.Decode(new(any)); err != io.EOF {
		return c, fmt.Errorf("trailing configuration")
	}
	if c.Schema != 1 || c.Chain.Validate(c.Chain.ChainID) != nil || len(c.Providers) == 0 || len(c.Providers) > 64 {
		return c, fmt.Errorf("invalid configuration")
	}
	seen := map[string]bool{}
	for _, p := range c.Providers {
		if p.Name == "" || p.SecretRef == "" || p.ChainID != c.Chain.ChainID || seen[p.Name] || p.RequestsPerSecond < 1 || p.RequestsPerSecond > 10000 || p.TimeoutMillis < 1 || p.TimeoutMillis > 120000 {
			return c, fmt.Errorf("invalid provider profile")
		}
		seen[p.Name] = true
	}
	return c, nil
}

// RevisionStore retains immutable validated documents. Activation here changes
// configuration only; consumers must separately qualify any runtime changes.
type RevisionStore struct {
	mu               sync.Mutex
	active, previous []byte
	audit            [][32]byte
}

func (s *RevisionStore) Activate(raw []byte) error {
	if _, err := ParseRuntimeConfig(raw); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.previous = s.active
	s.active = bytes.Clone(raw)
	s.record()
	return nil
}
func (s *RevisionStore) record() {
	s.audit = append(s.audit, sha256.Sum256(s.active))
	if len(s.audit) > 128 {
		s.audit = append([][32]byte(nil), s.audit[len(s.audit)-128:]...)
	}
}
func (s *RevisionStore) Effective() ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return bytes.Clone(s.active), len(s.active) > 0
}
func (s *RevisionStore) Rollback() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.previous) == 0 {
		return fmt.Errorf("no previous revision")
	}
	s.active, s.previous = s.previous, s.active
	s.record()
	return nil
}
