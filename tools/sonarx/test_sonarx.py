import datetime as dt
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import duckdb
import sonarx as s


class SonarTests(unittest.TestCase):
    def test_pagination_and_missing_dates(self):
        prefix = s.PREFIX + "logs/date=2026-12-19/"
        def page(key, truncated, token=""):
            return (f'<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/">'
                    f'<Contents><Key>{key}</Key><Size>12</Size><ETag>x</ETag></Contents>'
                    f'<IsTruncated>{truncated}</IsTruncated><NextContinuationToken>{token}</NextContinuationToken>'
                    '</ListBucketResult>').encode()
        class Fake:
            def __init__(self):
                self.n = 0
            def fetch(self, url, limit):
                self.n += 1
                if self.n == 1:
                    return page(prefix + "a.parquet", "true", "next")
                if self.n == 2:
                    self_test.assertIn("continuation-token=next", url)
                    return page(prefix + "b.parquet", "false")
                return b'<ListBucketResult xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><IsTruncated>false</IsTruncated></ListBucketResult>'
        self_test = self
        plan = s.inventory(Fake(), s.dates("2026-12-19", "2026-12-21"))
        self.assertEqual(len(plan["objects"]), 2)
        self.assertEqual(plan["missing_dates"], ["2026-12-20"])
        self.assertEqual(plan["source_bytes"], 24)

    def test_normalization(self):
        h, a = "0x" + "ab"*32, s.POOLS[0]
        t = 1797638400
        raw = (123, t, h, h, 9, 3, a, "0x00ff", h, h, None, None, None)
        row = s.normalize(raw, "2026-12-19", {})
        self.assertEqual((row["data"], row["topics"], row["event"]), ("0x00ff", [h], "unknown"))
        with self.assertRaises(ValueError):
            s.normalize(raw, "2026-12-20", {})
        with self.assertRaises(ValueError):
            s.normalize((*raw[:-1], h), "2026-12-19", {})
        with self.assertRaises(ValueError):
            s.integer(1.5, "index")

    def test_budget_and_interruption(self):
        class Response(io.BytesIO):
            headers = {"Content-Length": "8"}
        class Opener:
            def open(self, *args, **kwargs):
                return Response(b"123")
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            b = s.Budget(root, 10, 100000)
            b.opener = Opener()
            with self.assertRaises(ValueError):
                b.fetch("https://example.invalid", 10, root / "part")
            self.assertEqual(s.Budget(root, 10, 100000).used, 8)
            with self.assertRaises(ValueError):
                b.fetch("https://example.invalid", 10)
            with self.assertRaises(ValueError):
                b.space(100001)

    def test_conversion_resume_and_corruption(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            source = root / "fixture.parquet"
            h = "0x" + "ab"*32
            c = duckdb.connect()
            c.execute("""create table fixture as select
                123::decimal(38,0) BLOCK_NUMBER, 1797638400::decimal(38,0) TIMESTAMP,
                ?::varchar BLOCK_HASH, ?::varchar TRANSACTION_HASH,
                2::decimal(38,0) TRANSACTION_INDEX, 3::decimal(38,0) LOG_INDEX,
                ?::varchar ADDRESS, '0x00ff'::varchar DATA, ?::varchar TOPICS,
                ?::varchar TOPIC1, null::varchar TOPIC2, null::varchar TOPIC3, null::varchar TOPIC4
                """, [h, h, s.POOLS[0], h, h])
            c.execute("copy fixture to ? (format parquet)", [str(source)])
            c.close()
            obj = {"key": s.PREFIX + "logs/date=2026-12-19/a.parquet", "size": source.stat().st_size}
            plan = {"pools": [s.POOLS[0]], "topics": [], "days": ["2026-12-19"], "objects": [obj]}
            b = s.Budget(root, 0, 20 << 20)
            meta = s.convert(root, obj, source, plan, b)
            self.assertEqual(meta["records"], 1)
            self.assertEqual(s.convert(root, obj, source, plan, b), meta)
            self.assertEqual(len(list(s.merged(root, plan))), 1)
            path = next((root / "events").glob("*.jsonl"))
            path.write_bytes(b"corrupt")
            with self.assertRaises(ValueError):
                list(s.merged(root, plan))

    def test_conflicting_duplicates(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            (root / "events").mkdir()
            import hashlib
            objects = []
            for name, value in [("a", "0x01"), ("b", "0x02")]:
                key = s.PREFIX + "logs/date=2026-12-19/" + name + ".parquet"
                stem = hashlib.sha256(key.encode()).hexdigest()
                path = root / "events" / (stem + ".jsonl")
                path.write_bytes(s.encoded({"block_number": 1, "log_index": 1, "transaction_index": 0, "data": value}))
                (root / "events" / (stem + ".json")).write_bytes(s.encoded({"sha256": s.digest(path)}))
                objects.append({"key": key})
            with self.assertRaises(ValueError):
                list(s.merged(root, {"days": ["2026-12-19"], "objects": objects}))


if __name__ == "__main__":
    unittest.main()
