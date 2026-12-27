# P06.3-SW sparse Algebra observation witnesses

Baseline `ae26f34bc1a7407c1b0ffdcb73598ac7425e650f` on `feature/v2-p03-replay`. The report commit identifies the delivered revision. Offline implementation complete. AC05 and AC06 remain BLOCKED. Deployment qualification and P07 readiness are both NO. Live blockchain RPC items and additional expenditure were zero.

## Implementation and trust boundary

`go/internal/dex/algebra_sparse.go` adds deterministic slot planning, bounded replay and a prepared fee witness. `algebra_observation.go` shares the verified interpolation primitive and retains full-ring replay. `go/internal/quotes/algebra.go` adds explicit sparse admission to the existing bounded offline quote constructor. The sparse, full-history and legacy update inputs are mutually exclusive when sparse evidence is supplied. Existing execution eligibility is unchanged. The other Go changes are the sparse tests and benchmarks, observation oracle checks, and quote fixture and oracle checks. The roadmap now records this prerequisite.

Reference source is Algebra V1.9 Directional Fees at `a45417ed5048c0a9ad3c673e41a00bb3c3880f6f`. Reviewed DataStorage's write, previous-tick and average-tick calculation, binary search, interpolation and averages, plus DataStorageOperator and AdaptiveFee. Source SHA-256 values are `e36df6abcdd373b234fdeb2eacc79f18dbf18efaf9b927bafa1ac2b91100050b` (DataStorage), `81ffe2a2587542db98c29cf9b6d70973ffa9594c559d43ecb51421acadecb056` (operator) and `e1206e296fe4647bfb53df206f93ddc9743cf3d81afd8662a7298eb4d1be3346` (AdaptiveFee). Runtime identities still require deployment evidence.

- Planning requests the next missing index and proves neither provenance nor completeness. Preparation requires a trusted external verifier for the exact input and evidence record. The verifier must independently establish canonical chain, deployment, pool and operator runtime identity, block hash, generation, slot contents, current index, timestamp, tick and liquidity, fee configurations and preceding in-block volume in the block-end simulation context. The caller must provide stable inputs during verification. The prepared object retains no slot map or mutable integers.
- The verifier must also establish contiguous initialization and strictly ordered occupied slots with an unambiguous timestamp epoch relative to the anchor. An authenticated slot read or proof establishes a slot value. The global invariant requires separate evidence, such as a verified initialization and transition history or verified state and runtime evidence establishing the invariant. The implementation supplies the verifier boundary. This milestone supplies controlled fixture verifiers and no production verifier or canonical attestation.
- The latest slot and next initialization bit determine the pre-write bounds. A new timestamp uses the preceding slot for active tick reconstruction when initialized, the pre-write oldest and any 86,400-second bracket for average tick, and the next oldest when a full-ring write evicts a slot. The post-write window uses the new endpoint and the surviving oldest or bracket. When the timestamp is unchanged, quote admission reuses the anchored current fees. Both directional fee configs are required for new fees. Missing or inconsistent evidence, unsupported identities and unverified transaction-index state cannot admit a sparse quote.
- Supports partial and full rings, index and timestamp wrap, exact targets, interpolation, 86,400-second boundaries, same-timestamp replay and virtual writes under the verifier's invariants. Cumulative arithmetic preserves int56, uint160, uint88 and uint144 wrapping and the upstream division order. A successful sparse quote is bounded offline evidence. Block-end data supports simulation at the pinned block state only. It cannot establish earlier transaction prestate.
- Lookup uses at most 16 midpoint iterations per search, two searches and 69 unique slots, including up to five fixed slots. The checked slot map and scalar widths bound work and allocations. The prepared value can be reused only at the identical anchor. No cross-block cache or automatic fallback acquisition was added. Full-ring replay remains explicitly available when complete independent evidence exists. Local quote execution issues zero remote requests.

## Verification

Windows amd64, Go 1.26.4. `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...` with CGO and LLVM MinGW, and `go vet ./...` passed. Final targeted unit and race checks plus build and vet passed after the bounded deployment-string ownership adjustment. Offline Foundry 1.7.1 `forge test --offline --no-match-path '*Fork*'` reported 40 passes and one integration setup skip. Live fork tests and unrelated differential corpora were excluded. Linux/VPS was unnecessary for this change.

Use the [P06.3 oracle build and environment](../P06.3/REPORT.md#reproduction) with Solidity 0.7.6, optimizer enabled with zero runs, metadata bytecode hash disabled, and unmodified pinned source. Observation runtime ASCII SHA-256 is `33c796f75606d8b24212bb654c6069dc5b2b7744cffc0d95d68abc122a531018`. From `go/`:

~~~text
go test ./internal/dex -run 'TestAlgebraV19Observation|TestAlgebraSparse' -count=1 -v
go test ./internal/quotes -run '^TestAlgebraV19PoolReference$' -count=1 -v
go test ./internal/dex ./internal/quotes -run 'TestAlgebraSparse|TestAlgebraReplayHistory' -bench 'BenchmarkAlgebraSparse' -benchmem -count=1
~~~

- Observation seed 60631, 2,000 eight-transition sequences and one dedicated wrap fixture. Sparse and full replay agreed on complete start and end timepoints, duration, index and averages. All 2,000 sequence digests covering 16,000 transitions and the wrap digest agreed with Solidity. The Solidity wrap fixture seeds only the four slots used for its short lookback.
- Pool seed 60622 and fixed boundary cases produced 4,446 Solidity comparisons, including 90 matching reverts, 4,304 successful observation updates and 4,304 successful directional fee states. Sparse and full successful quotes matched exactly. No unexplained mismatches. Deployed Quoters were outside these comparisons.
- The separate Go boundary grid covers 36 full-reference comparisons including 65,535 and 65,536 slots, rotated ring identities, timestamp overflow and cumulative widths near wrap. Large-ring interpolation in that grid is Go-reference coverage. Adversarial fixtures reject missing slots, missing or rejected attestation, malformed widths and brackets, oversized witnesses and mismatched identity or generation. Unsupported provenance is excluded from parity counts.

## Performance and acquisition bounds

Controlled full-ring fixture with 38 unique slots and 25 midpoint iterations. The final Windows run measured 22.84 ms, 11.06 MB and 393,353 allocations for full replay. Iterative cold planning with in-memory fixture acquisition took 370 µs, 382 KB and 1,776 allocations. Preparation including replay, fee calculation and the fixture verifier took 24.16 µs, 13.1 KB and 176 allocations. Prepared reuse took 19.43 ns with zero allocations. These timings exclude external state verification. The prepared object and fixture deployment string occupied 223 B by struct size plus string payload, excluding allocator rounding and the shared quote engine. Retained deployment strings have a 256-byte cap. Warm quote measurements were approximately 1.54M full and 1.16M sparse quotes/s, both 240 B and six allocations per quote. The earlier concurrent-load run reversed the ranking. Both use the same quote kernel, and these runs do not establish a throughput difference. The optional quote cache is the existing local cache.

Conditional planning envelope for the prior four-pool sample assuming two Algebra pools, one getter per slot per provider and no retries. Provider split is SolidRPC/Ankr. State proof and ordering acquisition, if needed, require separately bounded counts.

| Category | Primary | Secondary |
|---|---:|---:|
| Chain/headers | 5 | 5 |
| Runtime code | 12 | 0 |
| Associations | 12 | 4 |
| Core/config from DQ | 24 | 8 |
| Bitmap/ticks | 96 | 32 |
| Observation context, including operator configs and volume | 8 | 8 |
| Sparse observation slots, two pools at 69 each | 138 | 138 |
| Quoter comparisons | 96 | 0 |
| **Conditional subtotal** | **391** | **195** |

Subtotal **586 items**, or **462** with both pools matching the measured 38-slot fixture. Separate storage reads or proofs can increase this count. The previous 454 items are not demonstrated sufficient. Runtime, topology, timestamp epoch and volume evidence must be verified before an executable sample budget can be set. Two-provider agreement is not evidence of backend independence. Request counts are distinct from billing units.

## Billing, blockers and rollback

Owner dashboard observations dated December 27, 2026. SolidRPC active Free, 10,000 daily responses, zero displayed usage, 10 calls/s and burst 50, PAYG inactive, HTTP 402 on exhaustion, midnight UTC reset. Ankr Freemium, zero displayed API Credits, zero displayed usage with usage data syncing, no periodic payments, monthly renewal displayed as January 1, 2027. These are owner-supplied dashboard observations. Method weights and failed request rules, endpoint-to-account mapping and usable Ankr allowance remain unverified. Reconfirm current conditions and obtain approval of the frozen sample and zero-charge limits before acquisition. No billing settings changed.

Next establish a reproducible independent verifier of canonical deployment and ring invariants for the selected pools, resolve remaining billing evidence, then seek approval for a bounded acquisition and pinned Quoter comparisons. AC05 shadow reconciliation and outstanding AC06 deployment and corpus evidence remain required. Roll back by reverting the P06.3-SW commit as a unit. The existing full-ring path requires no data migration or server rollback.
