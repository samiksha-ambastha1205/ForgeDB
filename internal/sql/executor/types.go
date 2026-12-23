package executor

import (
	"fmt"

	"forgedb/internal/relational"
	"forgedb/internal/sql/parser"
)

// expressionType checks expressions even when the input table is empty.
// NULL is compatible with any operand and propagates through expressions.
func expressionType(e *parser.Expr, cols []relational.Column) (relational.Type, error) {
	if e == nil {
		return relational.Null, nil
	}
	switch e.Kind {
	case "literal":
		switch e.Value.(type) {
		case nil:
			return relational.Null, nil
		case bool:
			return relational.Boolean, nil
		case int64:
			return relational.Int64, nil
		case float64:
			return relational.Float64, nil
		case string:
			return relational.String, nil
		}
	case "column":
		i, err := columnIndex(cols, e.Name)
		if err != nil {
			return relational.Null, err
		}
		return cols[i].Type, nil
	case "unary":
		t, err := expressionType(e.Right, cols)
		if err != nil {
			return relational.Null, err
		}
		switch e.Op {
		case "IS", "IS NOT":
			return relational.Boolean, nil
		case "NOT":
			if t == relational.Null || t == relational.Boolean {
				return relational.Boolean, nil
			}
		case "+", "-":
			if t == relational.Null || t == relational.Int64 || t == relational.Float64 {
				return t, nil
			}
		}
	case "binary":
		a, err := expressionType(e.Left, cols)
		if err != nil {
			return relational.Null, err
		}
		b, err := expressionType(e.Right, cols)
		if err != nil {
			return relational.Null, err
		}
		switch e.Op {
		case "AND", "OR":
			if (a == relational.Null || a == relational.Boolean) && (b == relational.Null || b == relational.Boolean) {
				return relational.Boolean, nil
			}
		case "=", "!=", "<>", "<", "<=", ">", ">=":
			if a == b || a == relational.Null || b == relational.Null {
				return relational.Boolean, nil
			}
		case "+", "-", "*", "/":
			if a == relational.Null {
				a = b
			}
			if b == relational.Null {
				b = a
			}
			if a == b && (a == relational.Null || a == relational.Int64 || a == relational.Float64) {
				return a, nil
			}
		}
	}
	return relational.Null, fmt.Errorf("invalid operands for %s", e.Op)
}
