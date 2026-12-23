// Package forgedb provides a persistent SQL database backed by the LSM manager.
package forgedb

import (
	"errors"
	"os"
	"sync"
	"time"

	"forgedb/internal/intelligence"
	"forgedb/internal/lsmstore"
	"forgedb/internal/metrics"
	"forgedb/internal/mvcc"
	"forgedb/internal/relational"
	"forgedb/internal/sql/executor"
	"forgedb/internal/sql/parser"
	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

type Result = executor.Result
type Advice = intelligence.Report
type Metrics = metrics.Snapshot
type Table = relational.Table
type MaintenanceOptions = storage.MaintenanceOptions

// DB owns one storage manager and one relational catalog. The directory must
// not be opened by another process or DB instance concurrently.
type DB struct {
	mu            sync.Mutex
	manager       *storage.Manager
	versions      *mvcc.DB
	rel           *relational.Database
	window        *intelligence.Window
	adviceOptions intelligence.Options
	closed        bool
	sessions      map[*Session]bool
}

// Open creates or recovers a database in dir. Catalog and index consistency
// are checked on open before the database is made available.
func Open(dir string) (*DB, error) {
	return openWithFS(dir, &vfs.OSFS{})
}

// OpenWithMaintenance opens a database with explicit maintenance targets.
func OpenWithMaintenance(dir string, options MaintenanceOptions) (*DB, error) {
	return openWithOptions(dir, &vfs.OSFS{}, options)
}

func openWithFS(dir string, fs vfs.FS) (*DB, error) {
	return openWithOptions(dir, fs, MaintenanceOptions{
		MemtableBytes: 4 << 20, MaxFrozen: 2, L0Trigger: 4,
		LevelTargetBytes: []uint64{4 << 20, 4 << 20, 8 << 20, 16 << 20},
		LevelMaxBytes:    []uint64{16 << 20, 64 << 20, 256 << 20, 0},
	})
}

func openWithOptions(dir string, fs vfs.FS, options MaintenanceOptions) (*DB, error) {
	if dir == "" {
		return nil, errors.New("database directory is required")
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	m, err := storage.OpenManager(fs, dir)
	if err != nil {
		return nil, err
	}
	versions, err := mvcc.Open(m)
	if err != nil {
		_ = m.Close()
		return nil, err
	}
	rel := relational.Open(&lsmstore.Store{Versions: versions})
	if err = rel.Initialize(); err != nil {
		_ = m.Close()
		return nil, err
	}
	w, err := intelligence.NewWindow(5*time.Minute, 10*time.Second)
	if err != nil {
		_ = m.Close()
		return nil, err
	}
	if err = m.StartMaintenance(options); err != nil {
		_ = m.Close()
		return nil, err
	}
	return &DB{manager: m, versions: versions, rel: rel, window: w,
		adviceOptions: intelligence.Options{MemtableBytes: options.MemtableBytes, L0Trigger: uint64(options.L0Trigger)},
		sessions:      make(map[*Session]bool)}, nil
}

// Exec executes one autocommit SQL statement.
func (db *DB) Exec(sql string) (Result, error) {
	stmt, err := parser.Parse(sql)
	if err != nil {
		return Result{}, err
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return Result{}, errors.New("database is closed")
	}
	return db.executeLocked(db.rel, stmt)
}

func (db *DB) executeLocked(rel *relational.Database, stmt *parser.Statement) (Result, error) {
	before := db.manager.MetricsSnapshot()
	result, err := executor.Execute(rel, stmt)
	after := db.manager.MetricsSnapshot()
	var l0 uint64
	for _, level := range db.manager.Levels() {
		if level == 0 {
			l0++
		}
	}
	sample, metricErr := intelligence.FromStorage(before, after, l0)
	if metricErr == nil {
		// SQL access counts describe statements. Storage Get calls also include
		// catalog and index lookups, so do not count them as SQL point queries.
		sample.PointReads, sample.IndexReads, sample.Scans, sample.Writes = 0, 0, 0, 0
		if err == nil {
			switch result.Stats.Access {
			case "PointLookup":
				sample.PointReads++
			case "IndexScan":
				sample.IndexReads++
			case "FullScan", "PKRangeScan":
				sample.Scans++
			default:
				if stmt.Kind == "INSERT" || stmt.Kind == "UPDATE" || stmt.Kind == "DELETE" ||
					stmt.Kind == "CREATE TABLE" || stmt.Kind == "CREATE INDEX" || stmt.Kind == "DROP TABLE" {
					sample.Writes++
				}
			}
		}
		intelligence.RecordLatency(&sample, result.Stats.Elapsed)
		_ = db.window.Observe(time.Now(), sample)
	}
	return result, err
}

func (db *DB) Metrics() (Metrics, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return Metrics{}, errors.New("database is closed")
	}
	return db.manager.MetricsSnapshot(), nil
}

// PruneVersions removes obsolete logical versions while preserving active
// snapshots. Physical space is reclaimed by subsequent storage compaction.
func (db *DB) PruneVersions() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return errors.New("database is closed")
	}
	return db.versions.Prune()
}

func (db *DB) Tables() ([]string, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return nil, errors.New("database is closed")
	}
	return db.rel.Tables()
}

func (db *DB) Schema(name string) (Table, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return Table{}, errors.New("database is closed")
	}
	return db.rel.DescribeTable(name)
}

// Advise reports observed SQL workload and storage evidence. Unsupported
// tuning options are left unset, so no setting-specific advice is fabricated.
func (db *DB) Advise() (Advice, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return Advice{}, errors.New("database is closed")
	}
	return db.window.Report(time.Now(), db.adviceOptions), nil
}

func (db *DB) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if db.closed {
		return nil
	}
	db.closed = true
	for session := range db.sessions {
		if session.tx != nil {
			_ = session.tx.Rollback()
			session.tx = nil
		}
		session.closed = true
	}
	db.sessions = nil
	return db.manager.Close()
}
