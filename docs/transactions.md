# Transactions

The relational API stages each statement in a private overlay. Autocommit
publishes the overlay in one versioned WAL batch. Sessions support BEGIN,
COMMIT and ROLLBACK. A transaction reads its starting sequence plus its own
staged writes. Commit serializes validation and publication, rejecting keys
changed after the snapshot. SQL schema and range guards also reject relevant
concurrent changes. A failed commit ends the transaction.

This provides snapshot isolation with conservative SQL guards. It does not
provide serializable isolation. Disjoint unguarded writes can exhibit write
skew. A sync error has an uncertain outcome and a complete commit may appear
after recovery. Closing a session or database rolls back pending writes.

Pruning keeps the newest version at or below the oldest live snapshot and
all newer versions. With no live snapshots it retains the current version.
Physical space is reclaimed during storage compaction. Pruning is explicit
through `DB.PruneVersions`.

Point reads binary-search the per-key sequence index and fetch the selected
version from storage. The index changes under the MVCC lock after each
successful write or prune batch and is rebuilt on open. Deleted versions
retain their sequence for conflict detection. Range scans and prefix guards
still traverse storage iterators.
