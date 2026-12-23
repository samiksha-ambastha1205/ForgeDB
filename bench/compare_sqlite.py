"""Compare ForgeDB and SQLite on identical seeded SQL traces."""
import argparse
import json
import os
import platform
import random
import sqlite3
import subprocess
import tempfile
import time
from pathlib import Path


def trace(rows, n, warmup, seed, workload, small_levels=False):
    rng = random.Random(seed)
    setup = ["CREATE TABLE bench (id INT64 PRIMARY KEY, value INT64)"]
    setup += [f"INSERT INTO bench VALUES ({i},{i})" for i in range(rows)]
    setup += ["CREATE INDEX by_value ON bench (value)"]
    live = {i: i for i in range(rows)}
    next_id = rows

    def operation():
        nonlocal next_id
        key = rng.choice(list(live)) if live else None
        kind = workload
        if kind == "mixed":
            kind = rng.choice(["point", "scan", "update", "insert", "delete"])
        if kind == "insert" or key is None:
            value = rng.randrange(1 << 30)
            sql = f"INSERT INTO bench VALUES ({next_id},{value})"
            live[next_id] = value
            next_id += 1
            return [sql]
        if kind == "point":
            return [f"SELECT * FROM bench WHERE id = {key}"]
        if kind == "scan":
            return ["SELECT * FROM bench"]
        if kind == "index":
            return [f"SELECT * FROM bench WHERE value = {live[key]}"]
        if kind == "delete":
            del live[key]
            return [f"DELETE FROM bench WHERE id = {key}"]
        value = rng.randrange(1 << 30)
        live[key] = value
        update = f"UPDATE bench SET value = {value} WHERE id = {key}"
        return ["BEGIN", update, "COMMIT"] if kind == "transaction" else [update]

    warm = [sql for _ in range(warmup) for sql in operation()]
    ops = [sql for _ in range(n) for sql in operation()]
    return {"Setup": setup, "Warmup": warm, "Operations": ops, "LiveRows": len(live),
            "SmallLevels": workload == "compaction" or small_levels}


def sqlite_run(data, directory):
    path = Path(directory) / "bench.sqlite"
    db = sqlite3.connect(path, isolation_level=None)
    mode = db.execute("PRAGMA journal_mode=WAL").fetchone()[0]
    if mode.lower() != "wal":
        raise RuntimeError("SQLite WAL mode unavailable")
    db.execute("PRAGMA synchronous=FULL")
    db.execute("PRAGMA wal_autocheckpoint=0")

    def execute(sql):
        cursor = db.execute(sql)
        if cursor.description:
            cursor.fetchall()

    for sql in data["Setup"] + data["Warmup"]:
        execute(sql)
    samples = []
    start = time.perf_counter_ns()
    for sql in data["Operations"]:
        tick = time.perf_counter_ns()
        execute(sql)
        samples.append(time.perf_counter_ns() - tick)
    elapsed = time.perf_counter_ns() - start
    db.close()
    size = sum(p.stat().st_size for p in Path(directory).iterdir() if p.is_file())
    start = time.perf_counter_ns()
    db = sqlite3.connect(path)
    db.execute("SELECT * FROM bench LIMIT 1").fetchall()
    recovery = time.perf_counter_ns() - start
    db.close()
    samples.sort()

    def percentile(p):
        return samples[(len(samples) * p + 99) // 100 - 1]

    return {"engine": "SQLite", "sqlite": sqlite3.sqlite_version,
            "durability": "WAL synchronous=FULL", "elapsed_ns": elapsed,
            "ops_per_second": len(samples) * 1e9 / elapsed,
            "p50_ns": percentile(50), "p95_ns": percentile(95),
            "p99_ns": percentile(99), "database_bytes": size, "reopen_ns": recovery,
            "write_amplification": None, "read_amplification": None,
            "compaction_nanos": None}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--forge-exe", required=True)
    parser.add_argument("--rows", type=int, default=100)
    parser.add_argument("--operations", type=int, default=100)
    parser.add_argument("--warmup", type=int, default=10)
    parser.add_argument("--seed", type=int, default=1)
    parser.add_argument("--workload", choices=["point", "scan", "insert", "update",
                        "delete", "mixed", "index", "transaction", "compaction"],
                        default="mixed")
    parser.add_argument("--output", required=True)
    parser.add_argument("--small-levels", action="store_true",
                        help="compare smaller ForgeDB maintenance targets")
    args = parser.parse_args()
    if args.rows < 1 or args.operations < 1 or args.warmup < 0:
        parser.error("rows and operations must be positive and warmup nonnegative")
    data = trace(args.rows, args.operations, args.warmup, args.seed, args.workload, args.small_levels)
    with tempfile.TemporaryDirectory(prefix="forgedb-comparison-") as temp:
        root = Path(temp)
        trace_path = root / "trace.json"
        trace_path.write_text(json.dumps(data), encoding="utf-8")
        sqlite_dir = root / "sqlite"
        sqlite_dir.mkdir()
        forge = json.loads(subprocess.check_output(
            [os.path.abspath(args.forge_exe), "-trace", str(trace_path)], text=True))
        sqlite = sqlite_run(data, sqlite_dir)
    before, after = forge.pop("storage_before"), forge["storage_cumulative"]
    delta = lambda field: after[field] - before[field]
    logical = delta("UserBytesWritten")
    forge["write_amplification"] = (
        (delta("WALBytesWritten") + delta("FlushBytesWritten") +
         delta("CompactionBytesWritten")) / logical if logical else None)
    logical_read = delta("LogicalBytesRead")
    forge["read_amplification"] = delta("FileBytesRead") / logical_read if logical_read else None
    forge["compaction_nanos"] = delta("CompactionNanos")
    forge["compaction_bytes_read"] = delta("CompactionBytesRead")
    forge["compaction_bytes_written"] = delta("CompactionBytesWritten")
    for engine in (forge, sqlite):
        engine["space_amplification"] = (
            engine["database_bytes"] / (data["LiveRows"] * 16) if data["LiveRows"] else None)
    result = {"configuration": vars(args), "platform": platform.platform(),
              "processor": platform.processor(), "logical_cpus": os.cpu_count(),
              "measured_statements": len(data["Operations"]),
              "method": "Identical SQL; each statement timed, results consumed. "
                        "ForgeDB uses WAL sync per commit, SQLite WAL FULL. "
                        "Size measured after close; reopen includes engine-specific recovery. "
                        "ForgeDB write amplification uses storage counter deltas; "
                        "read amplification uses file bytes returned per logical storage "
                        "byte returned, including OS cache hits. Space uses 16 bytes "
                        "per live row as logical payload. SQLite write and compaction "
                        "I/O counters are unavailable. Transactions count SQL statements.",
              "forgedb": forge, "sqlite": sqlite}
    Path(args.output).write_text(json.dumps(result, indent=2) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
