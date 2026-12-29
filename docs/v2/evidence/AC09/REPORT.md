# AC09 — public RPC qualification continuation

## Nitro execution and independent finality qualification

Baseline `6cf12efb08e624bcadc0ab70b741797121154197`. AC09 remains **BLOCKED**. No fresh target was selected and no blockchain RPC items were sent. The [build ledger](NITRO_BUILD_LEDGER.json) records source identities, per-download bytes and checksums, failed transfers and job metrics. The [RPC ledger](RPC_LEDGER.json) retains the cumulative count of 236/294, with 58 remaining. Expenditure was USD 0.

### Runtime and retained evidence

The official [Nitro v3.13.0 source](https://github.com/OffchainLabs/nitro/tree/b72783f5a8cccaf59884d78a1b1c1c0a073fa631) and its pinned [go-ethereum fork](https://github.com/OffchainLabs/go-ethereum/tree/282af63b9086edbad2ec015ab27dfac48b1ac483) were acquired without repository history. Source file Git blob hashes were checked against the pinned trees. The retained parent and target encode ArbOS 61. The historical block 250000000 encodes ArbOS 31. The pinned source contains these versions. This establishes source-level support, with execution compatibility still unverified. The local Go 1.26.4 compiler satisfies the module's Go 1.25 directive and differs from its suggested Go 1.27.3 toolchain.

The native build failed because gcc was unavailable, and Nitro's native Go packages require the Rust Stylus library and generated C header. No compatible native prebuilt release asset was available. No operating system, WSL distribution, full node, snapshot or container image was installed. A targeted WASI build succeeded after generating 19 precompile bindings from the pinned [precompile interfaces](https://github.com/OffchainLabs/nitro-precompile-interfaces/tree/4b42e8c0442469032d73c4cf31a818c3c6444adf), using Solidity 0.8.17 and the fork's `abigen.Bind`. The official `cmd/replay` WASI binary is 30,044,582 bytes, SHA-256 `893b5c8a251a88b142d465b8e52fb7447326022dc5d4e9831e1daec7c0e6ae10`.

The restricted Node WASI host implements bounded Keccak preimages, inbox reads and global state, and uses the pinned Go fork for cryptography. Unsupported host operations trap. Three host tests passed, including the existing Nitro recovery signature and the empty Keccak vector. A negative run using the retained parent header, proof nodes and code produced 21 preimages and stopped on missing authenticated trie node `7f187ef5df67b06ce79ef5cd41f6f101af6dab473ba27fccf392697191b6eced`. The fixture intentionally has no inbox messages. The run did not produce a block or verify transaction-index pre-state.

The host has no Brotli or Stylus execution implementation, and the retained capture lacks the complete parent trie and authenticated L1 inbox message. The official native host dependencies and a complete deterministic Nitro replay fixture were not validated. The WASI build therefore cannot yet qualify independent execution. The existing transaction root, receipt root, parent proofs, code hash and quote/trace results remain preserved. The negative test does not change their trust boundary.

### Independent finality procedure

The pinned local geth v1.17.1 light-client code provides a candidate verification path. Begin with an independently trusted, sufficiently recent Ethereum beacon checkpoint root under the weak-subjectivity assumption. The bundled mainnet checkpoint is a candidate only. Verify the bootstrap header root and current sync committee branch against the trusted root using `BootstrapData.Validate` and a production `CommitteeChain`. Verify each required period's next-committee branch and BLS signature with `LightClientUpdate.Validate` and `InsertUpdate`. Require the consensus supermajority, correct fork domain and slot ordering. Verify the finality branch and finalized execution payload inclusion with `FinalityUpdate.Validate`, then verify its signed attested header with `VerifySignedHeader`. Reject unsupported fork-boundary cases until the signature domain is handled correctly. These checks authenticate an execution payload hash under the checkpoint trust assumption.

Against the authenticated execution header, verify the rollup deployment identity and proxy implementation and the relevant finalized receipt or storage proofs. For BoLD, Nitro's `LatestConfirmedState` reads the confirmed assertion and its creation event's after-state. Authenticate the confirmation and creation data, recompute the assertion commitment with the applicable contract generation and inbox accumulator, and bind the after-state block hash and send root. Verify the target header's hash and its ancestry to that confirmed L2 block. An unauthenticated log, an `eth_call` result or a provider's finalized header is insufficient. If the necessary ancestry exceeds the remaining budget, stop rather than fetch a long sequential range.

No independent checkpoint was selected, no authenticated beacon bootstrap, update chain, execution inclusion, rollup proof or L2 ancestry was obtained. The attempted pinned contract source retrieval failed at TLS handshakes. The procedure remains unverified end to end. Consequently neither finality nor complete witness feasibility is established, and fresh acquisition is not authorized by the prerequisites.

### Accounting and reproduction

The conservative downloaded total was 95,353,415 bytes, including a 1,000,000-byte reserve for the interrupted transfer. Observed response-body bytes were 94,353,415. The ledger separates direct source downloads, Go module downloads, WASI dependency downloads and build tools. TLS failures recorded zero body bytes. There were no automatic external retries. A manually selected alternate source recovered the interrupted module metadata and was checked against the pinned Go sum. The local build workspace occupied 937,937,554 bytes at inventory time, with a sampled peak of 1,091,341,390 bytes. Peak job committed memory was 650,022,912 bytes. The 34 guarded jobs totaled 990.833 seconds of wall time. The three Go helper vet checks and the repeated precompile generation passed. Sampling can miss disk peaks. The Windows job object enforced the 12 GB committed-memory limit and the workspace guard was configured to stop jobs at 19 GB. No financial expenditure or new RPC items occurred.

The local evidence directory is `%LOCALAPPDATA%/TitanArb/nitro-qualification-6cf12ef`. Large artifacts and raw download manifests remain there. The build ledger contains their hashes and sanitized request records. Its hash in the RPC ledger uses UTF-8 with LF line endings, as stored in Git. Retained capture data remains in `%LOCALAPPDATA%/TitanArb/qualification/AC09-recent-20261229T092502Z`. Git push and remote verification use separate, unmetered Git transport metadata.

To reproduce from the retained, checksum-verified source and module cache, use Go 1.26.4 with `GOTOOLCHAIN=local`, `GOSUMDB=off`, `GOWORK=off`, `CGO_ENABLED=0` and `GOPROXY=off`. Set `GOMODCACHE` and `GOCACHE` to the retained `modcache` and `cache` directories. The following commands assume `$r` is the local evidence directory and `$repo` is this repository's root. Use the recorded job limits when rebuilding.

```powershell
$env:TITANARB_BUILD_ROOT = $r
$job = "$repo/docs/v2/evidence/AC09/nitro_wasi_job.py"
$tools = "$repo/docs/v2/evidence/AC09"
$fork = "$r/src/nitro/go-ethereum"
$nitro = "$r/src/nitro"
$env:GOTOOLCHAIN = "local"
$env:GOSUMDB = "off"
$env:GOWORK = "off"
$env:CGO_ENABLED = "0"
$env:GOPROXY = "off"
$env:GOMODCACHE = "$r/modcache"
$env:GOCACHE = "$r/cache"
$env:GOTMPDIR = "$r/tmp"
$env:GOMAXPROCS = "2"
$env:GOMEMLIMIT = "5GiB"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
python -B $job precompile $r python -B "$tools/nitro_wasi_precompile.py" $r
python -B $job bind $fork go run -mod=readonly -p=2 "$tools/nitro_wasi_bind.go" "$r/precompile-abis.json" "$nitro/solgen/go/precompilesgen"
python -B $job crypto $fork go build -mod=readonly -p=2 -o "$r/nitro-wasi-crypto.exe" "$tools/nitro_wasi_crypto.go"
python -B $job fixture $fork go build -mod=readonly -p=2 -o "$r/negative-fixture.exe" "$tools/nitro_wasi_negative_fixture.go"
& "$r/negative-fixture.exe" "$env:LOCALAPPDATA/TitanArb/qualification/AC09-recent-20261229T092502Z" "$r/retained-negative.json"
$env:GOOS = "wasip1"
$env:GOARCH = "wasm"
python -B $job replay $nitro go build -mod=readonly -p=2 -o "$r/nitro-replay.wasm" ./cmd/replay
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:TITANARB_NITRO_CRYPTO = "$r/nitro-wasi-crypto.exe"
python -B $job tests $r node --max-old-space-size=2048 --test "$tools/nitro_wasi_host.test.cjs"
python -B $job negative $r node --max-old-space-size=2048 "$tools/nitro_wasi_host.cjs" "$r/nitro-replay.wasm" "$r/nitro-wasi-crypto.exe" "$r/retained-negative.json"
```

The last command is expected to fail on the missing trie node. No live acquisition should follow this negative test. The next task is to supply and validate the missing official host semantics and a deterministic execution fixture, and independently authenticate the finality path before assessing a complete witness within 58 items. All Q01–Q08 obligations and outstanding AP11, Algebra, deployment, security, calibration and operational evidence remain unchanged. AM04 and M05 remain BLOCKED. P10 remains NOT STARTED. Roll back by reverting this checkpoint while retaining raw evidence and cumulative accounting.

## Targeted offline verification under the 100 MB authorization

Baseline `b419a15f524bb4d89acc101b63c33277c43bcff1`. No fresh target was selected. The retained recent capture checksums match the prior ledger. The existing replay commitment verifier, invoked through a temporary Go test overlay, verified the five transaction bodies against the transaction root, five receipts and 11 logs against the receipt commitment, header linkage, the parent account and two storage slots, and the 22,142-byte runtime code hash. These results establish consistency with the captured roots.

The test passed in 9.30 seconds including compilation, with a sampled aggregate Go-process working set peak of 284,995,584 bytes. Sampling every 250 ms can miss peaks and include unrelated Go processes. The test source, overlay, output and metrics occupy 3,057 bytes in the local `AC09-offline-b419a15` qualification directory. Checksums are in the [ledger](RPC_LEDGER.json). The Go toolchain ran with network module resolution disabled. The temporary overlay leaves repository source unchanged.

The pinned local geth module includes a beacon light-client implementation and a bundled mainnet checkpoint candidate. No authenticated bootstrap, consensus update chain, confirmed Arbitrum assertion or L2 ancestry witness is retained. A checkpoint candidate alone cannot authenticate the target. The existing provider finalized header remains an assertion by that provider.

No compatible Nitro/ArbOS runtime was found on PATH or in the inspected local toolchain, qualification and Go module locations. The repository's Nitro envelope and receipt codecs cannot execute ArbOS system effects. The authorized scope excludes a full Nitro runtime download or build. Complete independent execution and transaction-index pre-state verification therefore remain blocked. No fresh target was selected because complete qualification feasibility was unestablished.

Resource accounting remains 236/294 RPC items, 58 remaining, zero new RPC items, zero dataset or dependency downloads, and USD 0 expenditure. Additional retained offline evidence is 3,057 bytes. Git push and remote verification use normal Git transport metadata. Its byte count was not measured. No automatic retries or paid services were used.

AC09, AM04 and M05 remain BLOCKED. P10 remains NOT STARTED. Next obtain an authorized compatible independent Nitro execution environment and a verifiable Ethereum-to-Arbitrum anchoring path before selecting a fresh target. Preserve all Q01–Q08 obligations, including AP11, Algebra, deployment, security, calibration and recovery. Roll back by reverting this documentation checkpoint while retaining raw evidence and cumulative accounting.

## Recent canonical witness continuation

AC09 does not mandate block 250000000. Historical representative replay and B3 independent transaction-index authentication remain mandatory in their applicable scopes. Seven HTTPS requests captured a recent target and parent, parent pool proof for slots 0 and 4, target transactions and receipts, parent bytecode and a canonical height check. One official plugin request captured the provider finalized header. The provider header does not establish independent L1 finality. No complete transaction replay witness was acquired. The five-block window and two-items-per-second limit preclude assuming a complete multi-account witness. See the ledger for checksums and request parameters. Raw captures remain outside Git in the recorded local directory. No retries, USD 0, cumulative 236/294, 58 remaining.

The existing Go verifier passed header hashes, the parent account and two storage proofs, and the receipt root and metadata for five transactions. The 22,142-byte runtime Keccak matched the authenticated account code hash. The transaction root and complete Nitro state transition remain unverified. The first Go invocation failed because go was absent from PATH. The local Go 1.26.4 toolchain succeeded. AC09, AM04 and M05 remain BLOCKED; P10 NOT STARTED. Next independently anchor the captured root and establish complete transaction-index replay including Nitro system effects. Retain all historical, AP11, Algebra, deployment, security, calibration and recovery obligations. Rollback by reverting the documentation commit while retaining the capture and cumulative budget.

## QuickNode official plugin proof continuation

After restart, the official plugin exposed `call_rpc`. The owner-confirmed Free allowance was 10 million; [published pricing](https://www.quicknode.com/pricing) lists no overage and [Arbitrum documentation](https://www.quicknode.com/docs/arbitrum/eth_getProof) lists the method. [Archive policy](https://www.quicknode.com/docs/platform/supported-chains-node-types) lists Arbitrum Mainnet without pruning. These general statements do not override the Tooling Access plan restriction observed below.

One read-only `call_rpc` request used Arbitrum mainnet, `eth_getProof`, pool `0xc31e54c7a869b9fcbecc14363cf510d1c41fa443`, slots 0 and 4, and numeric block 250000000. The tool returned `INVALID_ARGUMENT`: “RPC call failed: eth_getProof is limited to a 5 range, upgrade from discover plan at https://dashboard.quicknode.com/billing/plan to increase the limit”. No proof was returned. No retry, upgrade or paid operation was initiated. Count the attempt conservatively as item 228, leaving 66 of 294. Expenditure remains USD 0. Actual provider credit consumption was not independently measured.

The [ledger](RPC_LEDGER.json) records the tool result. No historical state authentication or independent L1 anchoring was established. AC09, AM04 and M05 remain BLOCKED; P10 remains NOT STARTED. Next obtain verified zero-cost historical proof coverage or separately authorized equivalent evidence before further acquisition. Base SHA `73652416a4bb4bc99cc191c23d4cb1c2f78bd4c4`. Documentation validation used JSON parsing, local link checks and `git diff --check`. No source changed. Roll back this documentation checkpoint by reverting its commit while preserving the cumulative request history.

## QuickNode Tooling Access continuation

The owner reports nine additional manually executed RPC items, bringing the budget count to 227/294 with 67 remaining. Their individual methods, responses and checksums were not supplied. The ledger preserves the 218 captured events and records the nine items as owner-reported consumption without inventing per-request evidence.

The owner reports Admin OAuth and Tooling Access enabled. The official plugin's `call_rpc` capability is not exposed in this session. No local MCP server was configured or invoked as a substitute. The requested `eth_getProof` for the pool at block 250000000 was **not attempted** in this continuation. No provider response or error exists for that request. No additional RPC items were consumed here.

The prior owner-confirmed Free allowance was 10 million requests. Method-specific free coverage for Tooling Access could not be verified from the available session tools or documentation. The retained state root is header-consistent with prior captures, but independent L1 anchoring remains unproven. Do not count the owner-reported requests as authenticated proofs. AC09, AM04 and M05 remain BLOCKED and P10 remains NOT STARTED.

## QuickNode bounded qualification

From `ee017e25faf55af3cd428002828ef2b9d664566d`, items 212–218 used seven read-only HTTPS requests, with no automatic retries or WSS connections. The owner confirmed the Free plan and 10 million available requests. No dashboard or pricing review was repeated. Cumulative usage is 218/294, leaving 76. No purchase or paid operation was initiated; expenditure remains USD 0.

| Check | Result |
|---|---|
| Chain | `eth_chainId` returned 42161. |
| Historical proofs | Hash-pinned pool proofs at block 250000000 and its parent returned `-32000` classified as historical unavailable. Numeric pool proofs at both blocks and a parent account-only proof returned HTTP 413. The latter responses do not establish whether the underlying archive supports the method. No proof was obtained or authenticated. |
| Transaction prestate | `debug_traceTransaction` with `prestateTracer` succeeded for index 29. Its result exactly matched the retained NodeFlare block trace for nine accounts, including nine balances, 11 storage slots, four nonces, four codes and four code hashes. This is cross-provider agreement, not independently authenticated prestate or proof of independent infrastructure. |
| Trust boundary | No parent-state proof or independent Nitro replay was obtained. Header agreement and trace equality cannot authenticate preceding transitions or establish L1 finality. No transaction-index qualification was closed. |

The [ledger](RPC_LEDGER.json) retains all attempts, failures and capture hashes. Raw captures stay outside Git. Run `python -B docs/v2/evidence/AC09/verify_quicknode.py <capture>` for the offline comparison. The one-shot collector refuses an advanced ledger. Do not reset the ledger or repeat these probes. The existing Go regression results remain applicable because engine source was unchanged.

The next technical prerequisite is an authenticated historical parent-state witness for all accounts and storage needed by the preceding Nitro transactions, plus independently verified replay including system effects, or equivalent transaction-index evidence. Proofs must be checked against an independently trusted canonical root. A provider returning a trace alone does not meet this requirement. Q02 still lacks matched representative AP-11 workloads; Q03–Q06 retain the deployment, Algebra, security, calibration and operational evidence gaps below. Q07/Q08 remain subject to infrastructure and separately authorized shadow evidence. AC09, AM04 and M05 remain BLOCKED; P10 remains NOT STARTED.

## NodeFlare bounded qualification - 2026-12-29

AC09, AM04 and M05 remain BLOCKED; P10 NOT STARTED. At checkpoint 2e11c9e04a8a42316fc47b92c3cc8d7d2aa7c81a the User-scope HTTPS and WSS variables were present. The signed-in billing and overview pages showed Free at USD 0/month, 3,000,000 CU remaining, zero usage and no extra CU displayed. The [published quota behavior](https://nodeflare.app/docs/rate-limits) stops requests at exhaustion; paid plans and top-ups require separate purchase. The owner supplied the endpoints. No dashboard key was read, and no credentials were recorded. No WSS connection was made.

### Acquisition and verification

Items 194-211 used 18 read-only HTTPS requests, zero retries, at most 2 items/s. Total 211/294, 83 remaining, USD 0. The [ledger](RPC_LEDGER.json) includes failures. Raw captures remain outside Git; new successful NodeFlare JSON results were normalized and screened for credential strings before storage. Error bodies were discarded. Prior response checksums remain unchanged.

| Check | Result |
|---|---|
| Chain and header | 42161; block 250000000 hash and state root match the retained header. Parent 249999999 hash also matches the child link. Existing Go RLP verification passed for both. |
| Pinned state | EIP-1898 requireCanonical call, code and storage succeeded. Slot0 and runtime match prior providers; packed storage matches slot0 ABI. |
| Historical proof | Hash selector returned -32000. Numeric block and parent proofs returned historical unavailable (-32000). No historical account or storage proof was obtained. |
| Transaction trace | debug_traceTransaction returned -32000. Block tracing with prestateTracer succeeded in both diff and full modes, 30 ordered transaction hashes matching the retained body. |
| Trace consistency | 207 overlapping explicit fields in preceding diff traces matched, zero mismatches. At index 29, nine accounts and 11 slots were returned; five explicit prior-post fields matched and 23 fields had no prior explicit post witness. These are same-provider consistency checks, not independently authenticated pre-state. |
| Uniswap parity | Six new exact output, final price and initialized-count matches at the pinned 100-fee pool, both directions, 1,000 / 1,000,000 / 100,000,000 input. No crossings in these six. Together with earlier evidence, nine bounded matches and three unsupported cases. |

The trace cannot replace proofs against a trusted state root or independent replay. The header is hash-consistent with retained providers and the parent, without an independently trusted L1 anchor. Obtain authenticated parent-state witnesses for all touched accounts and slots and replay preceding Nitro transactions with system effects, or obtain equivalent independently verifiable transaction-index evidence. No full Algebra tick/fee or deployed execution qualification follows from these results.

The published method weights imply approximately 404 CU for the 18 requests, assuming one item per request; this is an estimate, not a measured billing total. No paid operation was initiated.

### Validation

Go 1.26.4, local toolchain and GOPROXY=off. Build, uncached unit tests, race tests and vet passed (21.2 s, 104.2 s, 138.6 s and 2.7 s respectively). The full suite omits opt-in capture tests; the focused quote capture passed separately under normal and race execution with the capture supplied. The first focused race command lacked CGO; it passed after enabling CGO with the existing local compiler. The offline NodeFlare verifier passed and the Go capture verifier reproduced header hashes and retained receipt roots. Git diff check passed.

### Remaining work

Q01 remains complete. Q02 still needs a matched representative AP-11 workload. The retained SonarX pilot is provisional filtered logs, and the six one-block captures do not constitute complete qualified days. Q03 gains bounded state and quote evidence but lacks authenticated historical proofs, independent transaction-index reconstruction and full Algebra qualification. Q04-Q06 still require authenticated executor/adapter identity, independent security review and pinned fork evidence, calibrated executor costs, and historical signer exposure and durable operational recovery evidence. Q07/Q08 require measured infrastructure and separately authorized no-send shadow evidence. No acceptance gate was closed.

Offline reproduction uses the retained capture at %LOCALAPPDATA%/TitanArb/qualification/AC09-public-de3115b. Run `python -B docs/v2/evidence/AC09/verify_nodeflare.py <capture>` and the existing `go run ../docs/v2/evidence/AC09/verify_public.go -root <capture>` from go/. Run `TestAC09PublicQuoteCapture` with TITANARB_AC09_PUBLIC_CAPTURE pointing to that directory. The one-shot acquisition helper refuses an advanced ledger; do not reset the ledger or repeat requests. Roll back scoped repository changes by reverting the commit while preserving external captures and the cumulative budget.



## Earlier NodeFlare preflight - blocked

At 0b307958a288f2897fe2f6e6869966e64307eb16 the owner reported registration and endpoint issuance. Neither NODEFLARE_RPC_HTTP nor NODEFLARE_RPC_WSS is present in the execution environment (process, user or machine scope). No endpoint value was read from any other location. No RPC or WebSocket connection was attempted.

The [published Free plan](https://nodeflare.app/pricing) advertises USD 0, 3M CU/month and 10 requests/s. [Quota documentation](https://nodeflare.app/docs/rate-limits) describes a 429 on exhaustion and optional paid top-ups. This does not establish the owner's current plan, remaining balance, endpoint-to-account association or disabled paid options. Obtain a redacted dashboard record of those items and confirm no PAYG, automatic top-up or paid subscription is active. Supply the two variables to the Codex process environment through a secure local mechanism; never paste credentials into chat or commit them.

After preflight, use the existing 101-item remainder for the minimum pinned proof and trace capability checks. Trace output alone cannot authenticate transaction-index state. Require a trusted canonical root and verified parent-state replay or equivalent witness. WSS is not needed for the initial HTTP checks and must not be connected without counting any chargeable items.

The retained [SonarX pilot](../P03-B2.2/REPORT.md) contains filtered provisional logs, not full canonical state or independent pre-state. The existing six one-block replay samples and boundary witnesses do not establish representative AP-11 coverage. Q01 remains complete; Q02-Q08 retain the limitations below. No new acceptance requirement closed. No source changed, so prior regression results remain applicable. RPC use remains 193/294, expenditure USD 0; AC09, AM04 and M05 remain BLOCKED and P10 NOT STARTED.


## Current continuation - provider capability review

Checkpoint 6a77c7a394aa6b383cf57be5e651fb7471263b82. AC09, AM04 and M05 remain BLOCKED; P10 NOT STARTED. Public documentation was reviewed on 2026-12-28. No new blockchain RPC items were sent: 193/294 used, 101 remaining, USD 0. No source changes. The previous captures and validation below remain applicable.

### Provider decision

| Provider | Documented access and limitations | Qualification decision |
|---|---|---|
| [PublicNode Arbitrum](https://arbitrum.publicnode.com/) | Shared keyless RPC is free; historical state requires a free Allnodes token. The keyless request previously returned 403. No published guarantee found for historical proofs, EIP-1898 or prestateTracer on that token. | Conditional candidate only. Create an [Allnodes account](https://www.allnodes.com/), open PublicNode Tokens and generate a token. Confirm applicable limits and methods before use. |
| [NodeFlare](https://nodeflare.app/chains/arbitrum) | Keyed Arbitrum endpoint lists proof and debug methods; [Free](https://nodeflare.app/pricing) advertises USD 0, 3M CU/month and 10 requests/s. [Method weights](https://nodeflare.app/docs/rate-limits) list proof 20 CU and debug 100 CU. Keyless historical proof failed; debug requires a key. Exact historical proof depth, EIP-1898 and prestateTracer on this chain are unverified. | Conditional candidate for proof and trace, not independently qualified. [Register](https://nodeflare.app/sign-up), select Free without payment or top-up, create an Arbitrum One endpoint using the [setup guide](https://nodeflare.app/docs/quick-start). Confirm remaining CU and hard quota behavior in the account. |
| [SolidRPC](https://solidrpc.io/docs/chains/arbitrum-one) | Arbitrum docs limit proofs to 96 blocks behind head; historical calls and traces are listed. [Public access](https://solidrpc.io/docs/public-rpc) has separate restrictions; earlier public route hit 429. [Free plan](https://solidrpc.io/docs/pricing) advertises 10K responses/day, 10 calls/s, one unit per method. | No old proof at block 250000000 on documented route. Account registration cannot remove the documented proof window. Do not retry the rate-limited public route. |
| [dRPC](https://drpc.org/docs/arbitrum-api) | Public historical block/receipt access succeeded, historical state/proof did not. Debug and trace are documented paid-tier only; [rate limits](https://drpc.org/docs/howitworks/ratelimiting) vary. | Retain existing evidence; paid tracing is outside budget. |
| [BlockReq](https://blockreq.com/rpc) | Keyless public route covers only the latest 1024 blocks. [Free grant](https://blockreq.com/docs/pricing/plans/) advertises 3M requests/30 days and excludes debug/trace. [Proof docs](https://blockreq.com/docs/build/api-reference/arbitrum/eth_getProof/) recommend paid endpoints for old state. | No qualifying keyless historical proof or trace; no calls made. |

For a keyed candidate, keep the full endpoint only in an untracked local secret store, never in chat or Git. Verify account-to-endpoint association, free balance, disabled PAYG/top-ups and method-specific limits before any request. Use the existing collector only after a separately reviewed secret-safe route is available; its allowlist currently permits keyless endpoints only. No account was created and no credentials were used. Provider independence remains unproven, including between public and keyed routes of one vendor.

### Evidence still needed

An independently trusted Arbitrum canonical root is required. Header hash agreement and a valid proof against an unanchored header do not establish L1 finality. Verify account/storage Merkle proofs against the trusted root and check runtime code hashes and immutable identities. Block-end proofs cannot establish transaction-index 29 pre-state. Obtain authenticated parent-state witnesses and replay all preceding Nitro transactions, including system effects, with the exact block context, checking commitments, or obtain independently verifiable equivalent transaction-index evidence. A prestateTracer response alone is not a proof.

The 101 remaining items are conditional on verified free access and suitable capabilities. For NodeFlare, 101 calls at the largest listed debug weight would be at most 10,100 CU under the published weights, assuming one item per call and no paid extras. This is a unit estimate, not verified account capacity or a promise of complete qualification. Prioritize pinned proofs and the necessary replay witnesses; stop on missing capability or disagreement. No live request was made for this review.

### Outstanding qualification and owner inputs

Q01 remains complete. Q02 needs representative qualified workloads and a matched AP-11 baseline. Q03 retains the historical proof, deployment and Algebra tick/fee gaps despite the bounded parity evidence. Q04 needs authenticated executor/adapter identities, pinned fork checks and independent contract security review. Q05 needs qualified executor cost and realized calibration evidence. Q06 needs historical signer exposure and transaction-index/receipt reconciliation plus durable host recovery evidence. Q07 needs measured production resource, backup and provider-independence evidence. Q08 needs separately authorized no-send shadow evidence. No additional gate was closed in this documentation review.

Minimum incremental RPC expenditure can be USD 0 only if a verified free account supports the required historical methods within its remaining quota. Independent review, representative workloads and durable production infrastructure have no verified price here; obtain quotes and authorization separately. No purchase or live execution is authorized. Roll back this documentation change by reverting its commit; preserve captures and ledger.


**AC09 BLOCKED · AM04 BLOCKED · M05 BLOCKED · P10 NOT STARTED.**
Baseline `de3115b7831988e922d582ba6cf56bbbfe60d2ff`, branch
`feature/v2-modular-architecture`. The owner authorized keyless public RPC only.
The [ledger](RPC_LEDGER.json) records 193/294 items, zero retries and USD 0
expenditure. No authenticated endpoint, signing, broadcast, deployment or
persistent shadow was used. The remaining 101 items are a ceiling, not a
requirement to spend them. Earlier checkpoints below retain their original scope.

## Public acquisition and verification

All reads were bounded to one item per HTTP exchange and at least one second
between dispatches per provider. The collector disables redirects and retries;
it stops a provider on HTTP access/rate errors. Results and request metadata are
retained outside Git at the ledger location. The ledger contains each request,
purpose, status, elapsed time and response SHA-256. Backend independence remains
unproven even when public operators and responses differ.

| Public source | Observed capability and limitation |
|---|---|
| [Arbitrum](https://docs.arbitrum.io/chain-info) | 1 item, HTTP 403; no retry. |
| [SolidRPC](https://solidrpc.io/docs/chains/arbitrum-one) | 25 items. Historical header, hash-pinned state, code, receipts and logs succeeded; HTTP 429 stopped access. Documented proof window is 96 blocks. [Public endpoint](https://solidrpc.io/docs/public-rpc) used without a key. |
| [PublicNode](https://arbitrum.publicnode.com/) | 3 items, chain/head succeeded; subsequent state call denied with HTTP 403 and token requirement. |
| [1RPC](https://www.1rpc.io/ecosystem/arbitrum) | 5 items, historical header matched; historical state unavailable and HTTP 429 stopped access. |
| [dRPC](https://drpc.org/docs/arbitrum-api) | 49 items. Historical header, full block and receipts succeeded; historical state and proof unavailable. Recent hash-pinned proof verified for two slots. [Public cost policy](https://drpc.org/docs/specs/balancing/costmodel) states public-provider requests are not charged. Trace API is paid-tier only. |
| [RPCFree](https://www.rpcfree.com/arbitrum-rpc/) | 1 item, HTTP 301; redirect not followed. No archive or trace claim verified. |
| [NodeFlare](https://nodeflare.app/blog/free-arbitrum-rpc-endpoint) | 109 items. Historical hash-pinned calls, code, pool state and Quoter responses matched the other public captures where compared. Historical proof returned -32000. Public debug/trace access is restricted; no keyed endpoint used. |

Observed all-attempt p50/p95 milliseconds were 561/943 for SolidRPC (25),
491/759 for dRPC (49), and 516/926 for NodeFlare (109). Other samples are too
small for meaningful latency estimates. These are development-connection
observations, not production capacity or provider guarantees. The 193 results
include 182 successes, five RPC -32000 errors, one RPC revert, two HTTP 403,
two HTTP 429 and one HTTP 301. The revert was a diagnostic call to a private
deployer field; its hash-pinned storage slot was read separately. Provider limits and billing semantics are not interchangeable
with request counts. No paid plan or account was used.

Block 250000000 hashes to
`0xa1cd445b4d96c115e590864242aee208ee240accd93ef147fab4a655080f5de5`.
SolidRPC, 1RPC, dRPC and NodeFlare returned the same header; local RLP hashing
reproduced it. This establishes consistency, not independent L1 finality.
dRPC's 30 transaction envelopes and 30 receipts reproduce the header transaction
and receipt roots using the existing Nitro verifier; 82 ordered logs reconcile,
including one nonempty filtered response. Transaction and receipt index 29
identities match. The historical state root was
`0xce3dab8f54524527640f6ae3cd579fef8c7b840f0585490da031e03a4ce7c7ed`.
At recent block 537481120, the dRPC account/storage proof for pool slots 0 and
4 verifies against that header's state root and slot 0 agrees with the pinned
ABI call. The root itself has no independently trusted L1 anchor. No proof was
obtained for the historical root or transaction-index pre-state.

At the historical hash, WETH decimals were 18 and Uniswap WETH/USDC.e slot0
matched across public endpoints. Eight configured runtime bytecodes matched
byte-for-byte across SolidRPC and NodeFlare, along with sampled Uniswap pool,
router and Quoter associations. Across the complete ledger, 42 same-request
cross-provider comparisons matched. This does not authenticate code against
reviewed deployment artifacts or establish independent operators. The configured
Camelot factory returned pool `0x521aa84ab3fcc4c05cabac24dc3682339887b126`;
its operator was `0x6c70ec64217cfe81a7961168ce9909ebad7c2935`.
The existing pinned V1.9 runtime verifier matched factory, deployer, pool and
operator normalized templates and all immutable words. The deployer factory
slot also matched the configured factory. These are hash-pinned provider
responses, without historical account proofs or a trusted origin.
Both fee configurations and four timepoints were read at the same hash.
Two Algebra Quoter calls returned fee 149. Sparse reads do not prove global
ring ordering, preceding in-block volume or exact local Algebra parity.

At block 537481748, the bounded Uniswap USDC/USDC.e 100-fee sample used
28 initialized ticks in two bitmap words. Two directions at 100 raw input
matched deployed Quoter amounts 99 and 98, final sqrt prices and Quoter bitmap
counts across dRPC and NodeFlare. A third 10^10 input matched with one
initialized crossing against NodeFlare. Three larger/directional samples left
the bounded witness and correctly failed closed; they are excluded from parity.
Uniswap's [PoolTicksCounter](https://github.com/Uniswap/v3-periphery/blob/main/contracts/libraries/PoolTicksCounter.sol)
counts an inclusive bitmap range and can report one when start and end ticks
are equal. The pinned test now checks that exact counter semantics. This is
limited parity evidence for one pool and two sizes, without independently
authenticated state for that sample or proof of general deployment qualification.

## Q01–Q08 qualification matrix

| Work | Result | Evidence and remaining action |
|---|---|---|
| Q01 | COMPLETE | Existing requirement inventory retained below. |
| Q02 | BLOCKED | Six retained one-block samples and this bounded block do not provide matched representative AP-11 workload or transaction-index state. Obtain qualified representative replay and baseline under identical conditions. |
| Q03 | BLOCKED | Header, receipt, code, association and bounded Uniswap parity checks above. Obtain independently anchored roots, deployment/runtime and immutable verification, broader pinned Quoter coverage, complete required tick and Algebra observation/transition evidence. |
| Q04 | BLOCKED | Aave provider resolved the configured pool; premium 5 bps, four reserve responses and underlying balances captured. Reserve flags reported active, unpaused and flash-enabled. Executor/adapter deployment identity, independent security review and pinned adversarial fork remain missing. |
| Q05 | BLOCKED | Historical ETH/USD round, decimals, reserve fees, gas prices and a NodeInterface estimate captured. The ETH/USD answer was 240588000000 at 8 decimals, updated 32 seconds before the block. The sample Quoter calldata returned 152635 gas including 18024 L1 gas, at 10000000 wei/gas. This is not executor calldata or realized cost calibration. Fresh qualified asset valuations, policy and actual execution costs remain required. |
| Q06 | BLOCKED | One historical transaction/receipt and full block commitments verified. Existing M05 offline recovery remains valid. No signer exposure records, independent transaction-index balance/storage or host durability and finality evidence. Reconcile historical signer exposure before any future signer activation. |
| Q07 | PREPARED / BLOCKED | Public limits and measured request latency above. Production host capacity, provider independence, archive/tracing guarantees, monitored quotas and backup/restore remain unqualified. |
| Q08 | PREPARED / BLOCKED | Existing no-send shadow boundary retained. Representative qualified state, separately bounded shadow duration and operational authorization remain missing. No synthetic opportunity is counted as production qualified. |

No acceptance gate is promoted. AC00–AC09 remain blocked where previously
required; AP-11, AM04 and M05 remain blocked. Historical evidence below is
preserved. The prior authenticated-account preflight is superseded only for
keyless public endpoints.

## Reproduction and limits

With the retained capture, run `python docs/v2/evidence/AC09/summarize_public.py
--root <capture> --ledger <ledger-copy>` to verify response checksums and paired
responses. From `go/`, build `../docs/v2/evidence/AC09/verify_public.go` and
run the resulting executable with `-root <capture>` to verify header hashes,
receipt roots and the recent storage proof. Run
`TITANARB_AC09_PUBLIC_CAPTURE=<capture> go test -count=1 -run TestAC09Public
./internal/quotes ./internal/replay` using the local toolchain. The focused
tests reuse the existing local quote and Nitro commitment verifiers. Capture
integrity is not a trusted chain anchor. No private keys are required.

The collector `acquire_public.py` accepts an explicit read-only plan and uses
the same capture directory for the cumulative budget. Do not start a new
directory to reset the budget. Stop on provider restrictions, disagreement,
missing evidence or exhausted allowance. Remaining external evidence requires
an independently trusted canonical anchor, archive state and transaction-index
replay or witnesses, independently reviewed deployment and signer exposure
records, and representative qualified workloads. Any additional budget or
paid service requires separate owner authorization.

Rollback by reverting the scoped qualification commit. Preserve external
captures, journals, nonce reservations and stop state.

## Validation

Go 1.26.4 offline: `go build ./...` passed (20.9 s),
`go test -count=1 -timeout 4m ./...` passed (96.3 s),
`go test -race -count=1 -timeout 4m ./...` passed (135.7 s), and
`go vet ./...` passed (2.1 s). The full suite preceded the final opt-in
quote-capture test extension. After that extension, the focused quote capture
and counter-boundary tests passed under normal and race execution, and
`go vet ./internal/quotes` passed. The focused replay capture test passed
against 30 bodies, 30 receipts and 82 logs. A tampered storage value was
rejected even after recomputing the capture checksum. No contract source
changed, so the prior offline Foundry result remains the applicable evidence.
Optional capture tests skip without `TITANARB_AC09_PUBLIC_CAPTURE`; they
were explicitly run against the retained captures for this report.
The Algebra runtime capture test also passed normally and under race, and
`go vet ./internal/dex` passed after its addition.

## Earlier qualification continuation — historical

**AC09 BLOCKED; AM04 BLOCKED; M05 BLOCKED; P10 NOT STARTED.** The owner approved up to 294 read-only items conditional on verified free allowances. No blockchain RPC was sent. The configured endpoints are present in the existing untracked dotenv file, but current account association, free balance and hard zero-charge enforcement could not be established. Public documentation does not satisfy this account gate. No source or execution policy changed.

Starting HEAD `badd00d0ea49519226b9864b30ec94c525537c23`; clean worktree and expected branch verified. [RPC consumption ledger](RPC_LEDGER.json) records the preflight and zero actual items. The prior qualification matrix and offline validation remain below.

## Provider preflight

The provider sign-in pages required authentication in the available browser session. No account changes or credential entry were made. The December 27 owner dashboard observations in [P06.3-SW](../P06.3-SW/REPORT.md) are historical and do not establish current usage, endpoint association or spend controls.

| Provider | Public evidence | Account-specific result |
|---|---|---|
| SolidRPC | [Pricing](https://solidrpc.io/docs/pricing) states 1 response unit per billable method, including batch members and node errors; public Free is 10K/day. [Arbitrum capabilities](https://solidrpc.io/docs/chains/arbitrum-one) lists archive calls but limits eth_getProof to the most recent 96 blocks. | UNVERIFIED. No current authenticated plan, remaining shared quota or disabled overage/PAYG proof. No historical proof capability inferred. |
| Ankr | [Pricing](https://www.ankr.com/docs/rpc-service/pricing/) lists 200 credits per EVM HTTPS method, 600 for verifiable RPC. [Charging policy](https://www.ankr.com/docs/rpc-service/charging-policy/) describes 200M monthly Freemium credits and different Premium/Enterprise overage behavior. | UNVERIFIED. No current account plan, endpoint association, remaining free credits, rate limits or hard no-charge control established. |

Public documentation was checked on 2026-12-28. It does not prove that the configured credentials use these plans or that provider backends are independent. Previous historical provider agreement establishes matching recorded responses only. No test RPC was used to discover billing.

The approved 294-item non-observation envelope covers 10 chain/header, 12 code, 16 association, 32 core/config, 128 tick and 96 Quoter items. The prior AC09 proposed provider caps are 244/50. The older [DQ stage table](../P06.3-DQ/REPORT.md) minus observation rows sums to 245/49, a one-item split discrepancy. The total agrees. Do not silently exceed the 244 primary cap or reassign work without reconciling the exact stage allocation. No observation proofs, historical receipt acquisition, broad replay or shadow calls are included in this envelope. The older [IV](../P06.3-IV/REPORT.md) 452-item conditional envelope is not authorized.

At published standard HTTPS weights, 244 SolidRPC items would consume at most 244 response units and 50 ordinary Ankr EVM items would consume 10,000 credits. Verifiable RPC has a different published weight. These are planning estimates, not verified account limits or cost guarantees. At the published Ankr PAYG rate, 10,000 credits have a USD 0.001 equivalent, which is not authorized. Actual usage and expenditure are zero.

## Current qualification matrix

| Work | Result | New evidence and remaining dependency |
|---|---|---|
| Q01 | COMPLETE | Existing inventory reused; no gate waived |
| Q02 | BLOCKED | No new representative qualified replay or independent transaction-index witness; prior six local samples cover zero complete days |
| Q03 | BLOCKED | Public capability limits identified; no authenticated roots, deployment runtime, pinned tick or Quoter evidence acquired |
| Q04 | BLOCKED | Offline contract tests retained; deployed funding/executor identity, pinned fork and independent security review missing |
| Q05 | BLOCKED | No candidate-specific calibrated costs or qualified fresh valuations acquired |
| Q06 | BLOCKED | M05 synthetic recovery remains valid; historical signer exposure and independent receipt/finality evidence unavailable |
| Q07 | PREPARED / BLOCKED | Public provider terms and local resource observations recorded; production capacity and account-specific limits unverified |
| Q08 | PREPARED / BLOCKED | Existing no-send shadow boundary retained; live shadow and qualified evidence not authorized |

No new qualification gate closed. AP-11, AM04 and M05 require matched representative evidence; synthetic performance cannot close them. No production execution authority is enabled.

## Consolidated external prerequisite

To resume the approved tranche, supply redacted authenticated dashboard/provider evidence for each configured endpoint: account association without keys, active plan, timestamp, free balance after shared consumers, reset, method and batch billing rules including failures, rate limits, overage/PAYG disabled and a hard USD 0 stop. Confirm provider independence with operator evidence or use an independently authenticated chain checkpoint. Reconcile the one-item provider split above within the approved 294 total. Freeze the pool list and exact hash, then use zero retries and 2 items/s/provider; stop on mismatch, unsupported required method or exhausted budget.

Separately supply trusted origin/anchor and transition evidence, canonical transaction-index balances/storage, representative replay and reference baseline, deployed identities and independently reviewed executor/adapter code, qualified price/funding/cost evidence and historical signer exposure records. No private keys are requested. Additional proof, receipt, fork and representative/shadow work may require more items or infrastructure; no amount beyond 294 or any expenditure is authorized. Exact additional counts depend on the supplied scope and must be itemized before requesting approval.

## Validation

No source changes were made. The prior checkpoint's full Go build, uncached unit/race, vet and offline Foundry checks passed, with 42 Foundry passes and two fork/integration skips. They were not repeated for this documentation-only preflight. Local link and diff checks were run. Live blockchain RPC items 0/294; actual expenditure USD 0. Roll back by reverting this documentation commit without altering journals or runtime state.

## Previous qualification checkpoint

# AC09 - production qualification checkpoint

**AC09 BLOCKED. AM04 BLOCKED. M05 BLOCKED. P10 NOT STARTED.** This is an offline qualification preparation checkpoint. No production authorization, live shadow, signing, deployment or submission is enabled.

Candidate `8ad2da9ce156cf7dd5f7565abee7c3eb1211deca`, branch `feature/v2-modular-architecture`. The source is unchanged from `1982cfee1ff082ef1e4ad1e0a22688ae2faa4252`; the intervening commit records M05 evidence. The expected checkpoint and clean tree matched at entry; 078b965 is an ancestor. Tests below use this candidate with local Go 1.26.4, Windows amd64 and offline module resolution. This report does not certify deployed code or grant execution authority.

## Q01 - dependency inventory

The authoritative gates are in [Acceptance Criteria](../../../../TITANARB_V2_ACCEPTANCE_CRITERIA.md), R11-R13 in [Master Spec](../../../../TITANARB_V2_MASTER_SPEC.md), units in [Economic Model](../../../../TITANARB_V2_ECONOMIC_MODEL.md), and AP-11 in [MIAP-01](../../../../TITANARB_V2_MARKET_INDEPENDENCE_SPEC.md). The following are outstanding gate obligations; historical offline passes retain their original scope. All evidence is local or previously recorded. Each missing external witness has an unknown acquisition cost until the specific provider units and account limits are verified. No paid work is authorized.

| Requirement | Existing evidence | Missing evidence / next action | Environment and dependency | Result |
|---|---|---|---|---|
| AC00 / R01 | P00 baseline and audit register | Independently identify deployed version and effective redacted production configuration; preserve A01-A13 evidence | Owner deployment records | BLOCKED |
| AC01 / R02-03 | P01 and P03-R1 integer, fee and rounding tests | Calibrate actual calldata gas and L1 costs on pinned deployment, compare conservative caps with qualified outcomes | Authorized pinned fork and calibrated cost evidence | BLOCKED |
| AC02 / R04 | P02/P04 trace and fault tests | Representative trace reconciliation including <=5% controlled critical-path residual, matched state lag and outcome denominators | Qualified replay / later shadow | BLOCKED |
| AC03 / R05 | P03-B2.2 provisional log pilot and small pinned samples | Independent transaction-index pre-state, coverage, ordering and calibrated comparison; alternatively separately owner-approved equivalent evidence ADR. No six-month acquisition authorized | Independent canonical replay or approved equivalent | BLOCKED |
| AC04 / R06 | P04 deterministic provider faults | Provider-specific verified caps, canonical failover and measured latency on intended infrastructure | Verified account quotas and authorized bounded probes | BLOCKED |
| AC05 / R07 | P05, M05 offline journal, gap and isolation tests | Pinned independent reconciliation and >=7 days representative shadow with no unexplained divergence; bounded ticks do not prove full coverage | Authorized read-only environment and independent references | BLOCKED |
| AC06 / R08 | P06-P06.3 integer Solidity differential and sparse proof tests | Deployed runtime identity and canonical hash-pinned Quoter parity; Algebra tick, fee, observation and trusted origin/anchor evidence | Authenticated checkpoints, pinned state proofs and qualified deployments | BLOCKED |
| AC07 / R09 | P07 and M03 bounded full/incremental parity | Representative qualified market-state and policy coverage, attribution and deferral reconciliation | Qualified replay / independent enumeration | BLOCKED |
| AC08 / R10 | P08 exhaustive synthetic 300/300 and 200/200 positive recall | Representative supported recall and gap against qualified evidence, including target denominator and funding/cost calibration | Independent qualified replay, fixed policy and budgets | BLOCKED |
| AC09 / R11-12 | P09-FINAL, audit ledger, M05 scoped recovery and reporting | All above plus security, deployed/fork, funding, ordering, simulation, recovery and operational evidence below | Independent review, deployment and owner authorization | BLOCKED |
| AP-11 / AM04 | M05 synthetic stage measurements | Matched representative baseline and candidate with stage distributions, resource and coverage denominators | Same host/toolchain and qualified workload; see Q02 | BLOCKED |

AC10 shadow and AC11 live release remain separately gated. AC12 expansion is outside this assignment. Neither an AC09 preparation report nor passing offline tests changes those gates.

## Q02 - representative evidence

The existing local replay directory under `%LOCALAPPDATA%/TitanArb/replay/p03-b21b-6b8d79c` was inspected without reading credentials. The current `replay verify` accepted six one-block captures: three SolidRPC UTC openings, one mirrored Ankr opening, route-parent and retryable. Each reports zero gaps and zero complete UTC days. This verifies local checksums, header/body/receipt consistency as implemented, not independent chain finality. The first mirrored opening has identical block, canonical header, transaction bodies and hashes, receipts, receipt root, L1 gas and 24 state fields. Independent backend ownership is unproven.

`replay window` accepted the four boundary witnesses. The previously frozen window is [2024-09-04, 2024-09-07) UTC, heights 249817811 through 250846779 inclusive. Only boundaries and opening samples are retained here. The boundary, economic sample and route probe SHA-256 values match the [P03-B2.1b report](../P03-B2.1b/REPORT.md). The current `replay economics` emits one block-end record for each opening; these do not establish pre-transaction balances or storage. USDC/USDT historical feeds were stale in the prior sample, and the single captured calldata fee is not route-wide calibration. The [SonarX pilot](../P03-B2.2/REPORT.md) is provisional filtered logs, not canonical state or a complete opportunity universe.

The current verifier returned these data digests (the digest includes the plan, so provider-specific values differ):

| Capture | Verified blocks | Data SHA-256 |
|---|---:|---|
| SolidRPC opening 249817811 | 1 | `f03cb7d41cba09c0472629b44729ff9284f8547542d916d2678a6876942753d3` |
| SolidRPC opening 250161129 | 1 | `d9c0c6f647c85dd95ffe40aa6fbbe80fbbfa12cfa5fa498084e93d951d086782` |
| SolidRPC opening 250503735 | 1 | `01ef26fa497b7849dcaa60ddf100ca6ccbf1ad28a14fc772d293440ed4302596` |
| Ankr opening 249817811 | 1 | `a10ff80ae482704a417023d52fab1f8476d37d9d5e1b375cd946dd96faf7f509` |
| Route parent | 1 | `0ccd03125c3c3c457a1c0be73006bf24bfd1ecf4ca879c45fb1cb0687ec9e7dd` |
| Retryable | 1 | `7db492f478a760383b67518f71525a1b3ff46e7047b237fe1a236aa184172bfd` |

The opening comparison also matched all seven ordered transaction bodies and receipts. These are stored response comparisons, not independently authenticated state proofs.

No retained representative qualified replay or independent transaction-index witness was established. No representative AP-11 comparison was run. M05 synthetic measurements remain valid only for their declared workload. Before comparing, freeze qualified market scope, canonical and pre-state provenance, policy, seed, size budget, exclusions, input size and resource limits. Run the retained MIAP baseline and candidate under identical toolchain/hardware; record stage p50/p95/p99, active and empty cycles, complete/deferred work, allocations, working memory, RPC items, queue delay and cancellation. Use the M03 reference `698d2d2c3adb6a5af8bfa5ec6fc04edb0df8cf24` and preserve the historical P09 4.409 ms synthetic reference separately. Do not select tolerances after observing results.

Reproduction from a locally built `go/cmd/replay` binary uses `verify -dataset <capture>`, `window -boundaries <root>/boundary-headers.json` and `economics -dataset <capture>`. All are offline paths; no capture command was used. Exact retained SHA-256 values are in P03-B2.1b.

## Q03 - canonical market and protocol

**BLOCKED.** Existing Uniswap V3 and Algebra source/math parity and bounded witness tests remain valid offline. [P06.3-Q](../P06.3-Q/REPORT.md), [SW](../P06.3-SW/REPORT.md) and [IV](../P06.3-IV/REPORT.md) distinguish address/source identity, bytecode templates, authenticated storage and independently trusted roots. The latter requires authenticated origin/anchor and chain transition evidence; provider agreement alone is insufficient. Verify runtime immutables, factory/pool/router/quoter associations, token order and decimals, initialized ticks, spacing, fees, operator, directional config and observation invariants at one hash. Obtain independent pinned Quoter comparisons for both directions, boundaries, crossings and reverts. The default RPC tick reader cannot establish arbitrary full-domain or Algebra fee/tick qualification. Reject missing witnesses; no latest/numeric fallback. Reconcile gaps and reorgs against pinned references and collect the required shadow period.

## Q04 - funding and contract security

**BLOCKED.** [P09-FINAL](../P09-FINAL/REPORT.md) records runtime-template digests, not deployed bytecode. [Audit ledger](../AUDIT_REMEDIATION/LEDGER.md) records contract FIXED_UNVERIFIED. Local tests cover authenticated callbacks, actual balance deltas, repayment, allowance clearing, reentrancy, minOut and profit checks. Require independently reviewed exact deployed executor/adapter code, immutables, proxy/upgrade authority if applicable, funding reserve identity, eligibility, liquidity, premium and repayment; run adversarial pinned fork tests. Independent security review must close critical/high findings. No deploy or funding action is authorized.

## Q05 - economics and costs

**BLOCKED.** P01/P03-R1/P08 preserve expected versus conservative output, premium, slippage and costs. Block-end historical unit prices are not exact candidate transaction estimates. Require fresh independently sourced valuation, verified funding and trading fees, chain-specific L1/L2 and priority costs without double counting, calldata-specific pinned simulation, actual fee and loss valuation and owner-approved surplus and loss caps. Record expected, conservative, required and realized values separately; report errors and cap breaches for matched receipts. Unknown costs and stale prices remain unknown. Reporting currency does not affect execution economics.

Ordering evidence also remains missing. Obtain current chain-specific ordering semantics, fee caps and independently measured network samples with uncertainty before applying any inclusion model. Historical P09 ordering references are not current production observations. No probability or profitability claim follows from the pilot.

## Q06 - lifecycle and operational recovery

**BLOCKED for production.** M05 C01 proves combined synthetic process restart, pending/unknown/submitted ownership, retained reservations, stop latches, isolated synthetic receipt reconciliation and continued healthy planning. H/J are closed in the documented offline scope; I/K remain FIXED_UNVERIFIED in the audit ledger. Journal file sync/rename and Unix directory sync are implemented; Windows directory durability is weaker. Verify actual host/power-loss behavior, independent canonical receipt commitments, signed payload identity, strict status, cost valuation, finality/reorg and restart reconciliation. Test ambiguous submission without releasing or replacing the nonce. The default daemon has no qualified signer or submission authority.

The prior VPS is cancelled. Obtain historical signer inventory, transaction hashes, nonce ranges, unresolved submissions, receipts, journal backups and independent exposure reconciliation. An empty journal is not evidence that a previously active signer has no exposure. If records cannot be recovered, keep that signer disabled; a separately authorized recovery decision and verified onchain history are required. No keys are requested here.

## Q07 - infrastructure and conditional authorization

**Preparation complete; operational readiness BLOCKED.** The current local host reports Intel i3-4170, 4 logical processors, 17.1 GB physical RAM and approximately 59.1 GB free on C: at inspection. This is a development machine, not a production sizing result. M05 synthetic stage test sampled about 28.5 MB working set for its small fixture; that is not a daemon memory bound. M03/M05 paired component measurements and M05 GC/queue data are in [M05](../M05/REPORT.md). Production CPU, RAM, durable storage and network headroom require representative workload measurements and explicit limits. Size journals for maximum unresolved exposure and retention, checkpoints and backups; benchmark sustained state lag, RPC and websocket recovery, queue p99 and RSS under the intended load before selecting infrastructure. Require monitored persistent storage with tested restore, scoped supervision, secure secret references, alerting, independent providers, and a tested global/scoped stop. No VPS is provisioned or changed.

One conditional owner authorization package is needed before any live calls:

1. Supply authenticated canonical checkpoints and chain rules, qualified replay inputs or an approved equivalent evidence ADR, deployment manifests, historical exposure and independent security review. Supply redacted account-to-endpoint association, current free balance, reset, shared quota, method/batch/failure weights, rate and hard zero-charge enforcement for each provider. Prior [SW](../P06.3-SW/REPORT.md) dashboard observations are dated December 27 and do not establish current allowance or endpoint association.
2. Proposed first bounded read-only tranche targets Arbitrum One chain 42161, block 250000000, hash `0xa1cd445b4d96c115e590864242aee208ee240accd93ef147fab4a655080f5de5`. Purpose is deployment identity, core state, tick and pinned Quoter evidence. Require canonical hash selectors, historical code, calls, receipts/logs and chain/header checks. The earlier DQ non-observation envelope is 294 JSON-RPC items, including 10 chain/header, 12 code, 16 association, 32 core/config, 128 bitmap/tick and 96 Quoter items. Propose at most 244 primary and 50 secondary, 2 items/s/provider, zero retries, abort on mismatch, unsupported required method or exhausted budget. This is a conditional planning ceiling, not a claim that all evidence fits or that either provider is independent. Require a frozen pool/deployment list and verified free billing before approval. Maximum authorized spend must be USD 0; otherwise do not run.
3. Full Algebra proof qualification is excluded from that tranche. The earlier IV conditional plan adds 158 items for origin, runtimes and adaptive proofs, giving 452 total (402 primary / 50 secondary) under its assumptions. The origin hash, independently trusted root and transition evidence are not established, so this is not an executable budget. Freeze the origin and proof keys and re-approve a complete itemized plan before any such calls. Additional receipt/fork and representative replay or shadow evidence is not included in 452. Its volume and cost cannot be bounded without the chosen evidence scope. Obtain a separate explicit limit before acquisition. Count items and maximum billable weights separately; batching does not guarantee a discount. No purchases, overage or automatic retries.

The actual live budget remains 0. Estimated additional RPC cost for this offline checkpoint is USD 0. A future zero-cost run is conditional on verified hard free limits; external security review, infrastructure and representative data costs are unknown and not approved.

## Q08 - controlled shadow preparation

**Offline preparation complete; live shadow BLOCKED.** The daemon connects canonical observations, route discovery, local quotes, sizing and planning. In the default path `unavailableV2Evidence` and the empty economic frame reject qualified sizing and execution. Synthetic qualified authorities exercise planning in M05 only. The observation path never submits. Distinguish observed state, discovered routes, evaluated opportunities, qualified recommendations, execution-eligible plans and authorized transactions; missing evidence is unknown, with terminal reasons and deferred counts. No production-qualified opportunities or transaction authorizations were observed. Require separately authorized read-only/shadow operation with no signer, independent state reconciliation and all relevant counters before claiming AC10 evidence.

## RPC and cost accounting

All work performed here consumed 0 live RPC items and USD 0. Proposed counts below are JSON-RPC items, including failures, not HTTP requests or provider billing units. Unknown is not a zero-cost estimate.

| Work | Conditional external items | Cost and stopping condition |
|---|---:|---|
| Q01 inventory | 0 | USD 0, local documents |
| Q02 representative replay | Unknown | Supply independently qualified retained data first; no bulk acquisition authorized |
| Q03 deployment/state tranche | <=294 | USD 0 only with verified hard free limits; otherwise stop. The <=452 extended envelope is not approved |
| Q04 funding/security | Included only for overlapping association calls in Q03; remainder unknown | Independent review and pinned fork scope/cost unknown |
| Q05 economic calibration | Unknown | Candidate/calldata-specific simulation and fee evidence require a separate itemized limit |
| Q06 receipt/recovery | Unknown | Historical exposure and independent receipt scope depend on owner records |
| Q07 infrastructure | 0 | USD 0 for assessment; hosting and provider costs unestimated and not authorized |
| Q08 live shadow | Unknown | No live shadow authorization; requires defined duration, method weights and per-provider cap |

## Qualification summary

| Work | Evidence and tested configuration | Result | Exact next action |
|---|---|---|---|
| Q01 | Gate inventory at candidate above | COMPLETE inventory | Satisfy missing gate evidence |
| Q02 | Six local replay verifies; four boundary witnesses; no complete days | BLOCKED | Supply qualified representative replay and compare matched baseline |
| Q03 | P06 source/fixture parity, no deployed witness | BLOCKED | Authenticate deployment, state and pinned Quoter results |
| Q04 | Offline executor tests and template digests | BLOCKED | Independent review and authorized pinned fork |
| Q05 | P01/P03-R1/P08 arithmetic, provisional historical inputs | BLOCKED | Calibrate exact calldata and funding with qualified valuations |
| Q06 | M05 combined synthetic recovery, I/K residuals | BLOCKED | Reconcile historical exposure and test host durability and receipts |
| Q07 | Local resource observation and conditional plan | PREPARED / BLOCKED operationally | Supply account, infrastructure and zero-cost bounds |
| Q08 | Default no-send daemon, synthetic planning tests | PREPARED / BLOCKED live | Separately authorize no-send shadow after evidence and limits |

## Validation and rollback

On the candidate above, from `go/` with Go 1.26.4, LLVM MinGW, `GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=1`, and live RPC/fork environment variables unset:

| Command | Result | Elapsed |
|---|---|---:|
| `go build ./...` | PASS | 20.54 s |
| `go test -count=1 -timeout 4m ./...` | PASS | 90.21 s |
| `go test -race -count=1 -timeout 4m ./...` | PASS | 134.94 s |
| `go vet ./...` | PASS | 1.84 s |
| `forge test --offline --summary` | 42 passed, 0 failed, 2 skipped | 1.46 s |
| `git diff --check` | PASS | - |

ArbitrumForkTest and IntegrationTest setup skipped without RPC variables. The optional pinned deployed Quoter and opt-in daemon/stage tests are not production qualification; their earlier scoped results remain in P06.3 and M05. No pinned fork or deployed parity test was run. Logs remain outside Git in the local temporary directory. No source was changed after this validation. No source or runtime policy changes were made for this checkpoint. The prior M05 evidence and historical P09 outcomes remain unchanged. Live blockchain RPC requests 0; expenditure USD 0. No production keys, signing, broadcast, deployment, infrastructure changes or P10 work.

Rollback by reverting the qualification documentation commit on the feature branch. Preserve all journals, unresolved nonce reservations and independent evidence. Do not start a signer or clear a stop to bypass qualification.

## Final qualification update

[Consolidated report](../FINAL-QUALIFICATION.md) · [Capture manifest](QUALIFICATION_CAPTURE.json).

Block 537769803 verified its header, transaction and receipt commitments,
eight receipts and 26 receipt logs, plus the pool account, slots 0 and 4 and
runtime hash relative to the captured root. The parent proof failed in
transport. Independent finality, complete Nitro execution, transaction-index
pre-state and the remaining Q02–Q08 qualification remain blocked. Q01 inventory
is preserved. The shared canonical verifier now binds transaction bodies to the
header hash. See the consolidated report for resource accounting and rollback.

## BlockReq and Willow qualification update

[Consolidated report](../FINAL-QUALIFICATION.md) and
[proof manifest](WILLOW_BLOCKREQ_MANIFEST.json) record verified parent account,
nonce, code hash and slots 0 and 4 for block 537769802. The parent header
links to the retained child. The official Willow verifier verified block
537769803 at signed level and rejected final level. This is sequencer
authentication under the Willow light-client trust assumptions. It does not
establish settled L1 finality or transaction-index pre-state. AC09 remains
BLOCKED. Eight additional public Willow items were used, with USD 0 expenditure.
