package expansion

import (
	"errors"
	"strings"
	"testing"
)

func fixture() Input {
	h := func(c string) string { return strings.Repeat(c, 64) }
	b := Profile{Release: "A", Chain: 42161, BuildSHA: strings.Repeat("a", 40), PolicyHash: h("b"),
		Components:            map[string]string{"provider/infrastructure": h("c"), "venue/base": h("d")},
		FixedMonthlyUSDMicros: Interval{"10", "10"}}
	c := b
	c.Release = "B"
	c.Components = map[string]string{"provider/infrastructure": h("e"), "venue/base": h("d")}
	c.FixedMonthlyUSDMicros = Interval{"15", "15"}
	in := Input{DatasetSHA: h("f"), Baseline: b, Candidate: c, Policy: Policy{MinSamples: 2, MonthlyEvents: 10,
		MinLatencyGainNS: 10, MaxLatencyRegressionNS: 5, MaxExtraMonthlyUSDMicros: "15"},
		Artifacts: map[string]string{"replay": h("1"), "affected_gates": h("2"), "rollback": h("3")}}
	for _, id := range []string{"one", "two"} {
		in.BaselineSamples = append(in.BaselineSamples, Sample{id, h("4"), h("5"), Interval{"100", "110"}, Interval{"2", "3"}})
		in.CandidateSamples = append(in.CandidateSamples, Sample{id, h("4"), h("5"), Interval{"80", "90"}, Interval{"2", "3"}})
	}
	return in
}

func lookup(in Input) Lookup {
	return func(id string) (Artifact, error) {
		for kind, digest := range in.Artifacts {
			if digest == id {
				return Artifact{kind, Scope(in), "pass", "local-test"}, nil
			}
		}
		return Artifact{}, errors.New("missing")
	}
}

func TestCompareConservativeBounds(t *testing.T) {
	in := fixture()
	r, err := Evaluate(in, lookup(in))
	if err != nil || r.Status != "REVIEW_CANDIDATE" || r.ConservativeLatencyGainNS != "10" ||
		r.BaselineMonthlyUSDMicros != (Interval{"30", "40"}) || r.CandidateMonthlyUSDMicros != (Interval{"35", "45"}) ||
		r.ConservativeMonthlySavingUSDMicros != "-15" {
		t.Fatal(r, err)
	}
}

func TestInsufficientOrUnmatchedEvidence(t *testing.T) {
	for _, fault := range []string{"missing", "mismatch", "artifact", "scope", "multiple", "duplicate"} {
		in := fixture()
		switch fault {
		case "missing":
			in.CandidateSamples = in.CandidateSamples[:1]
		case "mismatch":
			in.CandidateSamples[0].Block = strings.Repeat("6", 64)
		case "artifact":
			delete(in.Artifacts, "rollback")
		case "multiple":
			in.Candidate.Components["venue/base"] = strings.Repeat("7", 64)
		case "duplicate":
			in.CandidateSamples[0].ID = "two"
		}
		get := lookup(in)
		if fault == "scope" {
			get = func(string) (Artifact, error) { return Artifact{"replay", "wrong", "pass", "local"}, nil }
		}
		r, err := Evaluate(in, get)
		if err == nil && r.Status == "REVIEW_CANDIDATE" {
			t.Fatal("accepted", fault, r)
		}
	}
}

func TestRetainAAndCostBenefit(t *testing.T) {
	in := fixture()
	in.Policy.MaxExtraMonthlyUSDMicros = "0"
	r, err := Evaluate(in, lookup(in))
	if err != nil || r.Status != "RETAIN_A" {
		t.Fatal(r, err)
	}
	in.Candidate.FixedMonthlyUSDMicros = Interval{"0", "0"}
	in.CandidateSamples[0].LatencyNS = Interval{"101", "103"}
	in.CandidateSamples[1].LatencyNS = Interval{"101", "103"}
	// Ensure cost savings are conservative even with interval uncertainty.
	in.CandidateSamples[0].VariableUSDMicros = Interval{"0", "0"}
	in.CandidateSamples[1].VariableUSDMicros = Interval{"0", "0"}
	r, err = Evaluate(in, lookup(in))
	if err != nil || r.Status != "REVIEW_CANDIDATE" || r.ConservativeMonthlySavingUSDMicros != "30" {
		t.Fatal(r, err)
	}
}

func TestVenueRequiresSpecificEvidence(t *testing.T) {
	in := fixture()
	in.Candidate.Release = "A"
	in.Candidate.Components = map[string]string{"provider/infrastructure": strings.Repeat("c", 64),
		"venue/base": strings.Repeat("d", 64), "venue/new": strings.Repeat("8", 64)}
	r, err := Evaluate(in, lookup(in))
	if err != nil || r.Status != "INCOMPLETE" {
		t.Fatal(r, err)
	}
	for _, kind := range []string{"differential", "security", "fork", "allowlist"} {
		in.Artifacts[kind] = strings.Repeat("9", 64)
	}
	// Each digest identifies one document, so use unique fixture digests.
	for i, kind := range []string{"differential", "security", "fork", "allowlist"} {
		in.Artifacts[kind] = strings.Repeat(string(rune('a'+i)), 64)
	}
	r, err = Evaluate(in, lookup(in))
	if err != nil || r.Status != "REVIEW_CANDIDATE" {
		t.Fatal(r, err)
	}
}
