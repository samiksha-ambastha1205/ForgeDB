# ForgeDB Phase 4 — WAL-integrated writes and recovery

## Durable write path

For managers opened with `storage.OpenManager`, `Put` and `Delete` now execute under the manager's exclusive lock:

1. Encode and append the operation to the active WAL.
2. Call `Sync` on the WAL.
3. Apply the operation to the active Memtable.
4. Return success to the caller.

A write is therefore acknowledged only after the WAL sync succeeds. The exclusive manager lock preserves the same operation order in the WAL and Memtable, including concurrent writers.

`NewManager` remains an in-memory/testing constructor and does not promise WAL durability. Persistent callers must use `OpenManager` and check the returned error from `Put`, `Delete`, and `Rotate`.

## WAL generations and flush

Each Memtable generation is associated with one or more WAL files. `Rotate` closes the current WAL and starts a new generation. On a successful flush, the SSTable is written and synced, then installed in the manifest; only after that commit are the generation's WAL files removed.

If a crash occurs after manifest installation but before WAL cleanup, recovery may replay the same operations again. This is safe because replay is ordered and the WAL represents the same or older versions already present in the SSTable.

## Recovery

`OpenManager` loads the manifest and SSTables, then replays all surviving WAL files in numeric generation order into the active Memtable. It always creates a fresh WAL generation instead of appending to a recovered file. This matters because `wal.ReadBatches` intentionally ignores an incomplete final WAL unit (a legacy record or an atomic batch frame): appending after such a tail would make subsequent records unreachable during replay.

A failed append or sync latches the manager into a failed-WAL state. Further writes and rotations fail until the database is closed and reopened, avoiding uncertain write ordering after an I/O failure.

## Added tests

- Recover unflushed PUT records after reopening.
- Recover latest value after repeated updates.
- Recover DELETE tombstones.
- Continue writing after reopening.
- Remove the corresponding WAL generation after manifest-committed flush.
- Recover after an incomplete final WAL record and continue writing into a fresh WAL.

## Current limitations

- One `Sync` per write: safe but expensive. Group commit is not implemented.
- WAL generations are not yet listed in the manifest; startup discovers them by directory scan.
- WAL replay currently reads each WAL file fully into memory.
- A crash can leave orphan WAL/SSTable files; recovery tolerates WAL orphans, but a general orphan cleanup policy is still needed.
- Directory metadata sync is best effort because the current Windows VFS reports directory sync as unsupported.
- This is a single-process storage manager; multi-process database locking is not implemented.
