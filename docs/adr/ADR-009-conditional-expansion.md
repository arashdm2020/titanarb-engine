# ADR-009 Conditional infrastructure and market expansion

## Status

Offline decision for P12. Retain Release A. AC12 remains BLOCKED for any
expansion. No measured, independently qualified candidate or separate owner
approval was supplied. No provider, venue, funding source or infrastructure
was activated or purchased.

## Decision

Keep the existing adapters, policy and execution boundaries. Compare one
provider, venue or funding change at a time against the same Release A build,
chain, policy and workload. Release B or C can only be considered for an
isolated infrastructure change. A new venue or funding source requires the
existing differential, security, fork, allowlist and replay review, affected
gate reruns, rollback readiness and separate policy approval. No comparison
authorizes configuration changes or signing.

The offline comparator uses matched block and work identities, nearest-rank
p95 latency intervals and conservative monthly costs. Monthly variable cost
is the mean observed per-event cost multiplied by the declared monthly event
count, rounded outward. Fixed costs must include applicable infrastructure,
storage, operations and other incremental commitments. Cost estimates and
monthly volume are assumptions requiring independent review. The comparator
uses the baseline lower bound and candidate upper bound for both savings and
latency improvement. It recommends review only when supplied policy limits
permit the measured trade-off. This arithmetic does not establish a causal
benefit or representative production performance.

## Evidence and limits

Existing M05 timings describe synthetic local work and cannot establish a
Release A versus B/C benefit. No comparable qualified infrastructure or
new-market measurements are available in the retained evidence. Marginal
production cost and benefit are therefore unknown. Keep A and revisit only
with P11 evidence, a separately authorized scope, matched measurements,
reviewed cost assumptions and the applicable AC12 evidence. No paid resources
are authorized by this decision.

## Offline procedure

From `go/`, run `go run ./cmd/titanarb-expansion -input comparison.json -scope`
to obtain the SHA-256 comparison scope. Supply a local JSON artifact for each
applicable existing requirement, named `<sha256>.json` in the artifact
directory. Each contains `Kind`, `Scope`, `Result` and `Reference`.
The reference identifies the independently reviewed source evidence. Record
the artifact digests in the input's `Artifacts` map and run
`go run ./cmd/titanarb-expansion -input comparison.json -artifacts <directory>`.

The input schema is defined in `go/internal/expansion/evaluate.go`. Use lowercase
hexadecimal SHA-256 identities, a 40-character build SHA, integer USD micros
and nanosecond intervals. `Work` identifies the same operation and inputs on
both sides. The input policy supplies the minimum sample count, monthly event
estimate, latency limits and maximum extra monthly cost before measurement.
The comparator checks artifact content hashes and scope. It cannot authenticate
the reviewer, establish the underlying evidence's truth or approve a release.
`REVIEW_CANDIDATE` is a request for independent owner review. `INCOMPLETE` and
`RETAIN_A` confer no authority. The tool has no network or activation path.

## Rollback

Retain the prior validated configuration and its revision. Any separately
authorized change must use existing scoped invalidation and rollback, preserve
pending intents and exposure, and revalidate affected dependencies before use.
No runtime configuration was changed in P12.
