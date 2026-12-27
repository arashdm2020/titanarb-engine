package replay

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
)

// ProvisionalLog is an unqualified event from an external data source. It
// cannot create a Store record or establish a canonical View.
type ProvisionalLog struct {
	ChainID   uint64
	Timestamp time.Time
	Log       types.Log
	Event     string
}

type sonarRow struct {
	Schema           int      `json:"schema"`
	ChainID          uint64   `json:"chain_id"`
	BlockNumber      uint64   `json:"block_number"`
	Timestamp        uint64   `json:"timestamp"`
	BlockHash        string   `json:"block_hash"`
	TransactionHash  string   `json:"transaction_hash"`
	TransactionIndex uint     `json:"transaction_index"`
	LogIndex         uint     `json:"log_index"`
	Address          string   `json:"address"`
	Data             string   `json:"data"`
	Topics           []string `json:"topics"`
	Event            string   `json:"event"`
}

func sonarHex(s string, size int) ([]byte, error) {
	if !strings.HasPrefix(s, "0x") || len(s)%2 != 0 || (size >= 0 && len(s) != 2+2*size) {
		return nil, ErrInconsistent
	}
	b, err := hex.DecodeString(s[2:])
	if err != nil {
		return nil, ErrInconsistent
	}
	return b, nil
}

// ReadProvisionalLogs validates the ordered, filtered SonarX interchange.
// The caller must separately obtain canonical receipts and state for replay.
func ReadProvisionalLogs(ctx context.Context, input io.Reader, chain uint64, visit func(ProvisionalLog) error) error {
	if chain == 0 || visit == nil {
		return ErrUnsupported
	}
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	var previous *types.Log
	var lastTime uint64
	for scanner.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var row sonarRow
		line := scanner.Text()
		var fields map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &fields); err != nil {
			return fmt.Errorf("%w: event JSON", ErrInconsistent)
		}
		for _, name := range []string{"schema", "chain_id", "block_number", "timestamp", "block_hash",
			"transaction_hash", "transaction_index", "log_index", "address", "data", "topics", "event"} {
			if value, ok := fields[name]; !ok || string(value) == "null" {
				return fmt.Errorf("%w: missing event field", ErrInconsistent)
			}
		}
		decoder := json.NewDecoder(strings.NewReader(line))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&row); err != nil {
			return fmt.Errorf("%w: event JSON", ErrInconsistent)
		}
		if err := decoder.Decode(new(any)); err != io.EOF {
			return ErrInconsistent
		}
		if row.Schema != 1 || row.ChainID != chain || row.Timestamp > 1<<63-1 || len(row.Topics) > 4 {
			return ErrUnsupported
		}
		bh, e1 := sonarHex(row.BlockHash, 32)
		tx, e2 := sonarHex(row.TransactionHash, 32)
		addr, e3 := sonarHex(row.Address, 20)
		data, e4 := sonarHex(row.Data, -1)
		if e1 != nil || e2 != nil || e3 != nil || e4 != nil || common.BytesToHash(bh) == (common.Hash{}) || common.BytesToHash(tx) == (common.Hash{}) {
			return ErrInconsistent
		}
		log := types.Log{BlockNumber: row.BlockNumber, BlockHash: common.BytesToHash(bh),
			TxHash: common.BytesToHash(tx), TxIndex: row.TransactionIndex, Index: row.LogIndex,
			Address: common.BytesToAddress(addr), Data: data}
		for _, topic := range row.Topics {
			b, err := sonarHex(topic, 32)
			if err != nil {
				return err
			}
			log.Topics = append(log.Topics, common.BytesToHash(b))
		}
		if previous != nil {
			if log.BlockNumber < previous.BlockNumber || row.Timestamp < lastTime ||
				(log.BlockNumber == previous.BlockNumber && (log.BlockHash != previous.BlockHash ||
					row.Timestamp != lastTime || log.Index <= previous.Index || log.TxIndex < previous.TxIndex ||
					(log.TxIndex == previous.TxIndex && log.TxHash != previous.TxHash))) {
				return ErrInconsistent
			}
		}
		if err := visit(ProvisionalLog{chain, time.Unix(int64(row.Timestamp), 0).UTC(), log, row.Event}); err != nil {
			return err
		}
		// Keep identity independent of the callback's mutable slices.
		previous = &log
		lastTime = row.Timestamp
	}
	return scanner.Err()
}

// ReconcileProvisionalLog checks a filtered event against the receipt-verified
// block view produced by Store.Walk. It does not prove completeness of the feed.
func (v View) ReconcileProvisionalLog(p ProvisionalLog) error {
	if p.ChainID != v.chainID || p.Log.BlockNumber != v.block.Number ||
		p.Log.BlockHash != v.block.Hash || !p.Timestamp.Equal(v.block.Time) {
		return ErrCanonical
	}
	for _, l := range v.logs {
		if l.Index != p.Log.Index {
			continue
		}
		if l.TxHash != p.Log.TxHash || l.TxIndex != p.Log.TxIndex || l.Address != p.Log.Address ||
			string(l.Data) != string(p.Log.Data) || len(l.Topics) != len(p.Log.Topics) {
			return ErrInconsistent
		}
		for i := range l.Topics {
			if l.Topics[i] != p.Log.Topics[i] {
				return ErrInconsistent
			}
		}
		return nil
	}
	return ErrInconsistent
}
