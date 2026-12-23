package replay

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
)

type readFunc func(context.Context, string, any, any) error

func (f readFunc) Call(ctx context.Context, method string, params any, result any) error {
	return f(ctx, method, params, result)
}

func TestParallelOrderedWindowAndRestart(t *testing.T) {
	for _, chain := range []uint64{42161, 8453} {
		f := newFixture(chain)
		for _, cancelFirst := range []bool{false, true} {
			s, err := Create(t.TempDir(), f.plan)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			firstBlocked, laterFinished, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			var once sync.Once
			var laterReads atomic.Int64
			gated := readFunc(func(ctx context.Context, method string, params any, result any) error {
				if method == "eth_getBlockByNumber" {
					switch params.([]any)[0] {
					case "0x64":
						once.Do(func() { close(firstBlocked) })
						select {
						case <-release:
						case <-ctx.Done():
							return ctx.Err()
						}
					case "0x65":
						if laterReads.Add(1) == 2 {
							defer close(laterFinished)
						}
					default:
						select {
						case <-release:
						default:
							return errors.New("commit window dispatched too far")
						}
					}
				}
				return f.Call(ctx, method, params, result)
			})
			c, err := NewParallelCapture(gated, 50, CaptureOptions{Workers: 2, Window: 2})
			if err != nil {
				cancel()
				t.Fatal(err)
			}
			type outcome struct {
				manifest Manifest
				err      error
			}
			completed := make(chan outcome, 1)
			go func() { m, err := c.Run(ctx, s); completed <- outcome{m, err} }()
			for _, signal := range []chan struct{}{firstBlocked, laterFinished} {
				select {
				case <-signal:
				case <-ctx.Done():
					cancel()
					t.Fatal("worker did not reach expected point")
				}
			}
			if m, err := s.Manifest(); err != nil || m.CapturedBlocks != 0 {
				cancel()
				t.Fatalf("out-of-order checkpoint: %d %v", m.CapturedBlocks, err)
			}
			if cancelFirst {
				cancel()
			} else {
				close(release)
			}
			got := <-completed
			cancel()
			if c.Stats().PeakWindow != 2 {
				t.Fatal("worker window was not reached")
			}
			if cancelFirst {
				if !errors.Is(got.err, context.Canceled) || got.manifest.CapturedBlocks != 0 {
					t.Fatalf("cancellation committed an incomplete prefix: %v", got)
				}
				got.manifest, got.err = capture(t, f, 50, s)
			}
			fresh, err := Create(t.TempDir(), f.plan)
			if err != nil {
				t.Fatal(err)
			}
			want, err := capture(t, f, 50, fresh)
			if err != nil || got.err != nil || got.manifest.CapturedBlocks != 3 || got.manifest.DataSHA256 != want.DataSHA256 {
				t.Fatalf("parallel and sequential captures differ: %v, %v", err, got.err)
			}
		}
	}
}

func TestAcquisitionStateDedupAndSecondaryDisagreement(t *testing.T) {
	f := newFixture(42161)
	duplicate := f.plan.StateCalls[0]
	duplicate.ID = "duplicate"
	f.plan.StateCalls = append(f.plan.StateCalls, duplicate)
	s, err := Create(t.TempDir(), f.plan)
	if err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int64
	primary := readFunc(func(ctx context.Context, method string, params any, result any) error {
		if method == "eth_call" {
			reads.Add(1)
		}
		return f.Call(ctx, method, params, result)
	})
	secondary := readFunc(func(ctx context.Context, method string, params any, result any) error {
		if err := f.Call(ctx, method, params, result); err != nil {
			return err
		}
		if method == "eth_getBlockByNumber" && params.([]any)[0] == "0x65" {
			(*result.(**rpcHeader)).Hash = common.HexToHash("0x1234")
		}
		return nil
	})
	c, err := NewParallelCapture(primary, 100, CaptureOptions{Workers: 2, Window: 2, Secondary: secondary, VerifyEvery: 1})
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.Run(context.Background(), s)
	if !errors.Is(err, ErrCanonical) || m.CapturedBlocks != 1 || reads.Load() > 3 {
		t.Fatalf("disagreement/dedup: blocks=%d state reads=%d err=%v", m.CapturedBlocks, reads.Load(), err)
	}
	record, _, err := s.read(100, nil)
	if err != nil || len(record.State) != 2 || string(record.State[duplicate.ID]) != string(record.State[f.plan.StateCalls[0].ID]) {
		t.Fatalf("deduplicated value not published by both IDs: %v", err)
	}
}
