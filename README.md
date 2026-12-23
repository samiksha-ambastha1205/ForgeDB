# ForgeDB

ForgeDB is a Go LSM-backed relational database with checksummed WAL batches,
immutable SSTables, manifest recovery and a persistent SQL API.

```text
SQL -> parser -> planner/executor -> relational -> MVCC -> LSM
                                                        |
                                WAL / MemTables / L0 -> L1 -> ... -> bottom
                                                        |
                                                   manifest / disk
```

The persistent manager writes and syncs a WAL batch before applying it to the
MemTable. Reads check active and frozen MemTables, then SSTables newest first.
Flush installs a synced table through the manifest. Compaction retains files
that active readers still use. A bounded background worker flushes and
compacts levels. Use `OpenWithMaintenance` to configure level targets and
limits. See [architecture](docs/architecture.md).

## Quick start

Use Go 1.27.5 from the project root. A Go application can open a database with
`forgedb.Open(dir)`, execute one statement with `db.Exec(sql)`, and release
the database with `db.Close()`. Check errors from all three calls.

```go
db, err := forgedb.Open("mydb")
if err != nil { return err }
defer db.Close()
_, err = db.Exec("CREATE TABLE users (id INT64 PRIMARY KEY, name STRING)")
if err != nil { return err }
_, err = db.Exec("INSERT INTO users VALUES (1, 'Ada'), (2, 'Bob')")
if err != nil { return err }
result, err := db.Exec("SELECT name FROM users WHERE id = 1")
if err != nil { return err }
fmt.Println(result.Rows)
```

Use `db.NewSession()` for transactions. Execute `BEGIN`, SQL statements,
then `COMMIT` or `ROLLBACK` through the session. Close the session when done.
A conflicting commit fails and ends the transaction. Retry the whole
transaction with a new snapshot.

```powershell
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
go test ./internal/sql/executor -run TestSQLWorkflow -v
go run ./cmd/forgedb -db .\mydb
go run ./cmd/forgedb -db .\mydb -f .\script.sql
go run ./cmd/forgedb-bench -rows 100 -n 200 -warmup 20 -seed 1 -workload mixed
```

The root integration tests use temporary OS-backed directories, including
reopen and WAL failure cases. The shell accepts semicolon-terminated SQL and
supports .tables, .schema [table], .stats, .advise and .quit. See
[the audit](docs/ROADMAP_AUDIT.md) and [component notes](docs/relational-and-sql.md).

The benchmark command emits JSON for seeded point, scan, write or mixed SQL
workloads on a temporary OS-backed database. Latencies cover measured
operations only. Storage counters include setup and warmup. The command
records the Go version, platform and durability mode. The shared SQL
comparison runner and measured smoke results are described in
[experiments](docs/experiments.md) and [results](results/RESULTS.md).

## Current limitations

- Maintenance targets are configurable. The default uses four levels,
  a 4 MiB MemTable target and bounded frozen and L0 backlogs.
- Map-based MemTables. MVCC point reads use an in-memory sequence index
  reconstructed on open. Range scans still traverse storage iterators.
  Call `db.PruneVersions()` to remove versions no active transaction can see.
- Bloom filters are rebuilt at open and the cache is bounded by entries.
- Sessions provide snapshot isolation with write conflict detection. Disjoint
  writes can exhibit write skew. SQL range scans and schema access use
  additional conservative conflict checks for index and catalog consistency.
- The MVCC namespace is readable by this version alongside legacy keys.
  Older binaries cannot read subsequent versioned writes. Back up before upgrade.
- Windows directory syncing is unsupported. Power-loss durability is unproven.
- Single-process, single-open-instance access only. No directory lock is enforced.
- Each statement is one atomic WAL batch. A sync error has an uncertain
  outcome and may recover as a complete statement. Large statements and
  index backfills must fit the WAL frame limit.

The SQL API records workload observations for `db.Advise()`. Recommendations
suggest controlled experiments and never change settings automatically.
File-read amplification is measured at the storage boundary, including OS
cache hits. Physical device I/O remains unmeasured. Historical filesystem measurements are in
[engineering notes](docs/notes.md).

The [Phase 11 report](docs/phase11.md) covers the MVCC change, measured
results, validation commands and remaining roadmap work.
