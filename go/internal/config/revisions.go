package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"sync"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/registry"
)

type ProviderProfile struct {
	QuotaGroup           string `json:"quota_group,omitempty"`
	GroupItemsPerMinute  int    `json:"group_items_per_minute,omitempty"`
	GroupCriticalReserve int    `json:"group_critical_reserve,omitempty"`
	WebSocketRef         string `json:"websocket_ref,omitempty"`
	Name                 string `json:"name"`
	SecretRef            string `json:"secret_ref"`
	ChainID              int64  `json:"chain_id"`
	Priority             int    `json:"priority"`
	RequestsPerSecond    int    `json:"requests_per_second"`
	TimeoutMillis        int    `json:"timeout_millis"`
	Enabled              bool   `json:"enabled"`
}
type RuntimeConfig struct {
	EconomicPolicy       *EconomicPolicy         `json:"economic_policy,omitempty"`
	Funding              *registry.FundingConfig `json:"funding,omitempty"`
	Routing              *registry.RoutingConfig `json:"routing,omitempty"`
	Market               *registry.Market        `json:"market,omitempty"`
	WitnessMaxAgeSeconds int                     `json:"witness_max_age_seconds,omitempty"`
	WitnessRef           string                  `json:"witness_ref"`
	Schema               int                     `json:"schema"`
	Chain                ChainProfile            `json:"chain"`
	Providers            []ProviderProfile       `json:"providers"`
}

// EconomicPolicy can tighten the existing qualified policy. It never supplies
// prices, costs or funding evidence and cannot authorize execution.
type EconomicPolicy struct {
	Version            int    `json:"version"`
	RiskVersion        string `json:"risk_version"`
	MinimumUSDMicros   int64  `json:"minimum_usd_micros"`
	MaxPriceAgeSeconds int    `json:"max_price_age_seconds"`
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
	if c.WitnessRef == "" || c.Schema != 1 || c.Chain.Validate(c.Chain.ChainID) != nil || len(c.Providers) == 0 || len(c.Providers) > 64 {
		return c, fmt.Errorf("invalid configuration")
	}
	if c.WitnessMaxAgeSeconds < 0 || c.WitnessMaxAgeSeconds > 3600 {
		return c, fmt.Errorf("invalid witness freshness bound")
	}
	if p := c.EconomicPolicy; p != nil {
		var risk common.Hash
		if p.Version != 1 || risk.UnmarshalText([]byte(p.RiskVersion)) != nil || risk == (common.Hash{}) ||
			p.MinimumUSDMicros < 1 || p.MinimumUSDMicros > 1000000000000 || p.MaxPriceAgeSeconds < 1 || p.MaxPriceAgeSeconds > 3600 {
			return c, fmt.Errorf("invalid economic policy")
		}
	}
	if c.Market != nil {
		if err := c.Market.Validate(c.Chain.ChainID); err != nil {
			return c, err
		}
	}
	if c.Funding != nil {
		if err := c.Funding.Validate(c.Chain.ChainID, c.Market); err != nil {
			return c, err
		}
	} else if c.Market != nil && c.Market.AavePool == "" {
		return c, fmt.Errorf("funding registry or legacy Aave pool required")
	}
	if c.Routing != nil {
		if err := c.Routing.Validate(c.Chain.ChainID, c.Market); err != nil {
			return c, err
		}
	}
	seen := map[string]bool{}
	for _, p := range c.Providers {
		if p.Name == "" || p.SecretRef == "" || p.ChainID != c.Chain.ChainID || seen[p.Name] || p.RequestsPerSecond < 1 || p.RequestsPerSecond > 10000 || p.TimeoutMillis < 1 || p.TimeoutMillis > 120000 {
			return c, fmt.Errorf("invalid provider profile")
		}
		if p.Priority < 0 || p.GroupItemsPerMinute < 0 || p.GroupCriticalReserve < 0 ||
			p.GroupCriticalReserve > p.GroupItemsPerMinute ||
			(p.QuotaGroup == "" && (p.GroupItemsPerMinute != 0 || p.GroupCriticalReserve != 0)) ||
			(p.QuotaGroup != "" && p.GroupItemsPerMinute == 0) {
			return c, fmt.Errorf("invalid provider quota")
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
