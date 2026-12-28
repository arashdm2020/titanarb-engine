package orchestration

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/titanarb/titanarb-go/internal/pricing"
)

func hash(n int64) common.Hash { return common.BigToHash(big.NewInt(n)) }
func fixture(t *testing.T, p Policy) *Coordinator {
	t.Helper()
	c, err := New(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		if err = c.Register(id); err != nil {
			t.Fatal(err)
		}
		if err = c.SetExposure(id, nil); err != nil {
			t.Fatal(err)
		}
	}
	return c
}
func evidence(id int64, now time.Time) Evidence {
	a := pricing.Asset{ChainID: id, Address: common.HexToAddress("0x01"), Decimals: 6}
	return Evidence{ID: hash(id * 10), Route: hash(id*10 + 1), Funding: hash(3), Block: hash(4), Revision: hash(5),
		EconomicFrame: hash(6), FundingProof: hash(7), RiskVersion: hash(8), GasVersion: hash(9), Chain: id,
		Asset: a, Rate: pricing.Rate{Asset: a, USDBound: big.NewRat(1, 1), UpdatedAt: now, Source: "fixture"},
		Expected: big.NewInt(3000000), Conservative: big.NewInt(2000000), Required: big.NewInt(1000000),
		L1Cost: big.NewInt(1), L2Cost: big.NewInt(2), Repayment: big.NewInt(100), Expires: now.Add(time.Minute),
		MaxPriceAge: time.Minute, Qualified: true, Resource: 10, FundingAdapter: "fixture"}
}
func TestComparableImmutableAndScoped(t *testing.T) {
	c := fixture(t, DefaultPolicy())
	now := time.Now()
	a, b := evidence(1, now), evidence(2, now)
	b.Rate.USDBound = big.NewRat(3, 2)
	ea, eb := c.Observe(1, hash(4), hash(5)), c.Observe(2, hash(4), hash(5))
	if err := c.Publish(ea, a, now); err != nil {
		t.Fatal(err)
	}
	if err := c.Publish(eb, b, now); err != nil {
		t.Fatal(err)
	}
	b.Conservative.SetInt64(1)
	b.Rate.USDBound.SetInt64(0)
	ranked := c.Allocate(now)
	if len(ranked) != 2 || ranked[0].Chain != 2 || ranked[0].USD != "3" || ranked[1].USD != "2" {
		t.Fatalf("%+v", ranked)
	}
	if err := c.Reserve(ranked[0].ID, now); err != nil {
		t.Fatal(err)
	}
	if c.Reserve(ranked[0].ID, now) == nil {
		t.Fatal("duplicate reservation")
	}
	if got := c.Allocate(now); len(got) != 1 || got[0].Chain != 1 {
		t.Fatal(got)
	}
	c.Release(ranked[0].ID)
	a2 := evidence(1, now)
	a2.ID = hash(100)
	a2.Rate.USDBound = big.NewRat(2, 1)
	if err := c.Publish(ea, a2, now); err != nil {
		t.Fatal(err)
	}
	ranked = c.Allocate(now)
	if ranked[0].Chain != 1 {
		t.Fatal(ranked)
	}
	if _, err := Report(big.NewRat(4, 1), big.NewRat(2, 1)); err != nil {
		t.Fatal(err)
	}
	if _, err := Report(big.NewRat(4, 1), nil); err == nil {
		t.Fatal("unknown reporting rate")
	}
	if err := c.Pause(1, true); err != nil {
		t.Fatal(err)
	}
	if err := c.Publish(ea, a2, now); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	if got := c.Allocate(now); len(got) != 1 || got[0].Chain != 2 {
		t.Fatal(got)
	}
	c.Stop(true)
	if len(c.Allocate(now)) != 0 {
		t.Fatal("global stop")
	}
}

func TestPolicyChangesWakeQuietChains(t *testing.T) {
	c := fixture(t, DefaultPolicy())
	now := time.Now()
	old := c.Observe(1, hash(4), hash(5))
	if err := c.Publish(old, evidence(1, now), now); err != nil {
		t.Fatal(err)
	}
	p := DefaultPolicy()
	p.PlanningSlots = 1
	p.PerChainSlots = 1
	if err := c.Update(p); err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{1, 2} {
		select {
		case <-c.Changes(id):
		default:
			t.Fatalf("chain %d not notified", id)
		}
	}
	if err := c.Publish(old, evidence(1, now), now); !errors.Is(err, ErrStale) {
		t.Fatalf("old publication: %v", err)
	}
	current := c.Observe(1, hash(4), hash(5))
	if err := c.Publish(current, evidence(1, now), now); err != nil {
		t.Fatalf("same-head recovery: %v", err)
	}
	if err := c.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.Changes(1):
	default:
		t.Fatal("rollback did not wake worker")
	}
}
func TestEvidenceAndRevisionFailClosed(t *testing.T) {
	c := fixture(t, DefaultPolicy())
	now := time.Now()
	ep := c.Observe(1, hash(4), hash(5))
	for _, mutate := range []func(*Evidence){
		func(e *Evidence) { e.Qualified = false }, func(e *Evidence) { e.Rate.Source = "" },
		func(e *Evidence) { e.Rate.UpdatedAt = now.Add(-2 * time.Minute) }, func(e *Evidence) { e.Rate.Asset.ChainID = 2 },
		func(e *Evidence) { e.Conservative.SetInt64(999999) }, func(e *Evidence) { e.L1Cost = nil },
		func(e *Evidence) { e.Expires = now }, func(e *Evidence) { e.GasVersion = common.Hash{} },
	} {
		e := evidence(1, now)
		mutate(&e)
		if c.Publish(ep, e, now) == nil {
			t.Fatal("accepted invalid evidence")
		}
	}
	work, done, err := c.WorkContext(context.Background(), ep)
	if err != nil {
		t.Fatal(err)
	}
	defer done()
	p := DefaultPolicy()
	p.PlanningSlots = 1
	p.PerChainSlots = 1
	if err = c.Update(p); err != nil {
		t.Fatal(err)
	}
	select {
	case <-work.Done():
	case <-time.After(time.Second):
		t.Fatal("work not cancelled")
	}
	if c.Publish(ep, evidence(1, now), now) == nil {
		t.Fatal("stale policy")
	}
	if err = c.Rollback(); err != nil {
		t.Fatal(err)
	}
	p.Version = 0
	if c.Update(p) == nil {
		t.Fatal("invalid policy")
	}
	ep = c.Observe(1, hash(44), hash(5))
	c.Observe(1, hash(45), hash(5))
	if c.Publish(ep, evidence(1, now), now) == nil {
		t.Fatal("reorg accepted")
	}
}
func TestJournalExposureSurvivesUnavailableChain(t *testing.T) {
	p := DefaultPolicy()
	p.AllocationUnits = 20
	p.ChainAllocationUnits = 10
	c := fixture(t, p)
	now := time.Now()
	if err := c.SetExposure(1, []Reservation{{ID: hash(71), Route: hash(72), Chain: 1, Units: 10}}); err != nil {
		t.Fatal(err)
	}
	c.UnknownExposure(1)
	e := evidence(2, now)
	if err := c.Publish(c.Observe(2, hash(4), hash(5)), e, now); err != nil {
		t.Fatal(err)
	}
	if got := c.Allocate(now); len(got) != 1 || got[0].Chain != 2 {
		t.Fatal(got)
	}
	if err := c.SetExposure(2, []Reservation{{ID: hash(73), Route: e.Route, Chain: 2, Units: 10}}); err != nil {
		t.Fatal(err)
	}
	if got := c.Allocate(now); len(got) != 0 {
		t.Fatal("conflicting journal exposure", got)
	}
}
func TestBudgetAndFairQueue(t *testing.T) {
	p := DefaultPolicy()
	p.PlanningSlots = 1
	p.PerChainSlots = 1
	p.RPCPerSecond = 4
	p.ChainRPCPerSecond = 2
	p.GroupRPCPerSecond = map[string]int{"shared": 2}
	c := fixture(t, p)
	c.now = func() time.Time { return time.Unix(100, 0) }
	if c.AllowRPC(1, "shared") != nil || c.AllowRPC(2, "shared") != nil || !errors.Is(c.AllowRPC(1, "shared"), ErrCapacity) {
		t.Fatal("shared quota")
	}
	if c.AllowRPC(1, "other") != nil || c.AllowRPC(2, "other") != nil || !errors.Is(c.AllowRPC(2, "other"), ErrCapacity) {
		t.Fatal("global quota")
	}
	release, err := c.Acquire(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	granted := make(chan func(), 1)
	go func() {
		r, e := c.Acquire(ctx, 2)
		if e == nil {
			granted <- r
		}
	}()
	deadline := time.Now().Add(time.Second)
	for c.Status().Queued != 1 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if c.Status().Queued != 1 {
		t.Fatal("not queued")
	}
	release()
	select {
	case r := <-granted:
		r()
	case <-ctx.Done():
		t.Fatal("starved")
	}
	release, err = c.Acquire(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	blocked, stop := context.WithCancel(ctx)
	result := make(chan error, 1)
	go func() { _, e := c.Acquire(blocked, 2); result <- e }()
	stop()
	if err = <-result; err == nil {
		t.Fatal("cancel ignored")
	}
	release()
	if c.Status().Queued != 0 || c.Status().Running != 0 {
		t.Fatal(c.Status())
	}
}
func TestPriorityBurstYieldsToRoundRobin(t *testing.T) {
	p := DefaultPolicy()
	p.PlanningSlots = 1
	p.PerChainSlots = 1
	p.PriorityBurst = 1
	c := fixture(t, p)
	now := time.Now()
	for _, id := range []int64{1, 2} {
		e := evidence(id, now)
		if id == 1 {
			e.Rate.USDBound = big.NewRat(10, 1)
		}
		if err := c.Publish(c.Observe(id, hash(4), hash(5)), e, now); err != nil {
			t.Fatal(err)
		}
	}
	a, b := &waiter{chain: 1, ready: make(chan struct{})}, &waiter{chain: 2, ready: make(chan struct{})}
	c.chains[1].waiting = 1
	c.chains[2].waiting = 1
	c.queue = []*waiter{a, b}
	c.last = 1
	c.dispatch()
	if !a.granted || b.granted {
		t.Fatal("qualified priority not applied")
	}
	c.running = 0
	c.chains[1].running = 0
	a2 := &waiter{chain: 1, ready: make(chan struct{})}
	c.chains[1].waiting = 1
	c.queue = append(c.queue, a2)
	c.dispatch()
	if !b.granted || a2.granted {
		t.Fatal("priority burst starved round robin")
	}
}
func BenchmarkAllocate(b *testing.B) {
	c, _ := New(DefaultPolicy())
	_ = c.Register(1)
	_ = c.SetExposure(1, nil)
	now := time.Now()
	ep := c.Observe(1, hash(4), hash(5))
	for i := int64(1); i <= 100; i++ {
		e := evidence(1, now)
		e.ID = hash(i + 100)
		e.Route = hash(i + 200)
		_ = c.Publish(ep, e, now)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		c.Allocate(now)
	}
}
