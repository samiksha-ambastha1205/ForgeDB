# ForgeDB Phase 5 — Batch writes and group commit

## What changed

`wal.Writer.AppendBatch(records)` encodes a group of WAL records, writes them in order, and performs one `Sync` after all records have been appended. A failed append or sync is latched as the writer's error state; the caller must not apply the batch to the Memtable.

`storage.Manager.WriteBatch(operations)` is the durable write API. For a persistent manager opened with `OpenManager`, it:

1. Acquires the manager's exclusive lock so batches cannot interleave.
2. Converts the operations into ordered WAL records.
3. Appends every record and syncs the WAL once.
4. Applies the operations to the active Memtable in the same order.
5. Returns success only after the WAL sync and Memtable application.

`Put` and `Delete` are now convenience wrappers around a one-operation `WriteBatch`. They retain the same durability guarantee but still perform one sync per call. Callers that can collect several mutations should submit them together through `WriteBatch` to amortize sync cost.

## Group commit semantics and current boundary

This implementation provides caller-batched group commit: one explicit batch shares one WAL sync. It does **not** yet run a background queue that automatically coalesces independent concurrent `Put` calls. That can be added later with a bounded queue, flush policy, waiter coordination, shutdown protocol, and failure fan-out. The explicit batch API is the simpler first step and gives callers deterministic batching behavior.

The batch is ordered and becomes visible in the Memtable only after the shared WAL sync succeeds. If append or sync fails, the manager enters its failed-WAL state and none of the batch's operations are applied to the Memtable. A partially written tail may remain in the WAL; recovery's existing incomplete-tail handling and fresh-WAL-on-reopen behavior remain important.

## API

```go
err := manager.WriteBatch([]storage.BatchOperation{
    {Key: "account:1", Value: []byte("100")},
    {Key: "account:2", Value: []byte("250")},
    {Key: "account:3", Delete: true},
})
```

When `Delete` is true, `Value` is ignored. An empty batch is a no-op and performs no sync.

## Tests and benchmarks

Tests verify one WAL sync per multi-operation batch, operation ordering for repeated keys, tombstone behavior, recovery after reopening, and empty-batch behavior. Benchmarks compare individual persistent writes with batches of 100 operations.

The benchmark uses the in-memory VFS, so it measures batching and encoding/locking overhead, not physical NVMe fsync latency. Run on the target machine with:

```powershell
go test ./internal/storage -run "^$" -bench "BenchmarkPersistentManager(IndividualWrites|WriteBatch100)" -benchmem
```

## Remaining work

- Automatic background group commit for independent concurrent writes.
- Configurable maximum batch size and maximum batching delay.
- WAL segment size limits and rotation policy.
- Explicit fault-injection tests for append and sync failures.
- WAL directory durability and cross-process database locking.
