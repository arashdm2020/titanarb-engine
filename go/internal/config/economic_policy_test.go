package config

import (
	"encoding/json"
	"testing"

	"github.com/ethereum/go-ethereum/common"
)

func TestEconomicPolicyValidation(t *testing.T) {
	profile, err := ResolveChainProfile(31337, "evm-receipts-v1")
	if err != nil {
		t.Fatal(err)
	}
	c := RuntimeConfig{Schema: 1, Chain: profile, WitnessRef: "env:WITNESS",
		Providers:      []ProviderProfile{{Name: "fixture", SecretRef: "env:RPC", ChainID: 31337, RequestsPerSecond: 2, TimeoutMillis: 1000, Enabled: true}},
		EconomicPolicy: &EconomicPolicy{Version: 1, RiskVersion: (common.Hash{1}).Hex(), MinimumUSDMicros: 5000000, MaxPriceAgeSeconds: 60}}
	parse := func() error {
		b, err := json.Marshal(c)
		if err != nil {
			return err
		}
		_, err = ParseRuntimeConfig(b)
		return err
	}
	if err = parse(); err != nil {
		t.Fatal(err)
	}
	c.EconomicPolicy.RiskVersion = "0x1"
	if parse() == nil {
		t.Fatal("accepted malformed risk identity")
	}
	c.EconomicPolicy.RiskVersion = (common.Hash{1}).Hex()
	c.EconomicPolicy.MinimumUSDMicros = 0
	if parse() == nil {
		t.Fatal("accepted missing profit floor")
	}
	c.EconomicPolicy.MinimumUSDMicros = 1
	c.EconomicPolicy.MaxPriceAgeSeconds = 3601
	if parse() == nil {
		t.Fatal("accepted stale price policy")
	}
}
