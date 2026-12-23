# Phase 12 — Bounded range scans

## Original path

The [source audit](phase12-audit.md) traces the previous SQL, transaction,
MVCC and storage paths. `Manager.NewIterator` copied and sorted each MemTable,
opened every SSTable and traversed its blocks from the beginning. MVCC collected
and sorted visible keys. SQL primary-key ranges filtered the full table prefix
after reading it. For N memory entries, P physical records and S sources, the
old path incurred O(N log N) setup and O(P log S) merge work, even for an empty
range. The Phase 11 point-read sequence index remains in use.

## Scan path

```text
SQL primary-key bounds / existing prefix API
                  |
          transaction overlay
                  |
       MVCC physical key bounds
                  |
       storage bounded iterators
       /          |           \
 active AVL   frozen AVL   SSTable indexes
       \          |           /
          physical heap merge
                  |
    snapshot visibility and tombstones
                  |
           ordered logical rows
```

`internal/keyrange.Bounds` represents bytewise half-open intervals with optional
endpoints. Prefix scans use the smallest matching interval. SQL pushes down
single-column primary-key comparisons only when the literal matches the column
type and the key codec preserves the comparison order. The full predicate is
still evaluated. Other predicates and stores without range support use the
existing correct scan path. SQL strings use byte ordering and signed integers
use sign-adjusted big-endian encoding.

## MemTables and SSTables

`memtable.RangeSnapshot` traverses an AVL tree of keys, skipping branches
outside the bounds. The existing map holds values and tombstones. A new key
adds a tree node in O(log N); updates reuse the node. A range copies only its
K matching entries in O(log N + K), under the read lock. Returned values do
not alias the table. WAL replay and batch writes use the same mutation methods.
The tree adds one node per distinct physical key, including tombstones, plus
allocator overhead. It increases insertion and recovery work and retains the
existing map for point reads.

`sstable.Reader.NewRangeIterator` binary-searches block last keys, seeks within
the first decoded block and stops before a block whose first key reaches the
exclusive end. Blocks still pass through the existing checksum and index
validation. A boundary block may contain unrelated entries. Cache hits avoid
file reads but still require decoding. The point Bloom filter is never used to
reject a range. Every source's metadata is still opened, including tables
outside the range.

`storage.Manager.NewRangeIterator` takes bounded immutable MemTable snapshots
while holding the manager lock and pins installed files. It opens table readers
and uses the existing heap merge to choose the newest physical value for each
duplicate key. Physical storage tombstones suppress older physical records.
Pins remain held until close, including when compaction retires files.

## Visibility and concurrency

Version keys escape zero bytes, terminate the logical key, and append an inverted
sequence. The bounded MVCC scan therefore encounters versions newest first.
It skips versions newer than the read sequence and chooses the first visible
version, including a deletion marker. A visible deletion suppresses older values;
a future deletion does not. Legacy keys outside the reserved `v|` namespace
are merged at sequence zero. A versioned value takes precedence over its legacy
key. Scans still visit all retained versions within the requested interval.

The DB mutex protects the sequence, snapshot registrations, version index and
publication. Transaction scans overlay staged writes and deletes. SQL range
scans register range guards, checked under the same commit lock to detect
changes including inserted and deleted keys. Existing write conflicts and
snapshot isolation remain in force. Pruning retains the version needed by the
oldest live snapshot and all newer versions. Transaction overlays currently
materialize and sort their bounded results.

## Recovery and compatibility

No WAL, manifest, SSTable or MVCC encoding changes were made. WAL replay rebuilds
the MemTable tree through normal insertion. Opening MVCC rebuilds its existing
sequence index. Flush and compaction preserve physical ordering and tombstone
rules. Tests exercise process reopen and WAL replay, including multiple flushes
and compaction. These checks do not establish power-loss durability.

## Cost and measurements

For each MemTable the seek and traversal cost is O(log N + K). Each SSTable
requires metadata loading and O(log B) block selection for B blocks, plus
reading and decoding intersecting blocks. Physical merge costs O(P log S) for
P visited physical records and S sources. MVCC visibility adds O(P) processing.
Full scans still visit every matching record and retain output in memory.
Historical scans may visit future versions in the same range.

The [five-run median table](../results/phase12-range-medians.md) contains all
84 paired workloads and allocation counts. Raw outputs are [before](../results/phase12-before.txt)
and [after](../results/phase12-after.txt). The [baseline](../results/phase12-range-baseline.md)
was saved before implementation. `results/phase12-report.ps1` reproduces the
comparison. The paired command used `-benchtime=1x -count=5` to bound setup and
large scans. Single-operation timing is noisy. The memory and history layouts
are non-durable. Mixed and SSTable layouts use OS files and synced WAL writes
during setup. Non-memory layouts have three versions and delete every tenth
key on the last round, so a fixed ten-key interval can return nine live keys.

At 100,000 keys, the memory ten-key scan changed from 181.6 ms and 1,500,574
allocations to 51.9 µs and 159 allocations. The OS-backed three-table ten-key
scan changed from 869.9 ms to 2.82 ms. Its remaining cost includes opening
metadata for all tables and decoding boundary blocks. The memory full scan
improved from 188.5 ms to 80.5 ms while allocated bytes increased from 80.6 MB
to 88.4 MB. Full scans do not benefit from skipping unrelated keys. See the
table for all regressions and allocation changes.

## Validation and limitations

See [validation status](../results/phase12-validation-status.txt) and the raw
test logs. Structural tests check AVL height and bounded output and count SSTable
data-block reads. Visibility tests compare range results with point reads.
Range results are materialized; the API is not streaming. All SSTable metadata
is still opened for each physical scan, and legacy handling can require two
additional scans. The DB mutex serializes MVCC scans with writes. Index nodes
consume additional memory, and writes of new physical versions also insert a
node. Timings depend on cache state, source count and host scheduling.

## Next work

Prioritize measuring and reducing per-table metadata overhead for many-table
scans if production workloads show it matters. The roadmap's byte-bounded
cache and persistent Bloom filters remain separate work. A range filter cannot
rely on the existing point Bloom filter.
