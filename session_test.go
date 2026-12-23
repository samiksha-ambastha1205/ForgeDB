package forgedb

import (
	"errors"
	"reflect"
	"testing"

	"forgedb/internal/mvcc"
)

func sessionExec(t *testing.T, s *Session, sql string) Result {
	t.Helper()
	r, err := s.Exec(sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return r
}

func sessionRows(t *testing.T, s *Session, sql string, want [][]any) {
	t.Helper()
	r := sessionExec(t, s, sql)
	if !reflect.DeepEqual(r.Rows, want) {
		t.Fatalf("%s: got %#v, want %#v", sql, r.Rows, want)
	}
}

func TestPersistentSQLTransactions(t *testing.T) {
	dir := t.TempDir()
	db := reopenDB(t, dir)
	mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
	mustExec(t, db, "INSERT INTO t VALUES (1,'old')")
	mustExec(t, db, "CREATE INDEX by_v ON t (v)")
	a, b := db.NewSession(), db.NewSession()
	sessionExec(t, a, "BEGIN")
	sessionExec(t, a, "UPDATE t SET v = 'private' WHERE id = 1")
	sessionRows(t, a, "SELECT * FROM t WHERE v = 'private'", [][]any{{int64(1), "private"}})
	sessionRows(t, b, "SELECT * FROM t", [][]any{{int64(1), "old"}})
	sessionExec(t, b, "UPDATE t SET v = 'other' WHERE id = 1")
	sessionRows(t, a, "SELECT * FROM t", [][]any{{int64(1), "private"}})
	if _, err := a.Exec("COMMIT"); !errors.Is(err, mvcc.ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	sessionExec(t, a, "BEGIN")
	if _, err := a.Exec("INSERT INTO t VALUES (2,'x'),(1,'duplicate')"); err == nil {
		t.Fatal("expected duplicate error")
	}
	sessionRows(t, a, "SELECT * FROM t", [][]any{{int64(1), "other"}})
	sessionExec(t, a, "INSERT INTO t VALUES (2,'committed')")
	sessionExec(t, a, "COMMIT")
	sessionExec(t, b, "BEGIN")
	sessionExec(t, b, "DELETE FROM t")
	sessionExec(t, b, "ROLLBACK")
	sessionExec(t, b, "BEGIN")
	sessionExec(t, b, "INSERT INTO t VALUES (3,'uncommitted')")
	closeDB(t, db)
	db = reopenDB(t, dir)
	defer closeDB(t, db)
	assertRows(t, db, "SELECT * FROM t", [][]any{{int64(1), "other"}, {int64(2), "committed"}})
	if err := db.rel.VerifyTable("t"); err != nil {
		t.Fatal(err)
	}
}

func TestTransactionIndexBackfillConflicts(t *testing.T) {
	for _, first := range []string{"insert", "index"} {
		t.Run(first, func(t *testing.T) {
			db := reopenDB(t, t.TempDir())
			defer closeDB(t, db)
			mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
			mustExec(t, db, "INSERT INTO t VALUES (1,'a')")
			a := db.NewSession()
			defer a.Close()
			sessionExec(t, a, "BEGIN")
			if first == "insert" {
				sessionExec(t, a, "INSERT INTO t VALUES (2,'b')")
				mustExec(t, db, "CREATE INDEX by_v ON t (v)")
			} else {
				sessionExec(t, a, "CREATE INDEX by_v ON t (v)")
				mustExec(t, db, "INSERT INTO t VALUES (2,'b')")
			}
			if _, err := a.Exec("COMMIT"); !errors.Is(err, mvcc.ErrConflict) {
				t.Fatalf("expected conflict, got %v", err)
			}
			if err := db.rel.VerifyTable("t"); err != nil {
				t.Fatal(err)
			}
		})
	}
}
