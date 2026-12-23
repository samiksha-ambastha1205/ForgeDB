# Phase 10 — Crash boundaries

## Objective

Keep recovery correct when file installation or cleanup fails. This milestone
tests selected boundaries using a fault wrapper around MemFS. It does not model
power loss, torn directory entries or every possible I/O operation.

## Recovery boundary

The manifest now records the highest WAL generation covered by installed
tables. Flushes occur oldest first, so every generation through that number
has been incorporated. Recovery skips those generations even if deletion
failed. The next WAL ID advances past both the boundary and files on disk.
This prevents an old retained WAL from overriding a newer table or
resurrecting a deleted key.

Manifest format version 2 adds the optional boundary. The reader accepts
version 1 and treats its boundary as unknown. Existing version 1 databases
cannot retrospectively distinguish obsolete WALs from unflushed WALs.
Downgrading to an older binary is unsupported after writing version 2.
Keep a backup before opening an existing database with the new version.

## Failure handling

The SSTable is synced before the manifest is written. If saving the manifest
fails, its outcome may be uncertain. The manager refuses further flushes and
compactions until reopened. Recovery chooses the newest valid manifest and
uses its replay boundary. WALs are retained on a failed installation.
CURRENT remains a best-effort hint.

The boundary tests cover SSTable Sync failure, manifest Sync failure after
the underlying Sync, CURRENT rename failure, WAL removal failure, obsolete
SSTable removal failure and WAL generation allocation. They exercise
process-style reopening with retained in-memory file contents.

## Limits

Windows directory Sync is unsupported by the current OSFS. These tests do
not establish OS-crash or power-loss guarantees. A fault VFS with separate
durable file and directory state, systematic crash sweeps, remain necessary. Readers now pin SSTable files until their iterators close. Multi-process access is unsupported.

## Windows validation

Run from the project root in PowerShell:

```powershell
go test ./internal/storage -run "^TestCrashBoundary" -count=25
go test ./internal/manifest -run "^TestManifestReplayBoundaryCompatibility$" -count=1
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

The Windows user validation gate remains open until the author supplies
terminal output.
