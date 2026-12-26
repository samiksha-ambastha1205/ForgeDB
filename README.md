# ForgeDB

**A persistent, LSM-tree-based relational database engine built from scratch in Go.**

ForgeDB implements its own storage engine, write-ahead logging, SSTables, compaction, MVCC transactions and SQL execution layer. It includes a command-line shell and a React-based Studio for exploring queries, inspecting engine metrics and running workload experiments.

![Go](https://img.shields.io/badge/Go-00ADD8?style=flat&logo=go&logoColor=white)
![React](https://img.shields.io/badge/React-20232A?style=flat&logo=react&logoColor=61DAFB)
![TypeScript](https://img.shields.io/badge/TypeScript-3178C6?style=flat&logo=typescript&logoColor=white)
![SQL](https://img.shields.io/badge/SQL-Database_Engine-336791?style=flat)

## Overview

ForgeDB explores how a relational database works beneath the SQL interface, from parsing and executing queries to persisting data on disk and recovering after a crash.

Rather than wrapping an existing database, ForgeDB implements the underlying storage and transaction layers directly.

### Key features

- **LSM-based storage:** MemTables, immutable SSTables, manifests and leveled compaction.
- **Durability and recovery:** Checksummed WAL batches, crash recovery and atomic statement persistence.
- **MVCC transactions:** Snapshot isolation, write conflict detection and explicit transaction sessions.
- **SQL execution:** Custom lexer, parser, planner and executor.
- **Read-path optimization:** Bloom filters, caching and range iterators.
- **Background maintenance:** Automatic flushing, compaction and group commit.
- **ForgeDB Studio:** Interactive SQL editor, database metrics, workload laboratory and performance advisor.
- **Benchmarking:** Reproducible workloads and comparison experiments with SQLite.

## ForgeDB Studio

ForgeDB Studio provides a browser-based interface to the engine.

- Execute SQL queries and inspect results.
- Explore tables and indexes.
- Run transaction workflows.
- Observe storage and execution metrics.
- Run configurable workload experiments.
- Inspect performance recommendations.

## Architecture

```text
        CLI Shell             ForgeDB Studio
            |                       |
            +-----------+-----------+
                        |
                   SQL Interface
                        |
              Lexer -> Parser
                        |
                Planner / Executor
                        |
                 Relational Layer
                        |
                MVCC Transactions
                        |
                  Storage Manager
                        |
          +-------------+-------------+
          |             |             |
         WAL         MemTables     SSTables
                                      |
                              Leveled Compaction
```

The storage manager coordinates persistent writes, reads, flushing and compaction. The manifest tracks the installed storage state across restarts.

### Write path

1. SQL statements are parsed and executed.
2. Changes are encoded into an atomic WAL batch.
3. The WAL batch is written and synced before applying it to the MemTable.
4. MemTables are flushed into immutable SSTables.
5. Background compaction reorganizes SSTables across levels.

### Read path

1. Check active and frozen MemTables.
2. Search relevant SSTables in precedence order.
3. Use Bloom filters and caching to reduce unnecessary reads.
4. Apply MVCC visibility rules when retrieving versioned records.

## Quick start

### Requirements

- Go 1.27.5
- Node.js and npm for ForgeDB Studio

### Run the SQL shell

```powershell
go run ./cmd/forgedb -db .\mydb
```

Example SQL:

```sql
CREATE TABLE users (
    id INT64 PRIMARY KEY,
    name STRING
);

INSERT INTO users VALUES
    (1, 'Ada'),
    (2, 'Bob');

SELECT name FROM users WHERE id = 1;
```

The shell also supports:

```text
.tables
.schema [table]
.stats
.advise
.quit
```

### Run ForgeDB Studio

From the repository root, start the backend:

```powershell
go run ./cmd/forgedb-server
```

In a second terminal:

```powershell
cd studio
npm install
npm run dev
```

Open the local URL printed by Vite.

### Execute a SQL script

```powershell
go run ./cmd/forgedb -db .\mydb -f .\script.sql
```

## Transactions

ForgeDB supports explicit transaction sessions with snapshot isolation and write conflict detection.

```sql
BEGIN;

INSERT INTO users VALUES (3, 'Charlie');

COMMIT;
```

Use `ROLLBACK` to discard a transaction. A conflicting commit fails and ends the transaction; retry the entire transaction with a new snapshot.

## Performance and benchmarking

ForgeDB includes a benchmark runner for seeded point-read, scan, write and mixed workloads.

```powershell
go run ./cmd/forgedb-bench -rows 100 -n 200 -warmup 20 -seed 1 -workload mixed
```

The runner produces JSON results and records the platform, Go version and durability mode.

Measured operation latencies exclude setup and warmup. Storage counters include those phases.

- [Benchmark results](results/RESULTS.md)
- [Benchmark methodology](docs/experiments.md)
- [SQLite comparison summary](results/phase11-sqlite-summary.md)
- [Range scan experiments](results/phase12-range-medians.md)

## Testing and reliability

Run the full Go test suite:

```powershell
go test ./... -count=1
go test -race ./... -count=1
go vet ./...
```

Build the Studio:

```powershell
cd studio
npm run build
```

The repository includes tests covering:

- WAL encoding, checksums and recovery.
- Persistent storage and database reopening.
- Crash-boundary and failure scenarios.
- MVCC transactions and conflict handling.
- SSTable iteration and compaction.
- SQL execution and index consistency.
- Studio API and workload experiments.

## Repository structure

```text
ForgeDB/
├── cmd/
│   ├── forgedb/          # SQL shell
│   ├── forgedb-server/   # Studio backend
│   └── forgedb-bench/    # Benchmark runner
├── internal/
│   ├── wal/              # Write-ahead log
│   ├── memtable/         # In-memory storage
│   ├── sstable/          # Immutable sorted tables
│   ├── storage/          # Storage management and compaction
│   ├── manifest/         # Persistent storage metadata
│   ├── mvcc/             # Transaction and version management
│   ├── relational/       # Relational data layer
│   ├── sql/              # SQL processing
│   ├── bloom/            # Bloom filters
│   ├── cache/            # Caching
│   ├── intelligence/     # Metrics and recommendations
│   └── studioapi/        # Studio API
├── studio/               # React + TypeScript frontend
├── bench/                # Benchmark tooling
├── results/              # Experiment results
└── docs/                  # Architecture and engineering notes
```

## Engineering documentation

- [Architecture](docs/architecture.md)
- [Relational and SQL layers](docs/relational-and-sql.md)
- [Transactions](docs/transactions.md)
- [Engineering decisions](docs/decisions.md)
- [Benchmark experiments](docs/experiments.md)
- [Roadmap audit](docs/ROADMAP_AUDIT.md)

## Design trade-offs and limitations

ForgeDB is an educational systems database, not a production replacement for established database systems.

- Supports single-process, single-open-instance access. Directory locking is not enforced.
- Provides snapshot isolation with write conflict detection, not full serializability.
- Disjoint writes can exhibit write skew.
- MemTables are map-based, and the MVCC point-read index is reconstructed on open.
- Bloom filters are rebuilt at open, and the cache is bounded by entries.
- A WAL sync error has an uncertain outcome; a complete statement may recover.
- Windows directory syncing is unsupported, and power-loss durability remains unproven.
- Older binaries cannot read subsequent versioned writes. Back up before upgrading.

Maintenance targets and limits are configurable through `OpenWithMaintenance`.

## Performance advisor

ForgeDB records workload observations for `db.Advise()`.

The advisor recommends controlled experiments rather than automatically changing engine settings. File-read amplification is measured at the storage boundary, including operating-system cache hits; physical device I/O is not measured.

## Project motivation

ForgeDB was built to understand the engineering trade-offs behind database systems: durability versus write throughput, read amplification, version visibility, compaction and crash recovery.

The project combines a custom Go database engine with an interactive interface for inspecting and experimenting with its behavior.
