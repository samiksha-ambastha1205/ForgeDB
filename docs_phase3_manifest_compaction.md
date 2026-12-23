# ForgeDB Phase 3 — Manifest, Persistent Inventory, and Compaction

## Implemented

- `internal/manifest`: checksummed immutable manifest snapshots and a `CURRENT` pointer.
- `storage.OpenManager`: restores the installed SSTable inventory and rebuilds in-memory Bloom filters.
- Persistent flush installation: an SSTable is written and synced before its manifest entry is committed; the frozen Memtable is released only after that commit.
- File ID recovery: `NextFileID` is persisted and existing SSTable filenames are scanned to avoid reusing IDs left by interrupted writes.
- Level metadata: flushed tables enter L0; the first full-disk compaction produces an L1 table.
- `Manager.Compact`: merges all installed disk tables, keeps the newest value per key, removes deleted keys after all disk versions have participated, commits the replacement manifest, then removes old files.

## Manifest layout

`CURRENT` contains the active immutable manifest filename.

Each `MANIFEST-NNNNNN` contains:
- magic `FGMF`
- format version `1`
- JSON-encoded `manifest.State`
- CRC32C checksum

The manifest is the commit record. `CURRENT` is a convenience pointer. Recovery scans immutable manifests and selects the highest valid version if the pointer is missing, stale, or interrupted.

## Flush ordering

1. Freeze Memtable (already handled by `Rotate`).
2. Write SSTable and call file Sync.
3. Write and Sync a new immutable manifest containing the SSTable.
4. Update `CURRENT` best-effort.
5. Remove the frozen Memtable from the in-memory queue.

An orphan SSTable created before a manifest commit is ignored during recovery. Its filename still contributes to the next file ID, preventing accidental reuse.

## Compaction ordering

1. Read all currently installed SSTables, oldest to newest.
2. Resolve duplicate keys in memory; later tables overwrite earlier entries.
3. Omit tombstones only because every installed disk SSTable participates in this full compaction.
4. Write and Sync the replacement SSTable.
5. Commit a manifest containing only the replacement at L1.
6. Remove old SSTables.

If the process stops before step 5, the old manifest remains authoritative and the replacement is an orphan. If it stops after step 5, the new table is authoritative and old files are harmless orphans.

## Important limitations

This is a first persistent metadata/compaction milestone, not a production database yet.

- `Put` and `Delete` are not yet wired to WAL append+Sync. Therefore active Memtable writes are not crash-durable.
- Frozen Memtables are not reconstructed after restart; recovery restores only manifest-installed SSTables.
- Compaction is a full-disk merge, not size/score-triggered leveled compaction. It loads the current disk keyspace into a Go map, so memory use grows with the database.
- There is one L1 output table; L0/L1 overlap and multi-level compaction policies are not implemented.
- Directory syncing is best-effort because the current Windows VFS reports directory sync as unsupported.
- `CURRENT` replacement uses remove+rename for Windows compatibility. Recovery does not depend solely on it: it scans valid immutable manifests.
- Obsolete-file removal errors are ignored after manifest commit; such files are safe orphans and can be cleaned up later.
- No concurrent background compaction or WAL truncation is implemented.

## Validation performed

Validated with Go 1.23.2 on Linux after temporarily lowering the module directive for the local test run, then restoring the repository's original `go 1.27.5` directive:
- `go test ./...`
- `go test -race ./...`
- `go vet ./...`

The user should run the same checks on their Windows environment before treating the batch as integrated.
