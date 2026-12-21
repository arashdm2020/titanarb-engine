# ADR-006 · Causal replay and promotion gates

Status **Proposed for owner review**
Recorded in P00 · R-05/13 · AC03/AC10

## Decision

Pin replay state and policy to information available at decision time. Use a separate outcome pass for later observations and retain the independent reference workload.

## Rejected alternatives

Retrospective best-case scoring can leak future prices and state. Live trade counts alone leave eligibility and missed-opportunity denominators unknown.

## Baseline evidence

A12 and the historical shadow comparison expose incomplete evidence. No checksum-backed replay capture was available at P00. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Promotion requires explicit coverage, timing assumptions, and an owner-reviewed decision using reproducible data.
