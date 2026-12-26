package market

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pools"
)

const stateJournalLimit = 32 << 20

type stateEnvelope struct {
	Checksum [sha256.Size]byte
	Payload  json.RawMessage
}

func loadStateJournal(path string, chainID int64, deployment string) (stateHistory, error) {
	initial := stateHistory{Version: 1, ChainID: chainID, Deployment: deployment}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return initial, nil
	}
	if err != nil {
		return initial, err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, stateJournalLimit+1))
	if err != nil {
		return initial, err
	}
	if len(raw) > stateJournalLimit {
		return initial, ErrStateCapacity
	}
	var envelope stateEnvelope
	var history stateHistory
	if json.Unmarshal(raw, &envelope) != nil || sha256.Sum256(envelope.Payload) != envelope.Checksum ||
		json.Unmarshal(envelope.Payload, &history) != nil || history.Version != initial.Version ||
		history.ChainID != chainID || history.Deployment != deployment || len(history.Frames) == 0 || len(history.Frames) > stateRetention {
		return initial, fmt.Errorf("%w: state journal checksum or identity", ErrStateInconsistent)
	}
	current := make(map[string]pools.Pool)
	var previous StateAnchor
	for index, frame := range history.Frames {
		at := frame.Anchor
		if at.Number == 0 || at.Hash == (common.Hash{}) || at.Parent == (common.Hash{}) || at.Hash == at.Parent || frame.VerifiedAt.IsZero() ||
			index == 0 && len(frame.Removed) != 0 || index > 0 && (at.Parent != previous.Hash || at.Number != previous.Number+1) ||
			len(frame.Changes) > statePoolLimit || len(frame.Removed) > statePoolLimit {
			return initial, fmt.Errorf("%w: state journal continuity", ErrStateInconsistent)
		}
		for address, pool := range frame.Changes {
			identity, err := normalizePoolIdentity(pool)
			if err != nil || !samePoolIdentity(pool, identity) || address != pool.Address || pool.ChainID != chainID ||
				!validStateCore(pool) || pool.LastChangedBlock > pool.LastUpdatedBlock || pool.LastUpdatedBlock > at.Number ||
				index > 0 && pool.LastUpdatedBlock != at.Number {
				return initial, fmt.Errorf("%w: state journal pool", ErrStateInconsistent)
			}
			if err := validateTickEvidence(pool); err != nil {
				return initial, fmt.Errorf("%w: state journal tick coverage", ErrStateInconsistent)
			}
			if pool.TickState != nil && index > 0 && pool.TickState.Hash != at.Hash {
				return initial, ErrStateInconsistent
			}
		}
		for _, address := range frame.Removed {
			if _, ok := current[address]; !ok {
				return initial, ErrStateInconsistent
			}
		}
		applyStateFrame(current, frame)
		if len(current) == 0 || len(current) > statePoolLimit {
			return initial, ErrStateInconsistent
		}
		words, ticks := 0, 0
		for _, pool := range current {
			if pool.TickState != nil {
				words += len(pool.TickState.Words)
				ticks += len(pool.TickState.Ticks)
			}
		}
		if words > stateTickWordLimit || ticks > stateTickRecordLimit {
			return initial, ErrStateCapacity
		}
		previous = at
	}
	return history, nil
}

// The journal retains a compacted base and ordered deltas. A single atomic
// replacement commits the entire transition, including a reorg rollback.
func saveStateJournal(ctx context.Context, path string, history stateHistory) error {
	payload, err := json.Marshal(history)
	if err != nil {
		return err
	}
	raw, err := json.Marshal(stateEnvelope{Checksum: sha256.Sum256(payload), Payload: payload})
	if err != nil {
		return err
	}
	if len(raw) > stateJournalLimit {
		return ErrStateCapacity
	}
	dir := filepath.Dir(path)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(dir, ".market-state-*")
	if err != nil {
		return err
	}
	name := file.Name()
	defer os.Remove(name)
	_, writeErr := io.Copy(file, bytes.NewReader(raw))
	syncErr := file.Sync()
	closeErr := file.Close()
	if err = errors.Join(writeErr, syncErr, closeErr); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(name, path)
}

func headerProof(header StateHeader) [32]byte {
	h := sha256.New()
	h.Write(header.ReceiptRoot[:])
	for _, tx := range header.Transactions {
		h.Write(tx[:])
	}
	var proof [32]byte
	h.Sum(proof[:0])
	return proof
}

func applyStateFrame(current map[string]pools.Pool, f stateFrame) {
	for _, address := range f.Removed {
		delete(current, address)
	}
	for address, pool := range f.Changes {
		current[address] = pool
	}
}

func materializeState(frames []stateFrame) map[string]pools.Pool {
	current := make(map[string]pools.Pool)
	for _, frame := range frames {
		applyStateFrame(current, frame)
	}
	return current
}

func trimStateHistory(frames []stateFrame) []stateFrame {
	if len(frames) <= stateRetention {
		return frames
	}
	checkpoint := frames[1]
	checkpoint.Changes = materializeState(frames[:2])
	checkpoint.Removed = nil
	copy(frames, frames[1:])
	frames[0] = checkpoint
	frames[len(frames)-1] = stateFrame{}
	return frames[:stateRetention]
}
