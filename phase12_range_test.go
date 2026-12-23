package forgedb

import (
	"errors"
	"testing"

	"forgedb/internal/mvcc"
)

func TestPrimaryKeyRangeQueries(t *testing.T) {
	dir := t.TempDir()
	db := reopenDB(t, dir)
	mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
	mustExec(t, db, "INSERT INTO t VALUES (1,'a'),(2,'b'),(3,'c'),(4,'d')")
	for _, tc := range []struct {
		sql  string
		want [][]any
	}{
		{"SELECT id FROM t WHERE id >= 2 AND id <= 3", [][]any{{int64(2)}, {int64(3)}}},
		{"SELECT id FROM t WHERE id > 2 AND id < 4", [][]any{{int64(3)}}},
		{"SELECT id FROM t WHERE id >= 3 AND id > 3 AND id <= 4", [][]any{{int64(4)}}},
		{"SELECT id FROM t WHERE id > 3 AND id < 2", nil},
		{"SELECT id FROM t WHERE id <= 1", [][]any{{int64(1)}}},
		{"SELECT id FROM t WHERE id > 3", [][]any{{int64(4)}}},
	} {
		r := assertRows(t, db, tc.sql, tc.want)
		if r.Stats.Access != "PKRangeScan" {
			t.Fatalf("%s: access %s", tc.sql, r.Stats.Access)
		}
	}
	a := db.NewSession()
	defer a.Close()
	sessionExec(t, a, "BEGIN")
	sessionExec(t, a, "DELETE FROM t WHERE id = 2")
	sessionExec(t, a, "INSERT INTO t VALUES (5,'e')")
	sessionRows(t, a, "SELECT id FROM t WHERE id >= 2 AND id <= 5", [][]any{{int64(3)}, {int64(4)}, {int64(5)}})
	mustExec(t, db, "INSERT INTO t VALUES (6,'f')")
	sessionRows(t, a, "SELECT id FROM t WHERE id >= 5 AND id <= 6", [][]any{{int64(5)}})
	if _, err := a.Exec("COMMIT"); !errors.Is(err, mvcc.ErrConflict) {
		t.Fatalf("expected range conflict, got %v", err)
	}
	closeDB(t, db)
	db = reopenDB(t, dir)
	defer closeDB(t, db)
	assertRows(t, db, "SELECT id FROM t WHERE id >= 2 AND id <= 6", [][]any{{int64(2)}, {int64(3)}, {int64(4)}, {int64(6)}})
}

func TestStringPrimaryKeyRange(t *testing.T) {
	db := reopenDB(t, t.TempDir())
	defer closeDB(t, db)
	mustExec(t, db, "CREATE TABLE t (id STRING PRIMARY KEY)")
	mustExec(t, db, "INSERT INTO t VALUES ('a'),('aa'),('b'),('ba'),('c')")
	r := assertRows(t, db, "SELECT id FROM t WHERE id > 'a' AND id <= 'b'", [][]any{{"aa"}, {"b"}})
	if r.Stats.Access != "PKRangeScan" {
		t.Fatal(r.Stats.Access)
	}
}
