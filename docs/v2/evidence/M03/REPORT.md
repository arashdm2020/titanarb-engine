# M03 — Universal routing and funding independence

Baseline `73c7b742d699a8872d863c9c764a5626f5dd6f44`, branch `feature/v2-modular-architecture`. Tested source/test tree `eadf91c17aca4b8c8be0aed4d3fb8f1527409912` before this report and cursor updates. The commit containing this report is the final candidate.

## Implementation

- The chain-scoped, schema-1 funding registry identifies providers, deployments, adapter versions, assets, raw capacity bounds and enablement. Quarantined and disabled providers are excluded. The immutable source identity binds the registry revision. Aave V3 retains the existing P01 premium calculation. The separate offline credit fixture has a flat plus amount-dependent charge and deferred settlement, and cannot prepare an execution request.
- Funding evidence binds source, revision, chain, canonical block, policy, provenance, expiry, capacity and dependency coverage. The sizing interval intersects available liquidity, policy and risk caps, configured limits and asset caps. Shared funding/trading pool dependencies fail closed. P01 computes the same expected and conservative net values for every source; the existing optimizer is unchanged.
- Physical route identity binds chain, funding **asset** and ordered directed pool/deployment edges. The candidate binds the separate funding source. Execution plans additionally bind funding revision, repayment, routing policy, snapshot, economic frame and exact request. Legacy journal records remain readable.
- Configured routing limits filter the actual graph traversal by asset, intermediate, protocol and deployment. Pool reuse is forbidden. The graph supports bounded storage up to eight hops for explicitly capable callers; the installed executor permits two through four, and runtime configuration rejects larger requests. Work, candidate and memory limits return incomplete status with a resumable cursor.
- The daemon loads these registries through the existing validated revision path. Changes retire the affected scoped worker and invalidate its publications; rollback revalidates the previous revision. The planner compares conservative net values for the same route and frame, with deterministic candidate-ID ties, and defers incomplete comparisons. Analysis-only sources cannot produce execution plans.
- The installed execution binding is restricted to the Aave V3 callback and existing executor ABI. Qualification must independently establish the destination's lender identity and adapter compatibility. Successful reconciliation checks the authenticated execution event's actual repayment against the plan's conservative obligation. No contract or execution authority was added.

## Offline acceptance

| Requirement | Evidence |
|---|---|
| AM03 1–3, AP-05 | `TestFundingSelectionAndRevision` sizes a common route under Aave and an independent credit fixture. Changing fees changes the analytical winner; a credit winner remains non-executable. Two simulated Aave deployments exercise the executable-source ranking. |
| AM03 4, 8–9 | `TestFundingModelsAndRevisionSafety` covers deactivation, old revision, expiry, bounds, source mismatch, shared dependencies and settlement limits. Scoped config changes retire the worker. |
| AM03 5–7, AP-04 | `TestFundingIndependentRoutesAndBoundedPolicy` checks two source identities per route, both directions, five-hop synthetic traversal, pagination, intermediate filtering and executor rejection. `TestBoundedVariableHopEconomicQuotes` independently checks 2–5 hop integer economic outputs with a linear quote fixture. Existing independent 2–4 hop graph oracle tests remain in the suite. |
| AM03 10–12 | `TestDaemonMarketRegistryUpdateRollback` exercises authorized daemon config update/rollback and invalid limits. `TestDaemonFundingAndRoutingPolicies` configures the actual daemon, ingests offline state and observes 2, 4 and 0 indexed candidates as provider count and hop policy change. Runtime integration exercises sizing and planning with test authorities. The default daemon evidence authority remains unavailable; the credit fixture cannot execute. |
| AP-06 / AC09 | Algebra live tick/observation/fee qualification remains unavailable. No deployment or production execution qualification is inferred from fixtures. |

## Validation and performance

Go 1.26.4, Windows amd64, local toolchain and offline module resolution. From `go/`, `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go vet ./...` passed. Focused funding, route, runtime and daemon tests passed. `forge test --offline --summary` passed 42 tests with two fork/integration skips. `git diff --check` passed. Optional Go fork and external-reference fixtures were not supplied; no live checks were run.

Existing benchmarks were run against the baseline Git archive and the candidate on the same Windows i3-4170 host, with offline modules and identical commands. Values are single runs and are sensitive to host load.

| Benchmark | Baseline | M03 |
|---|---:|---:|
| Local sizing, 100 iterations | 154,521 ns/op; 33,410 B/op; 1,036 allocs/op | 144,352 ns/op; 34,896 B/op; 1,059 allocs/op |
| Integrated planning, 20 iterations | 4.428 ms/op; 287,336 B/op; 5,973 allocs/op | 4.850 ms/op; 299,696 B/op; 6,126 allocs/op |
| Sparse 35-pool enumeration, 5 iterations | 39,100 ns/op; 2,584 B/op; 5 allocs/op | 43,600 ns/op; 4,835 B/op; 21 allocs/op |
| Dense 90-pool enumeration, 5 iterations | 37.326 ms/op; 6,819,896 B/op; 16 allocs/op | 37.179 ms/op; 8,135,771 B/op; 38 allocs/op |

The dense fixture retains 18,468 candidates. Candidate source indices avoid storing a full source hash per candidate; the candidate hash still binds the source. The wider bounded edge array increases dense enumeration allocation by about 19%. Planning was about 10% slower in this single sample. These measurements do not establish production throughput.

## Limitations and rollback

Only the existing Aave executor has a reviewed execution binding. New mechanisms need a separately reviewed adapter, callback/settlement security and deployment qualification. Funding evidence and calibrated costs must be supplied by an independently qualified authority; registration alone cannot supply them. M04 and production qualification remain separate. AC09 stays BLOCKED.

Revert the M03 commit to restore the prior code and configuration reader. Revalidate the previous configuration before activation. Preserve all durable journals, in-flight reservations and recovery state; do not delete or reinterpret them.

No live RPC, expenditure, signing, broadcasting or deployment occurred.
