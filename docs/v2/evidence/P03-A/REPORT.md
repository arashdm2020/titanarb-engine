# P03-A historical replay foundation

Base `69bae16d3b097c9c65e6534b36b231b0669d008f` · R-05 · AC03. Offline and read-only authorization. AC00, AC01 and AC02 remain **BLOCKED**.

## Capture and replay

- The `go/cmd/replay` capture command uses the existing RPC transport with explicit call, pacing and timeout budgets and zero retries. The plan pins chain ID and both range ends. Receipt and log responses must match the pinned block, transaction membership and ordering. The receipt commitment is verified, and the hash-filtered logs must match the verified receipts. State queries use EIP-1898 with `requireCanonical`. The numeric header is reread after capture, and there is no numeric or latest-state fallback. [EIP-1898](https://eips.ethereum.org/EIPS/eip-1898) · [EIP-234](https://eips.ethereum.org/EIPS/eip-234)
- Per-block checkpoints are synced and atomically published as immutable files. Resume verifies the contiguous prefix, record checksums and the last saved canonical block before further capture. A missing middle block, changed anchor or unsupported query stops progress. The manifest hashes the immutable plan and ordered record checksums. The file store requires a filesystem that supports hard links.
- The replay clock advances by verified block-end UTC timestamps. The versioned reference adapter receives a copy-on-read view limited to the current snapshot, with no RPC client, future dataset cursor or signer. Future block, log or price evidence is refused. The harness exhaustively evaluates bounded supplied integer domains independent of the production detector. It uses P01 typed pricing and thresholds and P02 terminal traces on a deterministic simulated clock. Simulated durations do not measure RPC or host latency.
- Receipt formatting is selected by the capture plan. Ethereum-compatible receipts reuse go-ethereum, and a narrow Nitro codec handles Arbitrum-specific receipt types. The same capture, resume and reference code ran on Arbitrum mock chain ID 42161 and a second mock EVM chain ID 8453. Other networks with compatible receipt/state RPCs can use the same replay core by configuration. Production engine network wiring was outside this phase. [Nitro receipt encoding](https://github.com/OffchainLabs/go-ethereum/blob/master/core/types/receipt.go)

To reproduce the public probe, use the `plan` object from [the captured manifest](arbitrum-public-probe.manifest.json) as the plan file. Run these commands from `go/` and place the capture directory outside Git.

```powershell
$env:TITANARB_REPLAY_RPC_URL = 'https://arb1.arbitrum.io/rpc'
go run ./cmd/replay capture -dataset "$env:TEMP\titanarb-replay" -plan "C:\path\to\plan.json" -max-calls 5 -rps 2 -timeout 15s
go run ./cmd/replay verify -dataset "$env:TEMP\titanarb-replay"
```

## Public RPC evidence

The Arbitrum public endpoint returned block **250,000,000** at **2024-09-04 12:42:17 UTC**. The logs-only capture completed in five read requests. The program verified 30 receipts against the header commitment and reconciled 82 logs. Offline verification passed. The one-block dataset covers zero complete UTC days. Only its schema and small checksum manifest are tracked. Raw data was kept under the local temporary directory. [Arbitrum public endpoints](https://docs.arbitrum.io/chain-info)

A separate capture added a hash-pinned WETH `decimals()` query. The public endpoint returned JSON-RPC code `-32000` and reported that historical state was unavailable. The program withheld the checkpoint. The capture trusts provider canonical answers at the configured anchors. Successful state responses would still require an independent source or proof to establish provider agreement.

## Gate outcome

Go build, uncached unit tests, uncached race tests, and vet exited 0 from `go/`. Both test modes reported 41 passing packages, 299 passing test/subtest events and three skips. The Python calldata reference and two Anvil integration fixtures remained unavailable. Full check output is retained locally under `.git/p03-a-evidence-logs/`.

**AC03 BLOCKED.** Mock tests cover deterministic replay and resume across two network configurations, future-state refusal, reorgs during capture and resume, missing blocks and logs, invalid receipt commitments, unsupported state, HTTP 429 and timeout, and UTC boundaries. Historical competitor pre-state comparison, three complete UTC days, coverage and walk-forward splits, regime evidence, economic results and the owner decision remain open. No P03-B/P03-C work, profitability claim, deployment or transaction was performed.
