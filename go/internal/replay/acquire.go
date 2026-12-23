package replay

import (
	"context"
	"sync"
	"time"
)

type acquisitionResult struct {
	number uint64
	row    record
	err    error
}

type AcquisitionStats struct {
	PeakWindow      int   `json:"peak_window"`
	CheckpointCount int   `json:"checkpoint_count"`
	CheckpointNS    int64 `json:"checkpoint_ns"`
}

// Stats is available after Run returns.
func (c *Capture) Stats() AcquisitionStats { return c.stats }

func (c *Capture) commit(ctx context.Context, s *Store, n uint64, prior *BlockRef, row record) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.validateCoverage(n, prior, row); err != nil {
		return err
	}
	start := time.Now()
	if err := s.put(row); err != nil {
		return err
	}
	c.stats.CheckpointCount++
	c.stats.CheckpointNS += time.Since(start).Nanoseconds()
	return nil
}

func (c *Capture) acquire(ctx context.Context, s *Store, next uint64, prior *BlockRef) error {
	end := s.plan.Last.Number
	if c.options.Workers == 1 {
		for n := next; n <= end; n++ {
			c.stats.PeakWindow = 1
			row, err := c.block(ctx, s, n)
			if err != nil {
				return err
			}
			if err := c.commit(ctx, s, n, prior, row); err != nil {
				return err
			}
			prior = &row.Ref
		}
		return nil
	}
	ctx, cancel := context.WithCancel(ctx)
	jobs := make(chan uint64, c.options.Window)
	results := make(chan acquisitionResult, c.options.Workers)
	var workers sync.WaitGroup
	for i := 0; i < c.options.Workers; i++ {
		workers.Go(func() {
			for n := range jobs {
				if ctx.Err() != nil {
					return
				}
				row, err := c.block(ctx, s, n)
				select {
				case results <- acquisitionResult{n, row, err}:
				case <-ctx.Done():
					return
				}
			}
		})
	}
	defer func() {
		cancel()
		close(jobs)
		workers.Wait()
	}()

	pending := make(map[uint64]acquisitionResult, c.options.Window)
	scheduled := next
	for next <= end {
		// A slot stays occupied until its checkpoint commits, even when a
		// later height finishes first. Slow heights cannot grow the buffer.
		for scheduled <= end && scheduled-next < uint64(c.options.Window) {
			jobs <- scheduled
			scheduled++
		}
		c.stats.PeakWindow = max(c.stats.PeakWindow, int(scheduled-next))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case result := <-results:
			pending[result.number] = result
		}
		for {
			result, ok := pending[next]
			if !ok {
				break
			}
			if result.err != nil {
				return result.err
			}
			if err := c.commit(ctx, s, next, prior, result.row); err != nil {
				return err
			}
			prior = &result.row.Ref
			delete(pending, next)
			next++
		}
	}
	return nil
}
