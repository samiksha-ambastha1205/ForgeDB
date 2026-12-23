# ForgeDB roadmap audit

## Phase 11 status

Point lookups now use a reconstructed per-key sequence index. The
[Phase 11 report](phase11.md) records the baseline, measurements, regression
tests and remaining roadmap work. Earlier tables retain their historical
assessment of the storage implementation.

## Scope and evidence

Reviewed the Implementation Roadmap (phases 0–8), Learn Guide (modules 0–11), all present phase notes, Go sources and test inventory. The original roadmap remains the specification. Repository phases 4–10 describe storage extensions; original phases 4–8 remain relational, SQL, transactions, experiments and release. Phase 10 documentation and a dedicated Phase 10 suite were not present in the inspected tree.

COMPLETE means implementation and relevant tests exist. PARTIAL includes deliberate simplifications. NEEDS VALIDATION means the implementation or claimed gate lacks the required evidence. Priorities are ordered P0 correctness, P1 core functionality, P2 measurement and release.

| Roadmap requirement | Existing implementation | Status | Missing work | Priority |
|---|---|---|---|---|
| Go module, build targets | go.mod and Makefile test/race/vet/bench | COMPLETE | Preserve Go 1.27.5 | P1 |
| OS and memory VFS | internal/vfs; shared tests | COMPLETE | Windows directory sync unavailable | P0 |
| Counters and counting file | atomic metrics and wrapper | COMPLETE | Wire remaining counters into paths | P2 |
| Binary helpers, CRC32C | internal/codec and tests | COMPLETE | None for current API | P1 |
| Learning log and decisions | notes and phase documents | PARTIAL | Add decisions and learning log | P2 |
| Fsync experiment | bench/fsync and notes with machine details | COMPLETE | Preserve historical measurements | P2 |
| Internal keys and sequence ordering | user keys only, file recency | MISSING | Versioned internal keys and ordering tests | P0 |
| WAL record, checksum and recovery | legacy records, framed batches, replay and truncation tests | COMPLETE | Preserve legacy decoding | P0 |
| WAL sync policy options | sync per batch, optional group commit | PARTIAL | No general sync-policy option; benchmark-only unsynced mode if added | P2 |
| WAL fuzz and corruption coverage | truncation and checksum tests | PARTIAL | Fuzz reader and systematic byte mutations | P0 |
| Skip-list MemTable, seek and byte size | mutex-protected map, sorted copied snapshots | PARTIAL | Ordered index, size tracking and version lookup | P0 |
| 100,000-operation MemTable model | basic unit tests | MISSING | Seeded model and concurrent checks | P1 |
| Automatic rotation and flush | Size-tracked MemTables, one background worker and bounded backpressure | COMPLETE | Monitor under sustained workloads | P1 |
| Database open, put, get, delete, batch, close | storage.Manager and persistence tests | COMPLETE | Public API remains internal | P1 |
| SSTable blocks, index, footer, checksums | internal/sstable with round-trip and corruption tests | COMPLETE | Format differs from guide, retain version 2 | P1 |
| SSTable seek and range iteration | block/table/merge Next and Item | PARTIAL | Seek and boundary tests | P1 |
| Merge newest and tombstones | source-order merge with tests | COMPLETE | Extend to sequence visibility for snapshots | P0 |
| Bloom double hashing | in-memory filters and binary codec with round-trip tests | COMPLETE | None for basic filter | P1 |
| Persist Bloom in SSTable | rebuilt by scanning tables on open | MISSING | Versioned filter block, old-format fallback | P1 |
| Bloom false positives at 5/10/15 bits | no measured tests | MISSING | Configurable bits and seeded measurements | P2 |
| Byte-bounded LRU | thread-safe entry-count LRU | PARTIAL | Account bytes on replacement and eviction | P1 |
| Cache and Bloom counters | metric fields exist; no full path instrumentation | PARTIAL | Record actual hits, misses, checks and rejections | P2 |
| Manifest and CURRENT | checksummed immutable state snapshots, recovery scan | PARTIAL | Original edit log and file ranges absent; retain compatible snapshots with versioned metadata | P0 |
| Manifest crash recovery | basic save/load and checksum tests | PARTIAL | Crash boundaries, ambiguous sync outcomes, directory durability | P0 |
| Level-aware read and overlap selection | Sorted level ranges and overlap selection | PARTIAL | Range-pruned point reads remain open | P1 |
| Compaction | Configurable levels, streaming overlap merges and target-sized outputs | COMPLETE | Validate tuning under sustained workloads | P1 |
| Tombstone reclamation | Retained above bottom level; dropped only with no deeper files | PARTIAL | Filesystem power-loss model remains open | P0 |
| Background compaction and stalls | Single worker with coalesced wakeups and bounded frozen/L0 backpressure | COMPLETE | Sustained-load measurements remain open | P1 |
| Safe obsolete-file cleanup | Reader pins, retry and error reporting | COMPLETE | No power-loss guarantee | P0 |
| Startup orphan cleanup | orphan SSTables ignored for inventory and ID allocation | PARTIAL | Establish safe reachability and WAL lifecycle before deletion | P0 |
| WAL generation and group commit | explicit batch and optional bounded worker; failure and shutdown tests | COMPLETE | Measure queue wait and batch sizes | P1 |
| Atomic WAL recovery | versioned outer CRC frame, legacy compatibility, truncation tests | COMPLETE | Sync errors may recover a whole unacknowledged batch | P0 |
| Phase 10 crash-boundary suite | no dedicated suite or phase 10 document found | NEEDS VALIDATION | Add tests for SSTable/manifest sync, CURRENT, cleanup and generation boundaries | P0 |
| Fault VFS and crash at every operation | Deterministic mutating-operation fault sweep and SQL WAL failure tests | PARTIAL | Durable filesystem state simulation remains open | P0 |
| Randomized storage model and process crash loop | concurrent rotation tests, no full model or subprocess loop | MISSING | Seeded oracle and acknowledged-write tracking | P0 |
| Durable directory entries | SyncDir best effort; Windows reports unsupported | PARTIAL | Document platform guarantees and test modeled directory persistence | P0 |
| Multi-process locking | none | MISSING | Final hardening after core functionality | P2 |
| Order-preserving relational keys | relational.EncodeKey and randomized tests | COMPLETE | Fixed-schema types supported | P1 |
| Typed row codec | Versioned row codec and validation tests | COMPLETE | Preserve format compatibility | P1 |
| Persistent catalog and ID allocation | Versioned catalog, atomic ID allocation and OS-backed recovery tests | COMPLETE | Full namespace validation runs at open | P1 |
| Table API and constraints | Persistent table API, constraints and disk lifecycle tests | COMPLETE | Primary-key changes unsupported | P1 |
| Secondary indexes | Unique/nonunique, backfill, maintenance and OS-backed recovery tests | COMPLETE | Full simulated crash sweep remains open | P1 |
| SQL lexer and parser | Lexer, recursive descent, Pratt expressions and two-minute fuzz run | COMPLETE | SQL subset documented | P1 |
| Planner | Point/PK range/index/full scan, filter/project/limit | PARTIAL | Storage range seeking and broader plan tests | P1 |
| Iterator executor and DML | Next operators, typed expressions, atomic overlays and persistent failure tests | COMPLETE | SQL subset documented; scans materialize | P1 |
| EXPLAIN and ANALYZE | Plan tree, elapsed time and candidate counts | PARTIAL | Physical storage read counters | P1 |
| SQL shell | Persistent CLI, interactive and file modes, dot commands, session transactions | COMPLETE | Dot commands inspect committed catalog | P1 |
| Snapshots and MVCC | Versioned logical keys, persisted sequence, snapshot pinning and pruning | COMPLETE | Iterator-based version lookup needs performance work | P0 |
| Transactions and SQL transaction commands | Private write sets, snapshot reads, conflict checks, commit/rollback and SQL integration tests | COMPLETE | Snapshot isolation permits write skew | P1 |
| Benchmark harness | Go microbenchmarks, fsync experiment and seeded persistent SQL JSON runner | PARTIAL | CPU profiling and open-loop mode | P2 |
| SQLite parity | Shared SQL traces, WAL FULL and recorded smoke comparisons | PARTIAL | Larger repeated runs and physical I/O measurements remain open | P2 |
| Crash and recovery experiments | Process exit, WAL faults and storage mutation sweep | PARTIAL | Power-loss simulation and recovery scaling remain open | P0 |
| Results and dashboard | Raw JSON comparisons and Markdown summary | PARTIAL | Static dashboard and repeated-run summaries remain open | P2 |
| Workload Intelligence | Bounded window, real SQL/storage deltas, configured target advice and comparison runner | PARTIAL | Physical I/O and block reuse remain unmeasured | P2 |
| Release documentation and demo | phase notes, no README or full design docs | PARTIAL | Architecture, transactions, decisions, experiments, demo and honest limits | P2 |
| CI, license and release gates | no CI or license in inspected tree | MISSING | Test/race workflow, formatting, vet and final release checks | P2 |
| Historical tags and baseline results | not verified in a repository-local Git history | NEEDS VALIDATION | Preserve existing tags and verify baseline provenance before release | P2 |

## Correctness risks to resolve

- Initial recovery replayed every remaining WAL. If cleanup fails after a flush and a later flush installs a newer value, replaying the older WAL over the newer SSTable can resurrect stale data. The first milestone adds a replay boundary.
- A manifest Sync error can leave a complete readable manifest. The first milestone blocks subsequent manifest edits until reopen.
- Initially, compaction could remove a file before a reader opened the next block. Readers now pin files until close.
- Snapshot copies contain only the latest value. They cannot implement historical visibility across flush and compaction.
- Directory persistence is best effort. Process restart tests cannot establish power-loss durability on Windows.

These are code-review findings requiring focused regression tests. No claim of full Phase 10 validation is made.

## Validation and sequencing

Go version observed on this Windows host is go1.27.5. The local agent ran uncached tests, race tests and vet. Dedicated Phase 10 tests were not found, so a name-filtered command alone would not establish coverage.

### First milestone progress

Added focused crash-boundary tests and a version 2 manifest WAL replay
boundary. Recovery skips WAL generations already installed in tables, and a
manifest save error blocks further manifest edits until reopen. The regression
tests first reproduced stale replay and retry behavior. See
`docs_phase10_crash_consistency.md` for compatibility and validation steps.

Reader file references now defer deletion during compaction. Relational and SQL components now run through the persistent LSM adapter. Legacy manifests cannot identify
previously retained obsolete WALs. Full fault simulation,
and power-loss durability remain open.

1. **First milestone** — establish crash-boundary regressions, especially ambiguous manifest outcomes, stale WAL cleanup and reader lifetime. Fix failures with compatible metadata and explicit recovery rules. Run uncached tests, race and vet. Obtain Windows terminal output.
2. Add internal sequences, versioned persistence, snapshot reads and safe file lifetime. Preserve old files and WAL records through explicit version decoding.
3. Add size-based rotation, level metadata, overlap picking, streaming leveled compaction, pressure control, filter persistence and byte-bounded caching.
4. Build relational key and row codecs, catalog, table API and atomic indexes. Use seeded model tests and restart checks.
5. Build SQL lexer/parser, planner, iterator executor, atomic DML, EXPLAIN and shell.
6. Add serialized commit validation with private write sets and snapshot isolation, including SQL transactions. Test write skew as an allowed anomaly.
7. Expand simulated filesystem crash sweeps, subprocess crash loops and randomized tests. Run race stress tests.
8. Build seeded benchmarks, SQLite parity experiments, JSON results and dashboard. Record hardware and durability settings.
9. Complete Workload Intelligence, documentation, demo, CI and release gates. Tag only after validation.

## Workload Intelligence design

Keep bounded counters and fixed histogram buckets in the storage and SQL layers. Periodically sample counter deltas into a bounded rolling window. Classify by read/write and scan proportions, with a distinct point-read category only when access distribution is measured. Avoid per-key metric labels.

The advisor consumes a window and current options. Each rule reports evidence, an experiment, rationale, trade-off and confidence. For example, cache misses alone do not prove that a larger cache helps. Require repeat-access evidence or recommend measuring reuse first. Use a seeded benchmark to compare one changed setting against the baseline, saving raw JSON. Normal operation never changes settings automatically.

Define amplification using consistent windows: physical bytes written divided by logical user bytes, data-block reads divided by logical reads, and live on-disk bytes divided by estimated live logical bytes. Report unavailable denominators as unknown. Separate WAL, flush and compaction bytes and include metadata where measurable.

## Latest checks

On this Windows host, uncached tests, race tests and vet passed. The parser fuzz run completed two minutes without a panic. The author's own terminal validation remains pending.

## Persistent relational integration

The root DB API opens OS-backed storage and validates catalog versions,
IDs, row keys and index entries. Each SQL statement publishes one WAL batch.
OS-backed tests cover lifecycle, indexes, multi-row failures, incomplete WAL
tails and catalog migration. Sync errors may recover a complete statement.
The database requires exclusive ownership of its directory. Startup validation
scans the relational namespace. Leveled compaction remains a separate milestone.

The persistent SQL shell now supports interactive input, scripts, catalog and
statistics commands. Its golden workflow uses an OS-backed temporary database.

### MVCC integration

Versioned keys and a persisted commit sequence support snapshot reads across
flush, compaction and restart. SQL sessions stage writes and validate conflicts
on commit. Schema and range guards protect catalog and index maintenance.
Pruning preserves live snapshots. Legacy keys remain readable at sequence zero,
but older binaries cannot read new versioned writes. Iterator-based lookups
and scans need performance work. Write skew remains possible.

### Storage maintenance

The root API enables synchronous rotation at a 4 MiB logical target and
L0-to-L1 compaction after four L0 tables. The picker selects oldest L0
tables and overlapping L1 ranges. Output files are size-targeted, and
partial compaction retains tombstones. OS-backed tests cover precedence,
deletions, pinned readers, retry after flush failure and reopen. Higher
levels, background maintenance and systematic crash sweeps remain open.

### Latest validation

On Windows amd64 with Go 1.27.5, `go test ./... -count=1` and
`go vet ./...` passed after the storage maintenance and benchmark changes.
The earlier full race gate passed before those changes. The latest full race
build and sequential retry could not complete because the host ran out of
disk space while linking. A new full race run is required when space is
available.

The process-exit test verifies recovery of acknowledged SQL and exclusion
of an uncommitted transaction. The seeded SQL benchmark emits JSON and
includes setup and warmup in its cumulative storage counters. SQLite parity,
systematic crash simulation and a results dashboard remain incomplete.

## Final engineering milestone

This section supersedes the earlier milestone status and validation notes.

| Priority | Work | Current evidence |
|---|---|---|
| P0 | Preserve recovery and visibility during compaction | Configurable sorted levels, overlap selection, bottom-level tombstone removal, manifest installation and pinned readers |
| P0 | Bound maintenance and report failures | One worker, coalesced wakeups, frozen and L0 backpressure, shutdown drain and cleanup retry |
| P0 | Exercise interrupted operations | Storage mutation boundary sweep with partial writes and sync failures, OS-backed process exit and SQL WAL failure tests |
| P1 | Check transactional indexes | Snapshot and conflict tests, seeded index-versus-scan comparisons across commit, rollback and reopen |
| P1 | Measure comparable workloads | Shared SQL traces against SQLite WAL FULL, raw JSON and [results](../results/RESULTS.md) |
| P1 | Validate resource lifetime | Concurrent maintenance and close/write tests, repeated open/recovery cycles |
| P2 | Explain tuning | SQL workload classification and storage deltas inform bounded-window experiment suggestions using configured targets |

The fault sweep models operation failures in memory. It does not model
filesystem persistence or prove power-loss durability. Windows directory sync
remains unsupported. SQLite physical I/O and physical read amplification are
unavailable at the device level. File-read amplification is measured at the
storage boundary. The benchmark runs are small smoke measurements. Large repeated
experiments, an independent filesystem crash model, and production load
testing remain open. See [experiments](experiments.md).

### Final Windows validation

Go 1.27.5, Windows amd64. With `GOFLAGS=-p=1` and a shared build cache,
`gofmt -w .`, `go test ./... -count=1`, `go test -race ./... -count=1`
and `go vet ./...` completed successfully. Focused storage and MVCC
tests also passed with `-count=3`. Earlier attempts exhausted disk space
because separate sandbox sessions accumulated Go build caches. Only
identified reproducible build caches were removed.

File-read amplification now measures file bytes returned by the operating
system per logical storage byte returned. It includes metadata and cached
file reads. It does not measure device traffic or SQL result bytes.

### Phase 12 bounded scans

The MemTable key index and SSTable block seeks now support bounded scans.
Single-column primary-key SQL ranges use the bounded path when their types
and ordering match the key codec. See the [engineering report](phase12.md)
and [paired measurements](../results/phase12-range-medians.md). Byte-bounded
cache redesign and persistent Bloom filters remain separate roadmap items.
