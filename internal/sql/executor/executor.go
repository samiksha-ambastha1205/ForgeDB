// Package executor runs parsed statements against the relational API.
package executor

import (
	"fmt"
	"time"

	"forgedb/internal/relational"
	"forgedb/internal/sql/parser"
	"forgedb/internal/sql/planner"
)

type Stats struct {
	RowsScanned, RowsReturned uint64
	Index                     string
	Access                    string
	Elapsed                   time.Duration
}
type Result struct {
	Columns  []string
	Rows     [][]any
	Affected int
	Plan     string
	Stats    Stats
}

type iterator interface{ Next() ([]any, bool, error) }
type source struct {
	rows  [][]any
	pos   int
	stats *Stats
}

func (s *source) Next() ([]any, bool, error) {
	if s.pos == len(s.rows) {
		return nil, false, nil
	}
	row := s.rows[s.pos]
	s.pos++
	s.stats.RowsScanned++
	return row, true, nil
}

type filter struct {
	child iterator
	expr  *parser.Expr
	cols  []relational.Column
}

func (f *filter) Next() ([]any, bool, error) {
	for {
		row, ok, err := f.child.Next()
		if err != nil || !ok {
			return nil, ok, err
		}
		match, err := matches(f.expr, f.cols, row)
		if err != nil {
			return nil, false, err
		}
		if match {
			return row, true, nil
		}
	}
}

type project struct {
	child iterator
	exprs []*parser.Expr
	cols  []relational.Column
}

func (p *project) Next() ([]any, bool, error) {
	row, ok, err := p.child.Next()
	if err != nil || !ok {
		return nil, ok, err
	}
	out := make([]any, len(p.exprs))
	for i, e := range p.exprs {
		out[i], err = evaluate(e, p.cols, row)
		if err != nil {
			return nil, false, err
		}
	}
	return out, true, nil
}

type limit struct {
	child     iterator
	remaining uint64
}

func (l *limit) Next() ([]any, bool, error) {
	if l.remaining == 0 {
		return nil, false, nil
	}
	row, ok, err := l.child.Next()
	if ok {
		l.remaining--
	}
	return row, ok, err
}

func validateExpr(e *parser.Expr, cols []relational.Column) error {
	_, err := expressionType(e, cols)
	return err
}

func validateWhere(e *parser.Expr, cols []relational.Column) error {
	if e == nil {
		return nil
	}
	typ, err := expressionType(e, cols)
	if err != nil {
		return err
	}
	if typ != relational.Boolean && typ != relational.Null {
		return fmt.Errorf("WHERE requires a boolean")
	}
	return nil
}

// Execute executes one statement atomically. EXPLAIN ANALYZE executes SELECT.
func Execute(db *relational.Database, stmt *parser.Statement) (result Result, err error) {
	start := time.Now()
	defer func() { result.Stats.Elapsed = time.Since(start) }()
	err = db.Atomic(func(tx *relational.Database) error {
		return execute(tx, stmt, &result)
	})
	return result, err
}

func execute(db *relational.Database, s *parser.Statement, out *Result) error {
	switch s.Kind {
	case "EXPLAIN":
		if s.Inner == nil || s.Inner.Kind != "SELECT" {
			return fmt.Errorf("EXPLAIN requires SELECT")
		}
		t, err := db.DescribeTable(s.Inner.Table)
		if err != nil {
			return err
		}
		if err = validateSelect(s.Inner, t); err != nil {
			return err
		}
		out.Plan = planner.Plan(s.Inner, t).String()
		if s.Analyze {
			return execute(db, s.Inner, out)
		}
		return nil
	case "CREATE TABLE":
		cols := make([]relational.Column, len(s.Columns))
		var pk []int
		for i, c := range s.Columns {
			types := map[string]relational.Type{"BOOLEAN": relational.Boolean, "INT64": relational.Int64, "FLOAT64": relational.Float64, "STRING": relational.String, "BYTES": relational.Bytes}
			typ, ok := types[c.Type]
			if !ok {
				return fmt.Errorf("unknown type %s", c.Type)
			}
			cols[i] = relational.Column{Name: c.Name, Type: typ, Nullable: c.Nullable}
			if c.PrimaryKey {
				pk = append(pk, i)
			}
		}
		if len(s.PrimaryKey) > 0 {
			if len(pk) > 0 {
				return fmt.Errorf("multiple primary key definitions")
			}
			for _, name := range s.PrimaryKey {
				i, err := columnIndex(cols, name)
				if err != nil {
					return err
				}
				pk = append(pk, i)
				cols[i].Nullable = false
			}
		}
		if len(pk) > 1 && len(s.PrimaryKey) == 0 {
			return fmt.Errorf("use a table-level PRIMARY KEY for composite keys")
		}
		return db.CreateTable(s.Table, cols, pk)
	case "DROP TABLE":
		return db.DropTable(s.Table)
	case "CREATE INDEX":
		if len(s.Names) != 1 {
			return fmt.Errorf("indexes require one column")
		}
		return db.CreateIndex(s.Table, s.Index, s.Names[0], s.Unique)
	case "SELECT":
		return selectRows(db, s, out)
	case "INSERT", "UPDATE", "DELETE":
		t, err := db.DescribeTable(s.Table)
		if err != nil {
			return err
		}
		if s.Kind == "INSERT" {
			for _, exprs := range s.Rows {
				row := make([]any, len(t.Columns))
				names := s.Names
				if len(names) == 0 {
					for _, c := range t.Columns {
						names = append(names, c.Name)
					}
				}
				if len(names) != len(exprs) {
					return fmt.Errorf("insert column count mismatch")
				}
				seen := map[int]bool{}
				for n, name := range names {
					i, err := columnIndex(t.Columns, name)
					if err != nil {
						return err
					}
					if seen[i] {
						return fmt.Errorf("duplicate column %s", name)
					}
					seen[i] = true
					if err := validateExpr(exprs[n], nil); err != nil {
						return err
					}
					row[i], err = evaluate(exprs[n], nil, nil)
					if err != nil {
						return err
					}
				}
				if err := db.Insert(s.Table, row); err != nil {
					return err
				}
				out.Affected++
			}
			return nil
		}
		if err := validateWhere(s.Where, t.Columns); err != nil {
			return err
		}
		indices := make([]int, len(s.Assignments))
		seen := map[int]bool{}
		for n, a := range s.Assignments {
			i, err := columnIndex(t.Columns, a.Column)
			if err != nil {
				return err
			}
			if seen[i] {
				return fmt.Errorf("duplicate assignment")
			}
			seen[i] = true
			indices[n] = i
			if err := validateExpr(a.Value, t.Columns); err != nil {
				return err
			}
		}
		rows, err := db.ScanAll(s.Table)
		if err != nil {
			return err
		}
		for _, row := range rows {
			ok, err := matches(s.Where, t.Columns, row)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			pk := make([]any, len(t.PrimaryKey))
			for i, c := range t.PrimaryKey {
				pk[i] = row[c]
			}
			if s.Kind == "DELETE" {
				err = db.Delete(s.Table, pk)
			} else {
				newRow := append([]any(nil), row...)
				for i, a := range s.Assignments {
					newRow[indices[i]], err = evaluate(a.Value, t.Columns, row)
					if err != nil {
						return err
					}
				}
				err = db.Update(s.Table, pk, newRow)
			}
			if err != nil {
				return err
			}
			out.Affected++
		}
		return nil
	default:
		return fmt.Errorf("unsupported statement %s", s.Kind)
	}
}

func validateSelect(s *parser.Statement, t relational.Table) error {
	if err := validateWhere(s.Where, t.Columns); err != nil {
		return err
	}
	for _, e := range s.Projection {
		if e.Kind != "star" {
			if err := validateExpr(e, t.Columns); err != nil {
				return err
			}
		}
	}
	return nil
}

func selectRows(db *relational.Database, s *parser.Statement, out *Result) error {
	t, err := db.DescribeTable(s.Table)
	if err != nil {
		return err
	}
	if err = validateSelect(s, t); err != nil {
		return err
	}
	exprs := s.Projection
	if len(exprs) == 1 && exprs[0].Kind == "star" {
		exprs = nil
		for _, c := range t.Columns {
			exprs = append(exprs, &parser.Expr{Kind: "column", Name: c.Name})
		}
	}
	for _, e := range exprs {
		if err = validateExpr(e, t.Columns); err != nil {
			return err
		}
		name := e.Name
		if name == "" {
			name = "expression"
		}
		out.Columns = append(out.Columns, name)
	}
	plan := planner.Plan(s, t)
	out.Plan = plan.String()
	access := plan
	for access.Child != nil {
		access = access.Child
	}
	out.Stats.Access = access.Kind
	var rows [][]any
	switch access.Kind {
	case "PointLookup":
		var row []any
		var ok bool
		row, ok, err = db.Get(s.Table, access.Key)
		if ok {
			rows = append(rows, row)
		}
	case "PKRangeScan":
		var lo, hi []any
		if access.Low != nil {
			lo = []any{access.Low}
		}
		if access.High != nil {
			hi = []any{access.High}
		}
		rows, err = db.ScanWithBounds(s.Table, lo, hi, access.LowExclusive, access.HighInclusive)
	case "IndexScan":
		out.Stats.Index = access.Index
		rows, err = db.IndexLookup(s.Table, access.Index, access.Low)
	default:
		rows, err = db.ScanAll(s.Table)
	}
	if err != nil {
		return err
	}
	var it iterator = &source{rows: rows, stats: &out.Stats}
	if s.Where != nil {
		it = &filter{child: it, expr: s.Where, cols: t.Columns}
	}
	it = &project{child: it, exprs: exprs, cols: t.Columns}
	if s.Limit != nil {
		it = &limit{child: it, remaining: *s.Limit}
	}
	for {
		row, ok, err := it.Next()
		if err != nil {
			return err
		}
		if !ok {
			break
		}
		out.Rows = append(out.Rows, row)
		out.Stats.RowsReturned++
	}
	return nil
}
