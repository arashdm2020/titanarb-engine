# ADR-007 · Replaceable ordering adapter

Status **Proposed for owner review**
Recorded in P00 · R-12 · AC09

## Decision

Keep network ordering assumptions and bidding policy behind a distinct adapter at the approved submission boundary.

## Rejected alternatives

Embedding one bid formula throughout economics and execution couples both to a network regime with unverified activation and cost semantics.

## Baseline evidence

A09 describes source freshness and simulation. P00 has no verified deployed ordering regime or charged-tip samples. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Require official regime evidence and latency/cost measurements before relying on any ordering-dependent policy.
