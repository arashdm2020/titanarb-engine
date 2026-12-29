// Package expansion compares one proposed R-14 change with Release A using
// local evidence. It cannot change configuration or authorize execution.
package expansion

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"sort"
	"strings"
)

type Interval struct {
	Low, High string
}

// Costs are USD micros. Component keys identify a single provider, venue or
// funding source and values identify its pinned configuration.
type Profile struct {
	Release               string
	Chain                 int64
	BuildSHA, PolicyHash  string
	Components            map[string]string
	FixedMonthlyUSDMicros Interval
}

type Sample struct {
	ID, Block, Work   string
	LatencyNS         Interval
	VariableUSDMicros Interval
}

// Policy limits are supplied by the reviewer. No economic thresholds are
// inferred from the candidate's results.
type Policy struct {
	MinSamples, MonthlyEvents, MinLatencyGainNS, MaxLatencyRegressionNS uint64
	MaxExtraMonthlyUSDMicros                                            string
}

type Input struct {
	DatasetSHA                        string
	Baseline, Candidate               Profile
	Policy                            Policy
	BaselineSamples, CandidateSamples []Sample
	Artifacts                         map[string]string // requirement name to local SHA-256
}

// Artifact describes a locally retained result. Scope binds it to the full
// comparison. A recorded pass still requires independent owner review.
type Artifact struct {
	Kind, Scope, Result, Reference string
}

type Lookup func(sha256 string) (Artifact, error)

type Report struct {
	Scope, Status, Change, Reason                                 string
	Samples                                                       uint64
	BaselineP95NS, CandidateP95NS                                 Interval
	BaselineMonthlyUSDMicros, CandidateMonthlyUSDMicros           Interval
	ConservativeLatencyGainNS, ConservativeMonthlySavingUSDMicros string
	Artifacts                                                     map[string]string
}

func hexID(s string, size int) bool {
	b, err := hex.DecodeString(s)
	return err == nil && len(b) == size && hex.EncodeToString(b) == s && strings.Trim(s, "0") != ""
}

func integer(s string) (*big.Int, bool) {
	if len(s) == 0 || len(s) > 78 {
		return nil, false
	}
	n, ok := new(big.Int).SetString(s, 10)
	return n, ok && n.Sign() >= 0 && n.BitLen() <= 256 && n.String() == s
}

func bounds(i Interval) (*big.Int, *big.Int, error) {
	lo, a := integer(i.Low)
	hi, b := integer(i.High)
	if !a || !b || lo.Cmp(hi) > 0 {
		return nil, nil, errors.New("invalid nonnegative interval")
	}
	return lo, hi, nil
}

// Scope excludes artifact references to avoid a circular digest. It includes
// the measurements, identities, policy and workload.
func Scope(in Input) string {
	in.Artifacts = nil
	raw, _ := json.Marshal(in)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func change(b, c Profile) (string, error) {
	if b.Release != "A" || (c.Release != "A" && c.Release != "B" && c.Release != "C") ||
		b.Chain <= 0 || b.Chain != c.Chain || b.BuildSHA != c.BuildSHA || !hexID(b.BuildSHA, 20) ||
		b.PolicyHash != c.PolicyHash || !hexID(b.PolicyHash, 32) || len(b.Components) == 0 ||
		len(b.Components) > 4096 || len(c.Components) > 4096 {
		return "", errors.New("incompatible comparison profiles")
	}
	valid := func(p Profile) bool {
		for k, v := range p.Components {
			kind, id, ok := strings.Cut(k, "/")
			if !ok || id == "" || len(k) > 128 || (kind != "provider" && kind != "venue" && kind != "funding") || !hexID(v, 32) {
				return false
			}
		}
		return true
	}
	if !valid(b) || !valid(c) {
		return "", errors.New("invalid component identity")
	}
	var changed []string
	for k, v := range b.Components {
		if c.Components[k] != v {
			changed = append(changed, k)
		}
	}
	for k := range c.Components {
		if _, ok := b.Components[k]; !ok {
			changed = append(changed, k)
		}
	}
	if len(changed) != 1 || c.Components[changed[0]] == "" {
		return "", errors.New("compare exactly one addition or replacement")
	}
	if c.Release != "A" && changed[0] != "provider/infrastructure" {
		return "", errors.New("infrastructure change must be isolated")
	}
	return changed[0], nil
}

type measurement struct {
	block, work            string
	lo, hi, costLo, costHi *big.Int
}

func samples(in []Sample) (map[string]measurement, error) {
	out := make(map[string]measurement, len(in))
	for _, s := range in {
		if s.ID == "" || len(s.ID) > 128 || !hexID(s.Block, 32) || !hexID(s.Work, 32) {
			return nil, errors.New("invalid sample identity")
		}
		if _, ok := out[s.ID]; ok {
			return nil, errors.New("duplicate sample")
		}
		lo, hi, err := bounds(s.LatencyNS)
		if err != nil || lo.Sign() == 0 {
			return nil, errors.New("invalid latency interval")
		}
		cl, ch, err := bounds(s.VariableUSDMicros)
		if err != nil {
			return nil, err
		}
		out[s.ID] = measurement{s.Block, s.Work, lo, hi, cl, ch}
	}
	return out, nil
}

func summarize(m map[string]measurement, fixed Interval, events uint64) (Interval, Interval, *big.Int, *big.Int, error) {
	fl, fh, err := bounds(fixed)
	if err != nil {
		return Interval{}, Interval{}, nil, nil, err
	}
	var lo, hi []*big.Int
	cl, ch := new(big.Int), new(big.Int)
	for _, s := range m {
		lo, hi = append(lo, s.lo), append(hi, s.hi)
		cl.Add(cl, s.costLo)
		ch.Add(ch, s.costHi)
	}
	sort.Slice(lo, func(i, j int) bool { return lo[i].Cmp(lo[j]) < 0 })
	sort.Slice(hi, func(i, j int) bool { return hi[i].Cmp(hi[j]) < 0 })
	// Nearest-rank p95. Sample count is bounded by the caller.
	idx := (95*len(lo)+99)/100 - 1
	n, count := new(big.Int).SetUint64(events), big.NewInt(int64(len(lo)))
	cl.Mul(cl, n).Quo(cl, count).Add(cl, fl)
	ch.Mul(ch, n).Add(ch, new(big.Int).Sub(count, big.NewInt(1))).Quo(ch, count).Add(ch, fh)
	return Interval{lo[idx].String(), hi[idx].String()}, Interval{cl.String(), ch.String()}, cl, ch, nil
}

// Evaluate produces an advisory report only. Missing or unmatched evidence
// never yields a candidate for review.
func Evaluate(in Input, lookup Lookup) (Report, error) {
	r := Report{Scope: Scope(in), Status: "INCOMPLETE", Artifacts: in.Artifacts}
	key, err := change(in.Baseline, in.Candidate)
	if err != nil {
		return r, err
	}
	r.Change = key
	p := in.Policy
	cap, ok := integer(p.MaxExtraMonthlyUSDMicros)
	if !hexID(in.DatasetSHA, 32) || !ok || p.MinSamples == 0 || p.MinLatencyGainNS == 0 || p.MonthlyEvents == 0 ||
		len(in.BaselineSamples) > 100000 || len(in.CandidateSamples) > 100000 {
		return r, errors.New("invalid comparison policy or dataset")
	}
	b, err := samples(in.BaselineSamples)
	if err != nil {
		return r, err
	}
	c, err := samples(in.CandidateSamples)
	if err != nil {
		return r, err
	}
	if len(b) != len(c) || uint64(len(b)) < p.MinSamples {
		r.Reason = "insufficient matched samples"
		return r, nil
	}
	for id, x := range b {
		y, exists := c[id]
		if !exists || x.block != y.block || x.work != y.work {
			r.Reason = "sample identity mismatch"
			return r, nil
		}
	}
	r.Samples = uint64(len(b))
	var bl, bh, cl, ch *big.Int
	r.BaselineP95NS, r.BaselineMonthlyUSDMicros, bl, bh, err = summarize(b, in.Baseline.FixedMonthlyUSDMicros, p.MonthlyEvents)
	if err != nil {
		return r, err
	}
	r.CandidateP95NS, r.CandidateMonthlyUSDMicros, cl, ch, err = summarize(c, in.Candidate.FixedMonthlyUSDMicros, p.MonthlyEvents)
	if err != nil {
		return r, err
	}
	blo, _ := integer(r.BaselineP95NS.Low)
	chi, _ := integer(r.CandidateP95NS.High)
	gain := new(big.Int).Sub(blo, chi)
	saving := new(big.Int).Sub(bl, ch)
	r.ConservativeLatencyGainNS, r.ConservativeMonthlySavingUSDMicros = gain.String(), saving.String()
	required := []string{"replay", "affected_gates", "rollback"}
	if !strings.HasPrefix(key, "provider/") {
		required = append(required, "differential", "security", "fork", "allowlist")
	}
	for _, kind := range required {
		id := in.Artifacts[kind]
		if lookup == nil || !hexID(id, 32) {
			r.Reason = "missing artifact: " + kind
			return r, nil
		}
		a, err := lookup(id)
		if err != nil || a.Kind != kind || a.Scope != r.Scope || a.Result != "pass" || a.Reference == "" {
			r.Reason = "unverified artifact: " + kind
			return r, nil
		}
	}
	// Require either measured latency improvement within the cost limit, or
	// cost savings within the permitted latency regression.
	extra := new(big.Int).Sub(ch, bl)
	regression := new(big.Int).Neg(gain)
	if (gain.Cmp(new(big.Int).SetUint64(p.MinLatencyGainNS)) >= 0 && extra.Cmp(cap) <= 0) ||
		(saving.Sign() > 0 && regression.Cmp(new(big.Int).SetUint64(p.MaxLatencyRegressionNS)) <= 0) {
		r.Status, r.Reason = "REVIEW_CANDIDATE", "measured case merits separate owner review"
	} else {
		r.Status, r.Reason = "RETAIN_A", "conservative benefit does not meet supplied policy"
	}
	_ = bh
	_ = cl
	return r, nil
}

func (r Report) String() string { return fmt.Sprintf("%s %s: %s", r.Status, r.Change, r.Reason) }
