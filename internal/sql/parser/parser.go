// Package parser parses ForgeDB's SQL subset into an independent syntax tree.
package parser

import (
	"fmt"
	"strconv"

	"forgedb/internal/sql/lexer"
)

type Expr struct {
	Kind        string
	Value       any
	Name, Op    string
	Left, Right *Expr
}

type Column struct {
	Name, Type           string
	Nullable, PrimaryKey bool
}

type Assignment struct {
	Column string
	Value  *Expr
}

// Statement holds the fields relevant to Kind. Names are case-folded.
type Statement struct {
	Kind, Table, Index string
	Unique, Analyze    bool
	Columns            []Column
	PrimaryKey         []string
	Names              []string
	Projection         []*Expr
	Rows               [][]*Expr
	Assignments        []Assignment
	Where              *Expr
	Limit              *uint64
	Inner              *Statement
}

type parser struct {
	tokens     []lexer.Token
	pos, depth int
}

// Parse accepts one statement and an optional final semicolon.
func Parse(sql string) (*Statement, error) {
	tokens, err := lexer.Scan(sql)
	if err != nil {
		return nil, err
	}
	p := &parser{tokens: tokens}
	stmt, err := p.statement()
	if err != nil {
		return nil, err
	}
	p.take(";")
	if p.peek().Kind != "EOF" {
		return nil, p.error("end of input")
	}
	return stmt, nil
}

func (p *parser) peek() lexer.Token { return p.tokens[p.pos] }
func (p *parser) take(kind string) bool {
	if p.peek().Kind != kind {
		return false
	}
	if kind != "EOF" {
		p.pos++
	}
	return true
}
func (p *parser) error(want string) error {
	t := p.peek()
	return fmt.Errorf("%d:%d: expected %s, got %q (%s)", t.Line, t.Column, want, t.Text, t.Kind)
}
func (p *parser) expect(kind string) error {
	if !p.take(kind) {
		return p.error(kind)
	}
	return nil
}
func (p *parser) name() (string, error) {
	if p.peek().Kind != "IDENT" {
		return "", p.error("identifier")
	}
	name := p.peek().Text
	p.pos++
	return name, nil
}
func (p *parser) names() ([]string, error) {
	var names []string
	for {
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		names = append(names, name)
		if !p.take(",") {
			return names, nil
		}
	}
}
func (p *parser) where(s *Statement) error {
	if p.take("WHERE") {
		e, err := p.expr(1)
		if err != nil {
			return err
		}
		s.Where = e
	}
	return nil
}
func (p *parser) statement() (*Statement, error) {
	kind := p.peek().Kind
	switch kind {
	case "BEGIN", "COMMIT", "ROLLBACK":
		p.pos++
		return &Statement{Kind: kind}, nil
	case "EXPLAIN":
		p.pos++
		s := &Statement{Kind: kind, Analyze: p.take("ANALYZE")}
		if p.peek().Kind == "EXPLAIN" {
			return nil, p.error("statement")
		}
		inner, err := p.statement()
		if err != nil {
			return nil, err
		}
		s.Inner = inner
		return s, nil
	case "CREATE":
		p.pos++
		s := &Statement{Kind: "CREATE"}
		if p.take("TABLE") {
			s.Kind = "CREATE TABLE"
			var err error
			s.Table, err = p.name()
			if err != nil {
				return nil, err
			}
			if err = p.expect("("); err != nil {
				return nil, err
			}
			for {
				if p.take("PRIMARY") {
					if len(s.PrimaryKey) != 0 {
						return nil, p.error("a single primary key definition")
					}
					if err = p.expect("KEY"); err != nil {
						return nil, err
					}
					if err = p.expect("("); err != nil {
						return nil, err
					}
					s.PrimaryKey, err = p.names()
					if err != nil {
						return nil, err
					}
					if err = p.expect(")"); err != nil {
						return nil, err
					}
				} else {
					var col Column
					col.Name, err = p.name()
					if err != nil {
						return nil, err
					}
					switch p.peek().Kind {
					case "BOOLEAN", "INT64", "FLOAT64", "STRING", "BYTES":
						col.Type = p.peek().Kind
						p.pos++
					default:
						return nil, p.error("column type")
					}
					col.Nullable = true
					if p.take("NOT") {
						if err = p.expect("NULL"); err != nil {
							return nil, err
						}
						col.Nullable = false
					}
					if p.take("PRIMARY") {
						if err = p.expect("KEY"); err != nil {
							return nil, err
						}
						col.PrimaryKey = true
						col.Nullable = false
					}
					s.Columns = append(s.Columns, col)
				}
				if !p.take(",") {
					break
				}
			}
			if err = p.expect(")"); err != nil {
				return nil, err
			}
			return s, nil
		}
		s.Unique = p.take("UNIQUE")
		if err := p.expect("INDEX"); err != nil {
			return nil, err
		}
		s.Kind = "CREATE INDEX"
		var err error
		s.Index, err = p.name()
		if err != nil {
			return nil, err
		}
		if err = p.expect("ON"); err != nil {
			return nil, err
		}
		s.Table, err = p.name()
		if err != nil {
			return nil, err
		}
		if err = p.expect("("); err != nil {
			return nil, err
		}
		s.Names, err = p.names()
		if err != nil {
			return nil, err
		}
		if err = p.expect(")"); err != nil {
			return nil, err
		}
		return s, nil
	case "DROP":
		p.pos++
		if err := p.expect("TABLE"); err != nil {
			return nil, err
		}
		name, err := p.name()
		return &Statement{Kind: "DROP TABLE", Table: name}, err
	case "INSERT":
		p.pos++
		if err := p.expect("INTO"); err != nil {
			return nil, err
		}
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		s := &Statement{Kind: kind, Table: name}
		if p.take("(") {
			s.Names, err = p.names()
			if err != nil {
				return nil, err
			}
			if err = p.expect(")"); err != nil {
				return nil, err
			}
		}
		if err = p.expect("VALUES"); err != nil {
			return nil, err
		}
		for {
			if err = p.expect("("); err != nil {
				return nil, err
			}
			var row []*Expr
			for {
				e, err := p.expr(1)
				if err != nil {
					return nil, err
				}
				row = append(row, e)
				if !p.take(",") {
					break
				}
			}
			if err = p.expect(")"); err != nil {
				return nil, err
			}
			s.Rows = append(s.Rows, row)
			if !p.take(",") {
				break
			}
		}
		return s, nil
	case "SELECT":
		p.pos++
		s := &Statement{Kind: kind}
		if p.take("*") {
			s.Projection = append(s.Projection, &Expr{Kind: "star"})
		} else {
			for {
				e, err := p.expr(1)
				if err != nil {
					return nil, err
				}
				s.Projection = append(s.Projection, e)
				if !p.take(",") {
					break
				}
			}
		}
		if err := p.expect("FROM"); err != nil {
			return nil, err
		}
		var err error
		s.Table, err = p.name()
		if err != nil {
			return nil, err
		}
		if err = p.where(s); err != nil {
			return nil, err
		}
		if p.take("LIMIT") {
			if p.peek().Kind != "INTEGER" {
				return nil, p.error("nonnegative integer")
			}
			n, err := strconv.ParseUint(p.peek().Text, 10, 64)
			if err != nil {
				return nil, p.error("64-bit limit")
			}
			p.pos++
			s.Limit = &n
		}
		return s, nil
	case "UPDATE":
		p.pos++
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		s := &Statement{Kind: kind, Table: name}
		if err = p.expect("SET"); err != nil {
			return nil, err
		}
		for {
			name, err := p.name()
			if err != nil {
				return nil, err
			}
			if err = p.expect("="); err != nil {
				return nil, err
			}
			e, err := p.expr(1)
			if err != nil {
				return nil, err
			}
			s.Assignments = append(s.Assignments, Assignment{name, e})
			if !p.take(",") {
				break
			}
		}
		if err = p.where(s); err != nil {
			return nil, err
		}
		return s, nil
	case "DELETE":
		p.pos++
		if err := p.expect("FROM"); err != nil {
			return nil, err
		}
		name, err := p.name()
		if err != nil {
			return nil, err
		}
		s := &Statement{Kind: kind, Table: name}
		if err = p.where(s); err != nil {
			return nil, err
		}
		return s, nil
	default:
		return nil, p.error("SQL statement")
	}
}

func precedence(kind string) int {
	switch kind {
	case "OR":
		return 1
	case "AND":
		return 2
	case "=", "!=", "<>", "<", ">", "<=", ">=", "IS":
		return 3
	case "+", "-":
		return 4
	case "*", "/":
		return 5
	}
	return 0
}

func (p *parser) expr(min int) (*Expr, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > 256 {
		return nil, p.error("shallower expression")
	}
	t := p.peek()
	var left *Expr
	switch t.Kind {
	case "IDENT":
		p.pos++
		left = &Expr{Kind: "column", Name: t.Text}
	case "INTEGER":
		n, err := strconv.ParseInt(t.Text, 10, 64)
		if err != nil {
			return nil, p.error("64-bit integer")
		}
		p.pos++
		left = &Expr{Kind: "literal", Value: n}
	case "FLOAT":
		n, err := strconv.ParseFloat(t.Text, 64)
		if err != nil {
			return nil, p.error("64-bit float")
		}
		p.pos++
		left = &Expr{Kind: "literal", Value: n}
	case "STRING_LITERAL":
		p.pos++
		left = &Expr{Kind: "literal", Value: t.Text}
	case "NULL", "TRUE", "FALSE":
		p.pos++
		var value any
		if t.Kind != "NULL" {
			value = t.Kind == "TRUE"
		}
		left = &Expr{Kind: "literal", Value: value}
	case "(":
		p.pos++
		var err error
		left, err = p.expr(1)
		if err != nil {
			return nil, err
		}
		if err = p.expect(")"); err != nil {
			return nil, err
		}
	case "+", "-", "NOT":
		p.pos++
		binding := 6
		if t.Kind == "NOT" {
			binding = 3
		}
		right, err := p.expr(binding)
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: "unary", Op: t.Kind, Right: right}
	default:
		return nil, p.error("expression")
	}
	for {
		op := p.peek().Kind
		prec := precedence(op)
		if prec < min {
			break
		}
		p.pos++
		if op == "IS" {
			if p.take("NOT") {
				op = "IS NOT"
			}
			if err := p.expect("NULL"); err != nil {
				return nil, err
			}
			left = &Expr{Kind: "unary", Op: op, Right: left}
			continue
		}
		right, err := p.expr(prec + 1)
		if err != nil {
			return nil, err
		}
		left = &Expr{Kind: "binary", Op: op, Left: left, Right: right}
	}
	return left, nil
}
