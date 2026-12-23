# P03-B2.1b dataset readiness

**Validation complete. B2.2 readiness NO. AC03 BLOCKED.** Baseline `6b8d79cb026ea4f739510ade7221314db0d188cd`. All captured data is provisional. No full-day acquisition or transaction-index reconstruction started.

## Frozen UTC window and universe

Arbitrum One, chain `42161`, **[2024-09-04 00:00:00Z, 2024-09-07 00:00:00Z)**. SolidRPC located the boundaries by numeric binary search. Ankr returned the same adjacent headers. The offline window verifier recomputed both providers' header hashes, verified each predecessor link, and checked that every predecessor is timestamped `23:59:59Z` and every first block `00:00:00Z`. Exact hashes, parent hashes and times are in the [verified window](window.json).

| UTC boundary | Previous height | First at midnight | Use |
|---|---:|---:|---|
| Sep 4 | 249817810 | 249817811 | Training starts |
| Sep 5 | 250161128 | 250161129 | Validation starts |
| Sep 6 | 250503734 | 250503735 | Held-out test starts |
| Sep 7 | 250846779 | 250846780 | Exclusive end witness |

The 1,028,969 included blocks are partitioned into 343,318 training, 342,606 validation and 343,045 held-out blocks. Keep canonical block and transaction order, including quiet blocks. The market remains the pinned WETH/USDC.e Uniswap V3 pool `0xc31e54c7a869b9fcbecc14363cf510d1c41fa443`. Include all its swap logs, using canonical block hash, transaction hash and log index for deduplication. Retain multiple swaps per transaction and repeated senders. Other markets and unavailable economic inputs remain explicit exclusions from supported comparisons. Preserve token identities and record uncovered intervals and exclusion counts. No ordering-regime claim or cross-venue opportunity universe is inferred. [Predeclared pilot plan](../P03-B2.1/PLAN.md)

## Economic inputs and causal validity

The [historical profile](economic-profile.json) defines 24 hash-pinned reads with source identities. Both providers returned identical results for all 72 reads across the three midnight samples. The integrated capture also verified all three samples on SolidRPC and mirrored the first on Ankr with an identical inner record checksum. `replay economics` emits block-end inputs separately from landed receipt outcomes. Missing optional reads retain an explicit unknown marker. Transport failure or inconsistent canonical evidence stops capture. No numeric or latest-state fallback is used.

| Input | September 4 / 5 / 6 opening blocks |
|---|---|
| WETH, native ETH and ARB USD rates | Fresh at all three, using historical Chainlink round timestamps and the 3,600-second replay freshness bound taken from the existing P01 default. The profile also requires a usable sequencer status. |
| Native USDC and USDT USD rates | Oracle bytes agreed, but all six observations were stale and unavailable for decisions. Native USDC was 6,818–6,854 seconds old. USDT was 58,828–58,855 seconds old. USDC.e remains separate, with token metadata only. |
| Token metadata and market identity | ERC-20 decimals verified for WETH/ARB (18) and native USDC/USDC.e/USDT (6). Pool token identities and `slot0()` were pinned. |
| L2 base fee, wei per child gas | 27,647,000 / 10,000,000 / 10,000,000, from verified canonical headers. |
| L1 base fee estimate, wei per parent gas | 8,521,222 / 43,666,286 / 48,146,134, from hash-pinned ArbGasInfo. This is a unit price. |
| Aave V3 total flash premium and Uniswap V3 fee | 5 bps and 500 pips at all three snapshots. |
| Observed L2 execution and L1 data charges | Both components were available for all 11 unique midnight receipts. L1 equivalent gas comes from the Nitro receipt extension. Total gas agrees with the committed cumulative gas delta. The split uses receipt effective gas price, and Ankr corroborated the seven first-day receipt records. Outcome components remain outside decision estimates. |

For one retained zero-value landed pool transaction, both endpoints agreed on exact sender/calldata `gasEstimateComponents` at canonical parent block **250000057**. They returned 155,208 total child-equivalent gas, including 20,706 for L1, with child base fee 10,000,000 wei and parent base-fee estimate 32,818,139 wei. Both rejected a deliberately unknown block hash. The existing capture path also acquired the exact call successfully, and offline verification matched both returned values. `NitroRouteFeeAt` uses only the matching captured sender, destination and calldata in the current view, delegates fee arithmetic to P01 and leaves calibration unset. This sample establishes the read path. It leaves candidate-wide historical calldata coverage, route calibration and fresh stablecoin rates outstanding. [Chainlink historical data](https://docs.chain.link/docs/historical-price-data) · [Sequencer feed semantics](https://docs.chain.link/data-feeds/l2-sequencer-feeds) · [Arbitrum fee components](https://docs.arbitrum.io/arbitrum-essentials/how-to-estimate-gas)

## Nitro commitments

The narrow codec reconstructs the six Nitro typed body envelopes `0x64`, `0x65`, `0x66`, `0x68`, `0x69` and `0x6a`. Standard EVM bodies use go-ethereum. Verification recomputes transaction hashes and the ordered root, checks receipt types and canonical identities, then reconciles receipt commitments and logs. Unknown types and the Classic `0x78` wrapper with hash override fail closed.

The retained 12-block activity sample and four unique new blocks verified **135 transaction bodies across 16 unique blocks**. Live and retained evidence covers `0x0` (59), `0x2` (58), `0x6a` (16), `0x68` (1) and `0x69` (1). The in-window retryable sample is block `249818237`, pinned by both providers. Deposit, unsigned and contract encodings (`0x64`–`0x66`) have independent byte-vector fixture coverage and no live sample in this run. The route-parent recapture overlaps the retained activity input. [Nitro field layouts](https://github.com/OffchainLabs/go-ethereum/blob/260bc5dcbd5a16925d7e26145577b2612f30f428/core/types/arb_types.go) · [Nitro hashing and trie encoding](https://github.com/OffchainLabs/go-ethereum/blob/260bc5dcbd5a16925d7e26145577b2612f30f428/core/types/transaction.go)

## Acquisition and credit budget

Live validation used **387 of 500 items** (261 SolidRPC, 126 Ankr) at up to 2 items/s per provider, with retries disabled. This includes a corrected initial request shape and a retryable filter trial before the frozen window. No HTTP 429 was observed. The workstation's path in Iran established read capability at this cap. Sustained account rates, tariff overrides, credit balances and production throughput from the intended foreign environment remain unverified.

The B2.1a baseline of **6.18M items, 77.9 GB, 0.331 live blocks/s and 61.69 mock blocks/s** covered a narrower profile. Current budgeting uses two headers, block receipts, hash-filtered logs and 24 reads per block, plus chain checks at 103 proposed 10,000-block shard starts. That is **28,811,235 primary items** before retries. The illustrative Ankr budget is **201,543 items** for a header every six blocks, two shard anchors per shard and one full profile comparison per 1,000 blocks, conservatively counting overlaps. A 10% recovery reserve raises the two budgets to **31,692,359** and **221,698**. Duration below is the primary item-rate floor, excluding disk stalls and provider latency.

| Sustained primary items/s | Primary acquisition floor |
|---:|---:|
| 2 | 166.7 days |
| 10 | 33.3 days |
| 75 | 4.45 days |
| 120 | 2.78 days |
| 300 | 26.7 hours |
| 500 | 16.0 hours |

Finishing in 24 hours needs **333.5 primary and 2.34 secondary items/s**, or about **366.8 and 2.57** with the recovery reserve. Published SolidRPC default PAYG counts one response unit per billable method, including batch members, and lists 300 items/s and $4 per million. The primary projection is $115.24 before reserve. Ankr's published EVM HTTPS rate is 200 credits per method, or 40.31M credits and approximately $4.03 for the secondary projection. These are tariff scenarios, with no purchases or confirmed account capacity. [SolidRPC published limits](https://solidrpc.io/docs/getting-started#limits-at-a-glance) · [Ankr HTTPS pricing](https://www.ankr.com/docs/rpc-service/pricing/)

The added state and receipt fields consumed about 3.7 kB/block in the sampled opening blocks. Applied to the B2.1a full-block projection, a primary copy is roughly **81.7 GB**. Budget **105 GB** for one copy and working margin, and **210 GB** for two copies on separate storage, excluding any future wider market inputs. Each shard needs pinned start/end hashes, existing immutable per-block checkpoints on hard-link-capable storage, streamed offline verification, durable copies and a checksum manifest. On interruption verify the contiguous prefix and recheck the last committed canonical height before resume. Account for gaps, mismatches and orphaned partial data before merging shard manifests.

## Reproduction and remaining work

Raw samples, plans, RPC counts and test logs are under `%LOCALAPPDATA%/TitanArb/replay/p03-b21b-6b8d79c/`. Raw `boundary-headers.json` SHA-256 `3e858bb30cadcdfdcc67e944bc0d4c33d13ae3d810d283ccd8c585f203d8fe94`. `economic-sample.json` SHA-256 `a3aa11668ccd1d42d387dd90c6f174a4448ed16ff49d4ced33b3e9f500d9ad0e`. `route-probe-result.json` SHA-256 `9f22100b159e953078676633c112b73e6a48a5dce7d91c323fa78643e2a080a5`. From `go/`, use `go run ./cmd/replay window -boundaries PATH`, `go run ./cmd/replay verify -dataset PATH` and `go run ./cmd/replay economics -dataset PATH` offline. The acquisition plans use `full_blocks: true` and the checked-in profile. Revert this scoped commit to withdraw the new verification and the resume cursor. Raw captures remain external.

`go build ./...`, `go test -count=1 -json ./...`, `go test -race -count=1 -json ./...` and `go vet ./...` passed. Unit and race suites each recorded 329 passing test/subtest events and three existing Python and Anvil skips. The focused tests exercised UTC inclusivity and provider disagreement, stale/missing/future prices, exact route call binding, six Nitro byte vectors, unsupported encodings, receipt/body type reconciliation, EVM portability and deterministic replay. The offline verifier accepted the retained and new captured records.

**Remaining blockers:** fresh independent price observations for the intended stablecoin coverage, calibrated and time-aligned route fee evidence beyond the one calldata sample, and a verified sustainable credit/rate budget. Preserve any uncovered observations as unknown. B3 and later promotion gates are unchanged.
