# P06.3-Q deployment qualification

Baseline `3b443cdf8eb727d9a5ca5871dc4bf64f3a4f72c9`, branch `feature/v2-p03-replay`. Resulting SHA is the commit containing this report. Offline mathematical evidence remains in [P06.3](../P06.3/REPORT.md). Deployment qualification is **BLOCKED**.

## Deployment and state

The official [Uniswap Arbitrum list](https://developers.uniswap.org/docs/protocols/v3/deployments/v3-arbitrum-deployments) and [Algebra Camelot list](https://docs.algebra.finance/algebra-integral-documentation/overview-faq/partners/algebra-v1.9/camelot) corroborate configured addresses. P06.3 independently compared source ABIs and P06.2 checked Algebra creation identity. These are source/address evidence only. No canonical block hash, runtime bytecode, immutable substitution, proxy, factory association, operator, fee, incentive or tick witness was independently obtained in this qualification. Neither deployment is runtime-qualified.

No verified free allowance, billing semantics or owner-approved itemized live acquisition plan was available. **Zero live RPC items** and USD 0 expenditure. No pinned deployed Quoter comparisons or mismatches were observed because none were executed. The existing offline harness is not proof of canonicality. No block-end state is treated as transaction-index prestate.

Before any calls, obtain account allowance and billing evidence and owner approval of a bounded plan. At one verified canonical hash, budget chain/header checks, code and immutable reads, factory mappings, pool core and bounded bitmap/tick reads, operator configuration and required observation slots, then stratified Quoter calls. Count every JSON-RPC item, including verification and failed calls, at its applicable maximum billable weight. Establish explicit rate and retry limits. Abort on missing evidence or budget exhaustion. Exact item count depends on selected pools, tick intervals, observation brackets and provider weights; no approved live plan exists yet.

An unapproved planning ceiling for a four-pool sample is 454 items: 10 chain/header, 12 code, 16 association, 32 core/config, 128 bitmap/tick, 160 observation and 96 Quoter calls. Limit to 2 items/s and zero automatic retries. This is a proposed ceiling only. Stop if evidence, verified free billing allowance or any category budget is insufficient. Full-ring acquisition cannot fit this ceiling.

## Observation acquisition

Current code validates and copies a complete witnessed ring once at quote construction, then reuses latched fees. It performs zero RPC calls in quote evaluation. Full cold acquisition costs up to 65,536 getters or 131,072 storage reads per pool before other dependencies. P06.3 measured 31.79 ms and 9.44 MB allocated for a full replay and 9.44 MB retained for the result. The current implementation does not support sparse observation witnesses.

An exact smaller witness is plausible for a single write. It requires the latest and previous slots, next-slot initialization and oldest slot, plus the bracketing slots for each required 86,400-second lookup and the virtual write's resulting oldest slot. Each binary search over a verified ordered ring needs at most 16 iterations, with neighboring slots and overlapping reads deduplicated. Two searches can therefore require up to roughly 64 slot getters plus fixed boundary dependencies before pool/configuration reads. This is a conservative planning estimate, not a measured acquisition path. Binary search assumes the pinned implementation's ring ordering and independently verified initialization/oldest evidence. Reject missing slots. A sparse witness verifier and proof of coverage are future work.

Warm same-hash reads could reuse immutable hash-keyed slots and verified configurations. Incremental cross-block reuse requires verified transitions, generation checks and canonical ancestry; invalidate on reorg and backfill or quarantine gaps. The private preceding in-block volume requires independently witnessed storage or transaction replay. No warm cross-block cost is established. Same-hash cache hits can avoid repeated reads, but a new block is not automatically a valid cache hit. No acquisition optimization or execution gate was added.

## P04 regression

Original test expected both endpoints to be selected after two ordinary reads. Provider scoring includes measured latency; it does not promise alternation without configured rate weights. Shared quota still correctly counted three requests and reserved the critical item. The original test failed 0/100 idle normal, 37/100 CPU-loaded normal, 1/100 idle race and 0/100 CPU-loaded race. Load used two bounded PowerShell CPU jobs. No data race was reported.

The test now explicitly places the first provider on cooldown after its first read, exercising the second peer while retaining the shared quota and reserve assertions. No production code changed. Repeated fixed tests passed 100/100 in each of idle normal, idle race, loaded normal and loaded race. This resolves the test's scheduling assumption without changing quota semantics.

## Validation and rollback

From `go/`, `go build ./...`, `go test -count=1 ./...`, `go test -race -count=1 ./...` and `go vet ./...` passed. Targeted Solidity observation tests passed 16,000 writes/lookups and the index-wrap case; the quote history integration passed. `TestPinnedDeployedQuoterWitness` skipped for lack of an independently qualified fixture and digest. Offline Foundry `forge test --offline --no-match-path '*Fork*'` passed 40 and skipped one. `git diff --check` passed. Full arithmetic corpora were not rerun because shared arithmetic is unchanged. No production source changed.

The original and fixed quota repetitions used `go test -[race] -count=100 -json ./internal/rpc -run '^TestP04SharedQuotaAndReserve$'` with and without two CPU jobs. An initial race command had a PowerShell empty-argument error and executed zero tests; the corrected original race runs produced the counts above.

Revert the commit containing this report to restore the previous test and cursor. AC05 still requires seven days of shadow reconciliation. AC06 still requires independently verified runtime and canonical state plus stratified deployed Quoter comparisons. P07 remains blocked.
