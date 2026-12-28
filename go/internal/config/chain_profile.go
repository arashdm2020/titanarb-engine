package config

import (
	"fmt"

	"github.com/titanarb/titanarb-go/internal/replay"
)

// ChainProfile selects reviewed mechanics. It does not qualify a deployment.
type ChainProfile struct {
	Version       int
	ChainID       int64
	ReceiptFormat string
}

func ResolveChainProfile(chain int64, name string) (ChainProfile, error) {
	if name == "" && chain == ArbitrumOneChainID {
		name = "arbitrum-nitro-v1"
	}
	switch name {
	case "arbitrum-nitro-v1":
		if chain == ArbitrumOneChainID {
			return ChainProfile{1, chain, replay.NitroReceipts}, nil
		}
	case "evm-receipts-v1":
		if chain > 0 {
			return ChainProfile{1, chain, replay.EVMReceipts}, nil
		}
	}
	return ChainProfile{}, fmt.Errorf("unsupported chain profile")
}

func (p ChainProfile) Validate(chain int64) error {
	if p.Version != 1 || p.ChainID != chain || chain <= 0 {
		return fmt.Errorf("invalid chain profile")
	}
	if p.ReceiptFormat != replay.EVMReceipts && !(chain == ArbitrumOneChainID && p.ReceiptFormat == replay.NitroReceipts) {
		return fmt.Errorf("unsupported receipt capability")
	}
	return nil
}
