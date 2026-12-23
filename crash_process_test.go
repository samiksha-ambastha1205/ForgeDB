package forgedb

import (
	"errors"
	"os"
	"os/exec"
	"testing"
)

// The helper exits without closing the database or rolling back its session.
func TestProcessExitRecovery(t *testing.T) {
	if dir := os.Getenv("FORGEDB_CRASH_TEST_DIR"); dir != "" {
		db, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
		mustExec(t, db, "INSERT INTO t VALUES (1,'durable')")
		mustExec(t, db, "CREATE INDEX by_v ON t (v)")
		s := db.NewSession()
		sessionExec(t, s, "BEGIN")
		sessionExec(t, s, "INSERT INTO t VALUES (2,'pending')")
		os.Exit(23)
	}
	dir := t.TempDir()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestProcessExitRecovery$")
	cmd.Env = append(os.Environ(), "FORGEDB_CRASH_TEST_DIR="+dir)
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 23 {
		t.Fatalf("helper exit: %v, output %s", err, output)
	}
	db := reopenDB(t, dir)
	defer closeDB(t, db)
	assertRows(t, db, "SELECT * FROM t WHERE v = 'durable'", [][]any{{int64(1), "durable"}})
	assertRows(t, db, "SELECT * FROM t WHERE v = 'pending'", nil)
	if err = db.rel.VerifyTable("t"); err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, "INSERT INTO t VALUES (3,'after')")
}
