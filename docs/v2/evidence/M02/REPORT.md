# M02 — Asset and protocol independence

Baseline `2a2beb21ee6b8811aee2cd4d79ac5469c5a10ce0`, branch `feature/v2-modular-architecture`. Tested source tree `91a6a560d44ad5a18c9fe3077bf1386a702169de` (Git tree with the M02 Go changes staged, before these documentation changes). The commit containing this report is the final candidate.

## Implementation and acceptance

- The schema-1 market registry lives in the M01 runtime configuration. Assets use chain and address identity; symbols are display metadata. Standard ERC-20 behavior, observation/route/funding/execution roles, price references, raw funding caps, liquidity floors and deny-only restrictions are validated. Unsupported behavior is rejected.
- Deployments identify a protocol version, factory, router, quoter and execution adapter. Multiple instances and fee tiers are supported. Pool registrations can override discovery with disabled, quarantined or execution-restricted entries. An execution capability flag never grants execution authority.
- Registered discovery uses the existing protocol readers. Factory discovery is a numeric-height hint bracketed by canonical verification; state reads and the initial factory, token, decimal and fixed-fee checks are hash-pinned. Unsupported historical access or mismatched metadata fails closed. Discovery is capped at 8,192 factory probes per cycle and 4,096 pools, with existing RPC budgets and bounded tick acquisition still in force. An over-budget configuration or result is rejected.
- The daemon builds topology, funding candidates and adapter mappings from the active registry. An authorized market change cancels the scoped worker, retires its canonical state and opens a registry-specific journal. Rollback revalidates the prior configuration and reopens its namespace. Other chains retain their state. The previous journal is preserved. Legacy configuration remains a compatibility path.
- Protocol version selects existing local mathematics and encoding. The legacy venue enum remains an internal compatibility label for protocol families; registered deployment IDs distinguish instances. No new AMM mathematics or financial formulas were introduced.

| AM02 / AP evidence | Offline result |
|---|---|
| Configuration-only asset and deployment addition | Synthetic daemon update/rollback observes the new factory and token pairs without rebuilding. Registry and discovery tests cover parallel deployments, disabled and quarantined pools. |
| Identity and invalid input | Registry tests reject duplicate addresses, wrong chain, unsupported behavior/protocol, invalid addresses and inconsistent fees. Two runtime contexts with overlapping addresses remain isolated on retirement and rollback. |
| Pinned state and local quotes | Synthetic pinned factory/decimal checks reject mismatches; registered Uniswap pools produce local quotes and route candidates. Algebra core discovery and factory checks are exercised separately. Existing quote math and discovery regression suites are preserved. |
| Safety | Missing price provenance, stale inputs, liquidity and execution restrictions remain fail-closed. Registry changes cannot install execution authority. |
| AP-06 | Algebra core state is supported, but the live state reader does not acquire qualified Algebra tick/observation/fee witnesses. Local math exists; executable readiness remains unsupported until independent deployment and state evidence is supplied. |

AM02 applies to the offline synthetic scope. No additional deployment is qualified. AC09 and prior outstanding production gates remain BLOCKED. M03 funding and route-policy generalization is outside this milestone.

## Validation and limitations

Go 1.26.4, local toolchain, offline module resolution. From `go/`: `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...`, and `go vet ./...` all PASS. The focused registry, pool, market, daemon and runtime tests passed. Optional external-reference and fork tests skip in the ordinary suite without their fixtures.

The existing local Solidity/EVM reference tests were run separately using the retained P06 artifacts and explicit registered deployment/protocol identity in their pool fixtures. `go test -count=1 -v ./internal/quotes -run '^(TestBoundedV3PoolReferences|TestAlgebraV19PoolReference)$'` passed 1,280 Uniswap cases across spacings 1, 10, 60 and 200, including 88 matching reverts, and 4,446 Algebra cases, including 90 matching reverts and 4,304 successful directional fee states. These validate reference mathematics with registered identities, not a deployed pool. `forge test --offline --summary` passed 42 tests with two fork/integration skips. `git diff --check` passed.

Existing `BenchmarkSizingLocalWarm` at 100 iterations measured 134,813 ns/op, 33,402 B/op and 1,035 allocs/op on the Windows development host. This is a local observation without a matched baseline and does not establish a performance improvement or production capacity. Registry validation and discovery add work at configuration or discovery boundaries; local quote arithmetic is unchanged.

Rollback by reverting the M02 commit and revalidating the prior runtime configuration. Preserve all chain and market journals and unresolved recovery state; never delete them during rollback. No live RPC, expenditure, signing, broadcasting or deployment occurred. M03 and M04 have not started.
