#!/usr/bin/env python3
"""Verify a public capture's checksums and update its redacted AC09 ledger."""
import argparse
from collections import Counter
import hashlib
import json
import math
from pathlib import Path
import statistics


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--root", required=True, type=Path)
    p.add_argument("--ledger", required=True, type=Path)
    args = p.parse_args()
    rows = [json.loads(s) for s in (args.root / "events.jsonl").read_text(encoding="utf-8").splitlines()]
    attempts = {r["number"]: r for r in rows if r["kind"] == "attempt"}
    results = {r["number"]: r for r in rows if r["kind"] == "result"}
    if set(attempts) != set(range(1, len(attempts) + 1)) or set(results) != set(attempts) or len(attempts) > 294:
        raise ValueError("incomplete or over-budget ledger")
    values = {}
    events = []
    for n, a in sorted(attempts.items()):
        r = results[n]
        data = (args.root / Path(r["response_file"]).name).read_bytes()
        if hashlib.sha256(data).hexdigest() != r["sha256"]:
            raise ValueError(f"capture digest mismatch: {n}")
        if r["status"] == "ok":
            values[n] = json.loads(data)["result"]
        events.append({
            "number": n, "provider": a["provider"], "chain_id": a["chain_id"],
            "rpc_method": a["method"], "block_reference": a.get("block_reference"),
            "purpose": a["purpose"], "params": a["params"], "result": r["status"],
            "elapsed_ms": r["elapsed_ms"], "response_file": r["response_file"],
            "response_sha256": r["sha256"], "cumulative_rpc_items": n,
        })
    comparisons = []
    for n, a in attempts.items():
        if a["provider"] != "nodeflare" or not a["purpose"].startswith("cross-provider "):
            continue
        matches = [i for i, b in attempts.items() if b["provider"] in ("solid-public", "drpc-public")
                   and b["method"] == a["method"] and b["params"] == a["params"] and i in values]
        if matches and n in values:
            i = matches[0]
            comparisons.append({"primary_item": i, "secondary_item": n, "equal": values[i] == values[n]})
    # Check the recent proof's packed slot 0 against the separately returned
    # slot0() ABI. The Go verifier must also validate the Merkle proof.
    proof, call = attempts[41], attempts[43]
    if proof["block_reference"] != call["block_reference"] or proof["params"][0].lower() != call["params"][0]["to"].lower():
        raise ValueError("proof/call identity mismatch")
    raw = values[43][2:]
    fields = [int(raw[i:i + 64], 16) for i in range(0, len(raw), 64)]
    if len(fields) != 7:
        raise ValueError("invalid Uniswap slot0 ABI")
    widths = [160, 24, 16, 16, 16, 8, 8]
    packed, offset = 0, 0
    for field, width in zip(fields, widths):
        packed |= (field & ((1 << width) - 1)) << offset
        offset += width
    slot0 = next(s for s in values[41]["storageProof"] if int(s["key"], 16) == 0)
    if packed != int(slot0["value"], 16):
        raise ValueError("proof/call slot0 mismatch")
    latency = {}
    for provider in sorted({a["provider"] for a in attempts.values()}):
        samples = sorted(results[n]["elapsed_ms"] for n, a in attempts.items() if a["provider"] == provider)
        latency[provider] = {"count": len(samples), "p50_ms": statistics.median(samples),
                             "p95_ms": samples[math.ceil(0.95 * len(samples)) - 1],
                             "max_ms": samples[-1]}
    ledger = json.loads(args.ledger.read_text(encoding="utf-8-sig"))
    ledger["actual"] = {"rpc_items": len(attempts), "http_exchanges": len(attempts),
                        "expenditure_usd": "0", "automatic_retries": 0}
    ledger["capture"] = {"location": "%LOCALAPPDATA%/TitanArb/qualification/AC09-public-de3115b",
                         "events_sha256": hashlib.sha256((args.root / "events.jsonl").read_bytes()).hexdigest(),
                         "raw_responses_in_git": False}
    ledger["provider_counts"] = dict(Counter(a["provider"] for a in attempts.values()))
    ledger["status_counts"] = dict(Counter(r["status"] for r in results.values()))
    ledger["latency_all_attempts"] = latency
    ledger["cross_provider_comparisons"] = comparisons
    ledger["recent_proof_slot0_matches_call"] = True
    ledger["rpc_events"] = events
    args.ledger.write_text(json.dumps(ledger, indent=2) + "\n", encoding="utf-8")
    print(f"{len(attempts)} items; {len(comparisons)} paired responses; "
          f"{sum(not c['equal'] for c in comparisons)} differences")


if __name__ == "__main__":
    main()
