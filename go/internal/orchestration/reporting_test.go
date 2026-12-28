package orchestration

import (
	"math/big"
	"testing"
	"time"
)

func TestReportingRevisionIsPresentationOnly(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	p := DefaultPolicy()
	c := fixture(t, p)
	a, b := evidence(1, now), evidence(2, now)
	ea, eb := c.Observe(1, hash(4), hash(5)), c.Observe(2, hash(4), hash(5))
	if err := c.Publish(ea, a, now); err != nil {
		t.Fatal(err)
	}
	if err := c.Publish(eb, b, now); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		currency, rate, want string
		precision            int
	}{
		{"USD", "1", "2.00", 2}, {"EUR", "5/4", "1.60", 2}, {"IRR", "1/500000", "1000000", 0},
	} {
		p.Reporting = &ReportingPolicy{Currency: tc.currency, Precision: tc.precision, USDPerUnit: tc.rate,
			Source: "offline fixture", Revision: hash(10), ObservedAt: now, MaxAgeSeconds: 60}
		if err := c.Update(p); err != nil {
			t.Fatal(err)
		}
		if c.Current(1, hash(4), hash(5)) != ea || c.Current(2, hash(4), hash(5)) != eb {
			t.Fatal("reporting changed execution epoch")
		}
		ranked := c.Allocate(now)
		if len(ranked) != 2 || ranked[0].USD != "2" || ranked[1].USD != "2" {
			t.Fatal(ranked)
		}
		reports := c.ReportSelections(ranked, now)
		if len(reports) != 2 || !reports[0].Available || reports[0].Amount != tc.want || reports[1].Amount != tc.want {
			t.Fatal(reports)
		}
		for _, at := range []time.Time{now.Add(-time.Second), now.Add(61 * time.Second)} {
			if got := c.ReportSelections(ranked, at); got[0].Available || got[0].Amount != "" {
				t.Fatal(got)
			}
		}
	}
	bad := p
	r := *p.Reporting
	r.USDPerUnit = "0"
	bad.Reporting = &r
	if c.Update(bad) == nil {
		t.Fatal("accepted invalid valuation")
	}
	if err := c.Rollback(); err != nil {
		t.Fatal(err)
	}
	if c.Inspect().Policy.Reporting.Currency != "EUR" || c.Current(1, hash(4), hash(5)) != ea {
		t.Fatal("report rollback altered execution")
	}
	if _, err := Report(big.NewRat(1, 1), nil); err == nil {
		t.Fatal("missing rate accepted")
	}
}
