# Relational and SQL components

## SQL support

| Feature | Support |
|---|---|
| CREATE TABLE, DROP TABLE | Supported |
| CREATE [UNIQUE] INDEX | Supported |
| INSERT, SELECT, UPDATE, DELETE | Supported |
| WHERE, projection, LIMIT, EXPLAIN | Supported |
| BEGIN, COMMIT, ROLLBACK | Supported through sessions |
| Joins, ordering, aggregates, ALTER | Unsupported |
| Primary-key updates | Unsupported |

The relational package uses a small Store interface with ordered prefix scans
and atomic mutation batches. The root DB API connects it to the LSM manager
through internal/lsmstore and internal/mvcc. Tests cover both in-memory rules and OS-backed
recovery. The shell is available through cmd/forgedb.

## Encodings

Key components have a type tag followed by an order-preserving value.
Booleans use one byte. Signed integers flip the sign bit before big-endian
encoding. Unsigned integers use big-endian encoding. Strings escape zero bytes
as 00 FF and end with 00 00. Concatenating components preserves lexicographic
order for a fixed schema. Primary and indexed columns currently support
booleans, INT64 and STRING.

Rows start with version 1 and a four-byte column count, followed by a null
bitmap and non-null values in schema order. Fixed-width values use big-endian
bytes. Strings and byte arrays carry a four-byte length. Decoding requires the
original schema.

## Catalog and indexes

Catalog entries and the next ID counter use the m| namespace. Rows use r| plus
a table ID and encoded primary key. Index entries use i| plus table and index
IDs and the encoded indexed value. Nonunique entries append the primary key.
The value points to the row key. NULL values are omitted from indexes.

Database operations serialize constraint checks and mutations within one
Database instance. Atomic stages a statement in an overlay and publishes its
final mutations in one Store.Apply call. Large backfills and statements must
fit the underlying store's batch limit. Primary-key updates are currently
rejected. Multiple independent writers to the namespace are unsupported.

The catalog stores a format marker and schema version 1. Columns cannot be
altered in place. Open verifies table definitions, ID allocation, row keys,
and index entries in both directions. It rejects inconsistent metadata.

## SQL

The lexer tracks rune positions. The parser uses recursive descent for
statements and precedence binding for expressions. The planner selects
primary-key equality, simple primary-key bounds, secondary equality or a full
scan. It retains the original predicate as a filter. The executor composes
Next operators for filtering, projection and limiting.

The SQL subset supports CREATE TABLE, CREATE [UNIQUE] INDEX, DROP TABLE,
INSERT, SELECT, UPDATE, DELETE, WHERE, LIMIT, and EXPLAIN [ANALYZE] SELECT.
Expressions support literals, columns, arithmetic, comparisons, AND, OR, NOT
and IS [NOT] NULL. Types are checked without implicit numeric conversions.
Joins, ordering, aliases, aggregates and ALTER are
unsupported. Unknown columns and unsupported syntax return errors.

The current Store API materializes prefix scans. RowsScanned counts candidates
consumed by the executor, and does not measure physical disk reads. Storage
range seeking and physical read counters remain necessary for accurate I/O
analysis.

## Transactions

Use a session for BEGIN, COMMIT and ROLLBACK. Autocommit statements use the
root DB API. A session reads its starting snapshot plus its own staged changes.
Commit checks written keys for concurrent changes. Schema access and scanned
ranges also register conservative guards, including index backfills. A failed
commit closes the transaction. Write skew remains possible for disjoint
unguarded reads and writes. Session close and database close roll back pending
transactions. Shell dot commands inspect the committed catalog.

Version history is retained until `PruneVersions` is called. Pruning preserves
versions needed by active snapshots and leaves physical reclamation to LSM
compaction. Point reads use the in-memory sequence index. Scans still traverse
storage iterators, so large histories can be expensive. A sync error can recover a complete
unacknowledged commit.

## Workload Intelligence

The intelligence package accepts interval deltas in a bounded rolling
window. FromStorage computes deltas between two snapshots of the same manager.
PointReads and Scans count Get and NewIterator calls. BloomChecks and
BloomRejections count filter decisions. CacheHits and CacheMisses count block
cache lookups. WriteOperations counts successfully applied mutations.

UserBytesWritten counts key and value bytes, excluding deleted values.
WALBytesWritten counts successfully synced frames. Flush and compaction byte
counts use the sizes of successfully created files and compaction input files.
They describe logical file traffic, including cached reads, and are not
physical device I/O. A failed file-size lookup contributes zero.

The advisor classifies read, write, scan and mixed traffic and proposes
experiments only when evidence supports them. Random point reads and block
reuse must be measured by the caller. Recommendations never change options.
The root API records SQL access types and storage deltas. It exposes
`db.Advise()`. The configured MemTable target and L0 trigger inform
recommendations when the observation window contains supporting evidence.
Recommendations are experiments and never change settings automatically.
See [experiments](experiments.md) for controlled comparisons. Cache sizing
and Bloom bits are not configurable through the public API.
