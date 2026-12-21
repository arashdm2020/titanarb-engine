# ADR-002 · Pluggable RPC, Nitro and feed ingestion

Status **Proposed for owner review**
Recorded in P00 · R-06/14 · AC04/AC12

## Decision

Use commercial RPC as the initial source behind capability-aware interfaces. Keep Nitro and feed ingestion conditional on measured benefit. Require canonical reconciliation for every input.

## Rejected alternatives

A dedicated Nitro node from day one adds operations and spend before a baseline. Feed-only ingestion cannot supply canonical completeness on its own.

## Baseline evidence

A10 confirms managed RPC selection, budgets and cooldown. No matched provider or alternative-infrastructure measurements are available. [P00 baseline](../v2/evidence/P00/BASELINE.md) · [Audit register](../v2/evidence/P00/AUDIT_REGISTER.md)

## Consequences

Record head skew, queueing and quota account mapping before comparing paths. Require owner review of infrastructure spend.
