package replay

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math/big"
	"time"
	"unicode/utf8"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/pricing"
)

// EconomicProfile binds semantic inputs to versioned, hash-pinned plan reads.
// Rate limits on age here describe replay evidence, never runtime policy.
type EconomicProfile struct {
	Assets            []HistoricalAsset `json:"assets"`
	MaxPriceAgeSec    uint64            `json:"max_price_age_sec"`
	Sequencer         string            `json:"sequencer,omitempty"`
	SequencerGraceSec uint64            `json:"sequencer_grace_sec,omitempty"`
	L1BaseFee         string            `json:"l1_base_fee,omitempty"`
	FlashPremium      string            `json:"flash_premium,omitempty"`
	PoolFee           string            `json:"pool_fee,omitempty"`
	ReceiptL1GasField string            `json:"receipt_l1_gas_field,omitempty"`
}

type HistoricalAsset struct {
	Address      common.Address `json:"asset"`
	Decimals     string         `json:"decimals,omitempty"`
	Round        string         `json:"round"`
	FeedDecimals string         `json:"feed_decimals"`
	Description  string         `json:"description"`
	Label        string         `json:"label"`
}

func (e EconomicProfile) validate(plan Plan) error {
	if !plan.FullBlocks || plan.ChainID > 1<<63-1 || len(e.Assets) == 0 || e.MaxPriceAgeSec == 0 || e.MaxPriceAgeSec > 86400*365 ||
		(e.Sequencer == "") != (e.SequencerGraceSec == 0) || e.SequencerGraceSec > 86400*365 ||
		(e.ReceiptL1GasField != "" && (plan.ReceiptFormat != NitroReceipts || e.ReceiptL1GasField != "gasUsedForL1")) {
		return fmt.Errorf("invalid historical economic profile")
	}
	calls := make(map[string]StateCall, len(plan.StateCalls))
	for _, call := range plan.StateCalls {
		calls[call.ID] = call
	}
	lookup := func(id, selector string) (StateCall, bool) {
		call, ok := calls[id]
		return call, ok && call.Source != "" && call.Data.String() == selector
	}
	for _, item := range []struct{ id, abi string }{
		{e.Sequencer, "0xfeaf968c"}, {e.L1BaseFee, "0xf5d6ded7"},
		{e.FlashPremium, "0x074b2e43"}, {e.PoolFee, "0xddca3f43"},
	} {
		if _, ok := lookup(item.id, item.abi); item.id != "" && !ok {
			return fmt.Errorf("invalid economic read %q", item.id)
		}
	}
	seen := make(map[common.Address]bool)
	for _, asset := range e.Assets {
		dec, tokens := lookup(asset.Decimals, "0x313ce567")
		round, rounds := lookup(asset.Round, "0xfeaf968c")
		scale, scales := lookup(asset.FeedDecimals, "0x313ce567")
		description, descriptions := lookup(asset.Description, "0x7284e416")
		if seen[asset.Address] || !rounds || !scales || !descriptions || round.To != scale.To || round.To != description.To || asset.Label == "" ||
			(asset.Address != (common.Address{}) && (!tokens || dec.To != asset.Address)) ||
			(asset.Address == (common.Address{}) && asset.Decimals != "") {
			return fmt.Errorf("invalid asset pricing provenance at %s", asset.Address)
		}
		seen[asset.Address] = true
	}
	return nil
}

type HistoricalObservation struct {
	Value   *big.Int `json:"value,omitempty"`
	Unknown string   `json:"unknown,omitempty"`
}

type HistoricalRate struct {
	Asset     common.Address `json:"asset"`
	Decimals  *uint8         `json:"decimals,omitempty"`
	Rate      *pricing.Rate  `json:"rate,omitempty"`
	UpdatedAt *time.Time     `json:"updated_at,omitempty"`
	Unknown   string         `json:"unknown,omitempty"`
}

type EconomicSnapshot struct {
	Block                BlockRef              `json:"block"`
	USD                  []HistoricalRate      `json:"usd"`
	L2BaseFeeWeiPerGas   HistoricalObservation `json:"l2_base_fee_wei_per_gas"`
	L1EstimatedWeiPerGas HistoricalObservation `json:"l1_estimated_wei_per_gas"`
	FlashPremiumBPS      HistoricalObservation `json:"flash_premium_bps"`
	PoolFeePips          HistoricalObservation `json:"pool_fee_pips"`
}

type ObservedReceiptFee struct {
	Transaction common.Hash `json:"transaction_hash"`
	L2CostWei   *big.Int    `json:"l2_cost_wei,omitempty"`
	L1CostWei   *big.Int    `json:"l1_cost_wei,omitempty"`
	Unknown     string      `json:"unknown,omitempty"`
}

type EconomicEvidence struct {
	Inputs   EconomicSnapshot     `json:"block_end_inputs"`
	Outcomes []ObservedReceiptFee `json:"landed_receipt_outcomes,omitempty"`
}

// WalkEconomicEvidence is an offline report. Receipt outcomes never enter the
// causal reference oracle or stand in for estimates on unexecuted calldata.
func (s *Store) WalkEconomicEvidence(ctx context.Context, emit func(EconomicEvidence) error) error {
	return s.Walk(ctx, func(v View) error {
		in, err := v.EconomicsAt(v.block.Anchor)
		if err != nil {
			return err
		}
		out := EconomicEvidence{Inputs: in}
		for i, receipt := range v.row.Receipts {
			fee := ObservedReceiptFee{Transaction: receipt.TxHash}
			if i >= len(v.row.ReceiptL1Gas) || v.row.ReceiptL1Gas[i] == nil || receipt.EffectiveGasPrice == nil {
				fee.Unknown = "missing_receipt_cost_components"
			} else {
				l1 := uint64(*v.row.ReceiptL1Gas[i])
				fee.L1CostWei = new(big.Int).Mul(new(big.Int).SetUint64(l1), receipt.EffectiveGasPrice)
				fee.L2CostWei = new(big.Int).Mul(new(big.Int).SetUint64(receipt.GasUsed-l1), receipt.EffectiveGasPrice)
			}
			out.Outcomes = append(out.Outcomes, fee)
		}
		return emit(out)
	})
}

// EconomicsAt returns the decision inputs from the current block-end only.
// Unit prices are kept separate from estimates for a particular transaction.
func (v View) EconomicsAt(at Anchor) (EconomicSnapshot, error) {
	if err := v.check(at); err != nil {
		return EconomicSnapshot{}, err
	}
	if v.economics == nil {
		return EconomicSnapshot{}, ErrUnsupported
	}
	e := *v.economics
	out := EconomicSnapshot{Block: v.block, L2BaseFeeWeiPerGas: HistoricalObservation{Unknown: "missing_header_fee"},
		L1EstimatedWeiPerGas: observeWord(v, e.L1BaseFee, nil), FlashPremiumBPS: observeWord(v, e.FlashPremium, big.NewInt(10000)),
		PoolFeePips: observeWord(v, e.PoolFee, big.NewInt(999999))}
	var header types.Header
	if json.Unmarshal(v.row.Header, &header) == nil && header.BaseFee != nil && header.BaseFee.Sign() > 0 {
		out.L2BaseFeeWeiPerGas = HistoricalObservation{Value: header.BaseFee}
	}
	for _, asset := range e.Assets {
		out.USD = append(out.USD, e.rate(v, asset))
	}
	return out, nil
}

func (e EconomicProfile) rate(v View, asset HistoricalAsset) HistoricalRate {
	out := HistoricalRate{Asset: asset.Address}
	out.Unknown = "missing_token_decimals"
	decimals := uint8(18)
	if asset.Address != (common.Address{}) {
		value, ok := stateWord(v, asset.Decimals)
		if !ok || !value.IsUint64() || value.Uint64() > 77 {
			return out
		}
		decimals = uint8(value.Uint64())
	}
	out.Decimals = &decimals
	scale, scaleOK := stateWord(v, asset.FeedDecimals)
	description, _ := v.StateAt(v.block.Anchor, asset.Description)
	if !scaleOK || !scale.IsUint64() || scale.Uint64() > 77 || abiText(description) != asset.Label {
		out.Unknown = "missing_or_invalid_feed_metadata"
		return out
	}
	price, _, at, reason := readRound(v, asset.Round)
	if reason != "" {
		out.Unknown = reason
		return out
	}
	out.UpdatedAt = &at
	if price.Sign() <= 0 {
		out.Unknown = "nonpositive_price"
		return out
	}
	if e.Sequencer != "" {
		status, started, _, reason := readRound(v, e.Sequencer)
		if reason != "" || status.Sign() != 0 || v.Now().Sub(started) <= time.Duration(e.SequencerGraceSec)*time.Second {
			out.Unknown = "sequencer_unqualified"
			return out
		}
	}
	unit := new(big.Int).Exp(big.NewInt(10), scale, nil)
	rate := &pricing.Rate{Asset: pricing.Asset{ChainID: int64(v.chainID), Address: asset.Address, Decimals: decimals},
		USDBound: new(big.Rat).SetFrac(price, unit), UpdatedAt: at}
	if !rate.Valid(v.Now(), time.Duration(e.MaxPriceAgeSec)*time.Second) {
		out.Unknown = "stale_price"
		return out
	}
	out.Rate, out.Unknown = rate, ""
	return out
}

func readRound(v View, id string) (answer *big.Int, started, updated time.Time, reason string) {
	data, err := v.StateAt(v.block.Anchor, id)
	if err != nil {
		return nil, started, updated, "missing_round"
	}
	if len(data) != 160 {
		return nil, started, updated, "invalid_round"
	}
	round := new(big.Int).SetBytes(data[:32])
	answer = new(big.Int).SetBytes(data[32:64])
	if data[32]&0x80 != 0 { // ABI int256
		answer.Sub(answer, new(big.Int).Lsh(big.NewInt(1), 256))
	}
	start := new(big.Int).SetBytes(data[64:96])
	update := new(big.Int).SetBytes(data[96:128])
	answered := new(big.Int).SetBytes(data[128:])
	if round.Sign() <= 0 || round.BitLen() > 80 || answered.BitLen() > 80 || answered.Cmp(round) < 0 ||
		!start.IsInt64() || !update.IsInt64() || start.Sign() <= 0 || update.Cmp(start) < 0 {
		return nil, started, updated, "invalid_round"
	}
	if update.Int64() > v.Now().Unix() {
		return nil, started, updated, "future_round"
	}
	return answer, time.Unix(start.Int64(), 0).UTC(), time.Unix(update.Int64(), 0).UTC(), ""
}

func stateWord(v View, id string) (*big.Int, bool) {
	data, err := v.StateAt(v.block.Anchor, id)
	if err != nil || len(data) != 32 {
		return nil, false
	}
	return new(big.Int).SetBytes(data), true
}

func observeWord(v View, id string, limit *big.Int) HistoricalObservation {
	value, ok := stateWord(v, id)
	if !ok {
		return HistoricalObservation{Unknown: "missing_or_invalid_state"}
	}
	if (limit != nil && value.Cmp(limit) > 0) || (limit == nil && value.Sign() <= 0) {
		return HistoricalObservation{Unknown: "invalid_value"}
	}
	return HistoricalObservation{Value: value}
}

func abiText(data []byte) string {
	if len(data) < 64 || new(big.Int).SetBytes(data[:32]).Cmp(big.NewInt(32)) != 0 || new(big.Int).SetBytes(data[32:56]).Sign() != 0 {
		return ""
	}
	size := binary.BigEndian.Uint64(data[56:64])
	if size > 256 || uint64(len(data)) != 64+((size+31)/32)*32 || !utf8.Valid(data[64:64+size]) {
		return ""
	}
	for _, b := range data[64+size:] {
		if b != 0 {
			return ""
		}
	}
	return string(data[64 : 64+size])
}
