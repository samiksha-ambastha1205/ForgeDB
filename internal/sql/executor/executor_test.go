package executor

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"forgedb/internal/relational"
	"forgedb/internal/sql/parser"
)

type testStore map[string][]byte

func (s testStore) Get(k string) ([]byte, bool, error) {
	v, ok := s[k]
	return append([]byte(nil), v...), ok, nil
}
func (s testStore) Scan(prefix string) ([]relational.KV, error) {
	var out []relational.KV
	for k, v := range s {
		if strings.HasPrefix(k, prefix) {
			out = append(out, relational.KV{Key: k, Value: append([]byte(nil), v...)})
		}
	}
	relational.SortKeys(out)
	return out, nil
}
func (s testStore) Apply(ops []relational.Mutation) error {
	for _, op := range ops {
		if op.Delete {
			delete(s, op.Key)
		} else {
			s[op.Key] = append([]byte(nil), op.Value...)
		}
	}
	return nil
}
func run(t *testing.T, db *relational.Database, sql string) (Result, error) {
	t.Helper()
	stmt, err := parser.Parse(sql)
	if err != nil {
		return Result{}, err
	}
	return Execute(db, stmt)
}
func TestSQLWorkflow(t *testing.T) {
	db := relational.Open(testStore{})
	for _, sql := range []string{
		"CREATE TABLE users (id INT64 PRIMARY KEY, name STRING)",
		"INSERT INTO users VALUES (1,'Ada'), (2,'Bob'), (3,NULL)",
		"CREATE INDEX by_name ON users (name)",
	} {
		if _, err := run(t, db, sql); err != nil {
			t.Fatal(sql, err)
		}
	}
	result, err := run(t, db, "EXPLAIN ANALYZE SELECT id FROM users WHERE name = 'Bob'")
	if err != nil || !strings.Contains(result.Plan, "IndexScan") || result.Stats.Index != "by_name" ||
		!reflect.DeepEqual(result.Rows, [][]any{{int64(2)}}) {
		t.Fatalf("%+v %v", result, err)
	}
	result, err = run(t, db, "SELECT * FROM users WHERE id = 1")
	if err != nil || !strings.Contains(result.Plan, "PointLookup") || len(result.Rows) != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	if _, err = run(t, db, "INSERT INTO users VALUES (4,'ok'), (1,'duplicate')"); err == nil {
		t.Fatal("expected duplicate")
	}
	if _, ok, err := db.Get("users", []any{int64(4)}); err != nil || ok {
		t.Fatal("partial statement committed")
	}
	for _, sql := range []string{"UPDATE users SET name = 'Bea' WHERE id = 2", "DELETE FROM users WHERE name IS NULL"} {
		if _, err = run(t, db, sql); err != nil {
			t.Fatal(err)
		}
	}
	if err = db.VerifyTable("users"); err != nil {
		t.Fatal(err)
	}
	result, err = run(t, db, "SELECT id FROM users WHERE name = 'Ada' OR name IS NULL LIMIT 2")
	if err != nil || !reflect.DeepEqual(result.Rows, [][]any{{int64(1)}}) {
		t.Fatalf("%+v %v", result, err)
	}
}
func TestAtomicRollback(t *testing.T) {
	db := relational.Open(testStore{})
	expected := errors.New("abort")
	err := db.Atomic(func(tx *relational.Database) error {
		if err := tx.CreateTable("t", []relational.Column{{Name: "id", Type: relational.Int64}}, []int{0}); err != nil {
			return err
		}
		return expected
	})
	if !errors.Is(err, expected) {
		t.Fatal(err)
	}
	if _, err = db.DescribeTable("t"); err == nil {
		t.Fatal("rollback failed")
	}
}
