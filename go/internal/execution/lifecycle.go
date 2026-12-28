package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/gofrs/flock"
	"github.com/titanarb/titanarb-go/internal/decisiontrace"
	"github.com/titanarb/titanarb-go/internal/funding"
)

// PlanSpec is copied on construction. All amounts are raw integer units;
// loss and gas limits use native wei. No field grants signing authority.
type PlanSpec struct {
	FundingProvider, FundingRevision, RoutingPolicy                                                       common.Hash    `json:",omitzero"`
	FundingDeployment                                                                                     common.Address `json:",omitzero"`
	FundingAdapter                                                                                        string         `json:",omitempty"`
	Repayment                                                                                             *big.Int       `json:",omitempty"`
	Chain                                                                                                 int64
	Signer, Destination, Funding, Aave                                                                    common.Address
	Candidate, Route, Block, Deployment, EconomicFrame, RiskVersion, GasVersion, FundingProof, QuoteProof common.Hash
	BlockNumber, Generation                                                                               uint64
	Created, Expires                                                                                      time.Time
	Trace                                                                                                 string
	Request                                                                                               Request
	Gas                                                                                                   uint64
	FeeCap, TipCap, MaxLoss, Expected, Conservative, Required                                             *big.Int
}

type Plan struct {
	spec     PlanSpec
	id       common.Hash
	calldata []byte
}

func NewPlan(s PlanSpec) (*Plan, error) {
	if err := validateFundingBinding(s); err != nil {
		return nil, err
	}
	if s.Chain <= 0 || s.Signer == (common.Address{}) || s.Destination == (common.Address{}) ||
		s.Funding == (common.Address{}) || s.Aave == (common.Address{}) || s.Request.Asset != s.Funding ||
		s.BlockNumber == 0 || s.Generation == 0 || s.Gas == 0 || s.Created.IsZero() ||
		!s.Expires.After(s.Created) || len(s.Trace) == 0 || len(s.Trace) > 256 {
		return nil, errors.New("invalid execution identity")
	}
	for _, h := range []common.Hash{s.Candidate, s.Route, s.Block, s.Deployment, s.EconomicFrame, s.RiskVersion, s.GasVersion, s.FundingProof, s.QuoteProof} {
		if h == (common.Hash{}) {
			return nil, errors.New("missing execution evidence")
		}
	}
	for _, n := range []*big.Int{s.FeeCap, s.TipCap, s.MaxLoss, s.Expected, s.Conservative, s.Required} {
		if n == nil || n.Sign() < 0 || n.BitLen() > 256 {
			return nil, errors.New("invalid execution amount")
		}
	}
	if s.FeeCap.Sign() == 0 || s.TipCap.Cmp(s.FeeCap) > 0 || s.MaxLoss.Cmp(new(big.Int).Mul(new(big.Int).SetUint64(s.Gas), s.FeeCap)) < 0 ||
		s.Required.Sign() == 0 || s.Conservative.Cmp(s.Required) < 0 || s.Request.MinProfit == nil ||
		s.Request.MinProfit.Cmp(s.Required) < 0 || s.Request.Deadline == nil || !s.Request.Deadline.IsInt64() ||
		s.Request.Deadline.Int64() > s.Expires.Unix() {
		return nil, errors.New("invalid execution economics or deadline")
	}
	for _, n := range []*big.Int{s.Request.Amount, s.Request.MinProfit} {
		if n == nil || n.Sign() <= 0 || n.BitLen() > 256 {
			return nil, errors.New("invalid execution request amount")
		}
	}
	for _, step := range s.Request.Steps {
		if step.TokenIn == step.TokenOut || step.AmountOutMinimum == nil ||
			step.AmountOutMinimum.Sign() <= 0 || step.AmountOutMinimum.BitLen() > 256 || len(step.Data) > 4096 {
			return nil, errors.New("invalid execution step")
		}
	}
	data, err := s.Request.Calldata()
	if err != nil {
		return nil, err
	}
	// JSON round-trip owns all big integers, slices and nested request data.
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	var owned PlanSpec
	if err = json.Unmarshal(raw, &owned); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	return &Plan{spec: owned, id: common.BytesToHash(sum[:]), calldata: append([]byte(nil), data...)}, nil
}

func (p *Plan) ID() common.Hash { return p.id }
func (p *Plan) Spec() PlanSpec {
	raw, _ := json.Marshal(p.spec)
	var out PlanSpec
	_ = json.Unmarshal(raw, &out)
	return out
}
func (p *Plan) unsigned(nonce uint64) *types.Transaction {
	to := p.spec.Destination
	return types.NewTx(&types.DynamicFeeTx{ChainID: big.NewInt(p.spec.Chain), Nonce: nonce, To: &to,
		Value: new(big.Int), Gas: p.spec.Gas, GasFeeCap: p.spec.FeeCap, GasTipCap: p.spec.TipCap, Data: p.calldata})
}

// Authority must revalidate canonical state, policy, funding, deployment,
// calibration, emergency state and signer eligibility at every stage.
type PlanAuthority interface {
	Validate(context.Context, PlanSpec, string) error
}
type ExactSimulator interface {
	Simulate(context.Context, PlanSpec, *types.Transaction) error
}
type PlanSigner interface {
	Sign(context.Context, *types.Transaction) (*types.Transaction, error)
}
type Submitter interface {
	PendingNonce(context.Context, int64, common.Address) (uint64, error)
	Submit(context.Context, []byte) (common.Hash, error)
}

type RiskLimits struct {
	Version                  common.Hash
	MaxBorrow                map[common.Address]*big.Int
	MaxGas, MaxLoss          *big.Int
	MaxInflight, MaxFailures int
	// Zero disables rebroadcast. Only the identical signed bytes may be retried.
	MaxRebroadcasts int
}
type IntentState string

const (
	Prepared          IntentState = "PREPARED"
	Simulated         IntentState = "SIMULATED"
	Authorized        IntentState = "AUTHORIZED"
	Signed            IntentState = "SIGNED"
	SubmissionPending IntentState = "SUBMISSION_PENDING"
	SubmissionUnknown IntentState = "SUBMISSION_UNKNOWN"
	Submitted         IntentState = "SUBMITTED"
	IncludedSuccess   IntentState = "INCLUDED_SUCCESS"
	IncludedRevert    IntentState = "INCLUDED_REVERT"
	Reorged           IntentState = "REORGED"
	Reconciled        IntentState = "RECONCILED"
)

type Intent struct {
	ID, Candidate, Hash, Block common.Hash
	Spec                       PlanSpec
	Nonce                      uint64
	State                      IntentState
	// Raw contains a signed transaction. Never log or export it.
	Raw                        string
	Reserved, Loss             string
	ReceiptBlock               common.Hash
	ReceiptNumber              uint64
	NoSend                     bool
	SubmissionAttempts         int
	NativeCost, RealizedProfit string
	ReceiptSuccess             bool
	Updated                    time.Time
}
type lifecycleData struct {
	Version        int
	Chain          int64
	Signer, Limits common.Hash
	Stopped        bool
	StopReason     string
	Failures       int
	Intents        map[common.Hash]Intent
}
type lifecycleEnvelope struct {
	Checksum [32]byte
	Payload  json.RawMessage
}

// Lifecycle owns a single chain/signer journal and an exclusive OS lock.
// The directory must be dedicated to this process and protected by host ACLs.
type Lifecycle struct {
	mu      sync.Mutex
	path    string
	lock    *flock.Flock
	limits  RiskLimits
	data    lifecycleData
	closed  bool
	closing bool
	failed  bool
	active  sync.WaitGroup
	stopped atomic.Bool
}

func OpenLifecycle(path string, chain int64, signer common.Address, limits RiskLimits) (*Lifecycle, error) {
	if path == "" || chain <= 0 || signer == (common.Address{}) || limits.Version == (common.Hash{}) ||
		limits.MaxGas == nil || limits.MaxGas.Sign() <= 0 || limits.MaxLoss == nil || limits.MaxLoss.Sign() <= 0 ||
		limits.MaxInflight < 1 || limits.MaxInflight > 1024 || limits.MaxFailures < 1 ||
		limits.MaxRebroadcasts < 0 || limits.MaxRebroadcasts > 3 || len(limits.MaxBorrow) == 0 {
		return nil, errors.New("invalid lifecycle limits")
	}
	for a, n := range limits.MaxBorrow {
		if a == (common.Address{}) || n == nil || n.Sign() <= 0 || n.BitLen() > 256 {
			return nil, errors.New("invalid borrow limit")
		}
	}
	raw, _ := json.Marshal(limits)
	var owned RiskLimits
	_ = json.Unmarshal(raw, &owned)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLock()
	if err != nil || !ok {
		return nil, errors.New("execution journal already locked or unavailable")
	}
	sum := sha256.Sum256(raw)
	l := &Lifecycle{path: path, lock: lock, limits: owned, data: lifecycleData{Version: 1, Chain: chain,
		Signer: common.BytesToHash(signer.Bytes()), Limits: common.BytesToHash(sum[:]), Intents: make(map[common.Hash]Intent)}}
	file, err := os.ReadFile(path)
	if err == nil {
		if len(file) > 32<<20 {
			_ = lock.Unlock()
			return nil, errors.New("execution journal exceeds limit")
		}
		var env lifecycleEnvelope
		var loaded lifecycleData
		if json.Unmarshal(file, &env) != nil || sha256.Sum256(env.Payload) != env.Checksum ||
			json.Unmarshal(env.Payload, &loaded) != nil || loaded.Version != 1 || loaded.Chain != chain ||
			loaded.Signer != l.data.Signer || loaded.Limits != l.data.Limits || loaded.Intents == nil || len(loaded.Intents) > 4096 {
			_ = lock.Unlock()
			return nil, errors.New("execution journal integrity or policy mismatch")
		}
		l.data = loaded
		// These states precede signing and cannot have reached Submit. Recover
		// their reservations only while holding the exclusive journal lock.
		recovered := false
		for id, intent := range l.data.Intents {
			plan, planErr := NewPlan(intent.Spec)
			if planErr != nil || plan.ID() != id || intent.ID != id || intent.Candidate != intent.Spec.Candidate ||
				intent.Block != intent.Spec.Block || intent.Spec.Chain != chain || intent.Spec.Signer != signer {
				_ = lock.Unlock()
				return nil, errors.New("invalid persisted intent identity")
			}
			switch intent.State {
			case Prepared, Simulated, Authorized:
				if intent.Hash != (common.Hash{}) || intent.Raw != "" {
					_ = lock.Unlock()
					return nil, errors.New("unexpected signed artifact before signing")
				}
				intent.State, intent.NoSend, intent.Reserved, intent.Loss = Reconciled, true, "0", "0"
				intent.Updated = time.Now().UTC()
				l.data.Intents[id] = intent
				recovered = true
			case SubmissionPending:
				// A crash can occur after transmission and before the response.
				intent.State = SubmissionUnknown
				l.data.Intents[id] = intent
				recovered = true
			case Signed, SubmissionUnknown, Submitted, IncludedSuccess, IncludedRevert, Reorged, Reconciled:
			default:
				_ = lock.Unlock()
				return nil, errors.New("unknown persisted intent state")
			}
		}
		if recovered {
			if err := l.save(l.data); err != nil {
				_ = lock.Unlock()
				return nil, err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		_ = lock.Unlock()
		return nil, err
	}
	l.stopped.Store(l.data.Stopped)
	return l, nil
}

func (l *Lifecycle) save(next lifecycleData) error {
	if l.closed || l.failed {
		return errors.New("execution journal closed or durability uncertain")
	}
	payload, err := json.Marshal(next)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(lifecycleEnvelope{sha256.Sum256(payload), payload})
	if err != nil || len(raw) > 32<<20 {
		return errors.New("execution journal capacity")
	}
	f, err := os.CreateTemp(filepath.Dir(l.path), ".intent-*")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(raw)
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err = os.Rename(name, l.path); err != nil {
		return err
	}
	// Windows does not support syncing directory handles through os.File.
	// On Unix, persist the rename as well as the file contents.
	if runtime.GOOS != "windows" {
		dir, e := os.Open(filepath.Dir(l.path))
		if e != nil {
			l.stopped.Store(true)
			l.failed = true
			return e
		}
		e = errors.Join(dir.Sync(), dir.Close())
		if e != nil {
			l.stopped.Store(true)
			l.failed = true
			return e
		}
	}
	l.data = next
	return nil
}
func (l *Lifecycle) copyData() lifecycleData {
	next := l.data
	next.Intents = make(map[common.Hash]Intent, len(l.data.Intents))
	for k, v := range l.data.Intents {
		next.Intents[k] = v
	}
	return next
}
func (l *Lifecycle) Close() error {
	l.mu.Lock()
	if l.closed {
		l.mu.Unlock()
		return nil
	}
	l.closing = true
	l.stopped.Store(true)
	l.mu.Unlock()
	l.active.Wait()
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	l.closed = true
	return l.lock.Unlock()
}

// Stop takes effect immediately even if persistence fails. Resume is a
// separate explicit operator action and never clears outstanding reservations.
func (l *Lifecycle) Stop(reason string) error {
	l.stopped.Store(true)
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.copyData()
	n.Stopped = true
	if len(reason) > 256 {
		reason = reason[:256]
	}
	n.StopReason = reason
	return l.save(n)
}
func (l *Lifecycle) Resume(operator string) error {
	if operator == "" || len(operator) > 128 {
		return errors.New("operator identity required")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.copyData()
	n.Stopped = false
	n.StopReason = "resumed by " + operator
	n.Failures = 0
	if err := l.save(n); err != nil {
		return err
	}
	l.stopped.Store(false)
	return nil
}
func (l *Lifecycle) Intent(id common.Hash) (Intent, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	i, ok := l.data.Intents[id]
	i.Raw = "" // signed bytes never leave the journal
	if ok {
		raw, _ := json.Marshal(i.Spec)
		var owned PlanSpec
		_ = json.Unmarshal(raw, &owned)
		i.Spec = owned
	}
	return i, ok
}
func (l *Lifecycle) reserve(p *Plan, pending uint64) (Intent, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped.Load() || l.data.Stopped || l.data.Failures >= l.limits.MaxFailures ||
		p.spec.Chain != l.data.Chain || common.BytesToHash(p.spec.Signer.Bytes()) != l.data.Signer ||
		p.spec.RiskVersion != l.limits.Version {
		return Intent{}, errors.New("execution stopped or policy mismatch")
	}
	if cap := l.limits.MaxBorrow[p.spec.Funding]; cap == nil || p.spec.Request.Amount.Cmp(cap) > 0 ||
		p.spec.MaxLoss.Cmp(l.limits.MaxGas) > 0 {
		return Intent{}, errors.New("execution risk cap")
	}
	if _, ok := l.data.Intents[p.id]; ok {
		return Intent{}, errors.New("duplicate execution intent")
	}
	if len(l.data.Intents) >= 4096 {
		return Intent{}, errors.New("execution journal capacity")
	}
	loss := new(big.Int).Set(p.spec.MaxLoss)
	active := 0
	nonce := pending
	occupied := make(map[uint64]bool)
	for _, i := range l.data.Intents {
		if i.Candidate == p.spec.Candidate && (i.Block == p.spec.Block || i.State != Reconciled) {
			return Intent{}, errors.New("candidate already attempted")
		}
		if !i.NoSend {
			if i.Nonce == math.MaxUint64 {
				return Intent{}, errors.New("nonce overflow")
			}
			occupied[i.Nonce] = true
		}
		if i.State != Reconciled {
			active++
			v, ok := new(big.Int).SetString(i.Reserved, 10)
			if !ok {
				return Intent{}, errors.New("invalid reservation")
			}
			loss.Add(loss, v)
		} else if i.Loss != "" {
			v, ok := new(big.Int).SetString(i.Loss, 10)
			if !ok {
				return Intent{}, errors.New("invalid loss")
			}
			loss.Add(loss, v)
		}
	}
	for occupied[nonce] && nonce != math.MaxUint64 {
		nonce++
	}
	if active >= l.limits.MaxInflight || loss.Cmp(l.limits.MaxLoss) > 0 || nonce == math.MaxUint64 {
		return Intent{}, errors.New("execution exposure or nonce limit")
	}
	i := Intent{ID: p.id, Candidate: p.spec.Candidate, Block: p.spec.Block, Spec: p.Spec(), Nonce: nonce, State: Prepared, Reserved: p.spec.MaxLoss.String(), Updated: time.Now().UTC()}
	n := l.copyData()
	n.Intents[i.ID] = i
	err := l.save(n)
	i.Spec = PlanSpec{}
	return i, err
}
func (l *Lifecycle) transition(id common.Hash, from, to IntentState, hash common.Hash, raw string, noSend bool) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.copyData()
	i, ok := n.Intents[id]
	if !ok || i.State != from {
		return errors.New("invalid execution transition")
	}
	i.State, i.Updated, i.NoSend = to, time.Now().UTC(), noSend
	if from == Signed && to == SubmissionPending {
		i.SubmissionAttempts = 1
	}
	if hash != (common.Hash{}) {
		i.Hash = hash
	}
	if raw != "" {
		i.Raw = raw
	}
	if noSend {
		i.Loss = "0"
		i.Reserved = "0"
		i.State = Reconciled
	}
	n.Intents[id] = i
	return l.save(n)
}
func (l *Lifecycle) check(ctx context.Context, p *Plan, a PlanAuthority, stage string) error {
	defer decisiontrace.Start(ctx, "execution_"+stage, "v2")()
	if err := ctx.Err(); err != nil {
		return err
	}
	if l.stopped.Load() || !time.Now().Before(p.spec.Expires) {
		return errors.New("execution stopped or expired")
	}
	if err := a.Validate(ctx, p.Spec(), stage); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if l.stopped.Load() || !time.Now().Before(p.spec.Expires) {
		return errors.New("execution stopped or expired")
	}
	return nil
}

// Execute is an explicitly injected authority boundary. The daemon does not
// install a signer or submitter. Callers must provide independently qualified
// policy, exact simulation and signer implementations.
func (l *Lifecycle) Execute(ctx context.Context, p *Plan, a PlanAuthority, sim ExactSimulator, signer PlanSigner, net Submitter) (Intent, error) {
	if p == nil || a == nil || sim == nil || signer == nil || net == nil {
		return Intent{}, errors.New("execution authority unavailable")
	}
	l.mu.Lock()
	if l.closing || l.closed {
		l.mu.Unlock()
		return Intent{}, errors.New("execution journal closed")
	}
	l.active.Add(1)
	l.mu.Unlock()
	defer l.active.Done()
	ctx, cancel := context.WithDeadline(ctx, p.spec.Expires)
	defer cancel()
	if err := l.check(ctx, p, a, "prepare"); err != nil {
		return Intent{}, err
	}
	done := decisiontrace.Start(ctx, "execution_pending_nonce", "v2")
	pending, err := net.PendingNonce(ctx, p.spec.Chain, p.spec.Signer)
	done()
	if err != nil {
		return Intent{}, err
	}
	i, err := l.reserve(p, pending)
	if err != nil {
		return Intent{}, err
	}
	abort := func(from IntentState, e error) (Intent, error) {
		if persist := l.transition(i.ID, from, Reconciled, common.Hash{}, "", true); persist != nil {
			return i, errors.Join(e, persist)
		}
		i, _ = l.Intent(i.ID)
		return i, e
	}
	unsigned := p.unsigned(i.Nonce)
	if err = l.check(ctx, p, a, "before_simulation"); err != nil {
		return abort(Prepared, err)
	}
	done = decisiontrace.Start(ctx, "execution_simulation", "v2")
	err = sim.Simulate(ctx, p.Spec(), unsigned)
	done()
	if err != nil {
		return abort(Prepared, err)
	}
	if err = l.transition(i.ID, Prepared, Simulated, common.Hash{}, "", false); err != nil {
		return i, err
	}
	if err = l.check(ctx, p, a, "after_simulation"); err != nil {
		return abort(Simulated, err)
	}
	if err = l.transition(i.ID, Simulated, Authorized, common.Hash{}, "", false); err != nil {
		return i, err
	}
	if err = l.check(ctx, p, a, "before_signing"); err != nil {
		return abort(Authorized, err)
	}
	done = decisiontrace.Start(ctx, "execution_signing", "v2")
	signed, err := signer.Sign(ctx, unsigned)
	done()
	if err != nil {
		return abort(Authorized, err)
	}
	chainSigner := types.LatestSignerForChainID(big.NewInt(p.spec.Chain))
	if signed == nil || chainSigner.Hash(signed) != chainSigner.Hash(unsigned) {
		return abort(Authorized, errors.New("signer changed transaction"))
	}
	sender, err := types.Sender(chainSigner, signed)
	if err != nil || sender != p.spec.Signer {
		return abort(Authorized, errors.New("wrong transaction signer"))
	}
	raw, err := signed.MarshalBinary()
	if err != nil {
		return abort(Authorized, err)
	}
	if err = l.transition(i.ID, Authorized, Signed, signed.Hash(), hex.EncodeToString(raw), false); err != nil {
		return i, err
	}
	i, _ = l.Intent(i.ID)
	if err = l.check(ctx, p, a, "before_submission"); err != nil {
		return i, err
	}
	if err = l.transition(i.ID, Signed, SubmissionPending, signed.Hash(), "", false); err != nil {
		return i, err
	}
	i, _ = l.Intent(i.ID)
	// The pending record is durable before the external side effect.
	if err = l.check(ctx, p, a, "submit"); err != nil {
		return i, err
	}
	done = decisiontrace.Start(ctx, "execution_submission", "v2")
	hash, sendErr := net.Submit(ctx, raw)
	done()
	if sendErr != nil || hash != signed.Hash() {
		persist := l.transition(i.ID, SubmissionPending, SubmissionUnknown, signed.Hash(), "", false)
		i, _ = l.Intent(i.ID)
		return i, errors.Join(errors.New("submission outcome unknown"), sendErr, persist)
	}
	err = l.transition(i.ID, SubmissionPending, Submitted, hash, "", false)
	i, _ = l.Intent(i.ID)
	return i, err
}

// Rebroadcast requires a fresh, explicit authority decision for the same
// signed transaction. It never signs, changes fees, or allocates a nonce.
func (l *Lifecycle) Rebroadcast(ctx context.Context, p *Plan, a PlanAuthority, net Submitter) (Intent, error) {
	if p == nil || a == nil || net == nil {
		return Intent{}, errors.New("rebroadcast authority unavailable")
	}
	l.mu.Lock()
	if l.closing || l.closed {
		l.mu.Unlock()
		return Intent{}, errors.New("execution journal closed")
	}
	l.active.Add(1)
	l.mu.Unlock()
	defer l.active.Done()
	ctx, cancel := context.WithDeadline(ctx, p.spec.Expires)
	defer cancel()
	if err := l.check(ctx, p, a, "rebroadcast"); err != nil {
		return Intent{}, err
	}
	l.mu.Lock()
	i, ok := l.data.Intents[p.id]
	if !ok || i.State != SubmissionUnknown || l.stopped.Load() ||
		l.limits.MaxRebroadcasts == 0 || i.SubmissionAttempts < 1 ||
		i.SubmissionAttempts >= 1+l.limits.MaxRebroadcasts {
		l.mu.Unlock()
		return Intent{}, errors.New("rebroadcast not permitted")
	}
	raw, err := hex.DecodeString(i.Raw)
	var tx types.Transaction
	if err != nil || tx.UnmarshalBinary(raw) != nil || tx.Hash() != i.Hash {
		l.mu.Unlock()
		return Intent{}, errors.New("invalid recoverable signed transaction")
	}
	signer := types.LatestSignerForChainID(big.NewInt(p.spec.Chain))
	sender, err := types.Sender(signer, &tx)
	if err != nil || sender != p.spec.Signer || signer.Hash(&tx) != signer.Hash(p.unsigned(i.Nonce)) {
		l.mu.Unlock()
		return Intent{}, errors.New("recovered transaction differs from intent")
	}
	n := l.copyData()
	i.State, i.Updated = SubmissionPending, time.Now().UTC()
	i.SubmissionAttempts++
	n.Intents[i.ID] = i
	err = l.save(n)
	l.mu.Unlock()
	if err != nil {
		return Intent{}, err
	}
	if err = l.check(ctx, p, a, "submit"); err != nil {
		persist := l.transition(i.ID, SubmissionPending, SubmissionUnknown, i.Hash, "", false)
		result, _ := l.Intent(i.ID)
		return result, errors.Join(err, persist)
	}
	hash, sendErr := net.Submit(ctx, raw)
	if sendErr != nil || hash != i.Hash {
		err = l.transition(i.ID, SubmissionPending, SubmissionUnknown, i.Hash, "", false)
		result, _ := l.Intent(i.ID)
		return result, errors.Join(errors.New("rebroadcast outcome unknown"), sendErr, err)
	}
	err = l.transition(i.ID, SubmissionPending, Submitted, hash, "", false)
	result, _ := l.Intent(i.ID)
	return result, err
}

// ReceiptVerifier independently checks transaction identity, canonical receipt,
// confirmation policy, execution event and actual gas/data costs. Missing
// receipts and transient errors must return an error, never a settlement.
type ReceiptVerifier interface {
	VerifyReceipt(context.Context, Intent) (Settlement, error)
}
type Settlement struct {
	Hash, Block, Candidate                        common.Hash
	Chain                                         int64
	Nonce                                         uint64
	Number                                        uint64
	Destination                                   common.Address
	Canonical, Confirmed, Success, ExecutionEvent bool
	NativeCost, RealizedProfit, LossWei           *big.Int
	Repaid                                        *big.Int
}

// Reconcile remains available while stopped. An orphaned receipt restores the
// reservation; it never frees the nonce for a different intent.
func (l *Lifecycle) Reconcile(ctx context.Context, p *Plan, v ReceiptVerifier) (Intent, error) {
	defer decisiontrace.Start(ctx, "execution_reconciliation", "v2")()
	if p == nil || v == nil {
		return Intent{}, errors.New("receipt verifier required")
	}
	i, ok := l.Intent(p.id)
	if !ok || i.Hash == (common.Hash{}) || i.NoSend {
		return i, errors.New("no submitted identity")
	}
	e, err := v.VerifyReceipt(ctx, i)
	if err != nil {
		return i, err
	}
	if e.Hash != i.Hash || e.Chain != p.spec.Chain || e.Nonce != i.Nonce || e.Destination != p.spec.Destination ||
		e.Candidate != i.Candidate || e.Block == (common.Hash{}) {
		return i, errors.New("receipt identity mismatch")
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	n := l.copyData()
	current := n.Intents[i.ID]
	if current.State != i.State {
		return i, errors.New("concurrent receipt change")
	}
	if !e.Canonical {
		if current.ReceiptBlock == (common.Hash{}) || current.ReceiptBlock != e.Block {
			return i, errors.New("unknown orphan")
		}
		current.State = Reorged
		current.Loss = ""
		current.NativeCost, current.RealizedProfit, current.ReceiptSuccess = "", "", false
		current.ReceiptBlock = common.Hash{}
		current.ReceiptNumber = 0
		n.Stopped = true
		n.StopReason = "receipt reorg requires operator review"
		l.stopped.Store(true)
	} else {
		if e.Success && p.spec.FundingProvider != (common.Hash{}) &&
			!funding.VerifySettlement(p.spec.FundingAdapter, p.spec.Request.Amount, p.spec.Repayment, e.Repaid) {
			return i, errors.New("unverified funding settlement")
		}
		if e.Number == 0 || e.NativeCost == nil || e.LossWei == nil || e.RealizedProfit == nil ||
			e.NativeCost.Sign() < 0 || e.LossWei.Sign() < 0 || e.RealizedProfit.Sign() < 0 ||
			e.NativeCost.BitLen() > 256 || e.LossWei.BitLen() > 256 || e.RealizedProfit.BitLen() > 256 ||
			e.Success && !e.ExecutionEvent || !e.Success && e.RealizedProfit.Sign() != 0 {
			return i, errors.New("unqualified receipt settlement")
		}
		if current.State == Reconciled && current.ReceiptBlock == e.Block {
			return i, nil
		}
		if !e.Confirmed {
			current.State = IncludedRevert
			if e.Success {
				current.State = IncludedSuccess
			}
			current.ReceiptBlock = e.Block
			current.ReceiptNumber = e.Number
			current.Updated = time.Now().UTC()
			n.Intents[i.ID] = current
			if err = l.save(n); err != nil {
				return i, err
			}
			current.Raw = ""
			current.Spec = PlanSpec{}
			return current, nil
		}
		current.State = Reconciled
		current.ReceiptBlock = e.Block
		current.ReceiptNumber = e.Number
		current.Loss = e.LossWei.String()
		current.NativeCost, current.RealizedProfit, current.ReceiptSuccess = e.NativeCost.String(), e.RealizedProfit.String(), e.Success
		if !e.Success {
			n.Failures++
		} else {
			n.Failures = 0
		}
		reserved, valid := new(big.Int).SetString(current.Reserved, 10)
		if !valid || e.NativeCost.Cmp(reserved) > 0 || e.LossWei.Cmp(reserved) > 0 || n.Failures >= l.limits.MaxFailures {
			n.Stopped = true
			n.StopReason = "settlement exceeds reservation or failure limit"
			l.stopped.Store(true)
		}
	}
	current.Updated = time.Now().UTC()
	n.Intents[i.ID] = current
	if err = l.save(n); err != nil {
		return i, err
	}
	current.Raw = ""
	current.Spec = PlanSpec{}
	return current, nil
}

// RecoverPlan reconstructs the exact persisted identity for reconciliation.
func (l *Lifecycle) RecoverPlan(id common.Hash) (*Plan, error) {
	i, ok := l.Intent(id)
	if !ok {
		return nil, errors.New("unknown execution intent")
	}
	p, err := NewPlan(i.Spec)
	if err != nil || p.ID() != id {
		return nil, errors.New("persisted plan identity mismatch")
	}
	return p, nil
}

// RecoveryIDs returns only identities requiring reconciliation or review.
// Signed bytes remain inside the journal. No nonce is released by this read.
func (l *Lifecycle) RecoveryIDs() []common.Hash {
	l.mu.Lock()
	defer l.mu.Unlock()
	var ids []common.Hash
	for id, i := range l.data.Intents {
		if !i.NoSend && i.State != Reconciled {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].Hex() < ids[j].Hex() })
	return ids
}

// Exposure returns only resource identities for all unreconciled intents.
// It never exposes signed data or releases reservations.
type OpenExposure struct {
	ID, Route common.Hash
	Chain     int64
	Gas       uint64
}

func (l *Lifecycle) Exposure() []OpenExposure {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make([]OpenExposure, 0)
	for id, i := range l.data.Intents {
		if i.State != Reconciled {
			out = append(out, OpenExposure{id, i.Spec.Route, i.Spec.Chain, i.Spec.Gas})
		}
	}
	return out
}
