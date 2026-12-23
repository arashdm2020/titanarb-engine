# P03-B1 RPC capability validation

Base `a1c81f6434c8fe52a866ecc4de5bc4a08c96a34e` after fast-forwarding `feature/v2-p03-replay`. R-05 / AC03. The Go probe reuses the configured HTTP provider loader and the managed RPC read transport. It applies request, rate and time budgets with retries disabled. The probe exports ordinal provider IDs, check status, RPC/HTTP codes, elapsed call times and response digests. Endpoint URLs and raw provider messages stay outside the matrix.

## Evidence

The configured discovery run found zero HTTP endpoints. Two explicitly selected public Arbitrum endpoints were probed using the [P03-A manifest](../P03-A/arbitrum-public-probe.manifest.json). The inputs were WETH `decimals()`, WETH/USDC.e pool `slot0()` at `0xc31e54c7a869b9fcbecc14363cf510d1c41fa443`, and the final transaction in the pinned historical header as a bounded tracer sample. [Arbitrum public endpoint](https://docs.arbitrum.io/chain-info) · [PublicNode gateway and historical access](https://arbitrum.publicnode.com/)

| Provider | Identity and history | Historical state | Pre-state |
|---|---|---|---|
| Official public endpoint | Current `eth_chainId` request returned HTTP 403. P03-A's historical result is prior evidence. | Current probes stopped at identity. | Unverified. |
| PublicNode public endpoint | Chain 42161. Block 250,000,000 matched the P03-A anchor by height and hash. Verified receipt commitment and hash-filtered logs. Finalized block 535,670,132 also matched by height and hash. | All three WETH selectors at both heights returned HTTP 403 with JSON-RPC `-32602`. Access denial leaves parameter support unverified. Both pool numeric probes timed out. The deadline prevented dispatch of the hash-pinned pool checks. | `debug_traceTransaction` with `prestateTracer` returned `-32601` for `0x3d4aeff2a3a0adba8f2d1551a6fd4faf182439dffa7b1db70fa9b0febda35cab`. No independently verified witness or reconstruction route. |

PublicNode dispatched 12 requests in the first run and 13 in a second run that prioritized recent reads and pre-state. Successful chain/header/receipt/log dispatches took 142–890 ms including RPC pacing. WETH denials took 497 ms–15.18 s. The pool timeouts took 24.44 s and 55.35 s including provider wait. The tracer rejection took 462 ms. The official public endpoint's identity failure took 480 ms. These are sample bounds rather than steady-state latency distributions. Supplemental independent curl attempts hit Windows certificate-revocation service errors before receiving HTTP responses and provide no capability evidence.

The harness compares all three selectors and checks the canonical header again. A successful numeric query is diagnostic. Qualification requires the canonical selector, expected token decimals, a changed pool value matching independent pinned references at both blocks, and stable canonical headers. For transaction-level qualification the tracer response must agree with a supplied independent storage witness and the transaction's containing block. Mock inputs exercise both positive paths and cannot establish a live provider's capabilities. [EIP-1898](https://eips.ethereum.org/EIPS/eip-1898) · [Geth prestate tracer](https://geth.ethereum.org/docs/developers/evm-tracing/built-in-tracers)

## Acquisition estimate and reproduction

Retention is sampled only. Block 250,000,000 receipts and logs are available on PublicNode. Archive state retention and contiguous coverage are unknown. A planning scenario of four blocks per second over three UTC days contains 1,036,800 blocks. At four capture requests plus two state calls per block, this is about 6.22 million requests before resume and failure overhead. At two requests per second, the theoretical acquisition floor is 36 days. Scaling the one 87,175-byte P03-A logs-only block record gives about 90 GB before state, verification evidence and storage overhead. The single-block storage sample does not establish typical footprint. Monetary cost depends on verified archive tariffs and method weights, which were unavailable for the tested access. No purchase was made.

From `go/`, run `go run ./cmd/rpcprobe -plan PATH -max-calls 30 -rps 2 -timeout 8s -deadline 90s`. The external plan embeds the P03-A manifest and token/pool calls. The finalized block is sampled unless a recent anchor is supplied. Optional pool and pre-state reference inputs record pinned values and source IDs. `TITANARB_PROBE_RPC_URL` supplies an explicit endpoint alongside discovered providers. The plan and redacted results are retained locally under `.git/p03-b1-evidence/`. The second PublicNode run used 26 calls, 2 requests/s, a 6 s transport timeout and 60 s overall deadline as caps. Reverting the scoped commit on the feature branch withdraws the implementation and resume pointer.

| Retained file | SHA-256 |
|---|---|
| `plan.json` | `be5adf4f5db38f3fe47deff93ccec8656c3b4339a185b449c621953651b1aec6` |
| `public.json` | `05dd289b8fb470250abcbe3ee7de8f2dd5dbad5011a3e41efa9073750699daa3` |
| `publicnode.json` | `32b0af324636e8e1f9918cf6269a10d3867d7f6b356ffe7beba7aa2f7db125dd` |
| `publicnode-final.json` | `1266659e800b5966cad6ae47e5bf4cf5118ce2c9116904008193abcd35f43d8e` |

## Gate

Go build, uncached unit tests, uncached race tests and vet exited 0 from `go/`. Both test modes recorded 309 passing test/subtest events and three skips. Regressions covered identity and hash mismatches, state inconsistency, archive unavailability, distinct HTTP/RPC errors, request exhaustion and mock chain ID 8453. The Python calldata parity and two Anvil integration fixtures remained unavailable.

P03-B1 implementation is complete. **AC03 remains BLOCKED.** The next task is to rerun B1 with authorized archive state and tracer access and independent pinned witnesses. P03-B2 requires qualified canonical historical state and a feasible, independently verified transaction pre-state method. AC00, AC01 and AC02 remain blocked.

## Archive qualification follow-up

Validation base `30db45197ba2fbe819ea87d7fe2ed64d91db30d6`. Discovery found no configured HTTP endpoints in the process, user or machine environment or the workspace dotenv and configuration files. Windows Credential Manager had no matching provider entries. PowerShell SecretManagement was unavailable. The existing `rpcprobe` ran from `go/` with the retained plan, `-max-calls 40 -rps 2` and retries disabled by the command. It returned an empty provider list and exited 1 with `no configured HTTP RPC endpoints`. Zero RPC requests were sent. The public results above are prior evidence. This follow-up adds no new archive, EIP-1898, pool-state, transaction pre-state, retention, latency or quota measurements.

The probe accepts these HTTP endpoint variables:

- Alchemy · `RPC_ALCHEMY_HTTP_1`, `RPC_ALCHEMY_HTTP_2`, `RPC_ALCHEMY_HTTP_3`
- QuickNode · `RPC_QUICKNODE_HTTP`
- Ankr · `RPC_ANKR_HTTP_1`, `RPC_ANKR_HTTP_2`
- General · `RPC_PRIMARY_HTTP`, `RPC_SECONDARY_HTTP`, `HTTP_RPC_URL`, `ARBITRUM_RPC_URL`, `TITANARB_REPLAY_RPC_URL`, `TITANARB_PROBE_RPC_URL`

Provide the applicable endpoint through the process environment or a local dotenv file selected by `TITANARB_ENV_FILE`. Qualification also needs independent pinned pool and transaction pre-state witnesses. No provider recommendation or acquisition estimate was qualified in this follow-up. AC03 remains **BLOCKED** and P03-B2 remains on hold. This evidence-only update can be reverted independently of the probe implementation.

## Ankr qualification attempt

Validation base `761ddba2ac279c6b24786b609f6c9192cb62c91a`. The branch matched origin. `TITANARB_PROBE_RPC_URL` was unset in the process, user and machine environments. No repository dotenv, explicit `TITANARB_ENV_FILE` or chat attachment supplied the endpoint. The retained probe executable and plan were available. Validation stopped before dispatch. Zero requests were sent and no Ankr capabilities were measured.

Resume with the authorized Ankr HTTPS endpoint set locally as `TITANARB_PROBE_RPC_URL`. Use a maximum of 40 requests at 2 RPS with retries disabled. Canonical archive state and transaction pre-state still require independent pinned witnesses.

## Authenticated Ankr validation

Validation base `5a5bdbc1d603dde6c1d7e3a4e46ef62a00b05e2f`. Recorded on 2026-12-22 UTC using the retained probe and plan, `-max-calls 40 -rps 2 -timeout 10s -deadline 105s`, with transport retries disabled. One provider received 24 requests.

| Capability | Measured result |
|---|---|
| Chain and historical anchor | Chain ID 42161. Block 250,000,000 matched the P03-A canonical hash. Receipt commitment and hash-filtered logs were verified. Both the historical anchor and finalized block 535,674,159 passed the header stability checks. |
| Historical and recent WETH | Number, EIP-1898 block hash and block hash with `requireCanonical` returned the expected ABI encoding of 18 decimals at both sampled heights. |
| Historical and recent pool `slot0()` | All three selectors agreed within each height. Digests differed between the two heights. Historical digest `c60530b0fa290b318eff0ffcc6430a5ed110b2a97f86ac230fc72e72f058d28a`. Recent digest `2f3d9fd5b514d3b6357a6306532cca244deb5fb5b5d27b42c65beae6143d7f04`. The plan had no independent pool witness, so the probe withheld canonical state qualification. |
| Transaction pre-state | `debug_traceTransaction` with `prestateTracer` returned JSON-RPC `-32053` over HTTP 200 after 492 ms. The scoped run did not establish the failure's cause or verify a pre-state reconstruction route. |
| Latency and quota | 12 state requests took 367–711 ms with a median of 524 ms, including probe pacing. No rate limits were observed in the 24-request sample. Retention was demonstrated at the sampled heights. Continuous retention and sustained quota remain unmeasured. |

The redacted local result is `.git/p03-b1-evidence/ankr-qualification.json`, SHA-256 `993b4d860bb61f43ff51e013bffd759b2806a919ad3db3b3b64afe249fd390fa`. AC03 remains **BLOCKED**. Resume B1 with independent pinned pool witnesses and a feasible, independently verified transaction pre-state method. P03-B2 remains blocked.

## SolidRPC and Ankr qualification

Validation base `1fc4c7925cd65e35596b79393016f21efc73bfa8`. Both authorized HTTPS endpoints were loaded from the owner-supplied untracked dotenv into separate probe processes. The existing probe ran with at most 34 calls per endpoint at 2 RPS, no retries, a 10 s transport timeout and a 115 s deadline. A separate bounded witness check made four read-only calls with 10 s timeouts and at least 500 ms between calls. Total use was 25 calls per provider.

| Provider | Chain, history and state | Transaction pre-state | State latency, incl. probe pacing |
|---|---|---|---|
| SolidRPC · primary | Chain 42161, stable canonical headers and verified receipt commitment and logs at block 250,000,000. Both EIP-1898 selectors succeeded at both heights. | `prestateTracer` returned a response in 1.01 s. The supplemental trace covered 9 accounts and 11 storage keys. | 179–686 ms, median 499 ms across 12 calls. |
| Ankr · secondary | Chain 42161 and matching stable headers. Both EIP-1898 selectors succeeded at both heights. This run's historical receipts request timed out and log verification did not run. The earlier authenticated Ankr run verified both. | `debug_traceTransaction` and `trace_replayTransaction` both returned JSON-RPC `-32053`. Ankr supplied the canonical transaction ordering and hash-pinned parent nonce. | 268–885 ms, median 543 ms across 12 calls. |

Both providers matched the P03-A historical hash and used the same finalized block 535,965,613, hash `0xd7435ad83d1815eeca315aca00a59e890a3161251317035c004b5dc14bd20933`. Each returned the ABI encoding of 18 WETH decimals. For each block, number, hash and `requireCanonical` selectors returned identical pool bytes across both providers. Historical pool digest `c60530b0fa290b318eff0ffcc6430a5ed110b2a97f86ac230fc72e72f058d28a`. Recent digest `aa79514ac83393872f50d8b4f45aa72e1be8deb3d4166a026f3c0fb82bf30570`. Provider agreement is verified. Backend independence remains unknown.

The canonical block response placed the sampled type-2 transaction at index 29 with no preceding transaction from the same sender. Ankr returned parent-block nonce 252504 using the parent hash and `requireCanonical`. It matched the included transaction nonce and the SolidRPC trace nonce. This corroborates the nonce at that transaction index. The sampled balance and storage pre-state still lack independent witnesses or a verified replay of preceding transitions. A complete transaction-index reconstruction method is unqualified.

No rate limits were observed. Archive retention was sampled at two heights, with continuous retention, sustained quota and tariffs still unverified. No dataset was acquired. Coverage remains one retained 87,175-byte logs-only block and zero complete UTC days. The earlier acquisition scenario remains provisional. The redacted probe manifests and witness summary are under `.git/p03-b1-dual-evidence/`.

| Retained file | SHA-256 |
|---|---|
| `ankr.json` | `dabdeedc653579e15d077dbd3f7cd5df431812e1e23f1a6a0e805f2cee28eb47` |
| `solid.json` | `9db1ae6492d589f9375f3c5a87b70c5a05a22a5e44e1e1b38e1bf56a9c42134e` |
| `witness-summary.json` | `687102f363a2f74e6ab81af61a2d3f14926413d7fd8475d23ba248511678e1d0` |
| `shared-plan.json` | `9be6f857e9fe84c4f50d7933680f3a89ef740ff559a1f1d9c3b85e73dc51df13` |

Go build, uncached unit tests, uncached race tests, and vet exited 0 from `go/`. Both test modes recorded 309 passing test/subtest events and three skips. The replay regressions covered capability validation, deterministic resume, future-state refusal, canonical mismatches, missing data and bounded RPC failures. No engine changes were needed. B1 and AC03 remain **BLOCKED**. Resume B1 with independently verified balance and storage pre-state. P03-B2 did not start.

## Independent balance and storage pre-state follow-up

On 2026-12-23 UTC, from baseline `791995756d14839a9272af41ed74eb9539dac5b8`, Ankr confirmed chain 42161 and returned the P03-A anchored block 250,000,000 and its parent by hash. The offline test recomputed both header hashes and checked the sampled transaction `0x3d4aeff2a3a0adba8f2d1551a6fd4faf182439dffa7b1db70fa9b0febda35cab` at index 29 of the 30 hashes returned by Ankr. The earlier SolidRPC and Ankr pinned WETH and pool agreement and nonce corroboration remain in effect. Backend independence is still unknown.

| SolidRPC trace fields | Equal to Ankr parent read, prior writes unknown | Differ from Ankr parent read, dependent on preceding state changes or trace discrepancy | Independently verified at index 29 |
|---|---:|---:|---:|
| Balance | 8 | 1 | 0 / 9 |
| Storage | 7 | 4 | 0 / 11 |

The differing balance is at `0xa4B00000000000000000000000000000000000F6`. Three differing slots belong to `0xA4b05FffffFffFFFFfFFfffFfffFFfffFfFfFFFf` and one to `0xB1026b8e7276e7AC75410F1fcbbe21796e8f7526`. The local comparison log classifies every address and slot. The denominators include every balance and storage field used in this sample. All 20 remain unsupported for transaction-index verification. Ankr returned JSON-RPC `-32000` for all nine parent `eth_getProof` requests using `blockHash` and `requireCanonical`. The 20 fallback balance and storage reads used the same hash selector and provided parent observations. An account or storage proof against the parent header root would authenticate the parent value only. [EIP-1186](https://eips.ethereum.org/EIPS/eip-1186)

The attempted reconstruction requires ordered, independently verified state transitions for indices 0–28, including applicable Arbitrum system effects, applied to canonical parent state. Ankr returned `-32053` for both `trace_replayBlockTransactions` with `stateDiff` and `debug_traceBlockByHash` with `prestateTracer` in diff mode. SolidRPC supplied the trace under test. An independently verifiable index-29 witness or an independently reproduced replay of the preceding transitions is still missing. B1 and AC03 remain **BLOCKED**. P03-B2 did not start. [Geth debug RPC](https://geth.ethereum.org/docs/interacting-with-geth/rpc/ns-debug)

The probe issued 34 requests to Ankr (chain ID, two headers, two block trace methods, nine proofs, nine balances and eleven slots) and one transaction trace to SolidRPC. The per-provider cap was 40 requests, with at least 550 ms between request starts, a 10 s request timeout, a 160 s session deadline and no application retries. No HTTP 429 was observed. Tariffs and sustained quotas remain unverified. No paid capacity was purchased or dataset acquired.

The redacted `witness.json` (SHA-256 `8e551e91dbdf74eade85ec1b5e87644279ada3751bf17a7f93711c8df33d99c`) and `comparison.log` (SHA-256 `5e59389307f999183faf33cf44166257d5da7069e1838a56d2f66e0301cb0ae9`) are retained under `.git/p03-b1-final-prestate/`. To reproduce the classification offline, set `TITANARB_PRESTATE_EVIDENCE_FILE` to the capture path and run `go test -count=1 -v -run '^TestCapturedParentWitness$' ./internal/replay` from `go/`. The scoped evidence and test changes can be rolled back by reverting their commit.

`go build ./...`, `go test -count=1 -json ./...`, `go test -race -count=1 -json ./...` and `go vet ./...` exited 0 from `go/`. Unit and race suites each recorded 312 passing test/subtest events, including the captured witness, and three existing skips for Python calldata parity and Anvil integration. No engine source changed.
