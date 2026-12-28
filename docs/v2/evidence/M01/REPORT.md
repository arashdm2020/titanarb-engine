# M01 — offline closure

Starting checkpoint `55ddb4add2bd16ae5db1449acf407b2badfa8ae7`, branch `feature/v2-modular-architecture`. The candidate is the commit containing this report. AM01 applies to offline compatibility; AC09 and production deployment qualification remain BLOCKED.

## Implementation and evidence

| Requirement | Evidence |
|---|---|
| WebSocket replacement | A proposed socket is checked for chain and independently witnessed canonical head before revision activation. On activation the old subscription is cancelled and joined, and a new subscription is opened. Reconnects repeat identity checks. HTTP polling and canonical state recovery remain responsible for gaps; a socket head alone cannot apply state. |
| Freshness | Each profile requires a separately resolved `witness_ref`. The witness chain, recent header timestamp, provider height lag and canonical hash are checked. The default witness age bound is 120 seconds, configurable up to 3,600 seconds. A timestamp up to 30 seconds ahead is allowed for clock skew. Different URLs do not prove independent backends. Operators must supply a trusted independent witness; no live provider independence is asserted. |
| Daemon isolation | `TITANARB_RUNTIME_BUNDLE` selects a bounded JSON list of chain workers at the actual daemon entry point. Each worker owns its RPC registry, canonical journal namespace, metrics and stop state. Duplicate chain IDs are rejected. An initialization failure does not stop other workers. No signer or execution authority is installed. |
| Scoped shutdown | Authenticated stop signals the daemon cancellation path immediately. Planning, polling, socket reads and in-flight configuration probes receive cancellation. Existing durable journals and unresolved nonce reservations are retained. The daemon joins its planning worker before closing its execution lifecycle, if present. |
| Configuration and RPC | Provider priority orders the registry, per-provider deadlines apply to HTTP calls, and optional shared quota groups retain the existing RPC accounting. Invalid, stale, wrong-chain and conflicting revisions are rejected before activation. Rollback revalidates the prior revision. |

The bundle entries name `profile`, `market`, `directory`, `executor`, `uniswap_adapter`, `camelot_adapter` and `control_token_ref`. Profiles use schema 1 with `witness_ref`, provider `secret_ref` and optional `websocket_ref`. The daemon resolves `env:` references locally. No credential values belong in these files.

For local control, opt in with `TITANARB_CONTROL_STDIO=1`. Send one JSON object per line on the process's private stdin with `chain`, `operation`, `token` and, for update, `config`. Operations are inspect, update, rollback and stop. Replies on stdout include chain, operation and success; logs go to stderr. Updates and inspection use a bounded worker pool; stop bypasses that pool. Protect the process pipes and never log token-bearing requests.

## Acceptance evidence

The same compiled daemon worker path starts synthetic chain 42161 with Nitro receipt mechanics and synthetic chain 31337 with EVM receipt mechanics. Loopback fixtures observe both workers entering discovery; stopping one leaves the other available for authenticated inspection. The fixture market addresses are reused test data and do not qualify a second deployment.

Focused tests exercise actual WebSocket replacement, wrong-chain and stale sockets, canonical disagreement, stale and future witness timestamps, unauthorized stop, rollback, configured HTTP timeout and cancellation of a blocked probe. Context tests verify separate journal namespaces, rejected updates and continued access to the other chain. All network traffic is loopback fixture traffic.

AM01 is PASS for this offline scope. AP-01 and AP-02 are covered by the fixture tests and existing RPC regressions. Real provider independence, actual network behavior and production qualification remain unverified. No execution authorization is conferred.

## Validation

Go 1.26.4 with local toolchain and offline module resolution. Commands from `go/` are `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...` and `go vet ./...`. Offline Foundry `forge test --offline --summary` passed 42 tests; two fork tests skipped without external prerequisites. No contract code changed.

An initial focused cancellation test hung in the mock HTTP server's teardown. The fixture was corrected to release its handler independently; the cancellation assertion was retained. Focused race validation passed after that correction.

An intermediate full race run also encountered a compile error while source files were being edited. The settled tree subsequently passed the full build, uncached unit, race and vet commands above.

Live RPC requests 0. Additional expenditure USD 0. No signing, broadcasting or deployment. M02 and P10 have not started.

The independent witness checks and socket preflight occur at activation or reconnect, outside quote evaluation. They add bounded startup and reconnect requests. No production latency or throughput qualification was performed.

## Rollback and next task

Revert the M01 closure commit without rewriting history. Retain all chain journals, unresolved nonce reservations and prior configuration revisions. To roll back a supported provider revision, use the authorized local rollback operation; it revalidates the previous endpoints. M02 is eligible only upon separate owner assignment.
