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
