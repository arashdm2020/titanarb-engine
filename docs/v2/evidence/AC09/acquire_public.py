#!/usr/bin/env python3
"""Bounded read-only keyless AC09 evidence collector. No redirects or retries."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.request

ENDPOINTS = {
    "arbitrum": "https://arb1.arbitrum.io/rpc",
    "solid-public": "https://rpc.solidrpc.io/public/evm/42161",
    "publicnode": "https://arbitrum-one-rpc.publicnode.com",
    "1rpc": "https://public.1rpc.io/arb",
    "drpc-public": "https://arbitrum.drpc.org/",
    "rpcfree": "https://rpcfree.com/arbitrum-rpc",
    "nodeflare": "https://rpc.nodeflare.app/arb/public",
}
METHODS = frozenset({
    "eth_chainId", "eth_blockNumber", "eth_getBlockByNumber", "eth_getBlockByHash",
    "eth_getCode", "eth_call", "eth_getStorageAt", "eth_getProof",
    "eth_getBlockReceipts", "eth_getLogs", "eth_getTransactionByHash",
    "eth_getTransactionReceipt", "debug_traceTransaction",
})
LIMITS = {"arbitrum": 180, "solid-public": 180, "publicnode": 20, "1rpc": 20, "drpc-public": 80, "rpcfree": 40, "nodeflare": 120}
MAX_ITEMS = 294
MAX_RESPONSE = 4 * 1024 * 1024

class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None

def append(path, row):
    with path.open("a", encoding="utf-8", newline="\n") as f:
        f.write(json.dumps(row, separators=(",", ":"), sort_keys=True) + "\n")
        f.flush()
        os.fsync(f.fileno())

def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", required=True, type=Path)
    parser.add_argument("--plan", required=True, type=Path)
    args = parser.parse_args()
    root = args.root.resolve()
    root.mkdir(parents=True, exist_ok=True)
    lock = root / "collector.lock"
    fd = os.open(lock, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
    os.close(fd)
    try:
        log = root / "events.jsonl"
        events = [json.loads(x) for x in log.read_text(encoding="utf-8").splitlines()] if log.exists() else []
        attempts = [x for x in events if x["kind"] == "attempt"]
        count = len(attempts)
        used = {p: sum(x["provider"] == p for x in attempts) for p in ENDPOINTS}
        last = {p: max((x["time"] for x in attempts if x["provider"] == p), default=0) for p in ENDPOINTS}
        disabled = {x["provider"] for x in events if x["kind"] == "result" and x.get("disable")}
        plan = json.loads(args.plan.read_text(encoding="utf-8-sig"))
        if not isinstance(plan, list):
            raise ValueError("plan must be a list")
        for item in plan:
            if item["provider"] not in ENDPOINTS or item["method"] not in METHODS:
                raise ValueError("provider or method is not allowed")
        opener = urllib.request.build_opener(NoRedirect())
        for item in plan:
            p, method = item["provider"], item["method"]
            if p in disabled:
                continue
            if count >= MAX_ITEMS or used[p] >= LIMITS[p]:
                print("budget reached", p, count)
                continue
            time.sleep(max(0, 1.0 - (time.time() - last[p])))
            count += 1
            used[p] += 1
            stamp = time.time()
            last[p] = stamp
            request = {"jsonrpc": "2.0", "id": count, "method": method, "params": item["params"]}
            append(log, {"kind": "attempt", "number": count, "time": stamp, "provider": p,
                         "chain_id": 42161, "method": method, "params": item["params"],
                         "block_reference": item.get("block_reference"), "purpose": item["purpose"],
                         "cumulative_rpc_items": count})
            raw = b""
            status, disable = "transport_error", False
            try:
                req = urllib.request.Request(ENDPOINTS[p], json.dumps(request).encode(),
                    {"Content-Type": "application/json", "User-Agent": "TitanArb-AC09-qualification/1"})
                with opener.open(req, timeout=15) as response:
                    raw = response.read(MAX_RESPONSE + 1)
                    if len(raw) > MAX_RESPONSE:
                        status, disable = "response_too_large", True
                    else:
                        reply = json.loads(raw)
                        if not isinstance(reply, dict) or reply.get("id") != count:
                            status, disable = "invalid_response", True
                        elif "error" in reply:
                            code = reply["error"].get("code")
                            status = "rpc_error_" + str(code)
                            disable = code in (-32005, -32090, 429)
                        elif "result" in reply:
                            status = "ok" if reply["result"] is not None else "null_result"
                        else:
                            status, disable = "invalid_response", True
            except urllib.error.HTTPError as e:
                raw = e.read(MAX_RESPONSE)
                status = "http_" + str(e.code)
                disable = e.code in (401, 402, 403, 429) or 300 <= e.code < 400
            except (OSError, ValueError, TimeoutError) as e:
                status = "transport_" + type(e).__name__
                disable = True
            digest = hashlib.sha256(raw).hexdigest()
            filename = f"{count:04d}-{p}.json"
            (root / filename).write_bytes(raw)
            append(log, {"kind": "result", "number": count, "provider": p, "status": status,
                         "disable": disable, "response_file": filename, "sha256": digest,
                         "cumulative_rpc_items": count, "elapsed_ms": round((time.time()-stamp)*1000, 2)})
            if disable:
                disabled.add(p)
            print(count, p, method, status, flush=True)
        print("cumulative_items", count, "provider_items", used)
    finally:
        lock.unlink()

if __name__ == "__main__":
    main()
