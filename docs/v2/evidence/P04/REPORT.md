# P04 RPC infrastructure evidence

Branch `feature/v2-p03-replay`, baseline `36b839046b796aa6a13424feb64dce8b98db9477`. All RPC and WebSocket traffic for this phase used local fixtures. Provider account consumption and new expenditure were zero.

## Implementation and audit mapping

- **R-06 / AC04, Claude F2.** The baseline regression classified an economic screening `eth_estimateGas` revert as generic RPC failure. The simulation regression exercises the existing estimator and preserves the raw JSON-RPC code and revert data through wrapping. The revert stops estimation before fee repricing, without retrying, marking the endpoint unhealthy, or producing a usable estimate. Whether another size would be profitable remains with P07/P08 and requires its own reference fixture.
- **R-06 quotas and recovery.** The managed HTTP client retains its existing tier and class selection, per-endpoint pacing, aggregate budgets, probation and provider health. It adds shared-account rolling item limits and critical reserves, applies account-wide cooldown for 429 responses, honors longer `Retry-After` values, and bounds read occupancy and retries. Optional settings use the existing environment loader with the configured provider name in uppercase: `RPC_PROVIDER_<NAME>_QUOTA_GROUP`, `RPC_PROVIDER_<NAME>_GROUP_ITEMS_PER_MINUTE` and `RPC_PROVIDER_<NAME>_GROUP_CRITICAL_RESERVE`. A group uses its lowest positive declared limit and largest declared reserve. No live values were edited. These limits count items, not vendor-specific credits.
- **R-04 timings and observations.** P02 records queue, dispatch, transport, HTTP, processing, backoff and shared-wait spans with monotonic time and the existing correlation IDs. HTTP and coalescing counters survive span overflow. An exchange counts a client HTTP attempt, including a transport failure before a response. Use interval unions for overlapping spans. Shared waiters retain their own attribution, while physical items are charged to the initiating trace once. Provider snapshots expose observation time, observed-head skew and capability evidence separately from applied market state. WebSocket observations require a matching subscription acknowledgement and preserve different hashes at the same height.
- **R-03/R-04 follow-up.** P03-R1's quote-versus-lower-bound labeling correction belongs to the existing shared P01/P02 economics and attribution ownership. The follow-up must expose quoted and conservative fields separately in opportunity, execution and profit telemetry, with equality tests for existing eligibility inputs. P04 applied no financial or telemetry schema changes to those fields.

## Classification and fault matrix

| Injected condition | Expected and observed handling |
|---|---|
| Execution revert | `SIM_REVERT`, code/message/data preserved. Zero backup calls and no provider failure increment. |
| JSON-RPC application failure | `RPC_APPLICATION`, terminal. Request errors do not trip the circuit. |
| Unsupported method or EIP-1898 selector | `RPC_UNSUPPORTED`. Pinned read routes within the retry budget to an endpoint using the same selector. No numeric or latest fallback. |
| 429 and exhausted shared account | `RPC_QUOTA`. A 90-second server delay was honored, and the shared-limit fixture dispatched exactly three items across two endpoints, including one reserved critical item. |
| HTTP 5xx, socket close, client timeout, caller cancellation | Transport failure is retryable within budget. Timeout is distinct. Caller cancellation stops queued or in-flight work, with no provider penalty or retry. |
| Wrong chain, mismatched block, wrong response ID, missing result, null scalar | `RPC_INCONSISTENT`. Wrong chain stops before the state query. Invalid responses remain errors. |
| Recovery, retry exhaustion, WebSocket reconnect | Circuit and recovery regressions cover fails-to-healthy transitions and stickiness. A two-endpoint exhaustion fixture sends one request to each. Reconnect delivers the replacement same-height observation. Ambiguous broadcast regression remains single-attempt against local fixtures. |
| Concurrent identical or different pinned reads | Four logical reads with two identical inputs and differences in block hash and sender dispatch three state calls. Cancelling all waiters removes pending entries. A saturated read queue rejects extra work explicitly. |

Coalescing keys bind chain ID, canonical hash, RPC method, full call parameters and request class on a single managed client. Each physical pinned attempt checks chain ID on its selected endpoint and uses `requireCanonical`. Limits are 256 admitted managed reads, 64 pending pinned keys, 64 waiters per key, 128 KiB per pinned parameter payload, a 30-second shared-flight deadline and a 32 MiB response limit. Pinned results expire on completion. No persistent or latest-state cache was added.

## Controlled benchmark

`go test ./internal/rpc -run '^$' -bench '^BenchmarkP04' -benchtime=100x` on Windows amd64. The same loopback server and benchmark compiled against both the immediate baseline and the P04 working tree. Each client HTTP request incurred a 2 ms fixture sleep. Pinned replies were identical. P04 additionally verifies the chain, which the baseline fixture did not do. Each row has 100 completed waves, with eight evaluations per concurrent wave and one otherwise. Each fixture HTTP exchange contains one item.

| Workload | Items and exchanges per evaluation, baseline → P04 | Baseline p50/p95/p99 ms per wave | P04 p50/p95/p99 ms per wave | Bytes allocated per wave, baseline → P04 |
|---|---:|---:|---:|---:|
| Cold serial, new client per wave | 1 → 2 | 2.619 / 3.172 / 3.303 | 5.220 / 5.648 / 6.362 | 14,367 → 26,870 |
| Warm serial, reused client | 1 → 2 | 2.579 / 2.899 / 3.010 | 5.208 / 5.682 / 5.930 | 13,440 → 24,240 |
| Warm concurrent, eight overlapping evaluations | 1 → 0.25 | 3.241 / 4.061 / 4.427 | 5.204 / 5.870 / 6.058 | 172,213 → 32,672 |

Coalescing saves six exchanges per eight-evaluation wave, while the serial chain check adds an exchange and increases wall time. In the P02 intervention, the 80 ms queue injection produced 81.55 ms measured queue and 62.99 ms measured request time. The 80 ms server delay produced 0 ms measured queue and 100.05 ms measured request time. Each intervention used one fixture request, so there is no stage percentile estimate from that test. These samples characterize loopback behavior and do not qualify production network latency, quotas, or economics.

## Verification and handoff

`go build ./...`, `go test -count=1 -json ./...`, `go test -race -count=1 -json ./...`, `go vet ./...`, the targeted loopback integration suite, both benchmark runs and `git diff --check` passed. Unit and race suites each recorded 359 passing test cases, including subtests, and four skips. Skips covered the unavailable Python parity reference, two unconfigured Anvil fork cases, and the optional captured parent-witness file. Final checks used the source tree in this phase commit. An intermediate race build overlapped a test edit and failed to compile. The full final run completed after edits were finished.

**AC04 remains BLOCKED** pending provider load and quota evidence with the intended execution environment and authorized limits. Capability observations are local to the client lifetime, and error mapping is validated against the declared fixture set. AC00–AC03 remain BLOCKED.

Offline P05 development can consume `rpc.Client.VerifyCanonicalBlock`, `rpc.Client.EthCallPinned`, provider snapshots and `websocket.NewBlockEvent`. The latter carries observations for P05 to verify and apply. P05 owns contiguous application, backfill, journal and reorg recovery. The pinned APIs require a separately trusted anchor for end-to-end verification.

Rollback is a revert of this phase commit on the feature branch. There is no data migration. Next assignment is P05 offline, beginning with generation-aware dirty acknowledgement and last-verified versus last-changed fixtures under AC05.
