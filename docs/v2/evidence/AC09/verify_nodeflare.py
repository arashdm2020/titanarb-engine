#!/usr/bin/env python3
"""Offline consistency checks for the bounded NodeFlare capture."""
import hashlib
import json
from pathlib import Path
import sys


def main(root):
    rows = [json.loads(s) for s in (root / "events.jsonl").read_text(encoding="utf-8").splitlines()]
    results = {r["number"]: r for r in rows if r["kind"] == "result"}

    def value(n):
        r = results[n]
        data = (root / Path(r["response_file"]).name).read_bytes()
        if hashlib.sha256(data).hexdigest() != r["sha256"]:
            raise ValueError("capture checksum mismatch")
        return json.loads(data)["result"]

    assert value(194) == "0xa4b1"
    header, parent = value(195), value(203)
    assert header["hash"].lower() == "0xa1cd445b4d96c115e590864242aee208ee240accd93ef147fab4a655080f5de5"
    assert parent["hash"].lower() == header["parentHash"].lower()
    assert value(196) == value(88)
    assert value(197) == value(12)
    fields = [int(value(196)[i:i+64], 16) for i in range(2, len(value(196)), 64)]
    assert len(fields) == 7
    packed = offset = 0
    for field, width in zip(fields, (160, 24, 16, 16, 16, 8, 8)):
        packed |= (field & ((1 << width) - 1)) << offset
        offset += width
    assert packed == int(value(198), 16)
    block = value(79)
    hashes = [t["hash"].lower() if isinstance(t, dict) else t.lower() for t in block["transactions"]]
    diffs, full = value(201), value(205)
    assert [x["txHash"].lower() for x in diffs] == hashes
    assert [x["txHash"].lower() for x in full] == hashes

    def fields_of(account):
        for k, v in account.items():
            if k == "storage":
                for slot, x in v.items():
                    yield (k, slot.lower()), x.lower()
            elif k in ("balance", "nonce", "code"):
                yield (k, ""), str(v).lower()

    known = {}
    matched = mismatched = 0
    for item in diffs[:29]:
        d = item["result"]
        for addr, account in d.get("pre", {}).items():
            for field, v in fields_of(account):
                key = (addr.lower(), field)
                if key in known:
                    if known[key] == v:
                        matched += 1
                    else:
                        mismatched += 1
        for addr, account in d.get("post", {}).items():
            for field, v in fields_of(account):
                known[(addr.lower(), field)] = v
    target = full[29]["result"]
    tm = tb = tu = 0
    for addr, account in target.items():
        for field, v in fields_of(account):
            key = (addr.lower(), field)
            if key not in known:
                tu += 1
            elif known[key] == v:
                tm += 1
            else:
                tb += 1
    print("Pinned header, code, slot0 and trace ordering: PASS")
    print(f"Trace overlap matched={matched} mismatched={mismatched}")
    print(f"Target accounts={len(target)} slots={sum(len(a.get('storage', {})) for a in target.values())}")
    print(f"Target explicit prior post fields matched={tm} mismatched={tb} uncovered={tu}")
    print("Provider trace consistency only; no authenticated transaction-index proof.")
    assert mismatched == tb == 0


if __name__ == "__main__":
    main(Path(sys.argv[1]))
