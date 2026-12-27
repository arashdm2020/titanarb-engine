# P06.3-IV independent sparse witness verification

Baseline `c23d3ed8f3bff957ce43070d2e3c70fc37d861e5` on `feature/v2-p03-replay`. The report commit identifies the checkpoint. Live blockchain RPC items and additional expenditure were zero. AC05 and AC06 remain BLOCKED. Deployment qualification and P07 readiness are both NO.

## Architecture

`go/internal/dex/algebra_independent.go` adds an offline verifier for the exact Algebra V1.9 Directional Fees pool, operator, factory and deployer built from `a45417ed5048c0a9ad3c673e41a00bb3c3880f6f`. `go/internal/quotes/algebra.go` adds proof-backed offline admission and binds verified price, token order, spacing and current directional fees to the existing snapshot. The sparse planner, full-ring reference and execution eligibility are preserved. Tick data and readiness remain subject to the existing snapshot evidence requirements. The proof-backed constructor requires proofs even when supplied snapshot flags are true.

Local trust configuration supplies independently authenticated canonical hashes on the same chain, at an origin after the configured factory/deployer relationship was established and before pool/operator creation, and at the qualification block. The verifier recomputes both header hashes and uses their roots. It proves origin account absence for pool and operator, origin factory mapping absence, factory/deployer runtimes and relationships at both heights, and the final pair mapping and CREATE2 pool identity. The authenticated account code hash binds the entire supplied runtime. Every immutable word must contain the expected address before normalization and comparison against a compile-time template digest.

The verifier uses go-ethereum secure-trie primitives and authenticated RLP leaves. Account leaves provide runtime hashes and storage roots. It authenticates pool slots 2–4 (global state, liquidity and private volume, incentive and spacing), operator slots 131072–131073 (both fee configurations), and the two words at `2*i` and `2*i+1` for every submitted observation. Missing zero-valued storage requires a valid absence proof unless the authenticated storage root is empty. The proof format accepts a deduplicated node union and uses no provider-reported leaf values. The proof-backed mode rejects active incentives, inconsistent state, uninitialized pools and nonmatching protocol versions. A block-end proof authenticates block-end volume, including volume already accumulated in that block. It cannot authenticate volume before a specific transaction.

## Runtime invariant and prerequisites

Source reviewed under `src/core/contracts` at the pinned revision:

| Reachable path | Effect on the invariant |
|---|---|
| Factory and deployer constructors, `setFactory`, `createPool`, `deploy`, pool and operator constructors | Factory binds its immutable deployer. Deployer owner sets the factory once. Factory makes the operator with the predicted pool and sets both configurations, then deploys the pool and records the sorted pair mapping. The deployer accepts only the configured factory. The pool constructor reads immutable operator, factory and tokens from deployer parameters, sets initial fees and spacing, and starts with index zero and no unlocked price. Operator constructor binds immutable pool and factory and leaves the ring empty. |
| Pool, operator and library `initialize` | Pool requires unset price and derives tick from a valid initial price. Operator accepts only the bound pool. Slot zero is initialized once using truncated block time. The library rejects a second initialization based on slot zero, which remains initialized after eviction. |
| `mint`, `burn` and `_updatePositionTicksAndFees` | In-range liquidity changes can write using the current index, pre-change liquidity and current accumulator. A new index is committed with the fee update and volume reset. Other position operations update separate tick or position storage. |
| `swap` and `swapSupportingFeeOnInputTokens` via `_calculateSwapAndLock` | Both use the same observation write and time source. A new write updates both directional fees and resets accumulated volume for the new observation. Final state saves the returned index and adds current swap volume. Callback paths use ordinary calls and pool lock checks. The fee-on-input variant locks during the preliminary callback and relocks for swap calculation. Atomic rollback prevents a reverted write from leaving the pool and operator indices out of sync. |
| `DataStorage.write`, `createNewTimepoint`, average-tick lookup and `getAverages` | Equal timestamps leave the index unchanged. Other writes initialize or overwrite exactly the next modulo-65536 slot. Until full, initialized slots form a prefix. Once full, a write overwrites the oldest slot and advances both latest and oldest. Library calculation updates cumulative fields at their original widths. Lookup and interpolation are read-only. |
| Operator `changeFeeConfiguration`, factory administration, pool admin setters, `collect` and `flash` | Factory or owner can change directional config. Factory defaults influence future creations and initialization. Pool setters change related policy or incentive state, and fee collection and flash update separate balances and fee growth. These paths do not directly write observation storage or assign an observation index. Authenticated current configs are required regardless of who changed them. |

The pinned contracts have no proxy upgrade dispatch, delegatecall or selfdestruct path. Libraries used for these operations are internal. Token calls, swap/mint/flash callbacks and incentive calls do not run in pool or operator storage context. The pool lock and operator's immutable caller check constrain indirect writes. The assembly in `getOrCreatePosition` constructs a mapping key, and the tick and position mappings occupy distinct namespaces under ordinary EVM storage semantics. Bytecode template validation rejects alternative runtimes, including proxy and mutable code paths.

Given the origin and runtime facts, ordinary valid non-overridden EVM state transitions establish initialization and contiguous slot occupancy by induction. Nondecreasing full-width chain timestamps make successive non-skipped writes strictly increasing in chronological time. The verifier bounds the origin-to-anchor interval below 2^32 seconds and compares each proven timestamp's modular age to that bound. This provides a single epoch interpretation even when uint32 wraps. Uint16 wrap and eviction follow the modulo index rule independently. These deductions depend on the exact chain rules and canonical history covering the whole interval. Two header hashes supplied by the RPC witness alone, contract creation code alone, or even valid proofs for all queried sparse slots cannot establish the chain history premise. Without independent evidence of consensus timestamp behavior and absence of privileged state/code overrides over this interval, this mode remains unqualified. A pool older than the bounded epoch, an origin that cannot prove absence and authorized deployment setup, and transaction-index prestate require a different verified evidence path.

## Reproduction and tests

From the repository root with the existing pinned checkout and Node tools, run:

~~~text
node docs/v2/evidence/P06.3-IV/compile-runtime.cjs <algebra-src-core> <node-tools> <external>/iv-runtimes.json
~~~

The script uses solc 0.7.6+commit.7338295f, optimizer enabled with zero runs and metadata bytecode hash disabled. It emits normalized runtime digests, immutable offsets, storage layouts and offline test artifacts. Configure `TITANARB_P063_IV_RUNTIMES` to the artifact and run from `go/`:

~~~text
go test ./internal/dex -run 'TestAlgebraIndependent' -bench BenchmarkAlgebraIndependentProof -benchmem -count=1 -v
go build ./...
go test -count=1 ./...
go test -race -count=1 ./...
go vet ./...
~~~

The compiled-runtime test combines pinned Solidity runtime bytes with synthetic state tries. The fixtures validate membership and absence against roots generated by go-ethereum's trie builder, both time branches and the maximum submitted slot count. Negative cases exercise malformed, wrong-account, wrong-storage, incomplete and wrong-root proofs, a reorg hash, generation mismatch, nonempty origin, uninitialized pool, wrong runtime or immutable, epoch expiration, fabricated volume/config/observation and a missing dependency. Existing sparse tests cover circular-index and interpolation replay. No unrelated differential corpus was rerun.

Go build, uncached unit tests, uncached race tests (CGO with LLVM MinGW), vet and diff checks passed on Windows. The first targeted run found a test-fixture RLP encoding error, corrected by passing the fixture account by pointer. The compiled-runtime test passed on rerun and in the full unit and race runs. Foundry 1.7.1 `forge test --offline --no-match-path '*Fork*'` reported 40 passes and one integration setup skip. Live fork and deployed Quoter comparisons remain outstanding.

The 69-observation synthetic maximum-input benchmark verified a 16,047-byte deduplicated proof bundle with the four reference runtimes. The final Windows amd64 Go 1.26.4 run measured 1.50 ms/op, 699,552 B/op, 7,854 allocs/op and a 223 B retained witness (struct plus deployment string payload). The four runtimes total 70,700 bytes before transport encoding. The benchmark excludes header authentication and proof acquisition. Each proof node database is capped at 16,384 entries and 4 MiB raw payload, with a 4 KiB per-node cap. No proof database or runtime bytes are retained by a prepared witness.

## Conditional acquisition budget

Assume the prior four-pool sample with two Algebra pools sharing one factory, deployer and origin checkpoint. Require hash-bound proofs and locally authenticated roots. Batch keys per account when provider support permits. A numeric-height response alone never provides canonicality. No provider capability or billing was verified by RPC.

| Work | Maximum JSON-RPC items | Notes |
|---|---:|---|
| Existing DQ non-observation rows | 294 | Includes chain/anchor headers, non-proof code and associations, core state, tick data and Quoter calls. Budget preserved without assuming those rows can be removed. |
| Origin header transport | 2 | One per named provider for cross-checking. Independent checkpoint authentication is separate. |
| Runtime byte transport | 6 | Conservative additional allowance for one shared factory/deployer pair and two pool/operator pairs. Same bytes verify both origins and anchor account hashes. |
| Origin account and relation proofs | 6 | Factory pair mappings and deployer role in two items. Four pool/operator nonexistence proofs. |
| Anchor factory, deployer and pool proofs | 4 | Factory pair mappings, deployer factory and two packed pool states. |
| Adaptive operator proofs | 140 | Two pools, each up to 69 two-key observation proof calls plus one two-key directional configuration request. Reuse earlier nodes and the account proof locally. |
| **Conditional subtotal** | **452** | 402 SolidRPC and 50 Ankr under this allocation, assuming SolidRPC supports the complete proof workload. Zero retries. |

If all sparse keys are independently known for the exact anchor and fit one proof item per operator, the operator row becomes 2 and the subtotal 314. If the endpoint needs separate requests per slot word, the row becomes 280 and the subtotal 592. Unsupported proof methods, key bounds, receipt evidence, extra checkpoint windows or an operator/factory mismatch require a revised budget. The cryptographic proof need come from only one provider because proof validation uses independent roots. Optional full secondary duplication of the 150 proof items adds 150 items.

Independent authentication contributes zero **new RPC items only when** the origin and anchor are already independently authenticated and the chain-rule evidence is available offline. Otherwise add separately budgeted costs for a verified Arbitrum history source, such as locally authenticated Nitro execution or an independently verified finalized rollup assertion and its required L1 and L2 linkage. The repository currently has no such authenticated checkpoint pair for this sample and a numeric cost for acquiring it has not been established. An untrusted archive header pair cannot close that gap. The subtotal is conditional. Reconfirm endpoint association, proof capabilities and per-method response/credit weights, allowance and hard zero-charge enforcement under the [DQ plan](../P06.3-DQ/REPORT.md) and [SW billing observations](../P06.3-SW/REPORT.md). No paid allowance or automatic retry is authorized.

## Checkpoint and rollback

Provide the independently authenticated Arbitrum checkpoint pair, applicable chain transition and monotonic timestamp evidence, deployed identities, and exact hash-bound proof inputs, then approve an account-specific zero-cost acquisition budget. Run the verifier and pinned Quoter parity without weakening AC05 shadow reconciliation or AC06 corpus and deployed parity requirements. The full-ring path remains available for independently evidenced inputs. Revert the IV commit as a unit to roll back the verifier, quote entry point, evidence and cursor. There is no data migration or server action.
