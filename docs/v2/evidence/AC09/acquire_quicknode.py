#!/usr/bin/env python3
"""Bounded, manually selected AC09 QuickNode read-only probes. No retries."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.parse
import urllib.request

from acquire_public import NoRedirect, append

BLOCK = "0xa1cd445b4d96c115e590864242aee208ee240accd93ef147fab4a655080f5de5"
PARENT = "0x40e5feb497f51b00b8e0208195e8a2905569fc22070a67fb280828aee3052a87"
POOL = "0xc31e54c7a869b9fcbecc14363cf510d1c41fa443"


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--root", type=Path, required=True)
    p.add_argument("--ledger", type=Path, required=True)
    p.add_argument("--plan", choices=("initial", "numeric", "numeric-parent", "account-parent", "trace"), required=True)
    p.add_argument("--owner-free-confirmed", action="store_true", required=True)
    args = p.parse_args()
    url = os.environ.get("QUICKNODE_RPC_HTTP", "")
    u = urllib.parse.urlsplit(url)
    if (u.scheme != "https" or not u.hostname or
        not u.hostname.endswith((".quiknode.pro", ".quicknode.com")) or
        u.username or u.password or u.port not in (None, 443) or u.query or u.fragment):
        raise ValueError("invalid endpoint")
    secret = u.path.strip("/").split("/")[-1]
    if len(secret) < 8:
        raise ValueError("invalid endpoint")
    root = args.root.resolve()
    log = root / "events.jsonl"
    ledger = json.loads(args.ledger.read_text(encoding="utf-8-sig"))
    lock = root / "collector.lock"
    fd = os.open(lock, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    os.close(fd)
    try:
        lines = log.read_bytes().splitlines(keepends=True)
        rows = [json.loads(s) for s in lines]
        attempts = {r["number"]: r for r in rows if r["kind"] == "attempt"}
        results = {r["number"]: r for r in rows if r["kind"] == "result"}
        if (ledger["actual"]["rpc_items"] != 211 or
            hashlib.sha256(b"".join(lines[:422])).hexdigest() != ledger["capture"]["events_sha256"] or
            set(attempts) != set(range(1, len(attempts) + 1)) or set(results) != set(attempts) or
            len(attempts) > 294 or any(a["provider"] != "quicknode" for n, a in attempts.items() if n > 211)):
            raise ValueError("unexpected checkpoint")
        done = {a["purpose"] for n, a in attempts.items() if n > 211}
        if args.plan == "initial":
            plan = [("eth_chainId", [], None, "verify QuickNode chain"),
                    ("eth_getProof", [POOL, ["0x0", "0x4"], {"blockHash": BLOCK, "requireCanonical": True}], BLOCK, "historical pool proof at block hash"),
                    ("eth_getProof", [POOL, ["0x0", "0x4"], {"blockHash": PARENT, "requireCanonical": True}], PARENT, "historical pool proof at parent hash")]
        elif args.plan in ("numeric", "numeric-parent", "account-parent"):
            if not any(a["purpose"] == "verify QuickNode chain" and results[n]["status"] == "ok" for n, a in attempts.items()):
                raise ValueError("chain not verified")
            blocks = ((250000000, BLOCK), (249999999, PARENT)) if args.plan == "numeric" else ((249999999, PARENT),)
            keys = [] if args.plan == "account-parent" else ["0x0", "0x4"]
            plan = [("eth_getProof", [POOL, keys, hex(h)], b, f"historical {'account' if not keys else 'pool'} proof at numeric block {h}")
                    for h, b in blocks]
        elif args.plan == "trace":
            if not any(a["purpose"] == "verify QuickNode chain" and results[n]["status"] == "ok" for n, a in attempts.items()):
                raise ValueError("chain not verified")
            tx_event = next(e for e in ledger["rpc_events"] if e["number"] == 82)
            tx_bytes = (root / tx_event["response_file"]).read_bytes()
            if hashlib.sha256(tx_bytes).hexdigest() != tx_event["response_sha256"]:
                raise ValueError("transaction capture checksum")
            tx = json.loads(tx_bytes)["result"]
            if tx["transactionIndex"] != "0x1d" or tx["blockHash"].lower() != BLOCK:
                raise ValueError("transaction identity mismatch")
            plan = [("debug_traceTransaction", [tx["hash"], {"tracer": "prestateTracer"}], BLOCK,
                     "transaction index 29 independent provider prestate")]
        if any(purpose in done for _, _, _, purpose in plan) or len(attempts) + len(plan) > 294:
            raise ValueError("duplicate plan or budget exceeded")
        opener = urllib.request.build_opener(NoRedirect())
        for i, (method, params, block, purpose) in enumerate(plan, len(attempts) + 1):
            time.sleep(0.6)
            stamp = time.time()
            append(log, {"kind": "attempt", "number": i, "time": stamp, "provider": "quicknode",
                         "chain_id": 42161, "method": method, "params": params,
                         "block_reference": block, "purpose": purpose, "cumulative_rpc_items": i})
            body, status, stop = b"", "transport_or_parse_error", True
            try:
                req = urllib.request.Request(url, json.dumps({"jsonrpc": "2.0", "id": i, "method": method, "params": params}).encode(),
                                             {"Content-Type": "application/json", "User-Agent": "TitanArb-AC09/1"})
                with opener.open(req, timeout=45) as response:
                    raw = response.read(4 * 1024 * 1024 + 1)
                if len(raw) > 4 * 1024 * 1024:
                    status = "response_too_large"
                else:
                    reply = json.loads(raw)
                    if not isinstance(reply, dict) or reply.get("id") != i:
                        status = "invalid_response"
                    elif "error" in reply:
                        err = reply["error"]
                        code = err.get("code")
                        msg = str(err.get("message", "")).lower()
                        status = "rpc_error_" + str(code) if isinstance(code, int) else "rpc_error"
                        if any(s in msg for s in ("historical", "pruned", "missing trie")):
                            status += "_historical_unavailable"
                        elif any(s in msg for s in ("not supported", "not found", "disabled")):
                            status += "_unsupported"
                        stop = code in (429, 402, -32005, -32090) or any(s in msg for s in ("quota", "payment", "rate limit", "credits", "billing"))
                    elif "result" in reply and reply["result"] is not None:
                        body = json.dumps({"jsonrpc": "2.0", "id": i, "result": reply["result"]}, separators=(",", ":")).encode()
                        if url.encode() in body or secret.encode() in body:
                            body, status = b"", "secret_redacted"
                        elif method == "eth_chainId" and reply["result"] != "0xa4b1":
                            body, status = b"", "chain_mismatch"
                        else:
                            status, stop = "ok", False
                    else:
                        status = "null_result"
            except urllib.error.HTTPError as e:
                status = "http_" + str(e.code)
            except (OSError, ValueError, TimeoutError):
                pass
            filename = f"{i:04d}-quicknode.json"
            (root / filename).write_bytes(body)
            append(log, {"kind": "result", "number": i, "provider": "quicknode", "status": status,
                         "disable": stop, "response_file": filename, "sha256": hashlib.sha256(body).hexdigest(),
                         "cumulative_rpc_items": i, "elapsed_ms": round((time.time() - stamp) * 1000, 2)})
            print(i, method, status, flush=True)
            if stop or (method == "eth_chainId" and status != "ok"):
                break
    finally:
        lock.unlink()


if __name__ == "__main__":
    try:
        main()
    except Exception:
        raise SystemExit("Probe stopped; inspect the redacted ledger locally.") from None
