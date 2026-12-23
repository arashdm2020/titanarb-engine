# P03-B2.1a acquisition architecture optimization

**Implementation complete. B2.2 readiness NO. AC03 BLOCKED.** Baseline `6be9a1c01e44e08764792bb30e0c823ffb916cdd`. The [previous pilot](../P03-B2.1/REPORT.md) measured 0.317 blocks/s and projected 6.18 million items, 48.5 GB and roughly 38 days for its narrower record format.

## Acquisition path

- The existing `replay capture` entry point retains sequential operation by default. `-archive` enables provider capability profiles, an item-rate limit, separate HTTP and in-flight item limits, role-based hash-pinned method routing, and method-scoped batching. A shared physical item budget includes retries and secondary reads. Provider 429 responses impose a bounded-attempt cooldown with `Retry-After` honored. Transport failures are reported separately and require checkpoint resume. Per-call timeouts and the optional capture deadline cancel waiting and active workers. Response bytes and the uncommitted height window have explicit caps.
- Workers fetch and verify concurrently. The writer validates parent links and commits a contiguous prefix in order. Even a completed later block holds its slot until commit. Resume checks the immutable record checksums and rechecks the last saved canonical height. File inventory streams in bounded pages. Identical state call arguments at one hash share an immutable per-block result, and the canonical reread always reaches the provider. Receipt commitment validation runs once in the capture path and again on offline verification.
- Opt-in `full_blocks` persists canonical headers and indexed transaction bodies from the first block request. The transport still rereads the numbered canonical header and optionally compares it with a secondary. The verifier recomputes full header hashes, checks transaction membership and order against receipt and header reads, and verifies the transaction trie for the standard EVM codec. Nitro-specific transaction encodings remain unqualified for independent transaction-root reconstruction. Named historical state calls can carry source IDs. The pilot retains pool and token state, header fee fields and receipt evidence. A complete historical pricing, gas and funding input manifest remains outstanding.

## Live comparison at 2 items/s per provider

On 2026-12-23 UTC, four runs captured the same 12 blocks at heights 250000055–250000066 with the same full-block plan and two archive state reads. All four passed offline verification and produced dataset digest `3daddf2d95f3bb448294d7982a19646eb00f5da2aa7c2f85233637affc776032`. Results describe the development workstation's Internet path in Iran. HTTP round-trip includes network and provider time. Account capacity and production latency from the intended foreign environment remain unverified.

| Transport / workers | Blocks/s | RPC items / HTTP exchanges | HTTP p50 / p95 / p99 (ms) | Avg. client wait / decode (ms/exchange) | Checkpoint (ms/block) |
|---|---:|---:|---:|---:|---:|
| SolidRPC sequential, no batch | 0.327 | 73 / 73 | 165 / 327 / 779 | 306 / 1.7 | 12.9 |
| SolidRPC four workers, no batch | 0.331 | 73 / 73 | 166 / 325 / 615 | 1,556 / 2.5 | 10.9 |
| SolidRPC four workers, mixed batches of two | 0.311 | 73 / 49 | 158 / 342 / 751 | 2,594 / 3.3 | 13.8 |
| SolidRPC state batches of two with Ankr header checks | 0.313 | 77 / 65 | 166 / 295 / 633 (SolidRPC) | 2,145 / 1.1 (SolidRPC) | 17.6 |

The live benchmark used **296 items in 260 HTTP exchanges**, including four Ankr items. No 429, response or transport errors were observed. Ankr checked chain ID and three canonical headers. Its four HTTP samples were 149/550/550 ms at p50/p95/p99. At this rate ceiling four unbatched workers yielded **1.01×** the equivalent sequential throughput. Mixed batching reduced HTTP exchanges by **33%**, with identical JSON-RPC item count at **6.08 items per block** including startup. Concurrent waits overlap and their summed durations exceed wall time. Sampled process CPU was 0.50–0.98 s and peak working set 21.6–62.1 MB across the four runs. Each record copy occupied 908,238 bytes (75.7 kB/block, 23.5–25.1 kB/s). Relative to the 605,535-byte B2.1 activity sample, full-block provenance adds 50% storage for these same blocks. These brief observations establish working capabilities at the authorized cap. They provide no sustained limit, quota, billing or production qualification.

## Controlled local benchmarks

The benchmark runs the acquisition code against a local HTTP mock with 32 blocks, two pinned calls per block and a high mock item budget. Fixed delays model service latency. The loss case drops one response by closing the connection, and the throttle case returns one 429 with `Retry-After: 1`. These are recovery experiments with deterministic fault injection. Run `go test -run '^$' -bench '^BenchmarkArchiveCapture$' -benchtime=1x -benchmem ./internal/replay` from `go/`.

| Mock scenario | Blocks/s | RPC items / HTTP exchanges per block | Checkpoint ms/block |
|---|---:|---:|---:|
| Loopback, sequential | 161.7 | 6.03 / 6.03 | 3.47 |
| Loopback, 8 workers, 4-item batches | 235.8 | 6.03 / 3.03 | 3.84 |
| 35 ms, sequential | 4.51 | 6.03 / 6.03 | 4.71 |
| 35 ms, 4 workers, no batch | 17.82 | 6.03 / 6.03 | 5.03 |
| 35 ms, 8 workers, 4-item batches | 61.69 | 6.03 / 3.03 | 3.66 |
| 120 ms, 8 workers, 4-item batches | 18.63 | 6.03 / 3.03 | 5.00 |
| 35 ms plus one 429, 8 workers | 17.40 | 6.16 / 3.16 | 9.32 |
| 35 ms plus one dropped response and resume, 8 workers | 49.94 | 7.19 / 3.53 | 5.09 |

At 35 ms, the optimized mock ran **13.7×** faster, with HTTP p50/p95/p99 of 35.7/37.1/38.2 ms, mean queue wait 1.25 ms/exchange and decode 0.035 ms/exchange. Local 8-worker throughput was 464 kB/s at 1,969 bytes per mock record, compared with 318 kB/s sequentially. The 35 ms optimized run allocated 3.87 MB in total and wrote 121 kB/s. The benchmark process across the matrix used 1.28 s sampled CPU and peaked at 60.3 MB working set. The reset case resumed and completed in another 532 ms. Mock rates exclude contracted provider quotas and use much smaller records than the real chain.

## Three-day acquisition and next gate

For roughly 1.029 million blocks, the 24-hour target requires 11.91 verified blocks/s or at least **71.5 primary JSON-RPC items/s** with six unique items per block, before verification and retries. The current two-item/s cap gives a floor of **35.7 days**. Extrapolating the small live runs gives 36.0–38.3 days and approximately **77.9 GB** in the full-block format before backups and extra economic inputs. Mixed batching reduces round trips. It leaves about **6.18 million primary items** and a published SolidRPC PAYG scenario of **$24.70**, before Ankr verification and additional reads. SolidRPC's public $3 grandfathered rate would imply $18.53. Ankr's published EVM rate gives about $3.43 for one comparison header every six blocks. Account tariffs and the credits actually charged remain unverified. [SolidRPC terms](https://solidrpc.io/terms) · [SolidRPC plan changes](https://solidrpc.io/blog/plan-changes-october-2026) · [Ankr HTTPS pricing](https://www.ankr.com/docs/rpc-service/pricing/)

Use full block receipts, hash-pinned log reconciliation and method-scoped batches where tested. Use filtered range logs for market discovery and coverage evaluation, as in B2.1. Google Cloud lists Arbitrum blocks, transactions, receipts and logs, which could seed a capture after format and commitment checks. Its table schema leaves the pinned state oracle requirement open. Nitro snapshots may supply history through a local archive with the correct state scheme and retention, subject to independently checking the snapshot and canonical coverage. Neither bulk alternative was imported, benchmarked or provisioned. [Blockchain Analytics schema](https://docs.cloud.google.com/blockchain-analytics/docs/schema) · [Nitro database snapshots](https://docs.arbitrum.io/run-a-node/nitro/nitro-database-snapshots)

**B2.2 remains blocked** pending exact UTC boundaries, a complete time-aligned economic input manifest, validation of chain-specific transaction bodies, and a sustainable request and credit budget. Qualify production throughput separately once the intended hosting environment is available. Keep captured data provisional. No full acquisition, infrastructure changes or B3 work started.

## Reproduction and tests

Raw data and logs are outside Git under `%LOCALAPPDATA%/TitanArb/replay/p03-b21a-6be9a1c/`. `runs.json` SHA-256 `24cbb33938fff809e905cb3f540583c63cbca94b1285bc62fecd55ddc2fd0611`. `mock-bench.log` SHA-256 `1f2523a92eb96693b39c99e1ebda4ed014458fb704045a8f5fb339f62db487ed`. From `go/`, use the B2.1 SolidRPC activity plan with `full_blocks: true`. Run `replay capture -archive -dataset PATH -plan PLAN -rps 2 -max-calls 90 -timeout 10s -deadline 95s`. For optimized runs add `-workers 4 -window 8 -connections 4 -in-flight 8`, optionally `-batch 2 -batch-methods eth_getBlockReceipts,eth_getLogs,eth_call`. For the mirrored run use `-batch-methods eth_call -verify-every 6` with the secondary endpoint in `TITANARB_REPLAY_SECONDARY_URL`. Supply the primary URL privately in `TITANARB_REPLAY_RPC_URL`. Run `replay verify -dataset PATH` offline. Revert the scoped commit to withdraw the CLI, acquisition path and roadmap changes. Legacy plans remain readable.

Go build, uncached unit tests, uncached race tests and vet passed from `go/`. Unit and race suites each recorded 324 passing test/subtest events and three existing Python and Anvil skips. Coverage includes out-of-order completion, saturation of the ordered window and in-flight item limit, bounded response bodies, state deduplication, duplicate or partial batch responses, provider disagreement, throttled retry, cancellation and restart, missing data, canonical mismatches, EVM body commitments and sequential/concurrent equivalence on two mock chain configurations. The live samples were collected before the final cancellation and validation checks were tightened.
