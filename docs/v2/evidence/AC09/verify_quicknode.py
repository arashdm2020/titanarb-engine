#!/usr/bin/env python3
"""Compare the bounded QuickNode trace with the retained NodeFlare trace offline."""
import hashlib
import json
from pathlib import Path
import sys


def main(root):
    rows = [json.loads(line) for line in (root / "events.jsonl").read_text(encoding="utf-8").splitlines()]
    attempts = {r["number"]: r for r in rows if r["kind"] == "attempt"}
    results = {r["number"]: r for r in rows if r["kind"] == "result"}

    def value(n):
        r = results[n]
        assert r["status"] == "ok"
        data = (root / Path(r["response_file"]).name).read_bytes()
        assert hashlib.sha256(data).hexdigest() == r["sha256"]
        return json.loads(data)["result"]

    assert value(212) == "0xa4b1"
    assert attempts[218]["method"] == "debug_traceTransaction"
    tx = value(82)
    assert tx["transactionIndex"] == "0x1d"
    assert tx["blockHash"].lower() == attempts[218]["block_reference"]
    assert attempts[218]["params"] == [tx["hash"], {"tracer": "prestateTracer"}]
    block_trace = value(205)
    assert block_trace[29]["txHash"].lower() == tx["hash"].lower()
    actual, expected = value(218), block_trace[29]["result"]
    assert actual == expected, "provider trace disagreement"
    fields = {}
    for account in actual.values():
        for name, v in account.items():
            fields[name] = fields.get(name, 0) + (len(v) if name == "storage" else 1)
    print(f"Matched accounts={len(actual)} fields={dict(sorted(fields.items()))}")
    print("Cross-provider trace agreement only; no authenticated transaction-index proof.")


if __name__ == "__main__":
    main(Path(sys.argv[1]))
