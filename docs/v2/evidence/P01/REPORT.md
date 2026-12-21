# P01 economic correctness

Base `8a10965fb645e2b8b2e41f179c51240936850a94` · R-02/R-03 · A01/A02/A03/A04/A11. Owner authorized offline development. AC00 remains **BLOCKED**.

## Implementation and regression evidence

| Finding | Baseline failure and replacement |
|---|---|
| A01 | The former conversion multiplied USD cost by funding-asset decimals. Both decision paths now convert the native wei cap through fresh ETH and funding USD rates using a typed chain/address amount. A synthetic fee of 166,666,666,666,667 wei at $3,000/ETH costs the same raw amount in canonical WETH, 500,001 raw USDC at $1, 625,001 raw USDT at $0.80, and 1,000,000,000,000,002,000 raw ARB at $0.50. Goldens and a rounding property check independently verify the conversions. |
| A02 | Detection estimates encoded route calldata with the configured sender and executor. The pipeline applies unsigned execution simulation and reprices the final calldata containing the contract floor. Both estimates already contain parent gas. The implementation splits the NodeInterface estimate and bounds total cost with the padded gas limit times the all-in fee cap. Fee-cap headroom includes any permitted priority fee. Venue fees are reflected in quoted output. The fee test verifies separate 140/60 wei execution/data components inside a 528 wei total cap without another parent or priority charge. The legacy alpha observer requires an explicit analytical gas input. |
| A03 | Production detection and execution consume one runtime USD floor, stored as a decimal JSON number and resolved upward to funding units. The encoded contract floor includes the funding-unit fee cap. Policy updates version candidates, and execution rejects changed versions and final fee bounds above the encoded floor. The modeled output uses the last hop's slippage-adjusted minimum. Equality at the positive net threshold passes. Actual receipt accounting uses effective gas price times gas used once and reports net at decision-time FX when the inputs are available. |
| A04 | Feasible sizes rank independently from the analytical maximum. The latter can guide bounded refinement while only a feasible result can be reevaluated for dispatch. |
| A11 | Integer fields parse directly into checked integer types. USD floors parse exactly, existing JSON numeric settings remain readable, and updates serialize validation, persistence and publication. Regressions cover fractional integers, NaN, infinity, overflow, ranges and concurrent updates. |

The pre-fix run exited 1. `TestExactFloorAndNegativeNet` rejected equality, `TestInfeasibleProfitCannotDisplaceFeasibleSize` selected the infeasible amount, and `TestRejectInvalidNumbers` accepted fractional depths/BPS and NaN. Post-fix coverage adds four funding-asset goldens, 6/18 decimals, depeg and sub-dollar inputs, missing/zero/stale/future prices, one-unit rounding, a positive-gross loss, contract-floor parity, exact-request fee inputs and rejection before sending with an obsolete policy or uncalibrated costs.

## Scope and gate

AC01 remains **BLOCKED**. No approved pinned Arbitrum block, archive endpoint or deployment fixture was available. Mock caps establish accounting behavior. They provide no measured estimate/receipt error distribution, deployed ABI verification, executable-price bounds, or production economics. Off-chain evaluation accepts explicitly configured token USD feeds, with a chain/address-specific canonical WETH parity path. The checked-in Arbitrum token templates lack non-WETH funding feeds. P01 leaves those templates and deployed policy untouched. Unpriced assets fail closed. Route-level calibration evidence is mandatory before live signing and is unavailable for this candidate.

The [P00 baseline](../P00/BASELINE.md) and [audit register](../P00/AUDIT_REGISTER.md) retain pending effective policy, deployment and role attestations, provider/trace and replay evidence, benchmark coverage, follow-up runtime hypotheses and reviewer sign-off. Python reference parity and isolated Anvil integration remain blocked in the local environment. GitHub has no authenticated write credential in this session. No production transaction or pinned-fork case ran.

Protocol references for the fee split and oracle rounds. [Arbitrum gas estimation](https://docs.arbitrum.io/arbitrum-essentials/how-to-estimate-gas) · [Chainlink feed API](https://docs.chain.link/data-feeds/api-reference)

## Validation

| Working directory and command | Result |
|---|---|
| `go/` · `go build ./...` | PASS, exit 0 |
| `go/` · `go test -count=1 -json ./...` | PASS, exit 0. 39 packages passed, 10 had no tests, 273 test/subtest events passed and 3 skipped. |
| `go/` · `go test -race -count=1 -json ./...` | PASS, exit 0. Same counts as unit tests. |
| `go/` · `go vet ./...` | PASS, exit 0 |
| Repository root · `forge test --no-match-path 'test/{ArbitrumFork,Integration}.t.sol'` | PASS, exit 0. Two local suites and 40 passing tests. Fork suites excluded. |

Go 1.26.4 on Windows x64, with LLVM-MinGW CGO for the race run. Foundry 1.7.1 used the existing pinned Solidity dependencies. After removing the unused alpha default, the full Go build and vet and unit/race tests of `internal/alpha` and `cmd/titanarb` passed again. Go skipped Python calldata parity and the two Anvil integration cases in both full suites. Full suite output is retained locally under `.git/p01-evidence-logs/`.
