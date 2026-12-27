# P08 · Hybrid sizing

Baseline `611a63a59d9197ac39b1c04d3f1b67870c1fd95c` on `feature/v2-p03-replay`. Offline implementation and bounded qualification complete. AC08 **BLOCKED** for representative qualified-state workload and deployment evidence. Earlier gates retain their recorded status. No execution authorization or P09 work.

## Design and invariants

`optimizer.SolveSize` maximizes P01 conservative net profit over a closed raw-integer interval. It retains the analytical best among evaluated amounts separately from the best feasible amount; ties prefer the smaller amount. It re-evaluates the selected amount before returning it. Search and final verification both consume the candidate and shared cycle budgets.

* Exhaustive enumeration certifies the discrete domain when it fits the budget.
* For distinct fixed-fee Uniswap V3 pools, each hop's initial marginal price bounds output per input from above. Adverse price movement, nonnegative fees and output rounding cannot increase that bound. The product gives rate R. For slippage s, premium rate p and fixed calibrated cost C, conservative net is bounded by floor((R(1−s)−1−p)x−C). The maximum over an interval is at the endpoint selected by the slope sign. The solver prunes only intervals unable to improve the incumbent or meet the floor. Certification requires all intervals to be evaluated or pruned, including the tie rule. Bound violations fail closed. No bound is asserted for repeated pools or dynamic fees.
* Other supported routes use geometric sampling and alternating wide/promising interval refinement. This is a bounded heuristic, including for discontinuities. A best-found result does not certify unseen amounts or prove absence of profit. Budget exhaustion remains explicit.

The P07 offline frame supplies immutable state and economic inputs. `SizeCandidate` checks block-bound Aave eligibility, provider, provenance, expiry and policy, intersects verified availability, policy and risk caps, and uses local P06 quoters. Missing coverage fails closed. It checks publication currency during and after search. Results carry the P07 evaluation identity; consumers must recheck it before use. `SizeBatch` supplies per-candidate deadlines, a shared evaluation budget and a round-robin continuation cursor. No production scheduler is activated.

P01 performs raw-unit conversion and profit checks. The quote already includes DEX fees. Premium uses the existing P01 ceiling rule, cost is the converted sum of disjoint L1 and L2 bounds, and the lower output is floor(quote × (10000−slippageBPS)/10000). Expected and conservative net are evaluated separately. Contract floor is P01 minimum plus cost. Deployed premium rounding and cost calibration remain subject to deployment evidence. No threshold or economic formula was changed.

Conditional expected value is rational and analysis-only. Inclusion, survival given inclusion, and success given both are distinct; failure, non-inclusion and unconditional ordering costs are separately attributed. Unknown probabilities are rejected. No EV overrides hard gates.

## Independent checks

| Domain | Reference | Hybrid | Result |
|---|---|---|---|
| 300 seeded synthetic domains, seed 80808 | All integer amounts, independent of solver traversal | Exhaustive | 200/200 reference-positive recovered, 100/100 negative correctly rejected, exact objective and tie agreement |
| 1 to 1,000,000 | Dense step 1,000 plus ±1,000 unit refinement | 96 evaluations | Reference 246005 at 497001; hybrid 246005 at 497764; signed objective gap 0, best-found only |
| 2/3/4-hop local fixtures | Independent per-amount P07/P01 evaluation | Bounded exhaustive | Exact conservative objective agreement |

The synthetic recall denominator is 200 reference-positive fixtures, 200 recovered (100% observed). This is not a representative replay estimate or proof of ≥99% production recall. The large-domain reference is not a global certificate. The independent enumeration shares the synthetic economic definition, not the solver's candidate generation. Local integration tests also cover funding caps, depeg and decimals, alternate-size recovery, missing state, repricing, cancellation, concurrent budget use and supersession. P06 owns arithmetic and tick differential evidence.

## Measurements

Windows amd64, Intel Core i3-4170, Go 1.26.4, offline fixtures. `go test -run '^$' -bench 'BenchmarkSolveSize|BenchmarkSizingLocalWarm' -benchmem -benchtime=100x ./internal/optimizer ./internal/market`:

| Workload | ns/op | B/op | allocs/op |
|---|---:|---:|---:|
| Synthetic spot-bound solver | 268761 | 76339 | 3760 |
| Warm local candidate | 141232 | 32720 | 1011 |

The warm local benchmark corresponds to about 7,081 candidates/s on this fixture. A separate 100-sample individual-candidate run, 600 evaluations, measured p50 181.8 µs, p95 495.1 µs, p99 690.7 µs using Windows QPC. Process CPU was 15.625 ms, one GC occurred, and post-GC heap delta was −79,312 bytes. These short runs do not establish retained-memory bounds or production throughput. No separate per-candidate CPU profile was collected. The solver limits evaluations to 2,048 and keeps bounded candidate values and interval metadata; batches cap at 256. Context checks occur between evaluations and hops. Individual local quote work is bounded by P06.

## Validation and limitations

With the existing local toolchain, `GOTOOLCHAIN=local`, `GOPROXY=off`, `GOSUMDB=off`, and the existing C compiler, `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...` and `go vet ./...` passed. The focused P08 tests and targeted race rerun passed. An earlier race build failed when a source file changed during compilation; the frozen-tree rerun passed. Formatting followed the full run and targeted race tests followed formatting. No contract behavior changed, so no additional Foundry run was required. No live RPC, downloads, or expenditure.

The bounded fallback can miss a narrow profitable region. No approved approximation tolerance is assumed. Synthetic tests do not establish representative recall, full deployment identity, transaction-index state, or production performance. Funding evidence and cost calibration must be independently qualified before any future execution use. P03-B2.2 remains provisional. AC05–AC07 remain BLOCKED and AC08 remains BLOCKED. P09 requires separate authorization and applicable evidence.

## Rollback

Revert the P08 commit with `git revert <P08-commit>` on the feature branch. This removes the offline sizing boundary, tests and evidence changes without rewriting history or changing live configuration.
