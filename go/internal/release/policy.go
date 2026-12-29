// Package release validates owner-signed release policy and maintains a
// conservative canary budget. It has no signer, RPC client or sender.
package release

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math/big"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

// Policy contains public identities and explicit owner limits. Monetary
// integers use native wei, raw token units or USD micros as named.
type Policy struct {
	Version                                                              int
	Chain                                                                int64
	BuildSHA                                                             string
	Routing, Risk, Gas, Deployment                                       common.Hash
	Executor, Signer                                                     common.Address
	Assets                                                               []common.Address
	Adapters                                                             map[common.Address]common.Hash
	PoolLiquidityBPS                                                     map[common.Address]uint64
	Funding                                                              map[common.Hash]FundingRule
	MaxBorrowRaw                                                         map[common.Address]string
	MaxGas                                                               uint64
	MaxFeeWei, MaxTipWei, TxLossWei, TxLossUSDMicros                     string
	MinNetUSDMicros                                                      string
	MinReturnBPS                                                         uint64
	DailyLossWei, DailyLossUSDMicros, CanaryLossWei, CanaryLossUSDMicros string
	MaxInflight, MaxCanaryPlans, MaxSubmissions                          uint64
	AllowRebroadcast                                                     bool
	MaxBlockLag, Confirmations                                           uint64
	MaxEvidenceAge                                                       time.Duration
	OnCall, RollbackReference                                            string
}

type FundingRule struct {
	Deployment common.Address
	Revision   common.Hash
	Adapter    string
}

// Approval is a separate owner decision bound to the exact signed policy.
type Approval struct {
	PolicyHash common.Hash
	BuildSHA   string
	Start, End time.Time
	DecisionID string
}

func message(domain string, v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return append([]byte("titanarb/"+domain+"/1\n"), b...), nil
}

// PolicyMessage and ApprovalMessage define the canonical signing bytes.
func PolicyMessage(p Policy) ([]byte, error)     { return message("release-policy", p) }
func ApprovalMessage(a Approval) ([]byte, error) { return message("release-approval", a) }
func PolicyHash(p Policy) (common.Hash, error) {
	b, err := PolicyMessage(p)
	if err != nil {
		return common.Hash{}, err
	}
	return common.Hash(sha256.Sum256(b)), nil
}

func validSHA(s string) bool { b, err := hex.DecodeString(s); return err == nil && len(b) == 20 }
func number(s string) (*big.Int, bool) {
	if len(s) == 0 || len(s) > 78 {
		return nil, false
	}
	n, ok := new(big.Int).SetString(s, 10)
	return n, ok && n.Sign() > 0 && n.BitLen() <= 256 && n.String() == s
}
func nonnegative(s string) (*big.Int, bool) {
	if s == "0" {
		return new(big.Int), true
	}
	return number(s)
}
func signedNumber(s string) (*big.Int, bool) {
	if s == "0" {
		return new(big.Int), true
	}
	if len(s) > 79 || s == "" {
		return nil, false
	}
	n, ok := new(big.Int).SetString(s, 10)
	return n, ok && n.Sign() != 0 && n.BitLen() <= 256 && n.String() == s
}
func (p Policy) validate() error {
	if p.Version != 1 || p.Chain <= 0 || !validSHA(p.BuildSHA) || p.Executor == (common.Address{}) || p.Signer == (common.Address{}) ||
		p.Routing == (common.Hash{}) || p.Risk == (common.Hash{}) || p.Gas == (common.Hash{}) || p.Deployment == (common.Hash{}) ||
		p.MaxGas == 0 || p.MaxInflight == 0 || p.MaxInflight > 1024 || p.MaxCanaryPlans == 0 || p.MaxSubmissions == 0 ||
		p.Confirmations == 0 || p.MaxEvidenceAge <= 0 || p.OnCall == "" || len(p.OnCall) > 128 || p.RollbackReference == "" || len(p.RollbackReference) > 128 ||
		len(p.Assets) == 0 || len(p.Assets) > 64 || len(p.Adapters) == 0 || len(p.Adapters) > 64 || len(p.MaxBorrowRaw) == 0 || len(p.MaxBorrowRaw) > 64 ||
		len(p.PoolLiquidityBPS) == 0 || len(p.PoolLiquidityBPS) > 4096 || len(p.Funding) == 0 || len(p.Funding) > 64 || p.MinReturnBPS > 10000 {
		return errors.New("incomplete release policy")
	}
	for _, raw := range []string{p.MaxFeeWei, p.TxLossWei, p.TxLossUSDMicros, p.MinNetUSDMicros, p.DailyLossWei, p.DailyLossUSDMicros, p.CanaryLossWei, p.CanaryLossUSDMicros} {
		if _, ok := number(raw); !ok {
			return errors.New("invalid release limit")
		}
	}
	fee, _ := number(p.MaxFeeWei)
	tip, ok := nonnegative(p.MaxTipWei)
	if !ok || tip.Cmp(fee) > 0 {
		return errors.New("priority cap exceeds fee cap")
	}
	assets := make(map[common.Address]bool)
	for _, a := range p.Assets {
		if a == (common.Address{}) || assets[a] {
			return errors.New("invalid asset allowlist")
		}
		assets[a] = true
	}
	for a, n := range p.MaxBorrowRaw {
		if _, ok := number(n); !ok || !assets[a] {
			return errors.New("invalid funding cap")
		}
	}
	for a, h := range p.Adapters {
		if a == (common.Address{}) || h == (common.Hash{}) {
			return errors.New("invalid adapter identity")
		}
	}
	for a, bps := range p.PoolLiquidityBPS {
		if a == (common.Address{}) || bps == 0 || bps > 10000 {
			return errors.New("invalid pool limit")
		}
	}
	for id, f := range p.Funding {
		if id == (common.Hash{}) || f.Deployment == (common.Address{}) || f.Revision == (common.Hash{}) || f.Adapter == "" || len(f.Adapter) > 64 {
			return errors.New("invalid funding identity")
		}
	}
	return nil
}

func verify(owner ed25519.PublicKey, p Policy, psig []byte, a Approval, asig []byte, build string) (common.Hash, common.Hash, error) {
	if len(owner) != ed25519.PublicKeySize || p.validate() != nil || build != p.BuildSHA || a.BuildSHA != build ||
		a.Start.IsZero() || !a.End.After(a.Start) || a.DecisionID == "" || len(a.DecisionID) > 128 {
		return common.Hash{}, common.Hash{}, errors.New("invalid release authority")
	}
	ph, err := PolicyHash(p)
	if err != nil || ph != a.PolicyHash {
		return common.Hash{}, common.Hash{}, errors.New("approval policy mismatch")
	}
	pm, _ := PolicyMessage(p)
	am, _ := ApprovalMessage(a)
	if !ed25519.Verify(owner, pm, psig) || !ed25519.Verify(owner, am, asig) {
		return common.Hash{}, common.Hash{}, errors.New("invalid owner signature")
	}
	return ph, common.Hash(sha256.Sum256(am)), nil
}
