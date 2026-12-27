# SonarX operator workflow

Run from the repository root in PowerShell. Python and DuckDB are required for
conversion. The acquisition script uses anonymous HTTPS and never uses AWS or
blockchain credentials. Use an external directory with adequate free space.
Dates are UTC, with an exclusive end. The transfer limit is cumulative for
the job, including listing and interrupted responses. Set it before inventory.

```powershell
$job = "$env:LOCALAPPDATA\TitanArb\sonarx-pilot"
python tools/sonarx/sonarx.py sources --root $job --transfer-mib 256 --storage-mib 256
python tools/sonarx/sonarx.py inventory --root $job --start 2026-12-19 --end 2026-12-20 --transfer-mib 256 --storage-mib 256 --key v1.1/sonarx/arbitrum/logs/date=2026-12-19/data_9b03d93e-8e46-5401-ab79-2dfc20d4be82_000_0_5.snappy.parquet
python tools/sonarx/sonarx.py plan --root $job --storage-mib 256
python tools/sonarx/sonarx.py acquire --root $job --transfer-mib 256 --storage-mib 256 --workers 1
python tools/sonarx/sonarx.py status --root $job --storage-mib 256
python tools/sonarx/sonarx.py validate --root $job --storage-mib 256
python tools/sonarx/sonarx.py import --root $job --storage-mib 256 | go -C go run ./cmd/replay sonar-events
```

Inventory performs listing only. For a different job use a new directory and
explicitly choose dates, pool filters (`--pool` repeated), topic0 filters
(`--topic` repeated), transfer and disk caps. Omitting `--key` selects all
listed objects for those dates. Omitting topics preserves unknown events.
Review the source byte total before acquisition. Filtered output is not the
network transfer size. Larger jobs require separate owner approval and storage
planning. No command starts a download without an explicit `acquire` and
adequate transfer budget.

Monitor with `status` from another terminal. Press Ctrl+C to stop; active
downloads can take up to the request timeout to stop. Repeat the same
`acquire` command to resume. Completed objects and conversions are checked
before reuse. Interrupted responses remain charged to the transfer ledger;
increase a cap only with explicit authorization. A job lock prevents concurrent
writers. Do not edit the plan or ledger to bypass limits. Failed conversions
leave no published event checkpoint.

`import` writes ordered provisional JSONL to stdout. The Go command validates
the interchange. In Go, `replay.ReadProvisionalLogs` yields typed logs;
`View.ReconcileProvisionalLog` compares them against an existing
receipt-verified P03 view. Neither operation creates a canonical dataset,
proves completeness, supplies state, or enables execution. A successful
pipeline exit is required before consuming a stream. PowerShell 7 is
recommended for native byte pipelines. Run the topic-table check from `go/`
with `go run ../tools/sonarx/topicgen.go -check`.

The local SHA-256 files detect changes against the saved manifest; they do not
authenticate the publisher or prove chain canonicality. No state is fetched
from a blockchain endpoint.
