package parser

import "testing"

func TestStatements(t *testing.T) {
	for _, sql := range []string{
		"CREATE TABLE users (id INT64 PRIMARY KEY, name STRING NOT NULL)",
		"CREATE UNIQUE INDEX by_name ON users (name)",
		"DROP TABLE users",
		"INSERT INTO users (id,name) VALUES (1,'O''Brien'), (2,NULL)",
		"SELECT id, name FROM users WHERE id >= 2 AND NOT name IS NULL LIMIT 5;",
		"UPDATE users SET name = 'a', id = id + 1 WHERE id = 2",
		"DELETE FROM users WHERE id = 2",
		"EXPLAIN ANALYZE SELECT * FROM users",
		"BEGIN", "COMMIT", "ROLLBACK",
	} {
		if _, err := Parse(sql); err != nil {
			t.Errorf("%s: %v", sql, err)
		}
	}
	for _, sql := range []string{"", "SELECT FROM", "SELECT * FROM t WHERE x =", "INSERT INTO t VALUES ('bad)", "SELECT * FROM t LIMIT -1", "SELECT * FROM t; DROP TABLE t"} {
		if _, err := Parse(sql); err == nil {
			t.Errorf("accepted %q", sql)
		}
	}
}

func TestPrecedence(t *testing.T) {
	s, err := Parse("SELECT * FROM t WHERE NOT a + 2 * 3 > 4 AND b = 1 OR c IS NULL")
	if err != nil {
		t.Fatal(err)
	}
	e := s.Where
	if e.Op != "OR" || e.Left.Op != "AND" || e.Left.Left.Op != "NOT" ||
		e.Left.Left.Right.Op != ">" || e.Left.Left.Right.Left.Op != "+" ||
		e.Left.Left.Right.Left.Right.Op != "*" || e.Right.Op != "IS" {
		t.Fatalf("incorrect precedence: %+v", e)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"SELECT * FROM t", "'", "(((", "INSERT INTO t VALUES (1)"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) { _, _ = Parse(s) })
}
