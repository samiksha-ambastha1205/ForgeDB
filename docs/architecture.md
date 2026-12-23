# Architecture

```text
SQL -> parser -> planner/executor -> relational -> MVCC -> LSM
                                                        |
                                WAL / MemTables / L0 -> L1 -> ... -> bottom
                                                        |
                                                   manifest / disk
```

The storage manager owns the active and frozen MemTables, installed SSTables
and WAL writer. A durable write appends and syncs one checksummed batch
before applying it in memory. Recovery replays complete frames and ignores
an incomplete final frame. The manifest records the WAL generation covered
by installed tables. CURRENT is a hint and recovery scans manifest snapshots.
A failed manifest installation blocks further installations until reopen.

A single maintenance worker flushes frozen MemTables and compacts levels.
The writer rotates at the logical MemTable target before its next write.
It waits when the frozen or L0 backlog reaches its bound. Worker failures
stop subsequent writes and are reported by Close. Shutdown drains frozen
MemTables or leaves their WALs available for recovery on failure.

L0 compaction selects the oldest files and overlapping L1 ranges. Sorted
levels select source files and overlapping destination ranges. Merges stream
into size-targeted files. Tombstones remain until a merge reaches the bottom
level with no deeper files. Installation commits a manifest before retiring
inputs. Readers pin files until their iterators close. Failed deletions are
retried and reported by maintenance or Close.

Default targets are 4 MiB for MemTables, two frozen MemTables, four L0
files, and four levels. `OpenWithMaintenance` accepts custom targets and
per-level byte limits. SSTable and manifest formats are unchanged.

The relational layer encodes catalog, row and index keys into one namespace.
MVCC records logical versions and a commit sequence in one WAL batch.
Legacy keys remain visible at sequence zero. Catalog initialization validates
schemas, IDs, rows and indexes. Startup validation scans the namespace.
One DB instance serializes SQL statements and commit validation. External
writers and concurrent opens of the same directory are unsupported.

MVCC keeps an in-memory map of logical keys to ascending commit sequences.
Open rebuilds it from recovered storage. Point reads search the sequence
list and issue a targeted storage lookup. Values and tombstones remain in
the LSM. Range scans seek in ordered MemTable indexes and SSTable block
indexes, merge physical records and resolve snapshot visibility. See the
[Phase 11 report](phase11.md) for point reads and the [Phase 12 report](phase12.md)
for bounded scans, costs and measurements.

See [transactions](transactions.md) and [SQL support](relational-and-sql.md).
