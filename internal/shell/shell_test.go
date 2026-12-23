package shell

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"forgedb"
)

func TestPersistentShellGolden(t *testing.T) {
	dir := t.TempDir()
	db, err := forgedb.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	input, err := os.Open("testdata/workflow.sql")
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	var out, diagnostics bytes.Buffer
	if err = Run(db, input, &out, &diagnostics, Options{}); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/workflow.golden")
	if err != nil {
		t.Fatal(err)
	}
	if out.String() != string(want) || diagnostics.Len() != 0 {
		t.Fatalf("output:\n%s\nerrors: %s", out.String(), diagnostics.String())
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = forgedb.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	out.Reset()
	if err = Run(db, strings.NewReader("SELECT name FROM users;\n"), &out, &diagnostics, Options{}); err != nil {
		t.Fatal(err)
	}
	if out.String() != "name\nO'Brien\n1 rows\n" {
		t.Fatal(out.String())
	}
}

func TestShellErrorsAndCommands(t *testing.T) {
	db, err := forgedb.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var out, diagnostics bytes.Buffer
	if err = Run(db, strings.NewReader("SELECT * FROM missing;"), &out, &diagnostics, Options{}); err == nil {
		t.Fatal("script accepted error")
	}
	if err = Run(db, strings.NewReader("SELECT * FROM missing;\n.quit\n"), &out, &diagnostics, Options{Interactive: true}); err != nil || diagnostics.Len() == 0 {
		t.Fatalf("%v %s", err, diagnostics.String())
	}
	if err = Run(db, strings.NewReader("CREATE TABLE t (id INT64 PRIMARY KEY)"), &out, &diagnostics, Options{}); err == nil {
		t.Fatal("accepted missing semicolon")
	}
	out.Reset()
	if err = Run(db, strings.NewReader("CREATE TABLE t (id INT64 PRIMARY KEY);\n.schema t\n.stats\n.advise\n"), &out, &diagnostics, Options{}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "SchemaVersion") || !strings.Contains(out.String(), "Workload") {
		t.Fatal(out.String())
	}
}
