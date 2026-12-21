# ADR-004 · Hybrid trade sizing

Status **Proposed for owner review**
Recorded in P00 · R-10 · AC08

## Decision

Use a certified solver for proven classes and bounded deterministic search for remaining supported classes. Recheck candidate feasibility using exact evaluation.

## Rejected alternatives

A single linear grid can undersample the domain. A universal concavity assumption would exceed the available proof.

## Baseline evidence

A04–A05 establish the current sample ranking and first-pass admission. Sizing uplift and optimum gaps remain unmeasured. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Compare against bounded exhaustive references and record the coverage and proof limits of large-domain comparisons.
