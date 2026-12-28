package market

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/titanarb/titanarb-go/internal/pools"
)

const (
	stateRetention       = 32
	statePoolLimit       = 1024
	stateBackfillLimit   = 128
	stateTickRecordLimit = 8192
	stateTickWordLimit   = 8192
)

var (
	ErrStateGap          = errors.New("canonical state gap")
	ErrStateInconsistent = errors.New("inconsistent canonical state")
	ErrStateCapacity     = errors.New("canonical state resource limit")
)

type HeadObservation struct {
	Number   uint64
	Hash     common.Hash
	At       time.Time
	Provider string
}

type stateAnchorKey struct{}

func WithStateAnchor(ctx context.Context, hash common.Hash) context.Context {
	return context.WithValue(ctx, stateAnchorKey{}, hash)
}

type StateStatus struct {
	Observed          HeadObservation
	Applied           StateAnchor
	VerifiedAt        time.Time
	Verified          bool
	TickStateComplete bool
	Quarantined       bool
	QueueDepth        int
	DirtyBacklog      int
	Duplicates        uint64
	Superseded        uint64
	DirtySuperseded   uint64
	Recovered         uint64
	Resynchronized    uint64
	Reorgs            uint64
	LagBlocks         uint64
	ObservedToApplied time.Duration
	IngestionDuration time.Duration
	PublishDuration   time.Duration
	RecoveryDuration  time.Duration
}

func (s StateStatus) ExecutableReady() bool {
	return s.Verified && s.TickStateComplete && !s.Quarantined
}

type MarketSnapshot struct {
	ChainID             int64
	Deployment          string
	Generation          uint64
	ObservationRevision uint64
	Status              StateStatus
	Pools               []pools.Pool
	Dirty               map[string]uint64
}

type stateFrame struct {
	Anchor      StateAnchor
	HeaderProof [32]byte
	VerifiedAt  time.Time
	Changes     map[string]pools.Pool
	Removed     []string
}

type stateHistory struct {
	Version    int
	ChainID    int64
	Deployment string
	// A resynchronized base does not attest continuity with the discarded history.
	Discontinuity bool `json:",omitempty"`
	Frames        []stateFrame
}

type CanonicalState struct {
	source      StateSource
	path        string
	chainID     int64
	deployment  string
	writeMu     sync.Mutex
	history     stateHistory
	mu          sync.Mutex
	status      StateStatus
	current     map[string]pools.Pool // replaced atomically under mu, never mutated
	dirty       map[string]uint64
	generation  uint64
	observation uint64
	wake        chan struct{}
	retired     bool
}

// Retire permanently invalidates publications from an obsolete registry.
// The journal remains intact for recovery and audit.
func (s *CanonicalState) Retire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retired = true
	s.status.Verified = false
	s.status.Quarantined = true
	s.observation++
}

func OpenCanonicalState(path string, chainID int64, deployment string, source StateSource) (*CanonicalState, error) {
	if path == "" || chainID <= 0 || deployment == "" || source == nil {
		return nil, ErrStateInconsistent
	}
	history, err := loadStateJournal(path, chainID, deployment)
	if err != nil {
		return nil, err
	}
	s := &CanonicalState{source: source, path: path, chainID: chainID, deployment: deployment,
		history: history, wake: make(chan struct{}, 1), dirty: make(map[string]uint64)}
	if len(history.Frames) > 0 {
		started := time.Now()
		s.current = materializeState(history.Frames)
		last := history.Frames[len(history.Frames)-1]
		s.status.Applied, s.status.VerifiedAt = last.Anchor, last.VerifiedAt
		s.status.Recovered = 1
		s.status.RecoveryDuration = time.Since(started)
		s.generation = 1
		for address := range s.current {
			s.dirty[address] = s.generation
		}
	}
	return s, nil
}

// Observe retains one target. Advance follows its parent hashes to recover
// all intermediate blocks, regardless of how many targets were replaced.
func (s *CanonicalState) Observe(head HeadObservation) bool {
	if head.Number == 0 || head.Hash == (common.Hash{}) {
		return false
	}
	if head.At.IsZero() {
		head.At = time.Now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retired {
		return false
	}
	observed := s.status.Observed
	if head.Number < observed.Number || head.Number == observed.Number && head.Hash == observed.Hash {
		s.status.Duplicates++
		// Redelivery after a failed verification retries the same target.
		if !s.status.Quarantined || head.Number != observed.Number || head.Hash != observed.Hash {
			return false
		}
	}
	if s.status.QueueDepth != 0 {
		s.status.Superseded++
	}
	s.observation++
	s.status.Observed = head
	s.status.QueueDepth = 1
	s.status.Verified = false
	s.updateLagLocked()
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return true
}

func (s *CanonicalState) Status() StateStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.status
	out.DirtyBacklog = len(s.dirty)
	return out
}

func (s *CanonicalState) Snapshot() MarketSnapshot {
	s.mu.Lock()
	view := MarketSnapshot{ChainID: s.chainID, Deployment: s.deployment, Generation: s.generation, ObservationRevision: s.observation, Status: s.status, Dirty: maps.Clone(s.dirty)}
	view.Status.DirtyBacklog = len(view.Dirty)
	current := s.current
	s.mu.Unlock()
	view.Pools = make([]pools.Pool, 0, len(current))
	for _, pool := range current {
		pool = pool.Clone()
		pool.LastVerifiedBlock = view.Status.Applied.Number
		pool.VerifiedHash = view.Status.Applied.Hash
		pool.VerifiedAt = view.Status.VerifiedAt
		if !view.Status.Verified {
			pool.VerifiedHash = common.Hash{}
		}
		view.Pools = append(view.Pools, pool)
	}
	slices.SortFunc(view.Pools, func(a, b pools.Pool) int {
		if a.Address < b.Address {
			return -1
		}
		if a.Address > b.Address {
			return 1
		}
		return 0
	})
	return view
}

func (s *CanonicalState) Ack(ticket map[string]uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for address, generation := range ticket {
		if s.dirty[address] == generation {
			delete(s.dirty, address)
		}
	}
}

// Run serializes writes independently of evaluation. After bounded catch-up,
// the callback receives the exact observed hash whose state was committed.
func (s *CanonicalState) Run(ctx context.Context, universe func() []pools.Pool, published func(HeadObservation, error)) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.wake:
			if ctx.Err() != nil {
				return
			}
			attempt, cancel := context.WithTimeout(ctx, 45*time.Second)
			head, err := s.Advance(attempt, universe())
			if errors.Is(err, ErrStateGap) {
				err = s.Resynchronize(attempt, head, universe())
			}
			cancel()
			if head.Number != 0 && published != nil {
				published(head, err)
			}
		}
	}
}

// Resynchronize establishes a new canonical base after a gap. It never claims
// to have replayed the missing history. All prior evaluations are invalidated.
func (s *CanonicalState) Resynchronize(ctx context.Context, head HeadObservation, universe []pools.Pool) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	revision := s.observation
	valid := !s.retired && s.status.Quarantined && s.status.Observed.Hash == head.Hash && s.status.Observed.Number == head.Number
	s.mu.Unlock()
	if !valid || head.Hash == (common.Hash{}) {
		return ErrStateInconsistent
	}
	started := time.Now()
	base := &CanonicalState{source: s.source, chainID: s.chainID, deployment: s.deployment,
		history: stateHistory{Version: 1, ChainID: s.chainID, Deployment: s.deployment, Discontinuity: true}}
	history, current, _, _, err := base.reconstruct(ctx, head, universe)
	if err != nil {
		return err
	}
	if err = saveStateJournal(ctx, s.path, history); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retired {
		return ErrStateInconsistent
	}
	s.history, s.current = history, current
	last := history.Frames[len(history.Frames)-1]
	s.status.Applied, s.status.VerifiedAt = last.Anchor, last.VerifiedAt
	s.status.Verified = s.observation == revision
	s.status.Quarantined = false
	s.status.TickStateComplete = completeTickState(current)
	s.status.Resynchronized++
	s.status.RecoveryDuration = time.Since(started)
	s.generation++
	s.dirty = make(map[string]uint64, len(current))
	for address := range current {
		s.dirty[address] = s.generation
	}
	s.updateLagLocked()
	return nil
}

func (s *CanonicalState) Advance(ctx context.Context, universe []pools.Pool) (HeadObservation, error) {
	return s.advance(ctx, universe, nil)
}

// AdvanceAt consumes only the specified observed head. A newer observation
// remains queued for the next ingestion attempt.
func (s *CanonicalState) AdvanceAt(ctx context.Context, universe []pools.Pool, expected HeadObservation) (HeadObservation, error) {
	return s.advance(ctx, universe, &expected)
}

func (s *CanonicalState) advance(ctx context.Context, universe []pools.Pool, expected *HeadObservation) (HeadObservation, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.mu.Lock()
	if s.retired {
		s.mu.Unlock()
		return HeadObservation{}, ErrStateInconsistent
	}
	head, revision := s.status.Observed, s.observation
	if expected != nil && (head.Number != expected.Number || head.Hash != expected.Hash) {
		s.mu.Unlock()
		return HeadObservation{}, ErrStateInconsistent
	}
	pending := s.status.QueueDepth
	s.status.QueueDepth = 0
	s.mu.Unlock()
	if pending == 0 {
		return HeadObservation{}, nil
	}
	started := time.Now()
	history, current, affected, reorg, err := s.reconstruct(ctx, head, universe)
	if err == nil {
		err = ctx.Err()
	}
	publishStarted := time.Now()
	if err == nil {
		err = saveStateJournal(ctx, s.path, history)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.retired {
		return head, ErrStateInconsistent
	}
	if err != nil {
		s.status.Quarantined = true
		s.status.Verified = false
		return head, err
	}
	last := history.Frames[len(history.Frames)-1]
	s.history, s.current = history, current
	s.status.Applied, s.status.VerifiedAt = last.Anchor, last.VerifiedAt
	s.status.Quarantined = false
	s.status.Verified = s.observation == revision
	s.status.TickStateComplete = completeTickState(current)
	s.status.ObservedToApplied = time.Since(head.At)
	s.status.PublishDuration = time.Since(publishStarted)
	s.status.IngestionDuration = time.Since(started)
	if reorg {
		s.status.Reorgs++
		s.status.RecoveryDuration = s.status.IngestionDuration
	}
	s.generation++
	for address := range s.dirty {
		if _, ok := current[address]; !ok {
			delete(s.dirty, address)
		}
	}
	for address := range affected {
		if _, ok := current[address]; !ok {
			continue
		}
		if _, ok := s.dirty[address]; ok {
			s.status.DirtySuperseded++
		}
		s.dirty[address] = s.generation
	}
	s.updateLagLocked()
	return head, nil
}

func (s *CanonicalState) updateLagLocked() {
	s.status.LagBlocks = 0
	if s.status.Observed.Number > s.status.Applied.Number {
		s.status.LagBlocks = s.status.Observed.Number - s.status.Applied.Number
	}
}

func (s *CanonicalState) reconstruct(ctx context.Context, head HeadObservation, universe []pools.Pool) (stateHistory, map[string]pools.Pool, map[string]struct{}, bool, error) {
	if len(universe) == 0 {
		return stateHistory{}, nil, nil, false, ErrStateGap
	}
	if len(universe) > statePoolLimit {
		return stateHistory{}, nil, nil, false, ErrStateCapacity
	}
	registry := make(map[string]pools.Pool, len(universe))
	for _, pool := range universe {
		identity, err := normalizePoolIdentity(pool)
		if err != nil {
			return stateHistory{}, nil, nil, false, err
		}
		if previous, ok := registry[identity.Address]; ok && !samePoolIdentity(previous, identity) {
			return stateHistory{}, nil, nil, false, ErrStateInconsistent
		}
		registry[identity.Address] = identity
	}
	history := s.history
	headers, ancestor, err := s.branch(ctx, head, history.Frames)
	if err != nil {
		return stateHistory{}, nil, nil, false, err
	}
	reorg := ancestor < len(history.Frames)-1
	history.Frames = slices.Clone(history.Frames[:ancestor+1])
	current := materializeState(history.Frames)
	affected := make(map[string]struct{})
	if reorg {
		for address := range registry {
			affected[address] = struct{}{}
		}
	}
	if len(headers) == 0 {
		// A persisted checkpoint requires fresh canonical confirmation.
		history.Frames[len(history.Frames)-1].VerifiedAt = time.Now().UTC()
	}
	for i, header := range headers {
		if i < len(headers)-1 {
			if err := s.source.Verify(ctx, header); err != nil {
				return stateHistory{}, nil, nil, false, err
			}
		}
		logs, err := s.source.Logs(ctx, header)
		if err != nil {
			return stateHistory{}, nil, nil, false, err
		}
		dirty, err := validateStateLogs(header.StateAnchor, logs)
		if err != nil {
			return stateHistory{}, nil, nil, false, err
		}
		// Existing membership applies across backfilled blocks. New discovery
		// enters only at the target, with an explicit pinned baseline.
		scope := registry
		if i < len(headers)-1 && len(history.Frames) > 0 {
			scope = maps.Clone(current)
		}
		frame, err := s.nextFrame(ctx, header.StateAnchor, scope, current, dirty)
		if err != nil {
			return stateHistory{}, nil, nil, false, err
		}
		frame.HeaderProof = headerProof(header)
		for address := range frame.Changes {
			affected[address] = struct{}{}
		}
		for address := range dirty {
			if _, ok := scope[address]; ok {
				affected[address] = struct{}{}
			}
		}
		history.Frames = append(history.Frames, frame)
		history.Frames = trimStateHistory(history.Frames)
	}
	if len(headers) == 0 && !sameStateScope(current, registry) {
		return stateHistory{}, nil, nil, false, fmt.Errorf("%w: discovery scope awaits a new canonical block", ErrStateGap)
	}
	var target StateHeader
	if len(headers) > 0 {
		target = headers[len(headers)-1]
	} else {
		target, err = s.source.Header(ctx, head.Hash)
		if err == nil {
			previous := history.Frames[len(history.Frames)-1]
			if target.StateAnchor != previous.Anchor || headerProof(target) != previous.HeaderProof {
				err = ErrStateInconsistent
			}
		}
	}
	if err == nil {
		err = s.source.Verify(ctx, target)
	}
	if err != nil {
		return stateHistory{}, nil, nil, false, err
	}
	history.Frames[len(history.Frames)-1].VerifiedAt = time.Now().UTC()
	return history, current, affected, reorg, nil
}

func (s *CanonicalState) branch(ctx context.Context, head HeadObservation, frames []stateFrame) ([]StateHeader, int, error) {
	retained := make(map[common.Hash]int, len(frames))
	for i, frame := range frames {
		retained[frame.Anchor.Hash] = i
	}
	hash, number := head.Hash, head.Number
	reversed := make([]StateHeader, 0)
	for {
		if err := ctx.Err(); err != nil {
			return nil, -1, err
		}
		if index, ok := retained[hash]; ok {
			if frames[index].Anchor.Number != number {
				return nil, -1, ErrStateInconsistent
			}
			slices.Reverse(reversed)
			return reversed, index, nil
		}
		if len(reversed) >= stateBackfillLimit || number == 0 || len(frames) > 0 && number <= frames[0].Anchor.Number {
			return nil, -1, ErrStateGap
		}
		h, err := s.source.Header(ctx, hash)
		if err != nil {
			return nil, -1, err
		}
		if h.Hash != hash || h.Number != number || h.Parent == (common.Hash{}) || h.Parent == hash {
			return nil, -1, ErrStateInconsistent
		}
		reversed = append(reversed, h)
		if len(frames) == 0 {
			return reversed, -1, nil
		}
		hash, number = h.Parent, number-1
	}
}

func (s *CanonicalState) nextFrame(ctx context.Context, anchor StateAnchor, scope, current map[string]pools.Pool, dirty map[string]struct{}) (stateFrame, error) {
	f := stateFrame{Anchor: anchor, Changes: make(map[string]pools.Pool)}
	words, ticks := 0, 0
	// Sorted traversal gives reproducible request and interruption order.
	for _, address := range slices.Sorted(maps.Keys(scope)) {
		pool := scope[address]
		before, exists := current[address]
		_, touched := dirty[address]
		if exists && !samePoolIdentity(before, pool) {
			return stateFrame{}, ErrStateInconsistent
		}
		if exists && !touched && before.TickState == nil {
			continue
		}
		after := before.Clone()
		if !exists || touched {
			var err error
			after, err = s.source.Pool(ctx, anchor, pool, !exists)
			if err != nil {
				return stateFrame{}, err
			}
		}
		if !samePoolIdentity(pool, after) || !validStateCore(after) {
			return stateFrame{}, ErrStateInconsistent
		}
		after.TickState = nil
		if adapter, ok := s.source.(StateTickSource); ok {
			witness, err := adapter.Ticks(ctx, anchor, after)
			if err != nil {
				return stateFrame{}, err
			}
			if witness != nil {
				if witness.Hash != anchor.Hash {
					return stateFrame{}, ErrStateInconsistent
				}
				words += len(witness.Words)
				ticks += len(witness.Ticks)
				if words > stateTickWordLimit || ticks > stateTickRecordLimit {
					return stateFrame{}, ErrStateCapacity
				}
				after.TickState = witness
				if err := validateTickEvidence(after); err != nil {
					return stateFrame{}, err
				}
			}
		}
		after = after.Clone()
		after.ChainID = s.chainID
		after.LastVerifiedBlock, after.VerifiedHash, after.VerifiedAt = 0, common.Hash{}, time.Time{}
		after.LastUpdatedBlock, after.LastChangedBlock = anchor.Number, before.LastChangedBlock
		if exists && (poolChanged(before, after) || !reflect.DeepEqual(before.CurrentTick, after.CurrentTick) || tickStateChanged(before.TickState, after.TickState)) {
			after.LastChangedBlock = anchor.Number
		}
		f.Changes[address] = after
	}
	for _, address := range slices.Sorted(maps.Keys(current)) {
		if _, keep := scope[address]; !keep {
			f.Removed = append(f.Removed, address)
		}
	}
	f.VerifiedAt = time.Now().UTC()
	applyStateFrame(current, f)
	return f, nil
}

func validStateCore(p pools.Pool) bool {
	return p.Liquidity != nil && p.Liquidity.Sign() >= 0 && p.Liquidity.BitLen() <= 128 &&
		p.SqrtPriceX96 != nil && p.SqrtPriceX96.Sign() > 0 && p.SqrtPriceX96.BitLen() <= 160 &&
		p.CurrentTick != nil && *p.CurrentTick >= pools.MinStateTick && *p.CurrentTick <= pools.MaxStateTick
}

func validateTickEvidence(p pools.Pool) error {
	complete, err := p.TickState.Coverage()
	if err != nil || p.TickState == nil {
		return err
	}
	if p.CurrentTick == nil || p.Liquidity == nil {
		return ErrStateInconsistent
	}
	if !complete {
		return p.TickState.CheckIntervalLiquidity(*p.CurrentTick, p.Liquidity)
	}
	return p.TickState.CheckLiquidity(*p.CurrentTick, p.Liquidity)
}

func completeTickState(current map[string]pools.Pool) bool {
	for _, pool := range current {
		if pool.CurrentTick == nil || !pool.TickState.CompleteDomain() {
			return false
		}
	}
	return len(current) > 0
}

func tickStateChanged(a, b *pools.TickState) bool {
	if a == nil || b == nil {
		return a != b
	}
	x, y := *a, *b
	x.Hash, y.Hash = common.Hash{}, common.Hash{}
	return !reflect.DeepEqual(x, y)
}

func validateStateLogs(anchor StateAnchor, logs []types.Log) (map[string]struct{}, error) {
	if logs == nil {
		return nil, ErrStateGap
	}
	if len(logs) > 65536 {
		return nil, ErrStateCapacity
	}
	dirty := make(map[string]struct{})
	var previous uint
	for i, log := range logs {
		if log.BlockHash != anchor.Hash || log.BlockNumber != anchor.Number || log.Index != uint(i) ||
			log.Removed || log.TxHash == (common.Hash{}) || i > 0 && log.TxIndex < previous {
			return nil, ErrStateInconsistent
		}
		previous = log.TxIndex
		dirty[strings.ToLower(log.Address.Hex())] = struct{}{}
	}
	return dirty, nil
}

func sameStateScope(current, registry map[string]pools.Pool) bool {
	if len(current) != len(registry) {
		return false
	}
	for address, pool := range registry {
		if !samePoolIdentity(current[address], pool) {
			return false
		}
	}
	return true
}
