# ADR-008 · Atomic execution boundary

Status **Proposed for owner review**
Recorded in P00 · R-11/13 · AC09/AC10/AC11

## Decision

Preserve the allowlisted Aave same-asset repayment boundary and keep signer access confined to approved live submission. Require verification of the deployed version and contract invariants before promotion.

## Rejected alternatives

Residual inventory or cross-asset settlement expands the approval and accounting surface. Enabling a signer in replay would invalidate mode separation.

## Baseline evidence

A13 records source controls. Live code hashes, roles, allowlists and balance-delta evidence are unavailable. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Require defensive invariant verification and independent review. Roll back future operation to read-only if readiness or policy enforcement fails.
