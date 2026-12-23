# Design decisions

The storage engine retains the existing versioned SSTable and WAL formats.
Manifest version 2 adds a replay boundary and the reader accepts version 1.
Downgrading after writing version 2 is unsupported.

Reader references defer obsolete-file deletion until iterators close. This
keeps lazy block reads valid during compaction. Callers must close iterators.

The relational layer uses a small ordered-store interface so its constraints
and encoding rules can be tested independently. NULL index values are omitted.
Statements stage mutations before one atomic store write.

Workload recommendations are explicit experiments. A rolling window provides
bounded evidence, and normal operation never changes options automatically.

Use one maintenance worker with coalesced wakeups and bounded frozen and L0
backlogs. Size limits select work in sorted levels. Retain tombstones above
the bottom level to avoid resurrecting older values. The manifest remains
the installation commit point, including when a sync outcome is uncertain.

Version logical keys above the existing LSM format. Legacy keys remain
readable at sequence zero. Older binaries cannot read new versioned writes.
Snapshot isolation permits write skew. See [transactions](transactions.md).

The Phase 11 sequence index contains metadata only. Rebuilding it on open
avoids a new persistent format and preserves the existing WAL commit point.
The cost is additional memory per key and version plus a startup scan.
See [Phase 11](phase11.md) for measurements and failure handling.
