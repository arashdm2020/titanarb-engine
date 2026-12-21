# P00 baseline

## Repository and provenance

The workspace began empty. A no-checkout clone of the specification branch was materialized by creating `feature/v2-p00-baseline`. The branch was clean before evidence authoring. Remote HEAD and `master` both resolved to `eb5b64b139fe84cbb8a1cbdfbbf426cf5e10a478` (tree `569885d905e6f1bbdda14f1ae20df4357d982b97`). The remote specification ref resolved to `212973789a60500637ea2f605198d49739575134` (tree `c867d6a767a3cda6b00f9227279fd66102713300`). The specification is one direct child ahead of master and adds exactly the six root specification documents. P00 inherits their original blobs and the audited production tree.

## Architecture and dependencies

| Area | Audited entry points and responsibilities |
|---|---|
| Go runtime | `go/cmd/titanarb/main.go:51` loads configuration, assembles HTTP/WSS clients, market processing, scheduler, telemetry, Telegram, optional execution and a Phase 2 observer. `go/cmd/{universescan,mainnetobserve,mainnetsim,forkvalidate,forkexecute,benchmark}` are separate entry points. |
| Market state and discovery | `go/internal/{rpc,websocket,scheduler,pools,cache,universe,market}` provide transport, ingestion, cache and evaluation orchestration. `graph`, `routes`, `search`, `pairintel` and `quotes` handle selection and venue quotes. Existing quote paths use RPC. |
| Economics and execution | `opportunity`, `optimizer`, `pricing`, `fees` and `risk` implement current decisions. `decision` provides observer economics. `execution` builds and simulates ABI requests, with `safety`, `simulation`, `tx` and `wallet` at the execution boundary. |
| Go supply chain | `go/go.mod` declares Go 1.26.4, geth 1.17.1, Gorilla WebSocket 1.5.3, godotenv 1.5.1, gopsutil 4.26.1, x/crypto 0.55.0 and x/sys 0.47.0. The module lists 22 pinned dependencies including indirect requirements. `go/go.sum` has 88 checksum entries. |
| Solidity supply chain | Solidity source and `foundry.toml` pin 0.8.19. Foundry config requests Cancun, via IR and optimizer runs 200. `foundry.lock` and gitlinks resolve forge-std v1.16.2 (`bf647bd6046f2f7da30d0c2bf435e5c76a780c1b`) and OpenZeppelin v4.9.3 (`fd81a96f01cc42ef1c9a5399364968d0e07e9e90`). |
| Legacy Python | `bot/`, `requirements*.txt` and `pytest.ini` are retained. The Go execution suite includes optional Python parity. |
| CI | The audited tree has no tracked GitHub Actions workflow or build pipeline definition. Hosted branch protection and required checks remain unverified. |

## Configuration and deployment inventory

| Evidence | Source observation | Effective comparison |
|---|---|---|
| Networks and routing | `config/arbitrum.json` and `config/polygon.json` are chain templates. `go/cmd/titanarb/main.go:1392` accepts a market config path override. RPC credentials and signer material are process inputs. | BLOCKED. No operator snapshot of chain, provider accounts, runtime flags, market universe or allowlists. |
| Economics and safety settings | `go/internal/config/config.go:226–261` loads environment and parses dry run and execution settings. `go/cmd/titanarb/main.go:74,141–144,186,1035` wires persisted settings, observer flags, execution opt-in and quote budget. Source defaults include 2 blocks for candidate freshness and 40 quote units. See A03 for raw thresholds versus USD profiles. | BLOCKED. Effective profile, floors, budget, freshness, signer access, mode and redacted policy hash are unavailable. |
| Arbitrum executor | `script/DeployArbitrum.s.sol:48` wires the dynamic executor and Uniswap V3/Camelot adapters. `contracts/FlashArbitrageExecutor.sol:208–321` contains the 2–4-hop Aave V3 atomic route and callback. `go/internal/execution/abi/` carries executor and adapter v1 ABI snapshots. `interfaces/` contains Aave pool, adapter, both router families, Quoter V2 and pool interfaces. The Uniswap adapter expects the V3 SwapRouter interface documented in the deploy script. | BLOCKED. Deployed executor/adapter versions, bytecode hashes, deployed ABI parity, owner/authorized roles, token/adapter allowlists and actual router/pool identity are unavailable at a pinned block. |
| Polygon legacy | `script/Deploy.s.sol:26` deploys the fixed three-step `FlashTriangularArbitrage` with router allowlisting. `script/AllowlistTokens.s.sol:28` covers token administration. The runbook and fork suites describe historical setup. | Deployed identity and effective configuration unavailable. |

## Dataset, modes and rollback

The Phase 2 coverage audit names historical build `3888169` and a short observation window. Market and WSS remediation notes describe historical observations. The shadow comparison document records pending measurements. Preserve these as historical references. No raw capture, checksum, trace, deployment attestation, fork block fixture, or calibrated replay dataset was available for current comparisons. The roadmap's 35-pool/256-route workload is a benchmark scenario. Benchmark samples, distributions and replay coverage remain unmeasured.

P00 uses source inspection and isolated checks without chain endpoints. The production process and deployment scripts are outside this baseline run. READ_ONLY permits ingestion and replay with signer and sender unavailable. SHADOW adds unsigned simulation. FORK uses isolated chain state and disposable keys. LIVE requires separate owner authorization and verified versioned policy, limits, deployments and readiness. These are decision boundaries from Master Spec section 4. Effective capability enforcement at the deployed version remains unverified.

The rollback snapshot is the specification commit above. Revert the P00 documentation commit on its phase branch to withdraw the evidence while retaining history. There is no P00 runtime rollback operation. Functional ownership in the register identifies follow-up workstreams. Individual owner assignments and gate review remain pending.
