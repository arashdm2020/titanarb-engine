# P06 exact local AMM mathematics

Baseline `ebb97da1183d52d37f837dcab48bf9a68acfa43a` on `feature/v2-p03-replay`. Additional spend and live RPC use were zero. The new quote factory is for offline snapshot evaluation.

| Version and source | Implemented behavior and evidence boundary |
|---|---|
| Uniswap V3 Core `1.0.0` | Exact-input fixture adapter for the pinned upstream npm archive. Configured Arbitrum addresses and ABIs identify the venue family. Deployed runtime versions, immutables and pinned Quoter results remain unverified. |
| Camelot Algebra | The configured Camelot interfaces establish the no-fee-field exact-input router and the `globalState()` pool read. They do not bind the implementation, tick layout, spacing, directional/dynamic fee algorithm, plugin configuration, or time-dependent observations. The separate Algebra adapter returns an explicit unsupported result. |

Uniswap V3 uses Q64.96 price, signed ticks, uint128 active liquidity, signed int128 liquidity transitions and fees in millionths. The tested factory defaults are 500/10, 3000/60 and 10000/200 for fee/spacing. The full pool used 10000/200. Coverage inherits P05's bitmap limits, which exclude full-domain witnesses for spacing 1 and 10. Exact output, fee-on-transfer tokens and deployed callback/transfer behavior are outside the local quote interface. Fee amount is the total charged by swap steps.

Checked integer code covers 512-bit multiplication intermediates, uint256 quotients, rounding-up division, TickMath, SqrtPriceMath, SwapMath and LiquidityMath. The adapter handles both directions, empty bitmap words, initialized ticks, liquidity gaps, price limits and partial consumption. The quote owns its output and cannot mutate the published state. Validation binds the canonical hash, chain, deployment, generation, pool, source archive identity, fixed fee and complete tick witness. The offline factory requires tick evidence anchored to the quoted block. There is no RPC dependency in the local quote path. A cache holds at most 256 replies per immutable snapshot quoter, with direction, amount and price limit forming the per-quote key. Recreate the quoter for each snapshot identity.

## Reproducible reference

The upstream `@uniswap/v3-core@1.0.0` archive SHA-256 is `b74cf691f3713a6d6add72d861b5678c7bf2609ad8a0f53730e544e8e92d9928`. `Reference.sol` delegates to the original Solidity libraries. Compiling with `solc@0.7.6` and optimizer runs 200 gives the ASCII `reference.hex` SHA-256 `01d63d12771d1ed220cb201a51e2788eec53b609401bad867e450a77c9f9fed2`. `PoolReference.sol` drives the unmodified packaged factory and pool in an isolated local EVM. [Upstream source and artifacts](https://www.npmjs.com/package/@uniswap/v3-core/v/1.0.0)

In an external working directory, run `npm pack @uniswap/v3-core@1.0.0`, extract it into `package/`, and install `solc@0.7.6 @ethereumjs/evm@3.1.1 @ethereumjs/util@9.1.0`. Run `node docs/v2/evidence/P06/compile-reference.cjs <reference-directory>` from the repository root. Set `TITANARB_P06_REFERENCE_HEX` to the generated absolute path. From `go/`, run `go test -timeout 35m -count=1 -v ./internal/dex ./internal/quotes -run 'TestV3SolidityReference|TestLocalV3PoolReference'`. Inputs and large result streams use test temporary directories. The seed is 60601.

The full pool corpus has 2,188 cases with 32 matching reverts and zero mismatches. It combines 140 boundary cases and 2,048 cases from seed 60602. It compares consumed input, output, final price, tick and liquidity against the unmodified pool. It includes zero and one-unit inputs, extreme positive int256 inputs, signed crossings, sparse liquidity, and invalid or boundary price limits. Separate Go tests cover checked division and liquidity failures, missing coverage, version rejection, cache ownership, and cancellation.

The independent Solidity harness matched all four output fields including fees across 1,000,000 seeded exact-input swap steps, and matched 2,055 tick ratios including both endpoints. There were zero mismatches and zero step reverts in the valid step domain. The full run took about 845 seconds. Step cases are distinct from full swaps. There were zero Camelot differential cases and zero deployed Quoter comparisons.

Go build, uncached unit and race suites, vet, targeted integration and `git diff --check` passed. The two full Go suites each recorded 384 passes including subtests and six skips. The reference tests run separately with their compiled fixtures. The remaining skips require a Python parity reference, two local Anvil configurations, and a captured parent witness. `forge test --offline --no-match-path '*Fork*'` reported 40 passes and one skip from the offline integration suite.

The Windows amd64 benchmark used `go test ./internal/quotes -run '^$' -bench '^BenchmarkLocalV3' -benchtime=200x`. Latency percentiles are over 200 monotonic wave averages of 512 quotes, or 1,024 for cache hits. Reference verification and snapshot acquisition were outside the benchmark. The cache hit workloads reused the same snapshot and key. The miss case cleared the cache per evaluation. Each quote made zero RPC calls.

| Workload | Quotes/s | p50 / p95 / p99 µs | Bytes/quote | Allocations/quote | Crossings/quote |
|---|---:|---:|---:|---:|---:|
| Single tick, token0 in | 31,998 | 28.7 / 49.1 / 64.1 | 15,739 | 285 | 0 |
| Single tick, token1 in | 28,013 | 30.7 / 59.2 / 89.8 | 16,555 | 281 | 0 |
| Multiple ticks, token0 in | 22,235 | 37.6 / 70.0 / 236.0 | 19,980 | 378 | 2 |
| Multiple ticks, token1 in | 17,822 | 39.8 / 134.2 / 283.3 | 21,116 | 378 | 2 |
| Cache miss | 37,006 | 25.4 / 39.6 / 50.6 | 17,675 | 322 | 0 |
| Cache hit | 320,063 | 2.9 / 4.9 / 9.8 | 1,936 | 37 | 0 |
| Concurrent cache hit | 381,808 | 9.8 / 16.0 / 23.0 | 1,936 | 37 | 0 |

Measured cache workloads had 0% or 100% hit rates respectively. Dynamic fee throughput is unavailable because the Algebra version gate rejects that path. These measurements describe the offline fixture and development workstation.

**AC00–AC06 remain BLOCKED.** Deployment-bound code and tick witnesses, pinned Quoter comparisons, and AC06 full-swap coverage are outstanding. Camelot requires independent version, fee-state and parity evidence before local quotes can be enabled. The offline handoff is `market.MarketSnapshot.OfflineV3Quote` and `quotes.Local.QuoteExactInput`. Rollback is a revert of this source-only phase. The resume cursor stays on P06 qualification.
