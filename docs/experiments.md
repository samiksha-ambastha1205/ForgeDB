# Benchmark methodology

Build `go build -o forgedb-bench.exe ./cmd/forgedb-bench`. Python 3 with
the standard sqlite3 module is required for comparisons. For example

```powershell
python bench/compare_sqlite.py --forge-exe ./forgedb-bench.exe --rows 10 --operations 12 --warmup 2 --seed 7 --workload mixed --output results/my-mixed-run.json
```

Workloads include point, scan, insert, update, delete, mixed, index,
transaction and compaction. The last uses smaller ForgeDB maintenance
targets. Add `--small-levels` to any workload to compare those targets
against the defaults using the same seed and SQL trace. Save each run to a
different filename. Repeat at least five times with larger datasets before
drawing performance conclusions.

The runner generates one SQL trace, including setup and warmup. Both engines
execute the same statements, consuming query results. SQLite uses WAL,
synchronous FULL and disabled automatic checkpoints during the run. ForgeDB
syncs its WAL on commit. Timings include API and language overhead. Transaction
workloads count each SQL statement separately. Engine checkpoint behavior
differs, so results require care when interpreting write costs.

JSON records throughput, p50/p95/p99, size after close, reopen time,
platform, processor, versions and configuration. ForgeDB write amplification
uses WAL, flush and compaction byte deltas divided by storage logical bytes.
It excludes filesystem metadata. Read amplification divides bytes returned
by file reads by logical storage bytes returned by lookups and iterators.
File reads include metadata, compaction and operating-system cache hits.
Space amplification uses 16 logical bytes per live row. SQLite physical write,
read and compaction counters are unavailable and recorded as null. Compaction
duration and bytes are reported for ForgeDB. See [results](../results/RESULTS.md)
for the recorded smoke runs.

Phase 11 adds repeated in-memory MVCC lookup and concurrent transaction
measurements, an opt-in sustained SQL maintenance test, and a controlled
MemTable target experiment. See [Phase 11](phase11.md) for commands and
[comparison medians](../results/phase11-sqlite-summary.md) for the repeated
SQLite and maintenance runs.
