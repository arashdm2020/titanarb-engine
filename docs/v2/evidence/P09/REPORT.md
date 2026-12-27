# P09 — Execution and contract hardening

Baseline `91944040b6e8f33d6f7442652f074b62a3cf032e`, branch `feature/v2-p03-replay`. The final revision is the commit containing this report. Offline implementation is a checkpoint, not production authorization.

## Scope and gap assessment

| Area | Finding and disposition |
|---|---|
| State acquisition | Confirmed missing RPC tick source. Added hash-pinned Uniswap bitmap and initialized-tick reads with bounded interval and tick cap. Dense or unsupported evidence remains unknown. Algebra observation and tick qualification remain external. |
| Readiness | Confirmed global coupling. Discovery checks ingestion integrity globally and pool dependencies locally. Partial witnesses remain analysis-only until independently qualified. The 128-word bound is not a complete-domain guarantee. |
| Long gaps | Confirmed bounded backfill cannot establish continuity across arbitrary gaps. Explicit resynchronization establishes a fresh canonical base, marks discontinuity and invalidates prior generations. Failure leaves quarantine. It does not reconstruct missing history. |
| Dirty acknowledgments | Legacy evaluation may acknowledge early. Incremental discovery now acknowledges only a completed current indexed generation; generation comparisons preserve later mutations. Legacy execution is disabled. |
| Runtime | Previously separate P05–P08 interfaces. `runtimev2.Engine` connects publication, local discovery, sizing and exact re-quotation to an injected qualification authority. Its headless loop has no signer. The existing `cmd/titanarb` daemon is not switched to this API; production evidence-source and deployment wiring remain unimplemented. No live execution is enabled. |
| Legacy execution | Legacy linear sizing remains for legacy observation. The legacy pipeline cannot send after its final checks; it has no authority to bypass the new lifecycle. |
| Nonces and intent | Legacy ambiguous-send handling lacked the new durable ownership boundary. The V2 journal locks a chain/signer/policy scope and persists intent, reservation, signed bytes and submission-pending state before sending. Errors retain the nonce and budget. Restart maps pending to unknown; pre-sign states are safely reconciled as unsent. |
| Freshness | Added checks before preparation, before and after simulation, before signing, and before submission. The engine validates issued identities and current generation around external revalidation. Same-height and policy changes invalidate plans. Inclusion races remain. |
| Contract | Added callback asset, amount and parameter binding, one-use callback, actual per-hop balance deltas, initial-balance exclusion, allowance clearing and owner emergency stop. Existing deployment bytecode is unchanged; using this code requires separately authorized redeployment and review. |

## Boundaries and lifecycle

Plans own their calldata and bind chain, candidate, route, funding, block, generation, deployment, economic-frame digest, policy, calibration, quote proof, expiry and gas caps. The selected amount is re-evaluated with P01/P06. A qualified evidence source must establish actual deployment, funding, price, gas and risk validity at every stage; no production implementation is installed. The P08 analysis result alone cannot sign.

The journal uses an exclusive OS lock, checksummed snapshots, temporary-file sync and atomic rename, with directory sync on Unix. Protect its dedicated directory with host ACLs. Windows directory durability is weaker. Signed bytes are not returned by the public intent reader. Limit changes require explicit journal migration; mismatches fail closed. Maximum inflight, per-asset borrow, maximum cost, cumulative loss reservations, failure stop and manual resume are enforced. Same-hash rebroadcast is opt-in, bounded and revalidated; replacement signing is not implemented. Unknown signed or submitted intents retain reservations until independently reconciled. A persisted pending request may have been transmitted.

Pinned simulation checks calldata, destination, chain, value and gas context and requires the canonical hash selector. Receipt verification checks the transaction, committed receipts and logs, event amounts and fee accounting; a qualified loss valuer and explicitly approved fee model are required. Reorgs invalidate settlement and stop new execution. No automatic production submitter, signer, calibration or receipt valuer is installed.

## Ordering

Official references reviewed include [PGA](https://docs.arbitrum.io/how-arbitrum-works/priority-gas-auction/pga), [ordering announcement](https://blog.arbitrum.io/competing-for-transaction-priority-on-arbitrum/) and [Fast Feed](https://docs.arbitrum.io/how-arbitrum-works/priority-gas-auction/consume-fast-feed). Arbitrum One documents PGA ordering and effective priority subject to fee cap and base fee, with arrival ordering for ties. Fast Feed is an authenticated paid feed after ordering and cannot guarantee inclusion or canonicality. No subscription or empirical probability was assumed. The chain-scoped bid policy caps priority separately from total gas price. No live chain sample was acquired.

## Verification

Go 1.26.4 windows/amd64, local toolchain, `GOPROXY=off GOSUMDB=off`, CGO with existing LLVM MinGW. From `go/`: `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go vet ./...` passed. Focused tests cover actual P05–P08 orchestration to mock signing/submission/settlement, unqualified evidence, reorg/policy invalidation, gap resync, unknown restart, same-hash retry, concurrent reservations, stop and pinned calldata mismatch. Mock signer and provider are test-only.

`forge test --offline --match-path test/FlashArbitrageExecutor.t.sol`: Forge 1.7.1, solc 0.8.19, 24 passed, 0 failed, 0 skipped. Includes false adapter output with pre-existing balances and emergency stop. No deployed or pinned fork qualification was performed.

`go test ./internal/runtimev2 -run '^$' -bench '^BenchmarkP09IntegratedPlanning$' -benchtime=20x -benchmem`: 20 fresh two-pool synthetic fixtures, setup excluded, ingestion/publication and planning included. 4.409 ms/op, p50 3.871 ms, p95 6.431 ms, p99 6.431 ms, 285,364 B/op and 5,907 allocations/op. Percentiles use nearest lower rank over only 20 samples and are coarse. No production or inclusion latency claim. Dense mixed-hop integrated benchmarks, detailed per-stage distributions and retained-memory profiling remain open.

## Qualification and rollback

AC09 BLOCKED. AC00–AC08 retain their previous blocked status. The headless library is integrated in the offline harness, with no production daemon wiring or real qualification source. Independent security review, verified deployment and Quoter parity, pinned fork calibration, production fee and ordering evidence, provider health and state-lag policies, replacement authorization and recovery exercises remain required. Bounded tick acquisition for Camelot is unsupported. Receipt verification needs qualified historical price conversion and network-specific fee evidence. No claim of production readiness or complete operational qualification is made.

No live blockchain RPC, deployment, signing with production keys, broadcast or expenditure occurred. To roll back, revert the P09 commit on a new branch or commit without rewriting history. Preserve and separately reconcile any journal before changing code or policy; never delete unresolved nonce reservations. Contract changes require separate deployment authorization.

Next action is close the P09 integration and qualification gaps listed above. P10 and production activation remain unapproved.

## Completion assessment

- Functionally complete for the requested production-integrated engine: **No**. The tested offline orchestration and lifecycle are usable library boundaries. The primary daemon still uses legacy observation and has no V2 publication/evidence-source wiring.
- Headless read-only operation: available through `runtimev2.Engine.Run` with injected publications and evidence; the test harness exercises the library. There is no standalone qualified production entrypoint.
- Full offline lifecycle: exercised with deterministic test signing, submission and receipt authorities. The fixture uses no random seed. The real RPC receipt verifier and loss conversion still require independent integration qualification.
- High-severity open boundaries include production authority and policy wiring, independent contract and adapter security review, verified gas and fee calibration, provider/state degradation gates and replacement/conflict recovery. Signing and broadcasting remain disabled in the daemon. A production rollout would require separate authorization.
- Before P10, finish the outstanding integration and safety evidence under an assigned work order. Before controlled mainnet authorization, obtain the independent review, pinned fork and deployment evidence, calibrated costs and approved operational limits. No live chain checks were run.
