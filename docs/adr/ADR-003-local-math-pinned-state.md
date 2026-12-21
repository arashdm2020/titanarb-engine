# ADR-003 · Local math on pinned canonical state

Status **Proposed for owner review**
Recorded in P00 · R-07/08 · AC05/AC06

## Decision

Build local quote support against versioned, complete state and retain pinned external references for differential validation and final verification.

## Rejected alternatives

Remote quotes on every candidate consume provider budget. Approximate spot outputs cannot establish precise execution amounts.

## Baseline evidence

A07 and A09 identify current dirty acknowledgement and remote or numbered read paths. P00 has no differential or state-completeness distributions. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Support each venue version only after state and rounding parity. Incomplete state needs explicit readiness handling.
