// Package replay captures and replays bounded historical EVM datasets.
package replay

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
)

const SchemaVersion = 1

var (
	ErrGap          = errors.New("incomplete historical dataset")
	ErrCanonical    = errors.New("canonical block changed or disagrees with anchor")
	ErrInconsistent = errors.New("inconsistent historical response")
	ErrUnsupported  = errors.New("unsupported historical state or receipt format")
	ErrBudget       = errors.New("historical RPC budget exhausted")
	ErrFuture       = errors.New("observation is ahead of simulated chain clock")
)

type Anchor struct {
	Number uint64      `json:"number"`
	Hash   common.Hash `json:"hash"`
}

type BlockRef struct {
	Anchor
	Parent common.Hash `json:"parent_hash"`
	Time   time.Time   `json:"timestamp_utc"`
}

// StateCall is fixed by the capture plan. It has no signer, value, block override,
// or arbitrary method. A named zero-length result can be explicitly supported.
type StateCall struct {
	ID       string          `json:"id"`
	To       common.Address  `json:"to"`
	Data     hexutil.Bytes   `json:"data"`
	Source   string          `json:"source,omitempty"`
	Optional bool            `json:"optional,omitempty"`
	From     *common.Address `json:"from,omitempty"`
}

type Plan struct {
	Schema          int               `json:"schema_version"`
	ChainID         uint64            `json:"chain_id"`
	First           Anchor            `json:"first"`
	Last            Anchor            `json:"last"`
	Provider        string            `json:"provider"`
	Provenance      string            `json:"provenance"`
	ProtocolVersion string            `json:"protocol_version"`
	AdapterVersion  string            `json:"adapter_version"`
	ReceiptFormat   string            `json:"receipt_format"`
	StateCalls      []StateCall       `json:"state_calls,omitempty"`
	FullBlocks      bool              `json:"full_blocks,omitempty"`
	ReadSources     map[string]string `json:"read_sources,omitempty"`
	Economics       *EconomicProfile  `json:"economics,omitempty"`
}

var identifier = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,95}$`)

func (p Plan) validate() error {
	if p.Schema != SchemaVersion || p.ChainID == 0 || p.First.Number == 0 ||
		p.Last.Number < p.First.Number || p.Last.Number == ^uint64(0) ||
		p.First.Hash == (common.Hash{}) || p.Last.Hash == (common.Hash{}) ||
		(p.First.Number == p.Last.Number && p.First.Hash != p.Last.Hash) ||
		!identifier.MatchString(p.Provider) || !identifier.MatchString(p.Provenance) ||
		!identifier.MatchString(p.ProtocolVersion) || !identifier.MatchString(p.AdapterVersion) ||
		(p.ReceiptFormat != EVMReceipts && p.ReceiptFormat != NitroReceipts) {
		return fmt.Errorf("invalid replay plan or anchors")
	}
	seen := make(map[string]bool)
	for _, query := range p.StateCalls {
		if !identifier.MatchString(query.ID) || (query.Source != "" && !identifier.MatchString(query.Source)) ||
			seen[query.ID] || query.To == (common.Address{}) || (query.From != nil && *query.From == (common.Address{})) ||
			len(query.Data) < 4 || len(query.Data) > 65_536 {
			return fmt.Errorf("invalid or duplicate state call")
		}
		seen[query.ID] = true
	}
	for method, source := range p.ReadSources {
		if (method != "eth_getBlockReceipts" && method != "eth_getLogs" && method != "eth_call") || !identifier.MatchString(source) {
			return fmt.Errorf("invalid historical read provenance")
		}
	}
	if p.Economics != nil {
		return p.Economics.validate(p)
	}
	return nil
}

type Gap struct {
	First  uint64 `json:"first"`
	Last   uint64 `json:"last"`
	Reason string `json:"reason"`
}

type Manifest struct {
	Plan            Plan      `json:"plan"`
	PlanSHA256      string    `json:"plan_sha256"`
	DataSHA256      string    `json:"data_sha256"`
	CapturedBlocks  uint64    `json:"captured_blocks"`
	First           *BlockRef `json:"first_captured,omitempty"`
	Last            *BlockRef `json:"last_captured,omitempty"`
	CompleteUTCDays uint64    `json:"complete_utc_days"`
	Gaps            []Gap     `json:"gaps"`
}

type record struct {
	Ref          BlockRef                 `json:"block"`
	ReceiptRoot  common.Hash              `json:"receipts_root"`
	Transactions []common.Hash            `json:"transactions"`
	Receipts     types.Receipts           `json:"receipts"`
	State        map[string]hexutil.Bytes `json:"state,omitempty"`
	MissingState []string                 `json:"missing_optional_state,omitempty"`
	Header       json.RawMessage          `json:"canonical_header,omitempty"`
	Bodies       []json.RawMessage        `json:"transaction_bodies,omitempty"`
	ReceiptL1Gas []*hexutil.Uint64        `json:"receipt_l1_gas,omitempty"`
}

type envelope struct {
	PlanSHA256 string          `json:"plan_sha256"`
	SHA256     string          `json:"sha256"`
	Data       json.RawMessage `json:"data"`
}

type Store struct {
	dir    string
	plan   Plan
	digest string
}

func Create(dir string, plan Plan) (*Store, error) {
	if err := plan.validate(); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		return nil, err
	}
	if err := install(filepath.Join(dir, "plan.json"), raw); err != nil {
		return nil, err
	}
	return Open(dir)
}

func Open(dir string) (*Store, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "plan.json"))
	if err != nil {
		return nil, err
	}
	var plan Plan
	if err := json.Unmarshal(raw, &plan); err != nil {
		return nil, err
	}
	if err := plan.validate(); err != nil {
		return nil, err
	}
	return &Store{dir: dir, plan: plan, digest: checksum(raw)}, nil
}

func checksum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// install publishes a complete file atomically and never replaces an existing
// record. A crash before publication leaves only an ignored temporary file.
func install(path string, data []byte) error {
	temp, err := os.CreateTemp(filepath.Dir(path), ".replay-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(data)
	syncErr := temp.Sync()
	closeErr := temp.Close()
	if err := errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), path); err != nil {
		if saved, readErr := os.ReadFile(path); readErr == nil {
			if bytes.Equal(saved, data) {
				return nil
			}
			return fmt.Errorf("%w: conflicting dataset record", ErrInconsistent)
		}
		return err
	}
	return nil
}

func (s *Store) path(n uint64) string {
	return filepath.Join(s.dir, fmt.Sprintf("block-%020d.json", n))
}

func (s *Store) put(r record) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	wrapped, err := json.Marshal(envelope{s.digest, checksum(raw), raw})
	if err != nil {
		return err
	}
	return install(s.path(r.Ref.Number), wrapped)
}

func (s *Store) read(n uint64, prior *BlockRef) (record, string, error) {
	raw, err := os.ReadFile(s.path(n))
	if err != nil {
		return record{}, "", err
	}
	var wrapped envelope
	if err := json.Unmarshal(raw, &wrapped); err != nil || wrapped.PlanSHA256 != s.digest || checksum(wrapped.Data) != wrapped.SHA256 {
		return record{}, "", fmt.Errorf("%w: dataset checksum at %d", ErrInconsistent, n)
	}
	var r record
	if err := json.Unmarshal(wrapped.Data, &r); err != nil {
		return record{}, "", fmt.Errorf("%w: malformed block %d", ErrInconsistent, n)
	}
	return r, wrapped.SHA256, s.validateRecord(n, prior, r)
}

func (s *Store) validateRecord(n uint64, prior *BlockRef, r record) error {
	if err := s.validateCoverage(n, prior, r); err != nil {
		return err
	}
	if s.plan.FullBlocks {
		if err := r.verifyBodies(s.plan.ReceiptFormat); err != nil {
			return err
		}
	}
	_, err := r.verifiedLogs(s.plan.ReceiptFormat)
	return err
}

func (s *Store) validateCoverage(n uint64, prior *BlockRef, r record) error {
	if r.Ref.Number != n || r.Ref.Hash == (common.Hash{}) || r.Ref.Parent == (common.Hash{}) ||
		r.Ref.Time.Unix() <= 0 || r.Ref.Time.Location() != time.UTC {
		return fmt.Errorf("%w: invalid block header %d", ErrInconsistent, n)
	}
	if (n == s.plan.First.Number && r.Ref.Anchor != s.plan.First) || (n == s.plan.Last.Number && r.Ref.Anchor != s.plan.Last) ||
		(prior != nil && (n != prior.Number+1 || r.Ref.Parent != prior.Hash || r.Ref.Time.Before(prior.Time))) {
		return fmt.Errorf("%w: block %d", ErrCanonical, n)
	}
	if len(r.State)+len(r.MissingState) != len(s.plan.StateCalls) {
		return fmt.Errorf("%w: state coverage at %d", ErrGap, n)
	}
	missing := 0
	for _, query := range s.plan.StateCalls {
		if _, ok := r.State[query.ID]; !ok {
			if query.Optional && missing < len(r.MissingState) && r.MissingState[missing] == query.ID {
				missing++
				continue
			}
			return fmt.Errorf("%w: state call %s at %d", ErrGap, query.ID, n)
		}
	}
	if missing != len(r.MissingState) {
		return fmt.Errorf("%w: optional state coverage at %d", ErrInconsistent, n)
	}
	if s.plan.Economics != nil && s.plan.Economics.ReceiptL1GasField != "" && len(r.ReceiptL1Gas) != len(r.Receipts) {
		return fmt.Errorf("%w: receipt fee field coverage at %d", ErrGap, n)
	}
	return nil
}

func (r record) verifiedLogs(format string) ([]types.Log, error) {
	if len(r.Transactions) != len(r.Receipts) {
		return nil, fmt.Errorf("%w: receipt count at %d", ErrGap, r.Ref.Number)
	}
	var logs []types.Log
	seen := make(map[common.Hash]struct{}, len(r.Transactions))
	for i, receipt := range r.Receipts {
		if receipt == nil || receipt.BlockNumber == nil || !receipt.BlockNumber.IsUint64() ||
			receipt.BlockNumber.Uint64() != r.Ref.Number || receipt.BlockHash != r.Ref.Hash ||
			receipt.TransactionIndex != uint(i) || receipt.TxHash != r.Transactions[i] || receipt.TxHash == (common.Hash{}) {
			return nil, fmt.Errorf("%w: receipt identity at %d/%d", ErrInconsistent, r.Ref.Number, i)
		}
		if _, ok := seen[receipt.TxHash]; ok {
			return nil, fmt.Errorf("%w: duplicate transaction at %d/%d", ErrInconsistent, r.Ref.Number, i)
		}
		seen[receipt.TxHash] = struct{}{}
		if len(r.ReceiptL1Gas) > 0 {
			if len(r.ReceiptL1Gas) != len(r.Receipts) {
				return nil, fmt.Errorf("%w: receipt fee coverage at %d", ErrInconsistent, r.Ref.Number)
			}
			var previous uint64
			if i > 0 {
				previous = r.Receipts[i-1].CumulativeGasUsed
			}
			if receipt.CumulativeGasUsed < previous || receipt.GasUsed != receipt.CumulativeGasUsed-previous ||
				(r.ReceiptL1Gas[i] != nil && uint64(*r.ReceiptL1Gas[i]) > receipt.GasUsed) ||
				(receipt.EffectiveGasPrice != nil && (receipt.EffectiveGasPrice.Sign() < 0 || receipt.EffectiveGasPrice.BitLen() > 256)) {
				return nil, fmt.Errorf("%w: receipt fee evidence at %d/%d", ErrInconsistent, r.Ref.Number, i)
			}
		}
		for _, log := range receipt.Logs {
			if log == nil || log.BlockHash != r.Ref.Hash || log.BlockNumber != r.Ref.Number ||
				log.TxHash != receipt.TxHash || log.TxIndex != uint(i) || log.Index != uint(len(logs)) || log.Removed {
				return nil, fmt.Errorf("%w: receipt log identity at %d/%d", ErrInconsistent, r.Ref.Number, i)
			}
			logs = append(logs, *log)
		}
	}
	root, err := receiptRoot(format, r.Receipts)
	if err != nil {
		return nil, err
	}
	if root != r.ReceiptRoot {
		return nil, fmt.Errorf("%w: receipts root at %d", ErrInconsistent, r.Ref.Number)
	}
	return logs, nil
}

// Manifest verifies the committed prefix. An absent middle block is an error,
// even if later checkpoint files exist.
func (s *Store) Manifest() (Manifest, error) {
	plan := s.plan
	plan.ReadSources = maps.Clone(plan.ReadSources)
	if plan.Economics != nil {
		profile := *plan.Economics
		profile.Assets = slices.Clone(profile.Assets)
		plan.Economics = &profile
	}
	plan.StateCalls = slices.Clone(plan.StateCalls)
	for i := range plan.StateCalls {
		plan.StateCalls[i].Data = slices.Clone(plan.StateCalls[i].Data)
		if from := plan.StateCalls[i].From; from != nil {
			copy := *from
			plan.StateCalls[i].From = &copy
		}
	}
	manifest := Manifest{Plan: plan, PlanSHA256: s.digest, Gaps: []Gap{}}
	hash := sha256.New()
	_, _ = hash.Write([]byte(s.digest))
	for n := s.plan.First.Number; n <= s.plan.Last.Number; n++ {
		r, digest, err := s.read(n, manifest.Last)
		if errors.Is(err, fs.ErrNotExist) {
			manifest.Gaps = append(manifest.Gaps, Gap{n, s.plan.Last.Number, "NOT_CAPTURED"})
			if err := s.checkPrefixInventory(manifest.CapturedBlocks); err != nil {
				return manifest, err
			}
			break
		}
		if err != nil {
			return manifest, err
		}
		_, _ = hash.Write([]byte(digest))
		manifest.CapturedBlocks++
		if manifest.First == nil {
			manifest.First = &r.Ref
		}
		manifest.Last = &r.Ref
	}
	manifest.DataSHA256 = hex.EncodeToString(hash.Sum(nil))
	if manifest.First != nil {
		manifest.CompleteUTCDays = completeDays(manifest.First.Time, manifest.Last.Time)
	}
	return manifest, nil
}

func (s *Store) checkPrefixInventory(prefix uint64) error {
	// Inventory in bounded pages so a multi-day dataset does not materialize
	// a second filename index in memory during recovery.
	dir, err := os.Open(s.dir)
	if err != nil {
		return err
	}
	defer dir.Close()
	var files uint64
	for {
		names, err := dir.Readdirnames(512)
		for _, name := range names {
			if match, _ := filepath.Match("block-*.json", name); match {
				files++
			}
			if files > prefix {
				return fmt.Errorf("%w: missing middle block %d", ErrGap, s.plan.First.Number+prefix)
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func completeDays(first, last time.Time) uint64 {
	const day = 24 * time.Hour
	start := first.UTC().Truncate(day)
	if start.Before(first) {
		start = start.Add(day)
	}
	end := last.UTC().Truncate(day)
	if end.Before(start) {
		return 0
	}
	return uint64(end.Sub(start) / day)
}
