# P03-B2.2 · SonarX historical source adapter

Baseline `4a7ec8257a1f74082be25e9c752301adfbb0a843`. The standalone
anonymous HTTPS utility in [tools/sonarx](../../../../tools/sonarx/README.md)
inventories UTC log partitions, downloads size-bounded objects, converts
locally with DuckDB, and publishes checksummed per-object checkpoints and a
provisional manifest. The Go P03 reader accepts typed provisional logs and
can reconcile each against a receipt-verified `View`. It cannot create a
canonical Store or qualified state from the feed. No trading path changed.

## Source and pilot

The [AWS registry](https://registry.opendata.aws/aws-public-blockchain/)
and anonymous S3 listing identify `v1.1/sonarx/arbitrum/`. The listing
returned blocks, logs, receipts, transactions, failed transactions, traces,
transfers and approvals. Only logs were downloaded. The 2026-12-19 listing
contained six log objects totaling 512,639,981 bytes. The pilot selected only
`data_9b03d93e-8e46-5401-ab79-2dfc20d4be82_000_0_5.snappy.parquet`.
No complete UTC day was acquired.

| Measurement | Result |
|---|---|
| Object | 35,509,921 bytes, 318,639 rows, four Snappy row groups |
| Schema | Decimal(38,0) block/time/index fields, hex VARCHAR identities, data and topics; validated locally. No `date` column in this object; date comes from its partition and is checked against UTC timestamps. |
| Filtered | 774 records across 484 blocks, range 534615596–534638563; 521 Uniswap reference-pool logs and 253 Algebra reference-pool logs |
| Events | 634 Swap, 120 Fee, 8 Burn, 8 Collect, 3 Mint, 1 CollectProtocol; zero unknown in this sample |
| Output | 696,767 JSONL bytes; local source and event SHA-256 checked, Go stream validation passed |
| Transfer | 35,513,508 application response bytes charged including successful listing and source discovery; transport overhead and an initial rejected listing response were not measured. No other data object fetched. |
| Persistent storage | Approximately 36.2 MB for the pilot job, including source, events and metadata |
| Source SHA-256 | `ffd3cf6c82b3697e546ecd67ce368c5381205557a603d72f315baa66c33b662d` |
| Event SHA-256 | `dd56c4c82e5419cf39adff6d0f912e63999f1f61f57abcfc96183b7f7c9d6004` |

The selected source object is conditional on its listed ETag. Checksums
protect local restart integrity and do not authenticate the publisher. The
chain ID is the configured Arbitrum adapter identity, not an independently
verified chain assertion. Hashes, indices and timestamps were checked for
format, order and consistency within the filtered stream. No canonical
headers, receipt roots, complete block contents or independent state proofs
were acquired. Missing dates, conflicting duplicates, schema changes and
checksum failures stop processing. Unknown topics are retained by default.

## Protocol and replay boundaries

The signature table comes from the pinned
[Algebra V1.9 events](https://raw.githubusercontent.com/cryptoalgebra/AlgebraV1.9/a45417ed5048c0a9ad3c673e41a00bb3c3880f6f/src/core/contracts/interfaces/pool/IAlgebraPoolEvents.sol)
(SHA-256 `f27bfd6fd3b8652b010f084c9af401d4eb102d07e840f10bfcf1ef7640e54a15`)
and [Uniswap V3 v1.0.0 events](https://github.com/Uniswap/v3-core/blob/v1.0.0/contracts/interfaces/pool/IUniswapV3PoolEvents.sol)
(`2c2b798ca4288dfdf746bca8516b4e725b79ca6636af3d38a5a64801e50020a7`).
The Go topic generator uses the existing go-ethereum dependency and supports
`-check`. Labels identify matching signatures, not verified deployment
identity or decoded state transitions.

1. Event availability is demonstrated only for the selected object and pools.
2. Ordered event replay can inspect raw logs and reconcile them with an
   independently verified P03 view. It cannot prove omitted events absent.
3. Block-end state reconstruction needs a verified initial pool state, full
   event continuity, tick/liquidity coverage and protocol-specific state.
   Logs do not establish these.
4. Transaction-index state requires canonical parent state and ordered
   preceding transitions, including system effects, or equivalent independent
   witnesses. Receipts and transactions help reconcile order and commitments;
   traces may help explain transitions but are not independent state proofs.
5. Exact AMM and deployed Quoter parity additionally require qualified
   deployment identity, canonical tick and fee state, Algebra observations
   and pinned independent comparisons. No economic or profitability conclusion
   follows from this pilot.

## Resource estimates

Linear extrapolation of the one-day **log listing** only, assuming comparable
activity and compression. Three and six months are approximated as 90 and
180 days. No other dataset prefixes or canonical verification are included.

| Window | Source transfer / retained compressed | Projected filtered JSONL |
|---|---:|---:|
| 1 day | 0.513 GB | 0.010 GB |
| 7 days | 3.588 GB | 0.070 GB |
| 90 days | 46.138 GB | 0.905 GB |
| 180 days | 92.275 GB | 1.811 GB |

The output ratio is from one object and may be unrepresentative. Add
headroom for temporary files, metadata, retries and different activity.
Network transfer is the entire selected compressed object, not the filtered
rows. Worker count is capped at four, conversion uses one DuckDB thread and a
256 MB memory limit with disk spill disabled; an oversized query fails.
Merge opens at most 256 shards per day. Interrupted responses stay charged
against the persistent transfer cap. Source downloads and output are
published by rename; completed checkpoints are validated on resume.
Actual large-window availability, storage, network charges and throughput
remain unknown. No paid API or credentials were used.

## Validation and operation

Run the PowerShell workflow in [the operator guide](../../../../tools/sonarx/README.md).
The default inventory is one UTC day and no download is started by default.
Use a new job directory for a different immutable plan. Stop with Ctrl+C,
inspect `status`, and repeat `acquire` with the same caps to resume.
Validation checks local source and event hashes and ordered deduplication.

- `python -m unittest discover -s tools/sonarx -p 'test_*.py'` passed five
  local tests covering pagination, missing dates, numeric and hex validation,
  interruption, budgets, conversion/resume and corrupt/conflicting data.
- `go run ../tools/sonarx/topicgen.go -check` passed using existing Go 1.26.4.
- `go build ./...`, `go test -count=1 ./...`,
  `go test -race -count=1 ./...` and `go vet ./...` passed from `go/`.
  The first race attempt lacked cgo; the existing LLVM/MinGW toolchain enabled
  the successful rerun. After the final required-field validation change,
  build, vet and `go test -race -count=1 ./internal/replay` passed again.
- The real pilot passed `validate` and the Python `import` to Go
  `replay sonar-events` pipeline with 774 records. No blockchain RPC,
  paid service, signing or deployment was used. No unrelated differential or
  Foundry suites were rerun.

## Decision and rollback

**GO** for the bounded standalone provisional log workflow. **NO-GO** for
unapproved six-month acquisition or claims of canonical replay. Larger
acquisition requires owner-approved dates, filters, transfer/storage caps
and a plan for independent canonical and state verification. AC03, AC05,
AC06 and AC07 remain BLOCKED. P03-B3 owns independent transaction-index
qualification. P07 offline work remains unchanged; no P08 work was started.

Revert the P03-B2.2 commit with `git revert <commit>` on the feature branch
if needed. External job directories are not tracked and remain available for
inspection. Remove only an explicitly identified SonarX job after verifying
its path and preserving any required evidence.
