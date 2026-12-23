# ForgeDB — Automatic Group Commit

## Goal

Add an optional background coordinator that groups concurrent `Put` and `Delete` calls into shared WAL durability operations. This reduces the number of WAL `Sync()` calls when multiple callers write at around the same time.

## API

```go
manager, err := storage.OpenManagerWithOptions(fs, "db", storage.GroupCommitOptions{
    MaxBatchSize: 32,
    MaxDelay:     2 * time.Millisecond,
})
```

- `MaxBatchSize` is the maximum number of individual `Put`/`Delete` requests in one WAL group.
- `MaxDelay` is the maximum collection window after the first request arrives, unless the batch fills first.
- Both values must be greater than zero.
- The queue is bounded (four times `MaxBatchSize`); producers naturally wait when it is full.
- Each `Put` or `Delete` waits for its group to be written, synced, and applied to the Memtable before returning.
- `Close` stops accepting new automatic requests, drains already accepted requests, waits for the worker, and then closes the WAL.

The existing `OpenManager` remains unchanged and does not start a background worker. Explicit `WriteBatch` also remains available and performs its own one-sync batch directly.

## Write path

```text
Concurrent Put/Delete callers
          |
          v
   Bounded request queue
          |
          v
 Background group-commit worker
          |
          +---- collect until MaxBatchSize or MaxDelay
          |
          v
    Encode WAL records
          |
          v
    Append all records
          |
          v
       One Sync()
          |
          v
   Apply to active Memtable
          |
          v
 Return result to every caller
```

The ordering guarantee is the order in which requests are collected and written by the worker. Concurrent callers do not have a predetermined ordering relative to one another.

## Failure behavior

- If WAL append or Sync fails, the worker returns the error to every caller in that group.
- `WriteBatch` latches the WAL error in the Manager.
- None of the failed group's operations are applied to the Memtable.
- Subsequent writes fail because the Manager's WAL is in a failed state.
- A failed Sync does not establish whether bytes reached stable storage; recovery behavior after a real device failure must be tested on the target filesystem/device.

## Shutdown behavior

`Close` prevents new requests from being accepted by the coordinator, drains queued requests, waits for the worker to finish the final group, and only then closes the WAL writer. Calls racing with shutdown either enter the queue before shutdown and are drained, or receive `ErrGroupCommitClosed`.

## Tests

- Concurrent writes share WAL Sync calls.
- Maximum batch size caps each group.
- Delete operations preserve tombstone semantics.
- Shutdown drains accepted writes.
- Invalid options are rejected.
- Injected WAL Sync failure returns errors and does not expose failed writes in the Memtable.
- Existing tests continue to cover explicit `WriteBatch`, WAL recovery, manifest/flush, SSTables, iterators, Bloom filters, and cache.

## Limitations / next work

- Automatic group commit is opt-in through `OpenManagerWithOptions`.
- It groups individual `Put`/`Delete` calls; `WriteBatch` remains a direct caller-managed batch.
- Batch size is measured in request count, not encoded bytes.
- No adaptive tuning, byte limit, metrics for queue wait/group size, or throughput benchmark against physical disk is included yet.
- No multi-process database lock is implemented.
- A failed Sync is treated as a fatal WAL state; recovery and repair policy for ambiguous partial durability remains future work.
