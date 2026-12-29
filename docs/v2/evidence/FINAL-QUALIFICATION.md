# TitanArb V2 final qualification

**Production qualification BLOCKED.** V2 offline implementation remains complete.
No production execution, deployment, signing or broadcasting is authorized.
The existing acceptance criteria and Q01–Q08 remain unchanged.

## BlockReq and Willow qualification update

The BlockReq proof for block 537769802 verified the pool account, nonce, code
hash, and storage slots 0 and 4 against state root
`0x1b8d391b034b0c5bff230440611f990b34976e5c5142ffabbcc7a4607083d8aa`.
The Willow parent header hashes to the retained child's parent hash. Both
headers and transaction roots were verified. The parent and target pool
proofs report the same two slot values and code hash. This establishes
block-boundary state for those slots only. It does not establish the state
before an arbitrary transaction in the block.

The official `@willow-network/rpc` 0.4.6 verifier accepted the target at
`signed` and rejected `final` with `anchor-level` (-32099). The signed
result authenticates the sequencer under the verifier's Ethereum light-client
trust assumptions. It does not prove a settled Arbitrum assertion on Ethereum.
The verifier uses its shipped Ethereum checkpoint while fresh, or a refreshed
checkpoint checked against beacon APIs. Its pinned code and cryptographic
implementations remain trust assumptions. The verifier's default checkpoint
was used without an owner-supplied independent checkpoint.

The [capture manifest](AC09/WILLOW_BLOCKREQ_MANIFEST.json) records response
hashes, package integrity and resource accounting. The official verifier
results were also reproduced offline from the captured responses. The replay
maps recorded responses to known methods and relies on the official verifier
to check their cryptographic content. Raw evidence is held outside Git.
See [Willow verification](https://docs.willow.tech/proofs/verify/) and its
[trust model](https://github.com/willow-network/willow-verify). The
[public rate limit](https://docs.willow.tech/reference/limits-and-errors/)
is 25 requests per second, with batch items counted individually.

| Priority | Outcome after this evidence |
|---|---|
| AC09 | BLOCKED. Parent pool account and two slots now verify against a sequencer-authenticated chain. Independent L1 finality, complete Nitro replay and transaction-index pre-state remain unverified. Security, funding, economics and operational evidence remain outstanding. |
| M05 / AM04 | BLOCKED. The same bounded state witness supports the existing market evidence. Representative AP-11 measurements and combined qualified recovery remain missing. |
| P10 / AC10 | BLOCKED. The witness improves the pinned reference input. Independent reference coverage, seven-day representative shadow, fork parity and recovery qualification remain missing. |
| P11 / AC11 | BLOCKED. Receipt and release controls remain offline. CP07, qualified deployment, separate release authorization and canary evidence remain outstanding. |
| P12 / AC12 | BLOCKED. Release A remains in place. No measured marginal benefit or approved expansion is established. |

AC03 equivalence remains proposed for owner approval. No acceptance gate
changed. The prior sample and earlier validation results below remain
historical evidence.

The assignment used eight public Willow JSON-RPC items, including the
verifier's light-client requests. Captured response bodies totalled 1,126,218
bytes. Offline replay used zero RPC items. The BlockReq proof was supplied
locally and no BlockReq or QuickNode request was made here. Tracked cumulative
agent usage is 260 items. User-originated requests are outside this count.
The public path used no key or paid proof acceptance. Additional expenditure
was USD 0. The pinned verifier and its two dependencies occupied 16,255,435
extracted bytes outside Git. Exact package transfer bytes and peak RAM were
not measured.

Focused Go race verification, package build and vet passed. The test initially
needed an unused import removed and UTF-8 BOM handling for the supplied file.
No unchanged full regression suite was repeated. No production execution,
signing, broadcasting or deployment occurred.

For offline reproduction, install the pinned official package outside the
repository with scripts disabled, then set `WILLOW_RPC_MODULE` to its package
directory, `WILLOW_REPLAY_DIR` to the captured directory and
`WILLOW_CAPTURE_DIR` to a new output directory. Run
`node docs/v2/evidence/AC09/verify_willow.cjs` from the repository root.
The replay checks the manifest hashes and makes no network requests.
Set `TITANARB_WILLOW_CAPTURE` to the capture directory and
`TITANARB_BLOCKREQ_PROOF` to its `blockreq-parent-proof.json`, then run
`go test -race -count=1 -v -run '^TestBlockReqWillowParentWitness$' ./internal/replay`
from `go/`. The Go test checks the header links and trie proofs. The official
Willow verifier supplies the separate signed-level authentication.

## Previous qualification checkpoint

Baseline `db5eee11e0cf2687b8dd1e3785d29e1684f10052` on
`feature/v2-modular-architecture`. The [consolidated matrix](P12/REPORT.md)
retains the original implementation and acceptance evidence.

| Priority | Initial | Corrective action | Verified evidence | Final | Remaining prerequisites |
|---|---|---|---|---|---|
| AC09 | BLOCKED | Bind canonical block headers and ordered transactions to their hashes and trie root before accepting logs or receipts. Verify fresh targeted pool evidence. | [Capture manifest](AC09/QUALIFICATION_CAPTURE.json), [AC09](AC09/REPORT.md) | BLOCKED | Independent L1 finality, complete Nitro witness and replay, transaction-index pre-state, deployed security, calibrated funding and costs, pinned fork and operational qualification. |
| M05 / AM04 | BLOCKED | Apply the commitment checks to the shared market state path. Preserve existing portability and recovery evidence. | [M05](M05/REPORT.md), [MIAP-01](../../../TITANARB_V2_MARKET_INDEPENDENCE_SPEC.md) | BLOCKED | Representative AP-11 stage, queue, RPC and coverage measurements, combined qualified recovery and reporting-currency verification. |
| P10 / AC10 | BLOCKED | Apply the same commitment checks to receipt verification; prepare the owner-review AC03 equivalence proposal. | [P10](P10/REPORT.md), [ADR-010](../../adr/ADR-010-conditional-ac03-equivalent-evidence.md) | BLOCKED | Prior acceptance or approved equivalent AC03 evidence, seven continuous representative shadow days, independent reference and fork parity, recovery drills. |
| P11 / AC11 | BLOCKED | Preserve release, exposure and stop controls; share verified receipt commitments. | [P11](P11/REPORT.md) | BLOCKED | AC10 and CP07, independently verified deployment and policy, owner release authorization, separately authorized canary and independent review. |
| P12 / AC12 | BLOCKED | Retain Release A and its existing conditional comparison. No expansion justified by the sample. | [P12](P12/REPORT.md), [ADR-009](../../adr/ADR-009-conditional-expansion.md) | BLOCKED | Measured marginal cost and benefit, approved affected-gate evidence and rollback for any actual expansion. |

## Shared evidence and acceptance

AC00–AC08 remain BLOCKED. Effective deployment identity, calibrated costs,
representative timing, causal research or approved equivalence, provider load
and independence, continuous reconciliation, deployed quote parity, and
representative discovery and sizing coverage remain outstanding. The
[P12 matrix](P12/REPORT.md) maps each original gate to its evidence. The AC03
proposal is awaiting owner approval and establishes no acceptance.

M01–M04 implementation and the existing scoped AM01–AM03 offline results are
preserved. AM04 and M05 retain their original requirements. Q01 inventory remains
complete. Q02–Q06 remain blocked and Q07–Q08 remain prepared for offline scope
with operational qualification blocked. No gate is promoted by this capture.

The new block sample contains 8 transactions, 8 receipts and 26 logs. Header
hash, transaction and receipt roots, the pool account proof, slots 0 and 4, and
the pool runtime hash verify relative to that header. Logs for the root check
were reconstructed from the receipts. The provider also returned two Quoter
responses, pool metadata and code. Those responses do not establish local quote
parity or independently authenticate the Quoter and router. No trusted L1
checkpoint or assertion proof was available. The parent proof failed in
transport and was not retried. No complete execution witness was acquired.

The sampled WETH/USDC.e pool reported fee 500. For 1,000,000 raw input units,
the Quoter returned 0 raw USDC.e for WETH input and 644,752,413,326,829 raw
WETH for USDC.e input. Its reported gas values were 53,311 and 93,076.
These are provider quote observations, with no realized profit or executor
cost calibration. The WETH input is a dust-sized sample.

Existing M05 measurements remain synthetic. The retained integrated planning
comparison was 6.109 ms versus 6.650 ms and dense enumeration 48.529 ms versus
33.118 ms on the same host, with noisy short runs. These are not representative
AP-11 measurements. No new representative economic or performance result is
claimed. The retained AC09 sample's Quoter gas estimate is not a realized
executor cost. No production shadow, independent security review or live
canary was performed.

## Provider and resources

The owner superseded the historical 294-item ceiling. The signed-in dashboard
showed Free trial, 10,000,000 credits, 280 used in the displayed Dec 29–Jan 29
period, seven trial days remaining and no upcoming invoice. Endpoint 701261
was active on Arbitrum mainnet with 15 requests/s and 50,000/day; the configured
endpoint matched its account identity. The method-limit listing returned
HTTP 401 for this plan. Published standard Arbitrum reads cost 20 credits,
debug traces 40 and specialized replay traces 80. This trial advertises no
overage and no automatic scaling. Remaining credits were 9,999,720 at the
dashboard observation, before this capture. Shared usage and reporting lag
can change that balance.

Sources include [Quicknode pricing](https://www.quicknode.com/pricing),
[Arbitrum credit table](https://www.quicknode.com/api-credits/arb),
[trial terms](https://support.quicknode.com/articles/5387074982-1-month-free-trial)
and [usage limits](https://support.quicknode.com/articles/5364861616-monthly-usage-limits).

This assignment attempted 16 read-only items, 15 returned results and one
failed in transport. Historical 236 plus 16 gives 252 cumulative items.
The collector reserved 320 credits including the failed item. Captured response
bytes total 147,679; the failed transfer size is unknown and bounded above by
32 MiB. The local event log is 6,780 bytes. Raw files remain outside Git with
SHA-256 identities in the capture manifest. No dependencies or datasets were
downloaded separately. No paid services or add-ons were used. Additional
expenditure USD 0. Peak process RAM was not measured for acquisition.
Successful request times summed to 10.31 seconds. The first to last attempt
spanned 46.23 seconds, including the manual continuation after the failure.

## Validation

The tested Go subtree was `58ce49911ba936934d4a5ccd1d1392950096e277`.
Windows amd64 used the existing Go 1.26.4 and LLVM MinGW toolchains with
`GOTOOLCHAIN=local GOPROXY=off GOSUMDB=off CGO_ENABLED=1`.
The focused race tests passed, including the retained five-transaction
capture and the fresh eight-transaction capture with their respective local
capture variables set.

| Command from `go/` | Result | Wall time |
|---|---|---:|
| `go build ./...` | PASS | 23.34 s |
| `go test -json -count=1 -timeout 4m -skip $skip ./...` | PASS | 116.62 s |
| `go test -race -json -count=1 -timeout 4m -skip $skip ./...` | PASS | 179.72 s |
| `go vet ./...` | PASS | 3.64 s |

Both full test runs recorded 552 passes and 20 conditional skips, with zero
failures. The four commands took 323.32 seconds in total. Logs remain in the
local temporary `titanarb-final-qualification-validation` directory.
The skip expression matches the signing and fork exclusions documented in
[P12](P12/REPORT.md#validation-and-resources). Those tests were excluded to
preserve no-sign and no-send boundaries. Conditional skips require independent
Algebra or V3 reference fixtures, pinned deployment captures, the Python
reference environment, or opt-in portability and performance workloads.
The two capture commitment tests were run separately with the retained files.
Solidity and fork suites were not repeated because no contract changed and
qualified pinned fork inputs were unavailable. Fork-send tests were excluded.
No benchmark or security audit was repeated. Peak validation RAM was not measured.

## Corrective changes

The prior market and settlement paths accepted provider-reported transaction
lists and receipt roots without binding them to the requested header hash.
The shared verifier now checks the full header hash, transaction encodings and
transaction root, and checks receipt types and commitments. A negative
regression reproduced the missing binding before correction. The retained and
fresh capture tests check the commitment path. This adds full-block reads and
transaction decoding to those paths, with a corresponding bandwidth and CPU
cost. Canonical provider checks remain separate from independent finality.

The [AC03 proposal](../../adr/ADR-010-conditional-ac03-equivalent-evidence.md)
maps the existing assurances and explicitly lists excluded research claims.
It is proposed for owner approval. It grants no acceptance or live authority.

## Rollback and remaining work

Revert the scoped source changes if required, keeping the runtime stopped
where the older verifier lacks the new binding. Preserve all journals, stops,
reservations, captures and original qualification requirements. Obtain the
independently trusted finality evidence and compatible complete replay,
representative measurements, approved equivalence and separately authorized
operational evidence under their existing requirements. Retain Release A.
