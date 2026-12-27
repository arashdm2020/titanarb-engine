"""Bounded anonymous SonarX acquisition. No AWS credentials or RPC client."""
import argparse
import concurrent.futures
import contextlib
import datetime as dt
import hashlib
import heapq
import json
import os
from pathlib import Path
import re
import sys
import threading
from collections import deque
import time
import urllib.error
import urllib.parse
import urllib.request
import xml.etree.ElementTree as ET

BUCKET = "https://aws-public-blockchain.s3.amazonaws.com/"
PREFIX = "v1.1/sonarx/arbitrum/"
POOLS = ["0xc31e54c7a869b9fcbecc14363cf510d1c41fa443",
         "0x7cccba38e2d959fe135e79aebb57ccb27b128358"]
HEX = re.compile(r"0x[0-9a-fA-F]*\Z")
HASH = re.compile(r"0x[0-9a-fA-F]{64}\Z")
MAX_LIST = 4 << 20
CHUNK = 1 << 20


def atomic(path, data):
    tmp = path.with_name(path.name + ".tmp")
    with tmp.open("wb") as f:
        f.write(data)
        f.flush()
        os.fsync(f.fileno())
    os.replace(tmp, path)


def encoded(obj):
    return (json.dumps(obj, sort_keys=True, separators=(",", ":")) + "\n").encode()


def digest(path):
    h = hashlib.sha256()
    with path.open("rb") as f:
        for chunk in iter(lambda: f.read(CHUNK), b""):
            h.update(chunk)
    return h.hexdigest()


def dates(start, end):
    a, b = dt.date.fromisoformat(start), dt.date.fromisoformat(end)
    if not 0 < (b-a).days <= 190:
        raise ValueError("use an exclusive end date, 1..190 UTC days")
    return [(a + dt.timedelta(days=i)).isoformat() for i in range((b-a).days)]


@contextlib.contextmanager
def locked(root):
    root.mkdir(parents=True, exist_ok=True)
    with (root / ".lock").open("a+b") as f:
        f.seek(0)
        if os.name == "nt":
            import msvcrt
            msvcrt.locking(f.fileno(), msvcrt.LK_NBLCK, 1)
        else:
            import fcntl
            fcntl.flock(f, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield


class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise ValueError("unexpected redirect")


class Budget:
    def __init__(self, root, transfer, storage):
        self.root, self.transfer, self.storage = root, transfer, storage
        self.path = root / "transfer.json"
        self.used = json.loads(self.path.read_text())["reserved_bytes"] if self.path.exists() else 0
        self.opener = urllib.request.build_opener(NoRedirect)
        self.lock = threading.Lock()

    def space(self, extra):
        used = sum(p.stat().st_size for p in self.root.rglob("*") if p.is_file())
        if used + extra > self.storage:
            raise ValueError("persistent storage budget exhausted")

    def fetch(self, url, limit, destination=None, etag=None):
        # Reserve declared response size durably before reading. An interrupted
        # response remains charged in full, so restart cannot bypass the cap.
        headers = {"Accept-Encoding": "identity"}
        if etag:
            headers["If-Match"] = etag
        for attempt in range(3):
            try:
                response = self.opener.open(urllib.request.Request(url, headers=headers), timeout=30)
                break
            except urllib.error.HTTPError as e:
                if e.code not in (429, 500, 502, 503, 504) or attempt == 2:
                    raise
            except urllib.error.URLError:
                if attempt == 2:
                    raise
            time.sleep(2 ** attempt)
        with response:
            declared = int(response.headers.get("Content-Length", "-1"))
            size = declared if declared >= 0 else limit + 1
            with self.lock:
                if size > limit + (declared < 0) or self.used + size > self.transfer:
                    raise ValueError("missing size or transfer budget exceeded")
                self.used += size
                atomic(self.path, encoded({"reserved_bytes": self.used}))
            if destination:
                self.space(size + 4096)
            data = bytearray() if destination is None else None
            out = destination.open("wb") if destination else None
            try:
                remaining = size
                while remaining:
                    chunk = response.read(min(CHUNK, remaining))
                    if not chunk:
                        if declared < 0:
                            break
                        raise ValueError("interrupted response")
                    remaining -= len(chunk)
                    if out:
                        out.write(chunk)
                    else:
                        data.extend(chunk)
                if declared < 0:
                    if remaining == 0:
                        raise ValueError("response exceeds limit")
                    with self.lock:
                        self.used -= remaining
                        atomic(self.path, encoded({"reserved_bytes": self.used}))
                if out:
                    out.flush()
                    os.fsync(out.fileno())
            finally:
                if out:
                    out.close()
            return bytes(data) if data is not None else size - remaining


def inventory(budget, days):
    objects, missing = [], []
    for day in days:
        prefix = PREFIX + "logs/date=" + day + "/"
        token, seen, count = "", set(), 0
        while True:
            params = {"list-type": "2", "prefix": prefix}
            if token:
                params["continuation-token"] = token
            raw = budget.fetch(BUCKET + "?" + urllib.parse.urlencode(params), MAX_LIST)
            root = ET.fromstring(raw)
            ns = {"s": "http://s3.amazonaws.com/doc/2006-03-01/"}
            for entry in root.findall("s:Contents", ns):
                key = entry.findtext("s:Key", namespaces=ns)
                size = int(entry.findtext("s:Size", namespaces=ns))
                if not key or not key.startswith(prefix) or size <= 0:
                    raise ValueError("invalid object listing")
                if key.endswith(".parquet"):
                    objects.append({"key": key, "size": size,
                                    "etag": entry.findtext("s:ETag", namespaces=ns)})
                    if len(objects) > 10000:
                        raise ValueError("inventory object limit exceeded")
                    count += 1
            if root.findtext("s:IsTruncated", namespaces=ns) != "true":
                break
            token = root.findtext("s:NextContinuationToken", namespaces=ns)
            if not token or token in seen:
                raise ValueError("invalid pagination")
            seen.add(token)
        if not count:
            missing.append(day)
    if len({o["key"] for o in objects}) != len(objects):
        raise ValueError("duplicate listing")
    return {"schema": 1, "source": "sonarx-v1.1-arbitrum", "days": days,
            "objects": sorted(objects, key=lambda x: x["key"]), "missing_dates": missing,
            "source_bytes": sum(o["size"] for o in objects)}


def sources(budget):
    token, seen, prefixes = "", set(), set()
    while True:
        params = {"list-type": "2", "prefix": PREFIX, "delimiter": "/"}
        if token:
            params["continuation-token"] = token
        root = ET.fromstring(budget.fetch(BUCKET + "?" + urllib.parse.urlencode(params), MAX_LIST))
        ns = {"s": "http://s3.amazonaws.com/doc/2006-03-01/"}
        prefixes.update(x.findtext("s:Prefix", namespaces=ns) for x in root.findall("s:CommonPrefixes", ns))
        if root.findtext("s:IsTruncated", namespaces=ns) != "true":
            return sorted(prefixes)
        token = root.findtext("s:NextContinuationToken", namespaces=ns)
        if not token or token in seen:
            raise ValueError("invalid pagination")
        seen.add(token)


def download(root, obj, budget):
    folder = root / "objects"
    folder.mkdir(exist_ok=True)
    name = hashlib.sha256(obj["key"].encode()).hexdigest()
    path, meta = folder / (name + ".parquet"), folder / (name + ".json")
    if path.exists() and meta.exists():
        saved = json.loads(meta.read_text())
        if saved["object"] != obj or digest(path) != saved["sha256"] or path.stat().st_size != obj["size"]:
            raise ValueError("object checkpoint mismatch")
        return path
    tmp = path.with_suffix(".partial")
    try:
        n = budget.fetch(BUCKET + urllib.parse.quote(obj["key"], safe="/="),
                         obj["size"], tmp, obj.get("etag"))
        if n != obj["size"]:
            raise ValueError("object size mismatch")
        os.replace(tmp, path)
        data = encoded({"object": obj, "sha256": digest(path)})
        budget.space(len(data) + 4096)
        atomic(meta, data)
    finally:
        tmp.unlink(missing_ok=True)
    return path


def integer(value, name):
    if value is None or value != int(value) or not 0 <= int(value) < (1 << 64):
        raise ValueError("invalid " + name)
    return int(value)


def hexvalue(value, size=None):
    if not isinstance(value, str) or not HEX.fullmatch(value) or len(value) % 2:
        raise ValueError("invalid hexadecimal value")
    if size is not None and len(value) != 2 + size * 2:
        raise ValueError("invalid hexadecimal width")
    return value.lower()


def normalize(row, day, names):
    block, timestamp, bh, tx, ti, li, address, data, topics, *indexed = row
    block, timestamp = integer(block, "block"), integer(timestamp, "timestamp")
    ti, li = integer(ti, "transaction index"), integer(li, "log index")
    if dt.datetime.fromtimestamp(timestamp, dt.timezone.utc).date().isoformat() != day:
        raise ValueError("timestamp outside UTC partition")
    parts = [] if topics is None or topics == "" else [hexvalue(t.strip(), 32) for t in topics.split(",")]
    if len(parts) > 4 or [hexvalue(t, 32) if t else None for t in indexed] != parts + [None] * (4-len(parts)):
        raise ValueError("inconsistent topic columns")
    return {"schema": 1, "chain_id": 42161, "block_number": block, "timestamp": timestamp,
            "block_hash": hexvalue(bh, 32), "transaction_hash": hexvalue(tx, 32),
            "transaction_index": ti, "log_index": li, "address": hexvalue(address, 20),
            "data": hexvalue(data), "topics": parts,
            "event": names.get(parts[0], "unknown") if parts else "unknown"}


def order(row):
    return row["block_number"], row["log_index"], row["transaction_index"]


def convert(root, obj, source, plan, budget):
    import duckdb
    names = json.loads(Path(__file__).with_name("topics.json").read_text())
    folder = root / "events"
    folder.mkdir(exist_ok=True)
    key = hashlib.sha256(obj["key"].encode()).hexdigest()
    path, meta = folder / (key + ".jsonl"), folder / (key + ".json")
    source_sha = digest(source)
    filter_sha = hashlib.sha256(encoded([plan["pools"], plan["topics"]])).hexdigest()
    if path.exists() and meta.exists():
        m = json.loads(meta.read_text())
        if m["source_sha256"] != source_sha or m["filter_sha256"] != filter_sha or digest(path) != m["sha256"]:
            raise ValueError("event checkpoint mismatch")
        return m
    day = re.search(r"/date=(\d{4}-\d\d-\d\d)/", obj["key"]).group(1)
    con = duckdb.connect(config={"threads": "1", "memory_limit": "256MB", "temp_directory": ""})
    tmp = path.with_suffix(".partial")
    try:
        schema = {r[0]: r[1] for r in con.execute("describe select * from read_parquet(?)", [str(source)]).fetchall()}
        required = {"BLOCK_NUMBER": "DECIMAL(38,0)", "TIMESTAMP": "DECIMAL(38,0)",
                    "TRANSACTION_INDEX": "DECIMAL(38,0)", "LOG_INDEX": "DECIMAL(38,0)"}
        required.update({k: "VARCHAR" for k in ("BLOCK_HASH", "TRANSACTION_HASH", "ADDRESS", "DATA",
                                                 "TOPICS", "TOPIC1", "TOPIC2", "TOPIC3", "TOPIC4")})
        if any(schema.get(k) != v for k, v in required.items()):
            raise ValueError("unsupported Parquet schema")
        placeholders = ",".join("?" for _ in plan["pools"])
        if not placeholders:
            raise ValueError("empty pool filter")
        sql = ("select BLOCK_NUMBER,TIMESTAMP,BLOCK_HASH,TRANSACTION_HASH,TRANSACTION_INDEX,LOG_INDEX,"
               "ADDRESS,DATA,TOPICS,TOPIC1,TOPIC2,TOPIC3,TOPIC4 from read_parquet(?) "
               "where lower(ADDRESS) in (" + placeholders + ") order by BLOCK_NUMBER,LOG_INDEX,TRANSACTION_INDEX")
        cursor = con.execute(sql, [str(source), *plan["pools"]])
        count, duplicates, unknown, filtered, previous, written = 0, 0, 0, 0, None, 0
        with tmp.open("wb") as out:
            while batch := cursor.fetchmany(1024):
                for raw in batch:
                    row = normalize(raw, day, names)
                    if plan["topics"] and (not row["topics"] or row["topics"][0] not in plan["topics"]):
                        filtered += 1
                        continue
                    if previous is not None and order(row)[:2] == order(previous)[:2]:
                        if row != previous:
                            raise ValueError("conflicting duplicate log")
                        duplicates += 1
                        continue
                    payload = encoded(row)
                    if written % CHUNK + len(payload) >= CHUNK:
                        out.flush()
                        budget.space(CHUNK + 4096)
                    elif written == 0:
                        budget.space(CHUNK + 4096)
                    out.write(payload)
                    written += len(payload)
                    count += 1
                    unknown += row["event"] == "unknown"
                    previous = row
            out.flush()
            os.fsync(out.fileno())
        os.replace(tmp, path)
        m = {"schema": 1, "status": "PROVISIONAL", "object": obj["key"], "source_sha256": source_sha,
             "filter_sha256": filter_sha, "sha256": digest(path), "records": count,
             "duplicates": duplicates, "unknown_events": unknown, "topic_filtered": filtered, "schema_columns": schema}
        budget.space(len(encoded(m)) + 4096)
        atomic(meta, encoded(m))
        return m
    finally:
        con.close()
        tmp.unlink(missing_ok=True)


def rows(path):
    previous = None
    with path.open(encoding="utf-8") as f:
        for line in f:
            row = json.loads(line)
            if previous is not None and order(row) <= order(previous):
                raise ValueError("unordered event checkpoint")
            previous = row
            yield row


def merged(root, plan):
    # Limit open shards per UTC day. Dates are processed in order.
    last_day_row = None
    for day in plan["days"]:
        paths = []
        for obj in plan["objects"]:
            if "/date=" + day + "/" not in obj["key"]:
                continue
            key = hashlib.sha256(obj["key"].encode()).hexdigest()
            meta = json.loads((root / "events" / (key + ".json")).read_text())
            path = root / "events" / (key + ".jsonl")
            if digest(path) != meta["sha256"]:
                raise ValueError("event checksum mismatch")
            paths.append(path)
        if len(paths) > 256:
            raise ValueError("too many shards for bounded merge")
        prior = None
        for row in heapq.merge(*(rows(p) for p in paths), key=order):
            if last_day_row is not None and row["block_number"] < last_day_row["block_number"]:
                raise ValueError("nonmonotonic UTC partitions")
            if prior is not None and order(row)[:2] == order(prior)[:2]:
                if row != prior:
                    raise ValueError("conflicting cross-object duplicate")
                continue
            if prior is not None and row["block_number"] == prior["block_number"] and (
                    row["block_hash"] != prior["block_hash"] or row["transaction_index"] < prior["transaction_index"]):
                raise ValueError("inconsistent block or transaction ordering")
            prior = row
            last_day_row = row
            yield row


def process(command, root, plan, budget, workers=1):
    if plan.get("schema") != 1 or plan.get("source") != "sonarx-v1.1-arbitrum":
        raise ValueError("unsupported plan")
    days = plan["days"]
    if not days or days != sorted(set(days)) or len(days) > 190:
        raise ValueError("invalid UTC days")
    keys = set()
    for obj in plan["objects"]:
        match = re.fullmatch(r"v1\.1/sonarx/arbitrum/logs/date=(\d{4}-\d\d-\d\d)/[A-Za-z0-9_.-]+\.parquet", obj["key"])
        if not match or match[1] not in days or obj["key"] in keys or type(obj["size"]) is not int or obj["size"] <= 0:
            raise ValueError("invalid object plan")
        keys.add(obj["key"])
    if any(not any("/date=" + day + "/" in key for key in keys) for day in days):
        raise ValueError("selected objects omit a UTC day")
    if plan["missing_dates"]:
        raise ValueError("missing source dates")
    if command == "acquire":
        # Reserve enough disk for all missing source objects before dispatch.
        missing = 0
        for obj in plan["objects"]:
            key = hashlib.sha256(obj["key"].encode()).hexdigest()
            if not (root / "objects" / (key + ".parquet")).exists():
                missing += obj["size"]
        if missing > budget.transfer - budget.used:
            raise ValueError("planned source transfer exceeds remaining budget")
        budget.space(missing + (8 << 20))
        def acquire(obj):
            return download(root, obj, budget)
        with concurrent.futures.ThreadPoolExecutor(max_workers=workers) as pool:
            pending, objects = deque(), iter(plan["objects"])
            try:
                for _ in range(workers):
                    obj = next(objects, None)
                    if obj:
                        pending.append((obj, pool.submit(acquire, obj)))
                while pending:
                    obj, future = pending.popleft()
                    m = convert(root, obj, future.result(), plan, budget)
                    print(json.dumps({"object": obj["key"], "records": m["records"], "status": "checkpoint"}), file=sys.stderr)
                    obj = next(objects, None)
                    if obj:
                        pending.append((obj, pool.submit(acquire, obj)))
            finally:
                for _, future in pending:
                    future.cancel()
        total = sum(1 for _ in merged(root, plan))
        manifest = {"schema": 1, "status": "PROVISIONAL", "plan_sha256": hashlib.sha256(encoded(plan)).hexdigest(),
                    "records": total, "objects": [json.loads((root / "events" /
                    (hashlib.sha256(o["key"].encode()).hexdigest() + ".json")).read_text()) for o in plan["objects"]]}
        budget.space(len(encoded(manifest)) + 4096)
        atomic(root / "manifest.json", encoded(manifest))
    else:
        manifest = json.loads((root / "manifest.json").read_text())
        if manifest["plan_sha256"] != hashlib.sha256(encoded(plan)).hexdigest():
            raise ValueError("plan checksum mismatch")
        if len(manifest["objects"]) != len(plan["objects"]):
            raise ValueError("manifest object count mismatch")
        for obj, committed in zip(plan["objects"], manifest["objects"]):
            key = hashlib.sha256(obj["key"].encode()).hexdigest()
            source = root / "objects" / (key + ".parquet")
            source_meta = json.loads((root / "objects" / (key + ".json")).read_text())
            event_meta = json.loads((root / "events" / (key + ".json")).read_text())
            if (source_meta["object"] != obj or digest(source) != source_meta["sha256"] or
                    event_meta["source_sha256"] != source_meta["sha256"] or event_meta != committed):
                raise ValueError("source checksum mismatch")
        if command == "import" and sum(1 for _ in merged(root, plan)) != manifest["records"]:
            raise ValueError("record count mismatch")
        total = 0
        for row in merged(root, plan):
            total += 1
            if command == "import":
                sys.stdout.buffer.write(encoded(row))
        if total != manifest["records"]:
            raise ValueError("record count mismatch")
        if command == "validate":
            print(json.dumps({"status": "PROVISIONAL", "records": total}))


def main():
    p = argparse.ArgumentParser()
    p.add_argument("command", choices=["sources", "inventory", "plan", "acquire", "status", "validate", "import"])
    p.add_argument("--root", type=Path, required=True, help="external job directory")
    p.add_argument("--start", default="2026-12-19")
    p.add_argument("--end", default="2026-12-20", help="exclusive UTC date")
    p.add_argument("--transfer-mib", type=int, default=0)
    p.add_argument("--storage-mib", type=int, default=0)
    p.add_argument("--pool", action="append", default=[])
    p.add_argument("--topic", action="append", default=[], help="topic0 hex; default all")
    p.add_argument("--key", action="append", default=[], help="restrict to listed objects")
    p.add_argument("--workers", type=int, default=1, help="parallel object downloads, 1..4")
    args = p.parse_args()
    if args.transfer_mib < 0 or args.storage_mib <= 0 or not 1 <= args.workers <= 4:
        p.error("positive storage budget required")
    if args.root.resolve().is_relative_to(Path(__file__).resolve().parents[2]):
        p.error("dataset must be outside the repository")
    pools = [x.lower() for x in (args.pool or POOLS)]
    topics = [x.lower() for x in args.topic]
    if any(not re.fullmatch(r"0x[0-9a-f]{40}", x) for x in pools) or any(not HASH.fullmatch(x) for x in topics):
        p.error("invalid pool or topic")
    if args.command == "status":
        folder = args.root / "events"
        plan = json.loads((args.root / "plan.json").read_text())
        transfer = args.root / "transfer.json"
        print(json.dumps({"checkpoints": len(list(folder.glob("*.json"))), "objects": len(plan["objects"]),
                          "reserved_transfer_bytes": json.loads(transfer.read_text())["reserved_bytes"] if transfer.exists() else 0,
                          "complete": (args.root / "manifest.json").exists()}))
        return
    with locked(args.root):
        budget = Budget(args.root, args.transfer_mib << 20, args.storage_mib << 20)
        if args.command == "sources":
            print(json.dumps({"prefixes": sources(budget), "reserved_transfer_bytes": budget.used}))
            return
        if args.command == "inventory":
            plan = inventory(budget, dates(args.start, args.end))
            plan.update(pools=sorted(set(pools)), topics=sorted(set(topics)))
            plan["partition_complete"] = not args.key
            if args.key:
                selected = set(args.key)
                if not selected <= {o["key"] for o in plan["objects"]}:
                    raise ValueError("requested key missing")
                plan["objects"] = [o for o in plan["objects"] if o["key"] in selected]
                plan["source_bytes"] = sum(o["size"] for o in plan["objects"])
            target = args.root / "plan.json"
            if target.exists() and json.loads(target.read_text()) != plan:
                raise ValueError("immutable plan differs; use a new job directory")
            budget.space(len(encoded(plan)) + 4096)
            atomic(target, encoded(plan))
            print(json.dumps({"objects": len(plan["objects"]), "source_bytes": plan["source_bytes"],
                              "missing_dates": plan["missing_dates"]}))
            return
        plan = json.loads((args.root / "plan.json").read_text())
        if args.command == "plan":
            # Pilot ratio is meaningful only for its reference pool filters.
            comparable = set(plan["pools"]) == set(POOLS) and not plan["topics"]
            estimate = (plan["source_bytes"] * 696767 // 35509921) if comparable else None
            print(json.dumps({"plan": plan, "source_transfer_bytes": plan["source_bytes"],
                              "retained_source_bytes": plan["source_bytes"],
                              "pilot_ratio_event_bytes_estimate": estimate,
                              "estimated_storage_with_20pct_margin": (
                                  (plan["source_bytes"] + estimate) * 120 // 100
                                  if estimate is not None else None),
                              "note": "Estimate excludes metadata and is not a storage guarantee."}, indent=2))
        else:
            process(args.command, args.root, plan, budget, args.workers)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, urllib.error.URLError, KeyboardInterrupt) as exc:
        print("stopped:", type(exc).__name__, str(exc), file=sys.stderr)
        sys.exit(1)
