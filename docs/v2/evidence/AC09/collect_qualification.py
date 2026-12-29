#!/usr/bin/env python3
"""Read-only, zero-cost qualification sample. Requires a freshly verified free plan.

Run with QUICKNODE_RPC_HTTP set and the verified remaining credit allowance,
endpoint daily allowance and free-plan expiry supplied explicitly. Never retries.
Raw responses and the ledger belong outside the repository.
"""
import argparse
import hashlib
import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.parse
import urllib.request

POOL = "0xc31e54c7a869b9fcbecc14363cf510d1c41fa443"
QUOTER = "0x61ffe014ba17989e743c5f6cb21bf9697530b21e"
ROUTER = "0xe592427a0aece92de3edee1f18e0157c05861564"
METHODS = {"eth_getBlockByNumber", "eth_getBlockByHash", "eth_getProof",
           "eth_getBlockReceipts", "eth_getCode", "eth_call"}


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        raise urllib.error.HTTPError(args[0].full_url, 403, "redirect refused", {}, None)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--output", required=True, type=Path)
    p.add_argument("--free-credits", required=True, type=int)
    p.add_argument("--daily-requests", required=True, type=int)
    p.add_argument("--expires-utc", required=True, type=float)
    p.add_argument("--resume", action="store_true",
                   help="Continue independent hash-pinned reads after the initial proof attempt")
    args = p.parse_args()
    url = os.environ.get("QUICKNODE_RPC_HTTP", "")
    u = urllib.parse.urlsplit(url)
    if (u.scheme != "https" or not u.hostname or
            not u.hostname.endswith((".quiknode.pro", ".quicknode.com")) or
            u.username or u.password or u.query or u.fragment or u.port not in (None, 443)):
        raise SystemExit("Invalid endpoint")
    if not args.resume:
        args.output.mkdir(parents=True, exist_ok=False)
    opener = urllib.request.build_opener(NoRedirect())
    spent = count = transferred = 0
    last = 0.0
    ledger = args.output / "events.jsonl"
    ceiling = (64 if args.resume else 32) * 1024 * 1024
    if args.resume:
        rows = [json.loads(s) for s in ledger.read_text(encoding="utf-8").splitlines()]
        attempts = [r for r in rows if r["kind"] == "attempt"]
        if (len(attempts) != 3 or [r["method"] for r in attempts] !=
                ["eth_getBlockByNumber", "eth_getProof", "eth_getProof"] or
                rows[-1] != {"kind": "transport_error", "id": 3}):
            raise SystemExit("Unexpected resume checkpoint")
        for row in rows:
            if row["kind"] == "result":
                data = (args.output / row["file"]).read_bytes()
                if hashlib.sha256(data).hexdigest() != row["sha256"]:
                    raise SystemExit("Resume checksum mismatch")
                transferred += len(data)
        # The failed read was not instrumented. Reserve its maximum possible
        # response size against the new ceiling without claiming actual bytes.
        transferred += 32 * 1024 * 1024
        count = len(attempts)
        spent = sum(r["reserved_credits"] for r in attempts)

    def event(row):
        with ledger.open("a", encoding="utf-8") as f:
            f.write(json.dumps(row, separators=(",", ":")) + "\n")
            f.flush()
            os.fsync(f.fileno())

    def call(method, params):
        nonlocal spent, count, transferred, last
        if method not in METHODS or time.time() >= args.expires_utc:
            raise RuntimeError("method or trial expired")
        if spent + 20 > args.free_credits or count >= args.daily_requests or transferred >= ceiling:
            raise RuntimeError("verified resource limit reached")
        time.sleep(max(0, 0.08 - (time.monotonic() - last)))
        count += 1
        spent += 20
        event({"kind": "attempt", "id": count, "method": method, "params": params,
               "reserved_credits": 20, "time": time.time()})
        req = urllib.request.Request(url, json.dumps(
            {"jsonrpc": "2.0", "id": count, "method": method, "params": params}).encode(),
            {"Content-Type": "application/json", "User-Agent": "TitanArb-qualification/1"})
        last = time.monotonic()
        start = last
        try:
            with opener.open(req, timeout=30) as response:
                raw = response.read(ceiling - transferred)
            transferred += len(raw)
            if transferred >= ceiling:
                event({"kind": "limit", "id": count, "bytes": len(raw)})
                raise RuntimeError("transfer limit reached")
            if url.encode() in raw or u.path.strip("/").split("/")[-1].encode() in raw:
                raise RuntimeError("sensitive response refused")
            name = f"{count:04d}.json"
            (args.output / name).write_bytes(raw)
            reply = json.loads(raw)
            if reply.get("id") != count or "error" in reply or reply.get("result") is None:
                event({"kind": "error", "id": count, "bytes": len(raw),
                       "sha256": hashlib.sha256(raw).hexdigest(), "file": name})
                return None
            event({"kind": "result", "id": count, "bytes": len(raw), "file": name,
                   "sha256": hashlib.sha256(raw).hexdigest(),
                   "elapsed_ms": round((time.monotonic() - start) * 1000, 2)})
            return reply["result"]
        except (OSError, ValueError, urllib.error.URLError) as exc:
            event({"kind": "transport_error", "id": count,
                   "error_type": type(exc).__name__,
                   "http_status": getattr(exc, "code", None)})
            raise RuntimeError("transport failed; acquisition stopped") from None

    if args.resume:
        head = json.loads((args.output / "0001.json").read_bytes())["result"]
    else:
        head = call("eth_getBlockByNumber", ["latest", False])
    if not head or not head.get("hash") or not head.get("number"):
        raise RuntimeError("head unavailable")
    block, number = head["hash"], int(head["number"], 16)
    pin = {"blockHash": block, "requireCanonical": True}
    # The proof service may only retain the latest five blocks. Request it first.
    if not args.resume:
        call("eth_getProof", [POOL, ["0x0", "0x4"], hex(number)])
        call("eth_getProof", [POOL, ["0x0", "0x4"], hex(number - 1)])
    full = call("eth_getBlockByHash", [block, True])
    if not full or full.get("hash", "").lower() != block.lower():
        raise RuntimeError("block identity mismatch")
    call("eth_getBlockReceipts", [block])
    for address in (POOL, QUOTER, ROUTER):
        call("eth_getCode", [address, pin])
    values = {}
    for label, selector in (("token0", "0x0dfe1681"), ("token1", "0xd21220a7"),
                            ("fee", "0xddca3f43"), ("slot0", "0x3850c7bd"),
                            ("liquidity", "0x1a686502")):
        values[label] = call("eth_call", [{"to": POOL, "data": selector}, pin])
    if all(isinstance(values[k], str) and len(values[k]) == 66
           for k in ("token0", "token1", "fee")):
        a, b, fee = (int(values[k], 16) for k in ("token0", "token1", "fee"))
        for token_in, token_out, amount in ((a, b, 1000000), (b, a, 1000000)):
            data = "0xc6a5026a" + "".join(f"{v:064x}" for v in (token_in, token_out, amount, fee, 0))
            call("eth_call", [{"to": QUOTER, "data": data}, pin])
    call("eth_getBlockByNumber", [hex(number), False])
    print(json.dumps({"rpc_items": count, "reserved_credits": spent,
                      "response_bytes": transferred, "block": block, "number": number}))


if __name__ == "__main__":
    try:
        main()
    except RuntimeError as exc:
        raise SystemExit(str(exc)) from None
