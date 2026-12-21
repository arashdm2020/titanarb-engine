# P00 test evidence

## Test inventory

- Go has 238 top-level `Test*` declarations across 49 files. The count excludes subtests and the RPC benchmark in `go/benchmark_test.go`. Existing suites cover runtime and profiles, route discovery and incremental evaluation, staging and telemetry, caching, RPC transport and budgets, scheduler, venue quotes, fees, pricing, optimizer, calldata, candidate freshness and unit-level safety.
- Go test dependencies include mock HTTP/RPC and optional Python calldata parity. `go/internal/fork/anvil_integration_test.go:22–25,61–63` requires an isolated Anvil endpoint and adapter values for its integration paths. The benchmark requires `TITANARB_BENCH_RPC_URL`.
- Foundry has 40 local contract tests across `FlashArbitrageExecutor.t.sol` (22) and `FlashTriangularArbitrage.t.sol` (18). They cover atomic success, route shapes, caller/allowlist controls, deadlines, slippage and repayment/profit constraints using in-repository mocks.
- Foundry has seven Arbitrum and three Polygon fork test declarations. Their setup uses chain RPC inputs and can return early without a fork. The offline invocation excludes both fork files. A canonical archive block and deployment fixture were unavailable. No fork result is inferred.

## Reproducibility

Source checkout `212973789a60500637ea2f605198d49739575134` contains the exact audited production files. Use the tracked Foundry gitlinks and checked-in Go dependency files. Commands ran on Windows 10 build 19044 x64 with an Intel Core i3-4170 (4 logical CPUs, 16 GiB RAM), portable Go 1.26.4 and Foundry 1.7.1. The race invocation selected LLVM-MinGW Clang 23.1.8 with CGO enabled. Other Go runs used CGO disabled. Fork environment inputs were unset for the commands. Full command output is retained locally in `.git/p00-evidence-logs/` with SHA-256 hashes in the manifest.

| Working directory | Command | Result |
|---|---|---|
| `go/` | `go build ./...` | PASS · exit 0 |
| `go/` | `go test -count=1 -json ./...` | PASS · exit 0 · 39 packages passed, 10 had no tests · 260 passing test and subtest events, 3 skipped |
| `go/` | `go test -race -count=1 -json ./...` | PASS · exit 0 · same package and test counts as unit run |
| `go/` | `go vet ./...` | PASS · exit 0 · empty output |
| Repository root | `forge build` | PASS · exit 0 · 49 files compiled with Solidity 0.8.19 in 305.24 s. Existing mutability, timestamp and unchecked-transfer warnings are retained in the log. |
| Repository root | `forge test --no-match-path 'test/{ArbitrumFork,Integration}.t.sol'` | PASS · exit 0 · 40 local tests across two suites. The two fork suites were excluded. |

Both Go runs skipped `TestPythonCalldataParity` because its Python reference environment was unavailable. Both skipped `TestAnvilRealPoolConditioningWithoutEstimate` and `TestAnvilImpersonatedERC20Funding` because the local fork prerequisites were absent. Go and Foundry fork results are BLOCKED. No numerical coverage run or benchmark distribution was collected.
