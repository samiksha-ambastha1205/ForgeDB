# Phase 12 source audit

The original path starts at `internal/sql/planner.Plan`. It recognizes
single-column primary-key equality, >= and < predicates. It retains the
complete predicate as a filter. `executor` calls `relational.Database.Scan`
for PKRangeScan. The relational method encodes bounds with `EncodeKey`,
but calls `Store.Scan(rowPrefix)` first and filters the returned rows.
The statement overlay and transaction overlay each copy results into maps
and sort them. Transaction scans register a prefix guard.

`mvcc.DB.scanAt` opens `storage.Manager.NewIterator` without bounds.
It decodes physical version keys, checks the snapshot sequence, collects
visible candidates in a map, and sorts the logical results. Legacy keys
are also handled. The version key escapes zero bytes, terminates the logical
key with two zero bytes, and appends an inverted big-endian sequence.
Physical versions of one key therefore sort newest first. An MVCC deletion
is a value marker, distinct from a storage tombstone.

`storage.NewIterator` copies and sorts each MemTable via
`memtable.Snapshot`, pins installed files, and opens every SSTable.
`sstable.NewMergeIterator` uses a heap to merge physical keys, preferring
newer sources for duplicates and suppressing physical tombstones.
`TableIterator.Next` starts at block zero; `NewBlockIterator` reads,
checksums and decodes a whole block. The reader already has first/last
keys per block and `Reader.Get` binary-searches last keys. The block
cache stores block bytes, so a cache hit still requires decoding.
Point Bloom filters cannot establish absence of an arbitrary range.

For N in-memory entries and P physical entries, iterator setup copies and
sorts O(N log N) entries and traversal visits O(P log S) heap operations
for S sources. MVCC additionally allocates a map and sorts its results.
SQL bounds currently reduce returned rows only. Flush, WAL replay and
compaction already use the MemTable mutation paths and installed-file pins.
The Phase 10 recovery boundary and Phase 11 sequence index must remain intact.

The proposed change is a sorted key index alongside each MemTable map,
bounded snapshots of matching entries, block-index seeks for SSTables,
and a bounded physical merge. MVCC must separately handle legacy keys and
versioned keys, resolve the newest visible version, and retain tombstones
until visibility is decided. SQL pushdown is limited to encoded primary keys
whose types and ordering match the existing relational codec.
