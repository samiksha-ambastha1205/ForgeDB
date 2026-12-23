package executor

import (
	"bytes"
	"fmt"
	"math"
	"strings"

	"forgedb/internal/relational"
	"forgedb/internal/sql/parser"
)

func columnIndex(cols []relational.Column, name string) (int, error) {
	for i, c := range cols {
		if c.Name == name {
			return i, nil
		}
	}
	return 0, fmt.Errorf("unknown column %s", name)
}

func evaluate(e *parser.Expr, cols []relational.Column, row []any) (any, error) {
	if e == nil {
		return true, nil
	}
	switch e.Kind {
	case "literal":
		return e.Value, nil
	case "column":
		i, err := columnIndex(cols, e.Name)
		if err != nil {
			return nil, err
		}
		return row[i], nil
	case "unary":
		v, err := evaluate(e.Right, cols, row)
		if err != nil {
			return nil, err
		}
		switch e.Op {
		case "IS":
			return v == nil, nil
		case "IS NOT":
			return v != nil, nil
		}
		if v == nil {
			return nil, nil
		}
		switch e.Op {
		case "NOT":
			if b, ok := v.(bool); ok {
				return !b, nil
			}
		case "+":
			switch v.(type) {
			case int64, float64:
				return v, nil
			}
		case "-":
			switch n := v.(type) {
			case int64:
				if n == math.MinInt64 {
					return nil, fmt.Errorf("integer overflow")
				}
				return -n, nil
			case float64:
				return -n, nil
			}
		}
	case "binary":
		a, err := evaluate(e.Left, cols, row)
		if err != nil {
			return nil, err
		}
		b, err := evaluate(e.Right, cols, row)
		if err != nil {
			return nil, err
		}
		if e.Op == "AND" || e.Op == "OR" {
			x, xok := a.(bool)
			y, yok := b.(bool)
			if (a != nil && !xok) || (b != nil && !yok) {
				return nil, fmt.Errorf("boolean operands required")
			}
			if e.Op == "AND" {
				if (xok && !x) || (yok && !y) {
					return false, nil
				}
				if a == nil || b == nil {
					return nil, nil
				}
				return true, nil
			}
			if (xok && x) || (yok && y) {
				return true, nil
			}
			if a == nil || b == nil {
				return nil, nil
			}
			return false, nil
		}
		if a == nil || b == nil {
			return nil, nil
		}
		if e.Op == "+" || e.Op == "-" || e.Op == "*" || e.Op == "/" {
			return arithmetic(e.Op, a, b)
		}
		c, err := compare(a, b)
		if err != nil {
			return nil, err
		}
		switch e.Op {
		case "=":
			return c == 0, nil
		case "!=", "<>":
			return c != 0, nil
		case "<":
			return c < 0, nil
		case "<=":
			return c <= 0, nil
		case ">":
			return c > 0, nil
		case ">=":
			return c >= 0, nil
		}
	}
	return nil, fmt.Errorf("invalid expression %s %s", e.Kind, e.Op)
}

func compare(a, b any) (int, error) {
	switch x := a.(type) {
	case int64:
		if y, ok := b.(int64); ok {
			if x < y {
				return -1, nil
			}
			if x > y {
				return 1, nil
			}
			return 0, nil
		}
	case float64:
		if y, ok := b.(float64); ok && !math.IsNaN(x) && !math.IsNaN(y) {
			if x < y {
				return -1, nil
			}
			if x > y {
				return 1, nil
			}
			return 0, nil
		}
	case string:
		if y, ok := b.(string); ok {
			return strings.Compare(x, y), nil
		}
	case []byte:
		if y, ok := b.([]byte); ok {
			return bytes.Compare(x, y), nil
		}
	case bool:
		if y, ok := b.(bool); ok {
			if x == y {
				return 0, nil
			}
			if !x {
				return -1, nil
			}
			return 1, nil
		}
	}
	return 0, fmt.Errorf("cannot compare %T and %T", a, b)
}

func arithmetic(op string, a, b any) (any, error) {
	switch x := a.(type) {
	case int64:
		y, ok := b.(int64)
		if !ok {
			break
		}
		switch op {
		case "+":
			if (y > 0 && x > math.MaxInt64-y) || (y < 0 && x < math.MinInt64-y) {
				return nil, fmt.Errorf("integer overflow")
			}
			return x + y, nil
		case "-":
			if (y < 0 && x > math.MaxInt64+y) || (y > 0 && x < math.MinInt64+y) {
				return nil, fmt.Errorf("integer overflow")
			}
			return x - y, nil
		case "*":
			if x == math.MinInt64 && y == -1 || y == math.MinInt64 && x == -1 {
				return nil, fmt.Errorf("integer overflow")
			}
			z := x * y
			if y != 0 && z/y != x {
				return nil, fmt.Errorf("integer overflow")
			}
			return z, nil
		case "/":
			if y == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			if x == math.MinInt64 && y == -1 {
				return nil, fmt.Errorf("integer overflow")
			}
			return x / y, nil
		}
	case float64:
		y, ok := b.(float64)
		if !ok {
			break
		}
		switch op {
		case "+":
			return x + y, nil
		case "-":
			return x - y, nil
		case "*":
			return x * y, nil
		case "/":
			if y == 0 {
				return nil, fmt.Errorf("division by zero")
			}
			return x / y, nil
		}
	}
	return nil, fmt.Errorf("invalid arithmetic on %T and %T", a, b)
}

func matches(e *parser.Expr, cols []relational.Column, row []any) (bool, error) {
	v, err := evaluate(e, cols, row)
	if err != nil {
		return false, err
	}
	if v == nil {
		return false, nil
	}
	b, ok := v.(bool)
	if !ok {
		return false, fmt.Errorf("WHERE requires a boolean")
	}
	return b, nil
}
