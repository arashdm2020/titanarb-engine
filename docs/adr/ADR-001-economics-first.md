# ADR-001 · Economics first

Status **Proposed for owner review**
Recorded in P00 · R-02/03 · AC01

## Decision

Establish a shared economics boundary before optimizing market coverage or runtime latency. Retain the current call sites as integration points and use identical price and fee fixtures across them.

## Rejected alternatives

Tuning capacity first would measure more decisions against inconsistent fee units. Independent converters would preserve drift.

## Baseline evidence

The P00 register confirms duplicate conversion and separate thresholds in A01–A03. The size of production impact remains unmeasured. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Policy migration and rounding can change candidate eligibility. Require versioned inputs and before/after detector, sizing and pipeline comparisons.
