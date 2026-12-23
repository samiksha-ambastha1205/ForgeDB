# Phase 11 engineering report

## Scope and baseline

The source audit identified `internal/mvcc/db.go:getAt` as a candidate for
point-read overhead. It created a storage iterator for every lookup. The
iterator snapshots and sorts active and frozen MemTables, opens SSTable
iterators, and merges records from the beginning. A historical lookup also
skips versions newer than its snapshot. The baseline and scaling runs confirm
that both unrelated keys and retained history increase lookup cost.

The measured Windows amd64 host used an Intel Core i5-12450H and Go 1.27.5.
The MVCC benchmarks use a non-durable in-memory manager and exclude setup.
They measure the read path, including storage API overhead, and do not
establish durable SQL throughput. Raw output and medians are in
[the benchmark table](../results/phase11-medians.md).

| Original benchmark | Before ns/op | After ns/op | Speedup | Before B/op, allocs | After B/op, allocs |
|---|---:|---:|---:|---:|---:|
| One key | 2339 | 322.3 | 7.26× | 1152, 34 | 64, 4 |
| 1000 unrelated keys | 902595 | 367.1 | 2458.72× | 315121, 11023 | 64, 4 |
| 100 versions | 74796 | 382.7 | 195.44× | 34528, 1222 | 64, 4 |
| Snapshot, 1000 keys | 775244 | 378.6 | 2047.66× | 317137, 11131 | 64, 4 |

These are medians of five 1-second runs. The refined benchmark varies key
position, absent and deleted keys, and snapshot age across up to 10,000 keys
and 1,000 versions. Its three 100 ms repetitions are noisier, particularly
for the largest baseline cases. It uses snapshots for all cases. The separate
concurrent transaction benchmark uses disjoint worker keys and 100 total
operations per run. Its median changed from 99,662 to 3,338 ns/op, from
34,808 to 1,318 B/op, and from 1,109 to 22 allocations/op. This includes
write and conflict validation costs and is sensitive to scheduling.

Original benchmark ranges in ns/op were 2,227–2,459, 840,086–933,998,
71,896–80,084 and 740,826–800,360 respectively. Optimized ranges were
309.4–356.1, 347.4–410.2, 326.6–488.1 and 352.4–403.1. The optimized
100-version case showed the largest relative variation.

## Design and invariants

`internal/mvcc/versions.go` reconstructs a map from logical keys to ascending
commit sequences when opening an existing database. Point reads binary-search
that map and use `storage.Manager.Get` on the selected physical version key.
Values remain in the LSM. If no version is visible, the read checks the
legacy unversioned key. A visible tombstone returns absence with its sequence
for conflict checks.

The existing MVCC mutex protects the sequence, index, snapshots, validation
and publication. The index is extended after a successful atomic storage
batch. On an uncertain sync error the live index remains unchanged; reopening
reconstructs it from the recovered batch. Pruning keeps the newest version
at or below the oldest live snapshot and all newer versions. Each successful
deletion batch updates the index immediately, including when a later batch
fails. Storage retains responsibility for file pinning and retirement.

The index costs memory proportional to retained versions and logical keys,
and opening an existing database adds a full storage scan. It does not
duplicate values. The sequence payload is eight bytes per version before
slice and map overhead. Point reads still pay the storage cost of locating
the selected physical key across SSTables. Range scans and prefix guards
retain their iterator paths. Pruning remains explicit.

## Validation and experiments

Windows validation passed with `go test ./... -count=1`,
`go test -race ./... -count=1` and `go vet ./...`. Formatting was checked
with `gofmt -l .` and produced no output. The opt-in storage experiment also
passed under the race detector. See [exit codes](../results/phase11-validation-status.txt),
[tests](../results/phase11-validation-tests.txt),
[race](../results/phase11-validation-race.txt) and
[storage race](../results/phase11-storage-race.txt).

The regression tests cover binary and legacy keys, multiple snapshot
boundaries, deletes and reinsertion, conflict detection after deletion,
pruning, compaction, reopen, concurrent snapshots and pruning, uncertain
commits, and partial prune failure. The existing SQL index-consistency and
crash-boundary tests remain in the repository gate.

The opt-in sustained test uses three SQL workers, a pruning worker and small
maintenance targets over three close/reopen cycles. It checks row counts and
index consistency after reopening. [Raw output](../results/phase11-stress.txt)
records flush and compaction activity. SQL statements are serialized by the
root DB mutex, while transactions can overlap between statements.
An extended race run used 100 inserts per worker per cycle and passed with
21, 23 and 22 compactions. See [race stress output](../results/phase11-stress-race.txt).

The [advisor experiment](../results/phase11-advisor.txt) compares the default
4 MiB MemTable target with 8 MiB, using the same 120 measured inserts after
10 warmup inserts, with three runs per setting. Both configurations report
write-heavy advice. No flush or compaction occurred, so these measurements
cannot establish a benefit from the recommendation. The advisor suggests an
experiment and never applies settings automatically.

Median throughput was 366.3 ops/s at 4 MiB and 385.7 ops/s at 8 MiB.
Median p95 latency was 4.037 ms and 5.081 ms respectively. The first
default run was unusually slow, and neither setting flushed during the
measured window.

SQLite comparisons use the same seeded SQL, WAL with FULL synchronization
for SQLite and a synced WAL batch for ForgeDB. They include API overhead,
different storage formats and different checkpoint behavior. See the raw
Phase 11 JSON files and [results](../results/RESULTS.md). Small datasets and
warm OS caches limit generalization. Process-exit and simulated filesystem
fault tests do not prove OS-crash or power-loss durability. Windows directory
sync remains unsupported.

[SQLite and maintenance medians](../results/phase11-sqlite-summary.md)
show the three-run ranges. At this scale SQLite leads the indexed and scan
queries. The small-level update configuration incurred compaction traffic
and higher write amplification. Multiple settings changed together, so the
comparison cannot isolate the effect of any one target.

The [storage experiment](../results/phase11-storage-summary.md) measures
eight L0 tables before and after explicit compaction into higher levels at
three key counts. It records file-read amplification, compaction bytes and
duration, level counts, and foreground write latency. The 32 writes are
launched alongside the first compaction. Scheduling determines actual overlap.
This manual policy experiment does not establish optimal background targets.

An OS-backed sustained run also produced [CPU](../results/phase11-cpu-top.txt)
and [allocation](../results/phase11-alloc-top.txt) profiles. In that run
`runtime.cgocall` accounted for 84% of sampled CPU time, and SSTable decoding,
cache reads and MVCC scans were prominent allocation sites. The profile does
not attribute all system-call time to WAL synchronization. Raw profiles are
available as [CPU](../results/phase11-stress.cpu) and
[heap](../results/phase11-stress.heap) files.

## Remaining roadmap work

The original roadmap's core storage, relational, SQL and transaction phases
are implemented with documented design substitutions. The following planned
items still lack their specified implementation or evidence.

- Phase 1–2 use a map-based MemTable and copied iterators, with filters rebuilt
  on open and an entry-bounded cache. The planned skip list with seek, persisted
  filter blocks and byte-bounded cache remain open.
- Phase 3 uses manifest snapshots and best-effort directory sync. A durable
  filesystem crash model, safe orphan cleanup and large-load compaction
  evidence remain open.
- Phase 5 still materializes scans and lacks storage range seeking. Physical
  plan counters and the complete planned planner coverage remain partial.
- Phase 7 still needs the large repeated write/read experiments, one-knob
  sweeps, recovery scaling, open-loop load mode and static results dashboard.
  Existing SQLite comparisons and crash sweeps provide smaller-scale evidence.
- Phase 8 still needs the final demo capture, license and release checks.
  The roadmap's historical tags and baseline comparisons are unavailable
  in this uncommitted workspace. No Git state was changed.

Size-tiered compaction, compression, joins and replication are optional
extensions outside this milestone.

## Changed files

- `internal/mvcc/db.go`, `versions.go`, `prune.go` implement the index.
- `internal/mvcc/versions_test.go` and `lookup_scaling_bench_test.go` add
  correctness and scaling coverage.
- `phase11_stress_test.go`, `phase11_experiment_test.go` and
  `internal/storage/phase11_experiment_test.go` add opt-in experiments.
- `bench/phase11_compare.ps1` repeats the SQLite and maintenance comparisons.
- `README.md`, `docs/ROADMAP_AUDIT.md`, `docs/architecture.md`,
  `docs/transactions.md`, `docs/decisions.md`, `docs/experiments.md`,
  `docs/relational-and-sql.md` and this report document the changes.
- `results/RESULTS.md` and the `results/phase11-*` files contain the
  measurements, profiles and validation output.

## Reproduction

```powershell
go test ./internal/mvcc -run '^$' -bench '^BenchmarkVersionLookup$' -benchmem -benchtime=1s -count=5
go test ./internal/mvcc -run '^$' -bench '^BenchmarkLookupScaling$' -benchmem -benchtime=100ms -count=3
go test ./internal/mvcc -run '^$' -bench '^BenchmarkConcurrentTransactions$' -benchmem -benchtime=100x -count=5
$env:FORGEDB_STRESS='1'
go test . -run '^TestPhase11SustainedMaintenance$' -count=1 -v -timeout=10m
# Set FORGEDB_STRESS_ROWS to increase inserts per worker per cycle.
Remove-Item Env:FORGEDB_STRESS
$env:FORGEDB_EXPERIMENT='1'
go test . -run '^TestPhase11AdvisorExperiment$' -count=1 -v -timeout=10m
Remove-Item Env:FORGEDB_EXPERIMENT
.\bench\phase11_compare.ps1 -OutputDirectory results/phase11-repeat
$env:FORGEDB_STORAGE_EXPERIMENT='1'
go test ./internal/storage -run '^TestPhase11StorageExperiment$' -count=3 -v
Remove-Item Env:FORGEDB_STORAGE_EXPERIMENT
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

The before measurements were captured before the index was implemented.
The comparison requires the original implementation to reproduce them.
Preserve a separate copy of that implementation for future comparisons.
The comparison script requires Python 3 with its standard SQLite module.
It refuses to overwrite existing result files.
