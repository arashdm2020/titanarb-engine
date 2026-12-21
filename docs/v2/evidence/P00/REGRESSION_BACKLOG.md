# Regression backlog for P01

Use the audited Go module as the before baseline. Each fixture should record its seed or constants, policy inputs, current result and independent expected result. Build outputs belong to the subsequent implementation phase.

| Finding | Functional owner and existing fixture home | Before/after assertion |
|---|---|---|
| A01 | Economics · `opportunity/engine_test.go`, `execution/`, `pricing/pricing_test.go` | Synthetic rates and wei inputs for WETH, ARB, USDC and USDT, with 6/18 decimals, sub-dollar/depegged rates and a one-raw-unit rounding case. Assert identical detector/execution cost and conservative rounding. Cover negative residual and absent, zero or stale price. |
| A02 | Economics · `fees/arbitrum_test.go`, `execution/builder_test.go` | Record legacy proxy beside actual same-route calldata and split gas components. Assert parent data is charged once, included tip is charged once, and uncalibrated or missing bounds stay analytical. Compare raw predictions to read-only pinned fork fixtures when block, archive endpoint and deployment provenance are available. |
| A03 | Runtime policy · `runtimeconfig/runtime_test.go`, `cmd/titanarb/main_test.go` | Use one floor across detector, sizing, final pipeline and encoded contract floor for each funding asset. Cover equality, raw rounding, ratio floor and a policy update across stages with one immutable policy version per decision. |
| A04 | Optimizer · `optimizer/optimizer_test.go`, `market/incremental_test.go` | Use deterministic evaluations with a higher-net ineligible sample, a feasible lower-net sample and an all-infeasible set. Check the actionable result and analytical reporting independently. |
| A11 | Runtime policy · `runtimeconfig/runtime_test.go` | Exercise fractional integers, NaN, infinity, signedness, overflow and legitimate limits. Check atomic visibility and preservation of two supported updates using synchronized goroutines. |

Use the register for A05–A10 and A12–A13 workstream routing. P01 may use independent synthetic price and gas vectors. Fork calibration requires a pinned and reproducible dataset. Track missing data as an explicit outcome.
