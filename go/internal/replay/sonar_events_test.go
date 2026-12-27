package replay

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestSonarProvisionalReconciliation(t *testing.T) {
	h := "0x" + strings.Repeat("12", 32)
	a := "0x" + strings.Repeat("34", 20)
	row := sonarRow{Schema: 1, ChainID: 42161, BlockNumber: 123, Timestamp: 1797638400,
		BlockHash: h, TransactionHash: h, TransactionIndex: 2, LogIndex: 3,
		Address: a, Data: "0x00ff", Topics: []string{h}, Event: "unknown"}
	raw, err := json.Marshal(row)
	if err != nil {
		t.Fatal(err)
	}
	var p ProvisionalLog
	err = ReadProvisionalLogs(context.Background(), strings.NewReader(string(raw)), 42161, func(x ProvisionalLog) error {
		p = x
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	v := View{chainID: 42161, block: BlockRef{Anchor: Anchor{Number: 123, Hash: p.Log.BlockHash},
		Time: time.Unix(int64(row.Timestamp), 0).UTC()}}
	v.logs = append(v.logs, p.Log)
	if err := v.ReconcileProvisionalLog(p); err != nil {
		t.Fatal(err)
	}
	p.Log.Data = []byte{1}
	if !errors.Is(v.ReconcileProvisionalLog(p), ErrInconsistent) {
		t.Fatal("accepted changed payload")
	}
	p.ChainID = 1
	if !errors.Is(v.ReconcileProvisionalLog(p), ErrCanonical) {
		t.Fatal("accepted wrong chain")
	}
	visit := func(ProvisionalLog) error { return nil }
	if err := ReadProvisionalLogs(context.Background(), strings.NewReader(string(raw)+"\n"+string(raw)), 42161, visit); err == nil {
		t.Fatal("accepted duplicate")
	}
	if err := ReadProvisionalLogs(context.Background(), strings.NewReader(string(raw)), 1, visit); err == nil {
		t.Fatal("accepted wrong chain")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := ReadProvisionalLogs(ctx, strings.NewReader(string(raw)), 42161, visit); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
