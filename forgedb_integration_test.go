package forgedb

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"forgedb/internal/relational"
	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

func mustExec(t *testing.T, db *DB, sql string) Result {
	t.Helper()
	r, err := db.Exec(sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return r
}
func assertRows(t *testing.T, db *DB, sql string, want [][]any) Result {
	t.Helper()
	r := mustExec(t, db, sql)
	if !reflect.DeepEqual(r.Rows, want) {
		t.Fatalf("%s: got %#v want %#v", sql, r.Rows, want)
	}
	return r
}
func closeDB(t *testing.T, db *DB) {
	t.Helper()
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}
func reopenDB(t *testing.T, dir string) *DB {
	t.Helper()
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func TestPersistentSQLLifecycle(t *testing.T) {
	dir := t.TempDir()
	db := reopenDB(t, dir)
	mustExec(t, db, "CREATE TABLE users (id INT64 PRIMARY KEY, name STRING, active BOOLEAN NOT NULL)")
	assertRows(t, db, "SELECT * FROM users", nil)
	mustExec(t, db, "INSERT INTO users VALUES (1,'Ada',TRUE),(2,'Bob',FALSE),(3,NULL,TRUE)")
	mustExec(t, db, "CREATE INDEX by_name ON users (name)")
	mustExec(t, db, "CREATE UNIQUE INDEX unique_active_name ON users (id)")
	r := assertRows(t, db, "SELECT id FROM users WHERE name = 'Bob'", [][]any{{int64(2)}})
	if r.Stats.Index != "by_name" || r.Stats.Access != "IndexScan" {
		t.Fatalf("expected index plan: %+v", r)
	}
	mustExec(t, db, "UPDATE users SET name = 'Bea' WHERE id = 2")
	mustExec(t, db, "DELETE FROM users WHERE id = 1 OR id = 3")
	mustExec(t, db, "INSERT INTO users VALUES (1,'Ann',TRUE)")
	for _, sql := range []string{
		"INSERT INTO users VALUES (1,'duplicate',TRUE)",
		"INSERT INTO users VALUES (4,123,TRUE)",
		"SELECT missing FROM users",
		"SELECT * FROM missing",
		"UPDATE users SET missing = 1",
		"INSERT INTO users VALUES (4,'ok',TRUE),(1,'duplicate',TRUE)",
		"SELECT * FROM users ORDER BY id",
	} {
		if _, err := db.Exec(sql); err == nil {
			t.Fatalf("expected error: %s", sql)
		}
	}
	assertRows(t, db, "SELECT id FROM users WHERE name = 'Bob'", nil)
	if err := db.rel.VerifyTable("users"); err != nil {
		t.Fatal(err)
	}
	// Exercise installed SSTables as well as WAL recovery.
	if err := db.manager.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.manager.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	db = reopenDB(t, dir)
	assertRows(t, db, "SELECT * FROM users", [][]any{{int64(1), "Ann", true}, {int64(2), "Bea", false}})
	r = assertRows(t, db, "SELECT id FROM users WHERE name = 'Bea'", [][]any{{int64(2)}})
	if r.Stats.Index != "by_name" {
		t.Fatal("recovered index not used")
	}
	table, err := db.rel.DescribeTable("users")
	if err != nil || table.SchemaVersion != 1 || len(table.Indexes) != 2 {
		t.Fatalf("%+v %v", table, err)
	}
	mustExec(t, db, "INSERT INTO users VALUES (4,'Cy',TRUE)")
	mustExec(t, db, "UPDATE users SET name = 'Cee' WHERE name = 'Cy'")
	closeDB(t, db)
	db = reopenDB(t, dir)
	defer closeDB(t, db)
	assertRows(t, db, "SELECT id FROM users WHERE name = 'Cee'", [][]any{{int64(4)}})
	if err := db.rel.VerifyTable("users"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Advise(); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "DROP TABLE users")
}

var errDiskFault = errors.New("injected WAL fault")

type faultFS struct {
	vfs.FS
	mode string
}
type faultFile struct {
	vfs.File
	fs *faultFS
}

func (f *faultFS) OpenAppend(name string) (vfs.File, error) {
	file, err := f.FS.OpenAppend(name)
	if err != nil {
		return nil, err
	}
	return &faultFile{File: file, fs: f}, nil
}
func (f *faultFile) Write(p []byte) (int, error) {
	if f.fs.mode == "partial" {
		f.fs.mode = ""
		n, err := f.File.Write(p[:len(p)/2])
		if err != nil {
			return n, err
		}
		return n, errDiskFault
	}
	return f.File.Write(p)
}
func (f *faultFile) Sync() error {
	if f.fs.mode == "sync" {
		f.fs.mode = ""
		if err := f.File.Sync(); err != nil {
			return err
		}
		return errDiskFault
	}
	return f.File.Sync()
}

func TestPersistentStatementFailureRecovery(t *testing.T) {
	for _, mode := range []string{"partial", "sync"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			fs := &faultFS{FS: &vfs.OSFS{}}
			db, err := openWithFS(dir, fs)
			if err != nil {
				t.Fatal(err)
			}
			mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
			mustExec(t, db, "CREATE INDEX by_v ON t (v)")
			fs.mode = mode
			if _, err = db.Exec("INSERT INTO t VALUES (1,'a'),(2,'b')"); !errors.Is(err, errDiskFault) {
				t.Fatalf("expected fault, got %v", err)
			}
			closeDB(t, db)
			db = reopenDB(t, dir)
			defer closeDB(t, db)
			if mode == "partial" {
				assertRows(t, db, "SELECT * FROM t", nil)
			} else {
				// A sync error can leave the entire batch durable.
				assertRows(t, db, "SELECT * FROM t", [][]any{{int64(1), "a"}, {int64(2), "b"}})
			}
			if err := db.rel.VerifyTable("t"); err != nil {
				t.Fatal(err)
			}
			mustExec(t, db, "INSERT INTO t VALUES (3,'c')")
		})
	}
}

func TestPersistentIncompleteWALTail(t *testing.T) {
	dir := t.TempDir()
	db := reopenDB(t, dir)
	mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY)")
	mustExec(t, db, "INSERT INTO t VALUES (1)")
	closeDB(t, db)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "WAL-") && e.Name() > last {
			last = e.Name()
		}
	}
	if last == "" {
		t.Fatal("no WAL")
	}
	f, err := os.OpenFile(filepath.Join(dir, last), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.Write([]byte{0, 0, 0, 0, 'F'})
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("%v %v", err, closeErr)
	}
	db = reopenDB(t, dir)
	assertRows(t, db, "SELECT * FROM t", [][]any{{int64(1)}})
	mustExec(t, db, "INSERT INTO t VALUES (2)")
	closeDB(t, db)
	db = reopenDB(t, dir)
	defer closeDB(t, db)
	assertRows(t, db, "SELECT * FROM t", [][]any{{int64(1)}, {int64(2)}})
}

func TestOpenRejectsInconsistentCatalog(t *testing.T) {
	dir := t.TempDir()
	db := reopenDB(t, dir)
	mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
	mustExec(t, db, "INSERT INTO t VALUES (1,'a')")
	mustExec(t, db, "CREATE INDEX by_v ON t (v)")
	items, err := db.versions.Scan("i|")
	if err != nil {
		t.Fatal(err)
	}
	var key string
	if len(items) > 0 {
		key = items[0].Key
	}
	if key == "" {
		t.Fatal("index missing")
	}
	if err = db.versions.WriteBatch([]storage.BatchOperation{{Key: key, Delete: true}}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	if db, err = Open(dir); err == nil {
		_ = db.Close()
		t.Fatal("opened inconsistent index")
	}
}

func TestPersistentMultiRowFailureRecovery(t *testing.T) {
	for _, tc := range []struct {
		name, sql string
		changed   [][]any
	}{
		{"update", "UPDATE t SET v = 'changed'", [][]any{{int64(1), "changed"}, {int64(2), "changed"}}},
		{"delete", "DELETE FROM t", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			fs := &faultFS{FS: &vfs.OSFS{}}
			db, err := openWithFS(dir, fs)
			if err != nil {
				t.Fatal(err)
			}
			mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
			mustExec(t, db, "INSERT INTO t VALUES (1,'a'),(2,'b')")
			mustExec(t, db, "CREATE INDEX by_v ON t (v)")
			fs.mode = "partial"
			if _, err = db.Exec(tc.sql); !errors.Is(err, errDiskFault) {
				t.Fatalf("expected failure: %v", err)
			}
			closeDB(t, db)
			db = reopenDB(t, dir)
			defer closeDB(t, db)
			assertRows(t, db, "SELECT * FROM t", [][]any{{int64(1), "a"}, {int64(2), "b"}})
			if err = db.rel.VerifyTable("t"); err != nil {
				t.Fatal(err)
			}
			mustExec(t, db, tc.sql)
			assertRows(t, db, "SELECT * FROM t", tc.changed)
			if err = db.rel.VerifyTable("t"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestSQLTypesAndNullsOnEmptyAndPopulatedTables(t *testing.T) {
	db := reopenDB(t, t.TempDir())
	defer closeDB(t, db)
	mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
	for _, sql := range []string{
		"SELECT id FROM t WHERE id = 'wrong'",
		"SELECT id FROM t WHERE id",
		"SELECT id + 'wrong' FROM t",
		"EXPLAIN SELECT missing FROM t",
		"UPDATE t SET v = missing",
		"CREATE TABLE x (id INT64 PRIMARY KEY, v STRING, PRIMARY KEY (id), PRIMARY KEY (v))",
	} {
		if _, err := db.Exec(sql); err == nil {
			t.Errorf("accepted %s", sql)
		}
	}
	mustExec(t, db, "INSERT INTO t VALUES (1,NULL),(2,'x')")
	assertRows(t, db, "SELECT id FROM t WHERE v = NULL", nil)
	assertRows(t, db, "SELECT id FROM t WHERE v IS NULL OR id = 2 AND NOT FALSE", [][]any{{int64(1)}, {int64(2)}})
}

func TestLegacyCatalogMigrationAndVersionRejection(t *testing.T) {
	dir := t.TempDir()
	db := reopenDB(t, dir)
	mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY)")
	mustExec(t, db, "INSERT INTO t VALUES (1)")
	table, err := db.rel.DescribeTable("t")
	if err != nil {
		t.Fatal(err)
	}
	table.SchemaVersion = 0
	data, err := json.Marshal(table)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.versions.WriteBatch([]storage.BatchOperation{
		{Key: "m|format", Delete: true}, {Key: "m|table|t", Value: data},
	}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	db = reopenDB(t, dir)
	assertRows(t, db, "SELECT * FROM t", [][]any{{int64(1)}})
	raw, ok, err := db.versions.Get("m|table|t")
	var migrated relational.Table
	if err != nil || !ok || json.Unmarshal(raw, &migrated) != nil || migrated.SchemaVersion != 1 {
		t.Fatalf("migration failed: %s %v", raw, err)
	}
	migrated.SchemaVersion = 2
	data, err = json.Marshal(migrated)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.versions.WriteBatch([]storage.BatchOperation{{Key: "m|table|t", Value: data}}); err != nil {
		t.Fatal(err)
	}
	closeDB(t, db)
	if db, err = Open(dir); err == nil {
		_ = db.Close()
		t.Fatal("opened unsupported schema version")
	}
}
