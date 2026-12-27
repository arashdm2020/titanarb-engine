# P06.3 deployment qualification and differential closure

Baseline `778f87aa6b1a38aed099feb66eeecfdec676446b`, Windows amd64, Go 1.26.4, Intel i3-4170 (4 logical processors). Offline implementation and reference checks only. No live RPC, expenditure, execution enablement, or deployment. AC05 and AC06 remain **BLOCKED**. The tested tree is the scoped change in this commit.

## Observation replay

`dex.AlgebraReplayObservation` reproduces the pinned V1.9 Directional Fees DataStorage write and window averages using pre-write slots, timestamp, tick, liquidity and preceding in-block volume. It validates widths, chronological order, index/oldest consistency and copies mutable integers. The ring is limited to 65,536 points. A full ring overwrites the oldest slot and advances the index modulo 2^16. Time wraps modulo 2^32; cumulative widths are int56, uint160, uint88 and uint144. Interpolation follows the source's division order and signed truncation. The quote bridge binds the separately attested history, both fee configurations and volume to chain, deployment, pool, operator, hash and generation. No post-write endpoint is used in the new full-pool comparison. Legacy externally attested updates remain available for bounded offline use and do not qualify deployment.

The history's verification flag is an **input trust boundary**. A caller must independently verify every slot, the next-slot initialization bit, pool inputs, both configurations and pre-swap in-block volume at the same canonical state. This code does not obtain or prove those inputs. For transaction-index state, prior transactions must also be accounted for. A block-end read alone cannot establish that prestate. Missing evidence remains unsupported.

The original [pinned DataStorage](https://github.com/cryptoalgebra/AlgebraV1.9/blob/a45417ed5048c0a9ad3c673e41a00bb3c3880f6f/src/core/contracts/libraries/DataStorage.sol), [operator](https://github.com/cryptoalgebra/AlgebraV1.9/blob/a45417ed5048c0a9ad3c673e41a00bb3c3880f6f/src/core/contracts/DataStorageOperator.sol) and AdaptiveFee hashes are in P06.2. The independent Solidity harness imports that unmodified library. Its digest covers each exact endpoint and both averages. Seed 60631 exercises 2,000 eight-step sequences, including timestamp wrap, repeated timestamps, interpolation and the 86,400-second boundary. A separate Solidity-seeded wrap case checks index 65535 to 0 with the correct oldest slot. The pool corpus independently compares reconstructed endpoints, directional fees and swap results.

## Deployment and ABI

The [Uniswap Arbitrum deployment list](https://developers.uniswap.org/docs/protocols/v3/deployments/v3-arbitrum-deployments) and [Algebra Camelot manifest](https://docs.algebra.finance/algebra-integral-documentation/overview-faq/partners/algebra-v1.9/camelot) match the addresses in `config/arbitrum.json`. Uniswap's original deadline-bearing router selector is `414bf389`, and QuoterV2 is `c6a5026a`. Camelot's directional router is `bc651188` and its Quoter V1-shaped call is `2d9ebd1d`. The P06.2 Camelot adapter encodes the deadline, no fee tier, and a uint160 limit. Local compiled router interfaces and Uniswap Quoter ABI match the pinned upstream interfaces. The Algebra Quoter returns amount and directional fee.

Address lists, source interfaces, creation code and CREATE2 derivation do **not** establish deployed runtime identity. No canonical runtime or immutable/storage proofs were available. Sourcify v2 and repository artifact requests returned HTTP 403. No independently verified free RPC allowance was supplied, so no live RPC was initiated. Required evidence includes canonical runtime/code hashes for factories, deployer, pool, router, Quoter and operator; pool immutable/token/fee/spacing and incentive witnesses; state and Quoter transcripts at the same pinned hash. Provider quota and authorization must be verified before any read-only requests.

The offline `TestPinnedDeployedQuoterWitness` consumes an independently SHA-256-pinned external JSON fixture, a canonical header RLP, runtime bytes and hash, snapshot, call targets, calldata and return data. It checks amounts and Uni final price/tick count or Algebra directional fee. The external acquisition manifest must establish chain identity, canonicality, runtime at the target address and the actual hash-pinned call transcript. The test cannot establish these from a self-asserted manifest. Revert checks compare disposition only. No deployed comparisons were executed.

## Resource bounds and measurements

Full ring replay is O(65,536) time and memory, plus binary-search lookups. Each timepoint occupies two Solidity storage words. A cold full-ring witness requires up to 65,536 getter calls or 131,072 storage reads, plus pool/operator/configuration and canonicality checks. Batching may reduce HTTP exchanges without reducing billable items. Historical caching must be hash-bound. Pre-swap volume may require a storage proof or independently reconstructed preceding swaps. No acquisition was measured. Quotes themselves make zero RPC calls.

Offline replay preparation with GOMAXPROCS=1 measured 6.21 µs / 1,920 B / 52 allocations for one point, 29.18 µs / 17,520 B / 247 allocations for 64, 707.31 µs / 435,824 B / 6,199 allocations for 2,048, and 31.79 ms / 9,438,832 B / 196,662 allocations for 65,536 (100 iterations except 3 for the maximum). Post-GC retained output averaged 336,400 B at 2,048 and 9,437,616 B at 65,536 over three iterations. With two logical processors, 1,000 operations at 64 points measured 25.50 µs/op serial and 13.76 µs/op parallel. These are preparation costs, not quote latency or network performance. Each concurrent replay owns its output.

Uniswap multi-right comparison used five alternating runs of 100 waves × 512 quotes, GOMAXPROCS=1 with the benchmark shell pinned to one logical processor. Reference work ran on another processor. Baseline `2dc26d5` median 30,284 quotes/s (range 25,280–30,897); current median 30,370 (24,521–31,065). Median wave-average p50/p95/p99 were 31.61/58.12/70.06 µs baseline and 31.62/58.18/72.31 µs current. Approximately 6,144 B and 136 allocations/quote in both. The earlier 63,532 to 52,917 observation was not reproduced as a consistent relative regression under these conditions. Absolute rates differ from the earlier workstation runs. Percentiles are of wave averages, not individual quotes.

Algebra quote benchmark at GOMAXPROCS=2, 100 waves, measured 21,128 uncached quotes/s, 1,020,775 cache hits/s and 1,234,031 concurrent hits/s. Uncached p50/p95/p99 wave averages were 40.03/80.69/121.85 µs; about 7,833 B and 175 allocations per quote. Fee-only preparation measured 168,906 items/s. These are local fixture observations.

## Reproduction

Use the P06 and P06.2 reference setup and the pinned Algebra checkout from P06.2. The Uniswap periphery ABI archives `@uniswap/v3-periphery@1.0.0` and `1.4.4` have SHA-256 `45418a7c4a29b7e4346797ac829429f7d18d1e9a69b1e5fad42a4e3f0403470c` and `7177174c4b8c66bd1d61e7c4127ee15e95f851edfb1a65ee8225b6ab4f818bd7`. The compiled observation runtime ASCII SHA-256 is `33c796f75606d8b24212bb654c6069dc5b2b7744cffc0d95d68abc122a531018`. The swap reference hashes are in P06 and P06.2.

From the repository root, with external paths substituted for the arguments:

```text
node docs/v2/evidence/P06.3/compile-observation.cjs <algebra-src-core> <node-tools> <external>/observation.hex
node docs/v2/evidence/P06.3/compile-abi.cjs <algebra-src> <node-tools> <external>/algebra-abi.json
forge build --offline
forge build interfaces/IQuoterV2.sol --offline
node docs/v2/evidence/P06.3/verify-abi.cjs out <external>/algebra-abi.json <uniswap-1.4.4-package>
```

Set `TITANARB_P063_OBSERVATION_HEX`, `TITANARB_P062_NODE_TOOLS`, `TITANARB_P062_REFERENCE_HEX`, `TITANARB_P062_ARTIFACT`, `TITANARB_P06_REFERENCE_HEX` to the corresponding external artifacts and `NODE_PATH` to the tools' node_modules. From `go/`:

```text
go test -timeout 50m -count=1 -v ./internal/dex ./internal/quotes -run '^(TestV3SolidityReference|TestAlgebraV19SolidityReference|TestAlgebraV19Observation.*|TestLocalV3PoolReference|TestBoundedV3PoolReferences|TestAlgebraV19PoolReference)$'
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
```

Offline Foundry `forge test --offline --no-match-path '*Fork*'` reported 40 passes and one skip. `git diff --check` passed. The optional pinned deployed witness test skipped without an external fixture and digest. Set `TITANARB_P063_QUOTER_FIXTURE` and `TITANARB_P063_QUOTER_SHA256` only after independent verification. Its Go test defines the fixture schema.

The final `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...` and `go vet ./...` all passed. Optional reference tests skip in the ordinary suite without their external artifacts and were executed separately as listed below. No fork or live RPC tests were run.

## Differential results and gates

| Independent reference category | Comparisons | Matching reverts | Unexplained mismatches |
|---|---:|---:|---:|
| Uniswap swap steps, seed 60601 | 1,000,000 | 0 | 0 |
| Uniswap tick ratios, seed 60601 | 2,055 | 0 | 0 |
| Uniswap full pools, seeds 60602 and 60611 + spacing | 9,612 | 120 | 0 |
| Algebra swap steps, seed 60621 | 1,000,000 | 4,736 | 0 |
| Algebra AdaptiveFee, seed 60621 | 4,096 | 0 | 0 |
| Algebra observation, seed 60631 | 16,000 | 0 | 0 |
| Algebra observation index wrap | 1 | 0 | 0 |
| Algebra full pools, seed 60622 and boundaries | 4,446 | 90 | 0 |
| Deployed pinned Quoter | 0 | 0 | Unverified |

The Algebra pool corpus includes 4,304 successful observation transitions and directional fee states. Uniswap includes 320 cases per spacing 1, 10, 60 and 200 plus 8,332 other full-pool cases. Distinct swap-step, tick, fee, observation and full-pool counts are never added together to claim an acceptance gate. The stratified on-chain Quoter subset and deployment-bound state remain missing, so AC06 is **BLOCKED**. AC05 continuous shadow reconciliation remains outstanding.

The first full Go test run under concurrent reference workloads failed `TestP04SharedQuotaAndReserve` because all three requests went to the same endpoint. The uncached suite passed on rerun. No RPC infrastructure code was changed. A first Algebra reference invocation lacked the Node module search path; the corrected run passed. The first build command used an invalid shell wildcard; `go build ./...` passed.

## Rollback and next task

Revert this commit to restore the previous offline adapter and reference tests. No journal schema or deployed configuration changes. Resume P06.3 with independently verified runtime, immutables, tick/observation witnesses and stratified pinned Quoter comparisons. AC00–AC06 remain BLOCKED. P07 is not authorized by these offline results.
