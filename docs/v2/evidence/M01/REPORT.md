# M01 implementation and integration checkpoint

Branch `feature/v2-modular-architecture`. Previous checkpoint `d8f05ca4282f4a034e9afc3402dec10cc56c2f6e`. Candidate is the commit containing this report.

## Implemented

The daemon optionally loads a chain-scoped runtime via `TITANARB_RUNTIME_PROFILE`. The context owns a canonical state journal namespace, RPC client, stop flag and local authorized configuration operations. The daemon uses its RPC client and canonical state. Secret references resolve through the host environment. A constant-time token comparison protects inspection, update, rollback and stop operations. No operation grants signing or broadcast authority.

RPC replacement probes each enabled HTTP endpoint for chain ID and head, checks relative head lag within the proposed set, and atomically routes new calls to the replacement. Existing calls complete on their old client. Global read budgets and concurrency slots are retained. Matching quota groups retain their counters; quota changes require a scoped restart. Configuration changes activate only after successful probing. Rollback revalidates the previous revision.

An offline integration test starts two contexts with independent loopback JSON-RPC fixtures. It verifies namespace isolation, unauthorized update rejection, wrong-chain rejection, actual provider replacement, rollback, scoped stop and continued reads on the other chain.

## Acceptance

**AM01 BLOCKED.** The offline context test covers HTTP routing and context isolation, but full daemon initialization against two complete market configurations has not been demonstrated. The optional profile path still depends on legacy daemon configuration validation and WebSocket setup. Provider priority, per-provider timeout, capability metadata and WebSocket registry reload are not fully wired. A single proposed endpoint has no independent freshness reference. The scoped stop is checked by the daemon polling loop; immediate cancellation and operator control transport remain unqualified. No live execution is authorized.

## Validation

Local Go 1.26.4, offline module resolution. From `go/`, build, uncached unit tests, race tests and vet passed. After the final observer propagation correction, the focused runtime integration test passed under the race detector. Offline Foundry passed 42 and skipped 2 fork suites. Diff check passed. The existing P09 planning benchmark measured 4.524 ms/op, 288,534 B/op and 5,977 allocations/op over 20 synthetic fixtures. This is not a measured isolation overhead comparison.

Live blockchain RPC 0. Expenditure USD 0. AC09 remains BLOCKED. M02 and P10 have not started.

## Remaining work and rollback

Complete the provider and WebSocket configuration integration and independent freshness reference, remove legacy bootstrap dependencies, and validate both full daemon configurations and immediate scoped shutdown. Measure incremental overhead against the existing fixture baseline. Revert the candidate commit to roll back without rewriting history. Preserve journals and unresolved nonce reservations.
