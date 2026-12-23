# Phase 8 — Reliability Hardening

## Goal

Harden the persistent-write and automatic group-commit path before atomic batch recovery. This phase fixes DELETE record accounting and adds failure/recovery tests around WAL append, WAL generation rotation, concurrent writes, and shutdown.

## Changes

### 1. DELETE WAL records contain only the key

`BatchOperation` documents that `Value` is ignored when `Delete` is true. `Manager.WriteBatch` now writes a `RecordDelete` with a nil value, even if a caller supplied a non-empty value. This keeps tombstones canonical and avoids persisting meaningless bytes.

### 2. User-byte metrics reflect logical operation payloads

For PUT, `UserBytesWritten` counts key bytes plus value bytes. For DELETE, it counts only key bytes. A supplied DELETE value does not contribute to the metric.

### 3. WAL append failure does not mutate the Memtable

The append-failure test injects a partial WAL write followed by an error. `WriteBatch` returns an error and does not apply the failed request to the active Memtable. On reopen, the incomplete final WAL record is ignored by the existing WAL reader.

### 4. Generation rotation and recovery

Tests write across multiple WAL generations, close the manager, reopen it, and verify recovered values. A concurrent stress test runs eight writers (40 writes each) alongside repeated rotations, then verifies all 320 keys after reopening.

### 5. Shutdown behavior

The group-commit close test verifies that Close is idempotent, drains accepted work through the worker shutdown path, and rejects writes submitted after shutdown.

## Validation commands

Run from the ForgeDB project root in PowerShell:

```powershell
gofmt -w .\internal\storage
go test ./...
go test -race ./...
go vet ./...
go test ./internal/storage -run "TestAutomaticGroupCommit|TestDeleteMetrics" -count=25
```

## Important limitation carried forward

The WAL still stores a multi-operation batch as individually framed records followed by one Sync. A partial append can therefore leave earlier complete records replayable even when the caller received an error. These tests verify that an incomplete final record is ignored and that a failed request is not applied in memory, but they do **not** provide all-or-nothing recovery for a multi-record batch. Atomic batch framing and crash-consistent replay are the next milestone.

A Sync error also has an inherently uncertain durability outcome: some or all bytes may already have reached storage. ForgeDB can report the error and stop further writes on that WAL, but cannot promise that the batch will be absent after restart.
