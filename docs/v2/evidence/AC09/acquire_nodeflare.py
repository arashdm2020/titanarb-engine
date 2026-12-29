#!/usr/bin/env python3
"""One-shot, bounded NodeFlare AC09 probe. Credentials are never persisted."""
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


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", required=True, type=Path)
    parser.add_argument("--ledger", required=True, type=Path)
    parser.add_argument("--confirm-free-account", action="store_true")
    parser.add_argument("--continue-witness", action="store_true")
    parser.add_argument("--additional-quotes", action="store_true")
    args = parser.parse_args()
    if not args.confirm_free_account:
        raise ValueError("account verification required")
    if args.continue_witness and args.additional_quotes:
        raise ValueError("select one continuation")
    url = os.environ.get("NODEFLARE_RPC_HTTP", "")
    u = urllib.parse.urlsplit(url)
    if (u.scheme != "https" or not u.hostname or
        not u.hostname.endswith(".nodeflare.app") or u.username or u.password or
        u.port not in (None, 443) or u.query or u.fragment or
        not u.path.startswith("/arb/v1/") or not u.path.split("/")[-1]):
        raise ValueError("invalid endpoint")
    secret = u.path.split("/")[-1]
    if len(secret) < 8:
        raise ValueError("invalid endpoint")
    root = args.root.resolve()
    ledger = json.loads(args.ledger.read_text(encoding="utf-8-sig"))
    log = root / "events.jsonl"
    lock = root / "collector.lock"
    fd = os.open(lock, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    os.close(fd)
    try:
        rows = [json.loads(s) for s in log.read_text(encoding="utf-8").splitlines()]
        attempts = [r for r in rows if r["kind"] == "attempt"]
        original = b"".join(log.read_bytes().splitlines(keepends=True)[:386])
        expected = 205 if args.additional_quotes else 201 if args.continue_witness else 193
        if (len(attempts) != expected or
            ledger["actual"]["rpc_items"] != 193 or
            hashlib.sha256(original).hexdigest() != ledger["capture"]["events_sha256"]):
            raise ValueError("unexpected cumulative checkpoint")
        tx_event = next(e for e in ledger["rpc_events"] if e["number"] == 82)
        tx_bytes = (root / tx_event["response_file"]).read_bytes()
        if hashlib.sha256(tx_bytes).hexdigest() != tx_event["response_sha256"]:
            raise ValueError("transaction capture checksum")
        tx = json.loads(tx_bytes)["result"]
        block_hash = "0xa1cd445b4d96c115e590864242aee208ee240accd93ef147fab4a655080f5de5"
        state_root = "0xce3dab8f54524527640f6ae3cd579fef8c7b840f0585490da031e03a4ce7c7ed"
        if tx["transactionIndex"] != "0x1d" or tx["blockHash"].lower() != block_hash:
            raise ValueError("transaction identity mismatch")
        pin = {"blockHash": block_hash, "requireCanonical": True}
        pool = "0xc31e54c7a869b9fcbecc14363cf510d1c41fa443"
        plan = [
            ("eth_chainId", [], "verify provider chain"),
            ("eth_getBlockByNumber", [hex(250000000), False], "bind historical header"),
            ("eth_call", [{"to": pool, "data": "0x3850c7bd"}, pin], "pinned pool slot0"),
            ("eth_getCode", [pool, pin], "pinned pool runtime"),
            ("eth_getStorageAt", [pool, "0x0", pin], "pinned pool slot0 storage"),
            ("eth_getProof", [pool, ["0x0", "0x4"], pin], "historical pool proof"),
            ("debug_traceTransaction", [tx["hash"], {"tracer": "prestateTracer"}], "transaction index 29 prestate"),
            ("debug_traceBlockByNumber", [hex(250000000), {"tracer": "prestateTracer", "tracerConfig": {"diffMode": True}}], "preceding transaction transitions"),
        ]
        if args.continue_witness:
            # Numeric selectors are a distinct capability check after the hash
            # proof failed. Proofs must still verify against the pinned root.
            header = json.loads((root / "0195-nodeflare-keyed.json").read_bytes())["result"]
            if header["hash"].lower() != block_hash:
                raise ValueError("header identity mismatch")
            parent = header["parentHash"]
            plan = [
                ("eth_getProof", [pool, ["0x0", "0x4"], hex(250000000)], "numeric historical proof"),
                ("eth_getBlockByHash", [parent, False], "parent header identity"),
                ("eth_getProof", [pool, ["0x0", "0x4"], hex(249999999)], "parent state proof"),
                ("debug_traceBlockByNumber", [hex(250000000), {"tracer": "prestateTracer"}], "block touched prestate"),
            ]
        quote_hash = "0x95dca32a0b5d3a63f12dada0399fb16ef8d51480e88c8e8521f57ccea6db1adb"
        if args.additional_quotes:
            plan = []
            for token in ("0xff970a61a04b1ca14834a43f5de4533ebddb5cc8",
                          "0xaf88d065e77c8cc2239327c5edb3a432268e5831"):
                template = next(e for e in ledger["rpc_events"]
                                if e["purpose"].startswith("crossing quoter " + token)
                                and e["result"] == "ok")
                call = template["params"][0].copy()
                if template["params"][1]["blockHash"] != quote_hash:
                    raise ValueError("quote reference mismatch")
                for amount in (1000, 1000000, 100000000):
                    data = call["data"]
                    start = 10 + 64 * 2
                    updated = data[:start] + f"{amount:064x}" + data[start+64:]
                    plan.append(("eth_call", [{**call, "data": updated}, template["params"][1]],
                                 f"additional quoter {token} {amount}"))
        first = 206 if args.additional_quotes else 202 if args.continue_witness else 194
        opener = urllib.request.build_opener(NoRedirect())
        for i, (method, params, purpose) in enumerate(plan, first):
            if i > 294:
                raise ValueError("budget exhausted")
            time.sleep(0.6)
            stamp = time.time()
            append(log, {"kind": "attempt", "number": i, "time": stamp,
                         "provider": "nodeflare-keyed", "chain_id": 42161,
                         "method": method, "params": params,
                         "block_reference": quote_hash if args.additional_quotes else block_hash,
                         "purpose": purpose, "cumulative_rpc_items": i})
            body = b""
            status, stop = "transport_error", False
            try:
                req = urllib.request.Request(url, json.dumps({
                    "jsonrpc": "2.0", "id": i, "method": method, "params": params
                }).encode(), {"Content-Type": "application/json", "User-Agent": "TitanArb-AC09/1"})
                with opener.open(req, timeout=45) as response:
                    raw = response.read(4 * 1024 * 1024 + 1)
                if len(raw) > 4 * 1024 * 1024:
                    status, stop = "response_too_large", True
                else:
                    reply = json.loads(raw)
                    if not isinstance(reply, dict) or reply.get("id") != i:
                        status, stop = "invalid_response", True
                    elif "error" in reply:
                        code = reply["error"].get("code")
                        status = "rpc_error_" + str(code) if isinstance(code, int) else "rpc_error"
                        message = str(reply["error"].get("message", "")).lower()
                        if "historical" in message or "pruned" in message or "missing trie" in message:
                            status += "_historical_unavailable"
                        elif "not supported" in message or "not found" in message or "disabled" in message:
                            status += "_unsupported"
                        elif "canonical" in message:
                            status += "_canonical"
                        stop = code in (429, 402, -32005, -32090)
                    elif "result" in reply and reply["result"] is not None:
                        body = json.dumps({"jsonrpc": "2.0", "id": i, "result": reply["result"]},
                                          separators=(",", ":")).encode()
                        if url.encode() in body or secret.encode() in body:
                            body, status, stop = b"", "secret_redacted", True
                        else:
                            status = "ok"
                            if method == "eth_chainId" and reply["result"] != "0xa4b1":
                                status, stop = "chain_mismatch", True
                            if purpose == "bind historical header" and (
                                reply["result"].get("hash", "").lower() != block_hash or
                                reply["result"].get("stateRoot", "").lower() != state_root):
                                status, stop = "header_mismatch", True
                    else:
                        status = "null_result"
            except urllib.error.HTTPError as e:
                status, stop = "http_" + str(e.code), True
            except (OSError, ValueError, TimeoutError):
                status, stop = "transport_or_parse_error", True
            filename = f"{i:04d}-nodeflare-keyed.json"
            (root / filename).write_bytes(body)
            append(log, {"kind": "result", "number": i, "provider": "nodeflare-keyed",
                         "status": status, "disable": stop, "response_file": filename,
                         "sha256": hashlib.sha256(body).hexdigest(),
                         "cumulative_rpc_items": i, "elapsed_ms": round((time.time()-stamp)*1000, 2)})
            print(i, method, status, flush=True)
            if stop or (not args.continue_witness and i <= 195 and status != "ok"):
                break
    finally:
        lock.unlink()


if __name__ == "__main__":
    try:
        main()
    except Exception:
        # Never emit exceptions that could contain the authenticated URL.
        raise SystemExit("Probe stopped; inspect the redacted ledger locally.") from None
