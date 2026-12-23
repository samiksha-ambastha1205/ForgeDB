# Benchmark results

## Phase 11

The [MVCC median table](phase11-medians.md) compares the original and
optimized point-read paths. [SQLite and maintenance medians](phase11-sqlite-summary.md)
summarize three runs per configuration. The [engineering report](../docs/phase11.md)
describes the design, validation, and limitations. Raw Phase 11 output is
stored alongside these tables.

## Controlled maintenance comparison

Same update trace, seed 7, 10 initial rows, five warmup operations and 80 measured operations. Small targets use a 4 KiB MemTable and 8/16 KiB level limits.

| ForgeDB configuration | Ops/s | p95 ms | Write amplification | File-read amplification | Compaction ms |
|---|---:|---:|---:|---:|---:|
| [Default](comparison-update-default-seed7-80.json) | 241.8 | 5.296 | 1.25 | 0.000 | 0.000 |
| [Small levels](comparison-update-small-seed7-80.json) | 58.3 | 37.676 | 4.22 | 0.106 | 167.013 |

These single runs demonstrate sensitivity to maintenance targets. Repeat with realistic datasets before choosing settings.

## SQLite smoke comparisons

Windows smoke measurements, seed 7, 10 initial rows. Each run uses identical SQL on ForgeDB and SQLite. These small single runs demonstrate the harness and do not establish comparative performance.

| Workload | Statements | ForgeDB ops/s | SQLite ops/s | ForgeDB p95 ms | SQLite p95 ms |
|---|---:|---:|---:|---:|---:|
| [compaction](comparison-compaction-seed7-80.json) | 80 | 66.9 | 360.3 | 33.837 | 2.962 |
| [compaction](comparison-compaction-seed7.json) | 12 | 131.8 | 354.4 | 24.039 | 3.053 |
| [delete](comparison-delete-seed7.json) | 12 | 330.1 | 303.2 | 3.929 | 4.071 |
| [index](comparison-index-seed7.json) | 12 | 3747.5 | 46475.6 | 1.012 | 0.032 |
| [insert](comparison-insert-seed7.json) | 12 | 324.2 | 286.7 | 4.215 | 4.715 |
| [mixed](comparison-mixed-seed7.json) | 12 | 495.2 | 569.6 | 3.791 | 3.670 |
| [point](comparison-point-seed7.json) | 12 | 5891.6 | 28388.9 | 0.750 | 0.083 |
| [scan](comparison-scan-seed7.json) | 12 | 4138.2 | 40472.2 | 1.873 | 0.025 |
| [transaction](comparison-transaction-seed7.json) | 36 | 776.3 | 896.5 | 3.487 | 3.587 |
| [update](comparison-update-seed7.json) | 12 | 265.0 | 372.3 | 6.537 | 2.990 |

Host: Windows-10-10.0.26300-SP0, Intel64 Family 6 Model 154 Stepping 3, GenuineIntel, 12 logical CPUs. Go go1.27.5, SQLite 3.35.5.

The 12-operation runs use two warmup operations. The 80-operation runs use five warmup operations. Transaction operations count BEGIN, UPDATE and COMMIT as separate statements.

Both engines use a synced WAL per commit. SQLite uses WAL and synchronous FULL. The runner times individual SQL statements and consumes query results. Engine APIs, language overhead, checkpoint behavior and storage formats differ. Size is measured after close. Space amplification uses 16 logical payload bytes per live row. ForgeDB write amplification uses storage-counter deltas and excludes filesystem metadata. File-read amplification divides bytes returned by file reads by logical storage bytes returned by lookups and iterators. It includes metadata and OS cache hits. SQLite physical I/O counters and device-level I/O are unavailable. Reopen time includes each engine's own initialization. Raw JSON records p50, p99, size, reopen time and available compaction counters.

Reproduce with `go build -o forgedb-bench.exe ./cmd/forgedb-bench`, then `python bench/compare_sqlite.py --forge-exe ./forgedb-bench.exe --rows 10 --operations 12 --warmup 2 --seed 7 --workload mixed --output results/my-mixed-run.json`. Use a new output filename to preserve existing results.
