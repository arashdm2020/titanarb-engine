# ADR-010 · AC03 equivalent production evidence

Status **Proposed for owner approval**

## Context

The owner authorized preparation of the existing AC03 alternative described in
the acceptance criteria. Historical research still lacks the complete causal
dataset and independent transaction-index evidence. This proposal does not
accept AC03 or authorize live execution.

## Proposed decision

For the existing Release A scope, evaluate the following evidence package.
Keep original AC03 research status blocked until its requirements are met.
The owner must approve the equivalence decision and its actual evidence before
it can support downstream acceptance.

| Existing assurance | Evidence required for the proposed equivalent route |
|---|---|
| Causal information boundary | Pin policy, state and observations at decision time. Isolate outcome data in a later pass and demonstrate no future access in either the decision or reference. |
| Independent comparator | Compare the V2 decision, eligibility and sizing with an independently implemented pinned reference on the same inputs. Record denominators, mismatches, exclusions and uncertainty. |
| Canonical replay | Authenticate the block and relevant state independently, reproduce targeted transitions and reconcile receipts. Require independently verified transaction-index balances and storage for every pre-state-dependent claim, including preceding transitions and system effects. |
| Execution parity | Use reproducible authorized pinned fork and receipt comparisons for exact calldata, fees, funding and outcomes. Record unsupported cases explicitly. |
| Representative coverage | Collect representative no-send shadow observations with eligible, selected and missed-opportunity denominators, market and regime coverage, ordering evidence, and independent reference comparisons. Preserve timing and censoring limitations. |
| Economic decision | Calibrate costs to actual ordering and receipt evidence, include cost scenarios and break-even sensitivity, and obtain the owner GO/NO-GO decision. Unknown values remain unknown. |

## Omitted research claims

The proposed release package does not establish market-wide competitor survival,
competition attribution, cross-network generalization, or walk-forward historical
profitability over three complete UTC days. These require the original research
dataset, independent pre-state and research methods. They are outside the
proposed bounded Release A decision and remain unqualified. No synthetic sample
or provider agreement substitutes for representative evidence.

## Consequences

The current retained sample establishes commitments relative to a provider
header only. Independent finality, complete execution witnesses, reference
coverage, representative shadow, calibrated costs and owner approval remain
missing. AC03 and dependent gates remain blocked. All other existing acceptance
criteria and separate live authorizations remain applicable.

## Review and rollback

Review the evidence mapping and exclusions with the owner. If declined, retain
the original AC03 route. This proposal changes no runtime policy or permissions.
