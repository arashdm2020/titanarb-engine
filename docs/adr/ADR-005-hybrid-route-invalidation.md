# ADR-005 · Hybrid route invalidation

Status **Proposed for owner review**
Recorded in P00 · R-09 · AC07

## Decision

Preserve a full-scan reference and use dependency-based incremental invalidation when it meets equivalence and fairness gates.

## Rejected alternatives

Always scanning scales with the whole universe. Incremental-only evaluation removes the independent reference for cache invalidation.

## Baseline evidence

A06 and A07 identify current quote budgeting and dirty state primitives. There is no measured full-scan crossover. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Test non-pool dependencies and reorg invalidation. Retain a repeatable comparison on identical universe, state and policy.
