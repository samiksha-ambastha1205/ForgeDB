package forgedb

import (
	"errors"
	"reflect"
	"testing"

	"forgedb/internal/vfs"
)

func TestSQLInterruptedCommitBoundaries(t *testing.T) {
	for _, mode := range []string{"partial", "sync"} {
		for _, operation := range []string{"catalog", "index", "update", "transaction", "prune"} {
			t.Run(mode+"/"+operation, func(t *testing.T) {
				dir := t.TempDir()
				fs := &faultFS{FS: &vfs.OSFS{}}
				db, err := openWithFS(dir, fs)
				if err != nil {
					t.Fatal(err)
				}
				mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
				mustExec(t, db, "INSERT INTO t VALUES (1,'old'),(2,'old')")
				mustExec(t, db, "CREATE INDEX by_v ON t (v)")
				mustExec(t, db, "UPDATE t SET v = 'base'")
				var s *Session
				if operation == "transaction" {
					s = db.NewSession()
					sessionExec(t, s, "BEGIN")
					sessionExec(t, s, "UPDATE t SET v = 'new'")
				}
				fs.mode = mode
				switch operation {
				case "catalog":
					_, err = db.Exec("CREATE TABLE x (id INT64 PRIMARY KEY)")
				case "index":
					_, err = db.Exec("CREATE INDEX by_id ON t (id)")
				case "update":
					_, err = db.Exec("UPDATE t SET v = 'new'")
				case "transaction":
					_, err = s.Exec("COMMIT")
				case "prune":
					err = db.PruneVersions()
				}
				if !errors.Is(err, errDiskFault) {
					t.Fatalf("expected injected fault, got %v", err)
				}
				closeDB(t, db)
				db = reopenDB(t, dir)
				defer closeDB(t, db)
				if err = db.rel.VerifyTable("t"); err != nil {
					t.Fatal(err)
				}
				rows := mustExec(t, db, "SELECT * FROM t").Rows
				old := [][]any{{int64(1), "base"}, {int64(2), "base"}}
				newRows := [][]any{{int64(1), "new"}, {int64(2), "new"}}
				if !reflect.DeepEqual(rows, old) &&
					!((operation == "update" || operation == "transaction") && reflect.DeepEqual(rows, newRows)) {
					t.Fatalf("partial or lost commit: %#v", rows)
				}
			})
		}
	}
}
