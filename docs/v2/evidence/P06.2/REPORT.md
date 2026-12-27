# P06.2 Camelot Algebra mathematics and independent verification

Baseline `2dc26d536e109b5df1cb92de6b50a04b1e2614b2` on `feature/v2-p03-replay`. Additional paid RPC and live RPC use were zero. Protocol research used published documentation, upstream Git source and explorer evidence. Execution remains outside the scope of the offline quote factory.

## Protocol and deployment identity

The configured Arbitrum factory `0x1a3c9B1d2F0529D97f2afC5136Cc23e58f1FD35B`, router `0x1F721E2E82F6676FCE4eA07A5958cF098D339e18` and Quoter `0x0Fc73040b26E9bC8514fA028D998E73A254Fa76E` match the official Algebra V1.9 Directional Fees deployment list. Camelot independently names V1.9. The router interface comments now use that name. [Algebra deployment manifest](https://docs.algebra.finance/algebra-integral-documentation/overview-faq/partners/algebra-v1.9/camelot) · [Camelot V3 documentation](https://docs.camelot.exchange/protocol/amm-v3/)

The manifest points to upstream `direction-based-fee`. The reference uses commit `a45417ed5048c0a9ad3c673e41a00bb3c3880f6f` and that source's build configuration, Solidity 0.7.6, optimizer enabled with zero runs, metadata bytecode hash disabled. Independently compiled `AlgebraPool` creation code has Keccak-256 `6c1bebd370ba84753516bc1393c0d0a6c645856da55f5393ac8ab3d6dbc861d3`, an exact match for the official deployment manifest. The documented deployer `0x6Dd3FB9653B10e806650F107C3B5A0a6fF974F65` and the ABI-encoded WETH/USDT salt derive `0x7CcCBA38E2D959fe135e79AEBB57CCb27B128358`, independently identified in published on-chain receipt evidence. This establishes the reference creation identity for the sample. Historical runtime bytes and immutables at a canonical block remain unverified. Sourcify and Blockscout artifact requests returned HTTP 403. No distinct Camelot pool creation code was found for this identity. [Pinned upstream source](https://github.com/cryptoalgebra/AlgebraV1.9/tree/a45417ed5048c0a9ad3c673e41a00bb3c3880f6f/src/core) · [Sample WETH/USDT receipt](https://arbiscan.io/tx/0xe10829b6923984170715eee667ebe6281ee2fd22df896715dcf13c212ce8e0dd)

| Reference file | SHA-256 from the pinned checkout |
|---|---|
| `AlgebraPool.sol` | `95fea923ef80f86ae9c539696fe49f3f35f92e00b3da0a1f18a3ff5cc3a3458e` |
| `AdaptiveFee.sol` | `e1206e296fe4647bfb53df206f93ddc9743cf3d81afd8662a7298eb4d1be3346` |
| `DataStorage.sol` | `e36df6abcdd373b234fdeb2eacc79f18dbf18efaf9b927bafa1ac2b91100050b` |
| `DataStorageOperator.sol` | `81ffe2a2587542db98c29cf9b6d70973ffa9594c559d43ecb51421acadecb056` |
| Compiled `algebra-math.hex` ASCII runtime | `df6d868d05097a8fb3c4d37031cb8329574259470e77782d5faa06f36c37a55d` |

## Exact scope and fee state

The V1.9 price movement implementation uses a direction argument, uint16 fees in millionths and the Algebra exact-input target branch. The checked P06 token delta, price and liquidity primitives are shared where the verified formulas agree. Tick rows are indexed by raw tick numbers with 256 bits per signed row. The separately witnessed pool spacing limits position creation. Existing initialized ticks can survive a spacing change, so the Algebra witness uses raw bitmap spacing 1 even when permitted position spacing is 60. The offline result includes consumed input, output, total input fee, final price, tick, liquidity, applied directional fee, both pool fee values and timepoint index.

At the same uint32 timestamp as the last initialized timepoint, the pool selects the cached verified directional fee. At a different timestamp the reference first writes a timepoint, computes window averages, and latches new directional fees. The offline adapter requires independently verified post-write cumulative endpoints when that branch applies. It handles uint32 window time and uint16 index wrap, uint88 volatility and uint144 volume subtraction, window normalization, volatility division by 15, volume shift by 57 and the exact integer AdaptiveFee calculation. It rejects missing scope, endpoint proof, invalid configuration, a locked pool or an active external incentive.

Raw observation replay to produce that endpoint witness is an outstanding capability. A verifier must bind the pre-swap timestamp, tick, liquidity, timepoint index and previous timepoint, history bracketing the 86,400-second window, oldest-slot evidence, preceding in-block volume, and both operator configurations. The complete-pool fixture obtains the endpoints from original Solidity after its timepoint write. The Go adapter consumes the attestation and checks its scope and arithmetic. It does not publish an executable snapshot or subsequent transaction state. Virtual-incentive effects, fee-on-transfer paths, exact output, protocol fee settlement and chained state carry are outside this quote contract. This deployment's reference uses a DataStorageOperator and separate optional incentive contract. No Integral plugin mechanism is assumed.

`MarketSnapshot.BoundedOfflineAlgebraQuote` checks observed and applied hash and block number, verification, quarantine, deployment, chain and generation. Tick evidence uses the existing 128-word and 4,096-tick caps. Unknown rows fail closed. Fee evidence is scoped to the same pool, operator and snapshot. The quoter owns its prepared state, latches fee values during construction and caps its cache at 256 replies. Local evaluation has no RPC dependency.

## Independent execution and reproducibility

The original upstream contracts run on `@ethereumjs/evm@3.1.1` in local memory. Recreate the artifacts with `node docs/v2/evidence/P06.2/compile-algebra.cjs <pinned-checkout>/src/core <P06-node-tools-dir> <external-dir>/algebra.json`. Set `TITANARB_P062_REFERENCE_HEX` to the generated `algebra-math.hex`, `NODE_PATH` to the tool directory's node_modules, `TITANARB_P062_ARTIFACT` to `algebra.json` and `TITANARB_P062_NODE_TOOLS` to the tool directory. From `go/`, run `go test -timeout 45m -count=1 -v ./internal/dex ./internal/quotes -run '^TestAlgebraV19'`.

The math corpus seed is 60621. Full-pool seed 60622 is supplemented by boundary fixtures. The EVM setup mints positions across consecutive ticks and warms volume before the test swaps. Go comparisons check actual replies, including consumed input, output, price, tick, liquidity, both directional fee values and index. No on-chain Quoter samples were acquired in this phase.

Algebra matched all 1,000,000 swap-step cases including 4,736 matching reverts, and all 4,096 adaptive-fee cases. The final full-pool corpus matched all 606 cases including 90 reverts and 464 successful observation transitions with distinct directional fees. The fixture includes interior liquidity gaps and cases at 86,399 and 86,400 seconds. The snapshot integration check rejected a competing hash and traversal into a missing bitmap row.

The Uniswap baseline reran 1,000,000 steps. The shared-step revision independently matched 20,000 steps, 2,055 tick ratios and 2,700 full-pool cases, including 120 full-pool reverts. Go build, uncached unit and race tests, vet, and diff checks passed. Both full Go suites recorded 389 passes and nine skips. The additional final snapshot integration test passed separately. Offline Foundry recorded 40 passes and one skip with fork tests excluded.

## Local performance

The Windows amd64 benchmark used 200 waves per workload. Latencies are percentiles of wave averages over 512 uncached or fee observations and 1,024 cache hits. Zero means below the timer's measurement resolution. Benchmarks exclude EVM witness generation.

| Workload | Items/s | p50/p95/p99 µs | Bytes/item | Allocs/item |
|---|---:|---|---:|---:|
| Uncached quote, two tick crossings | 40,097 | 21.57/39.77/45.57 | 7,833 | 175 |
| Cache hit | 1,451,802 | < resolution/4.41/9.86 | 240 | 6 |
| Concurrent cache hit | 2,638,332 | 0.99/6.53/9.77 | 240 | 6 |
| Observation fee preparation, both directions | 246,598 | 2.99/19.58/21.54 | 776 | 41 |

Post-GC retention averaged approximately 138,635 bytes per full Algebra quoter across three rounds of 32 quoters with 256 replies each. The unchanged Uniswap workloads recorded 97,504 and 98,990 single-tick quotes/s, 58,577 and 52,917 multi-tick quotes/s, and 3,091,073 concurrent cache hits/s. Multi-tick token1 throughput was lower than the P06.1 sample of 63,532 quotes/s. Allocations per quote matched the P06.1 measurements. These workstation samples do not establish production performance.

## Remaining qualification

**AC00–AC06 remain BLOCKED.** Deployment-bound runtime, immutables and DataStorageOperator witnesses, an independent canonical observation replay path for post-write fee evidence, pinned deployed Quoter comparisons, and the required full-pool differential depth remain open. AC05 still requires seven days of shadow reconciliation. Proceed only with further P06 qualification when assigned. Revert this phase commit to roll back. The P05 journal schema remains compatible.
