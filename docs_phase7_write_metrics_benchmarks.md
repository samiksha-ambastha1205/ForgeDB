# ForgeDB — Write-Path Metrics and Disk Benchmarks

## Goal

Make the write path measurable and provide a benchmark that uses the operating-system filesystem rather than MemFS. This makes it possible to compare individual durable writes with automatic group commit on the target machine.

## Runtime metrics

`Manager.MetricsSnapshot()` returns a concurrency-safe snapshot containing:

- `WriteBatches`: successfully applied calls to `WriteBatch`.
- `WriteOperations`: successfully applied individual PUT/DELETE operations.
- `UserBytesWritten`: key plus value bytes supplied by callers. DELETE contributes key bytes only.
- `WALBytesWritten`: exact encoded WAL bytes for successfully appended and synced batches.
- `WALSyncs`: successful WAL syncs performed by `WriteBatch`.
- `GroupCommitBatches`: groups processed by the automatic group-commit worker, including groups that returned an error.
- `GroupCommitOperations`: requests included in those processed groups.
- `GroupCommitTotalNanos`: cumulative time spent processing those groups in `WriteBatch`.
- `GroupCommitMaxBatchSize`: largest processed group.

Counters are cumulative for the lifetime of the Manager. They are in-memory runtime metrics and are not persisted across restart. A successful durable `WriteBatch` increments `WALSyncs` once. The automatic worker calls `WriteBatch` once per collected group, so successful group-commit batches should have a one-to-one relationship with WAL syncs.

## Disk benchmarks

Two benchmarks use `vfs.OSFS` and `b.TempDir()`:

- `BenchmarkPersistentOSIndividualWrites`: concurrent callers each perform a separate durable `Put` and WAL sync.
- `BenchmarkPersistentOSAutomaticGroupCommit`: concurrent callers use the background worker, configured for up to 32 requests or a 1 ms collection window.

Run on the machine and filesystem you want to characterize:

```powershell
go test ./internal/storage -run "^$" -bench "BenchmarkPersistentOS(IndividualWrites|AutomaticGroupCommit)" -benchtime=500ms -benchmem
```

The automatic benchmark also reports `ops/group`, the observed average number of write operations per group. Benchmark numbers vary with CPU, filesystem, storage device, power settings, Go version, and concurrent workload. Run multiple counts for more reliable comparisons and avoid treating a short benchmark as a universal performance claim.

## Test coverage

- Exact WAL byte count returned by `AppendBatchWithStats`.
- Durable write-batch counters and byte accounting.
- Automatic group-commit group count, operation count, max group size, and sync count.
- Existing race, recovery, WAL failure, queue-drain, SSTable, manifest, and compaction tests.

## Interpretation

The benchmark compares actual file Sync behavior, unlike earlier MemFS benchmarks where Sync is a no-op. Automatic group commit is expected to help when concurrent writes arrive close enough together to share a WAL sync. A single caller or low-concurrency workload may see little benefit or added collection delay. Measure throughput and latency together before choosing `MaxBatchSize` and `MaxDelay` for an application.

## Limitations

- Metrics are process-local and reset on reopen.
- No latency histogram or percentile tracking is included.
- The benchmark uses concurrent writes with fixed-size keys and values; it is not a broad YCSB-style workload.
- No comparison with SQLite or another production database is claimed.
