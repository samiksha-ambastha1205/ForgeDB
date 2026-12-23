# Phase 9 — Atomic WAL Batch Recovery

## Goal

Make a `WriteBatch` an indivisible recovery unit. After a crash, ForgeDB must replay every operation in a complete batch frame or replay none of that frame. A partially appended batch must never expose a prefix of its operations during recovery.

This phase strengthens WAL batch framing and recovery. It does not yet claim full database-wide power-loss guarantees for SSTable installation, manifest replacement, directory metadata, or multi-process access; those remain separate crash-consistency work.

## Previous behavior and failure mode

Before this phase, `Writer.AppendBatchWithStats` encoded each operation as an independent legacy WAL record, wrote those records sequentially, and called `Sync` once at the end.

That reduced Sync calls, but did not make the batch atomic. If a process stopped after writing two complete records from a five-operation batch, recovery could replay those two records even though the caller's batch never completed.

## New WAL batch frame

`EncodeBatch` creates one frame around all operations:

```text
+----------------------+-------------------------------+
| Field                | Size                          |
+----------------------+-------------------------------+
| Reserved sentinel    | 4 bytes (zero)                |
| Magic                | 4 bytes (FDBT)                |
| Format version       | 1 byte                        |
| Payload length       | 4 bytes, big-endian           |
| Operation count      | 4 bytes, big-endian           |
| Payload              | N bytes                       |
| CRC32C               | 4 bytes, big-endian           |
+----------------------+-------------------------------+
```

The payload contains the existing encoded WAL records concatenated together. The outer CRC32C covers the magic, version, lengths, count, and complete payload. The frame currently supports version 1 and a maximum payload of 64 MiB.

The four-byte zero sentinel is reserved to distinguish a batch frame from legacy records. Valid legacy records have a non-zero length prefix (at least seven bytes after the prefix), so old WAL data remains unambiguous and readable.

## Write path

`Writer.AppendBatchWithStats` now:

1. Encodes and validates every operation before touching the file.
2. Builds one complete batch frame in memory.
3. Acquires the writer lock.
4. Writes the frame using `writeFull`.
5. Performs exactly one `Sync`.
6. Returns the exact frame byte count after successful Sync.

If the append fails partway through, the writer latches the error and refuses later writes. The incomplete outer frame is ignored during recovery. The manager applies no operations to the active Memtable unless the complete frame write and Sync both return successfully.

## Recovery path and legacy compatibility

`ReadBatches` returns complete recovery units:

- A legacy record becomes a one-operation batch.
- A new batch frame becomes one multi-operation batch.
- An incomplete final legacy record is ignored.
- An incomplete final batch frame is ignored in its entirety.
- A complete frame with a bad checksum, invalid header, unsupported version, invalid operation count, or malformed nested record returns a corruption error.

`ReadAll` remains available as a flattened compatibility API. Memtable recovery now uses `ReadBatches`, validates a whole unit before applying it, and then applies operations in their original order.

## Sync error semantics

A `Sync` error has an uncertain persistence outcome. The complete frame may already have reached storage even though the call returned an error. ForgeDB therefore does not apply that batch in the current process, but after restart the complete frame may be present and replayed.

The guarantee is atomicity, not “an errored call can never appear after restart”: recovery sees either the entire valid frame or none of it, never a prefix of its operations.

## Tests added or updated

- Encode/decode round-trip for multi-operation batch frames.
- Incomplete frame detection.
- CRC corruption rejection.
- Invalid operation-count rejection.
- Legacy-record plus new-frame compatibility in one WAL.
- Truncation at every byte position: no incomplete frame is replayed.
- Recovery applies a complete batch in order.
- Recovery does not apply any operation from an incomplete batch, even when an inner record is complete.
- Sync-error uncertainty: a complete frame may be recovered, but all operations are recovered together.
- Existing partial-append reliability test now exercises the outer batch frame.

## Validation performed in the development environment

- `go test ./...` — passed.
- `go test -race ./...` — passed.
- `go vet ./...` — passed.

The development environment has Go 1.23.2, while the project declares Go 1.27.5. For local checks only, `go.mod` was temporarily changed to `go 1.23` and restored to `go 1.27.5` before packaging. Run the validation commands on the Windows development machine before treating this phase as confirmed there.

## Remaining crash-consistency work

This phase does not complete the full crash-consistency milestone. The next work should inject failures around:

- SSTable file creation, write, and Sync.
- Manifest file creation and Sync.
- CURRENT temporary-file write and replacement.
- The manifest-commit / WAL-cleanup boundary.
- Compaction manifest installation and obsolete SSTable deletion.

The Windows VFS currently reports directory Sync as unsupported, and `manifest.Save` treats directory Sync as best effort. Any durability claims must explicitly account for that limitation.
