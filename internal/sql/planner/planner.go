// Package planner selects access paths using catalog metadata.
package planner

import (
	"fmt"
	"strings"

	"forgedb/internal/relational"
	"forgedb/internal/sql/parser"
)

type Node struct {
	Kind      string
	Child     *Node
	Index     string
	Key       []any
	Low, High any
}

// Plan keeps the complete predicate as a filter after the access path.
func Plan(stmt *parser.Statement, table relational.Table) *Node {
	access := &Node{Kind: "FullScan"}
	var conditions []*parser.Expr
	var split func(*parser.Expr)
	split = func(e *parser.Expr) {
		if e == nil {
			return
		}
		if e.Kind == "binary" && e.Op == "AND" {
			split(e.Left)
			split(e.Right)
			return
		}
		conditions = append(conditions, e)
	}
	split(stmt.Where)
	// Prefer a primary-key equality to any secondary index.
	if len(table.PrimaryKey) == 1 {
		col := table.Columns[table.PrimaryKey[0]].Name
		for _, e := range conditions {
			if e.Kind == "binary" && e.Left.Kind == "column" && e.Left.Name == col && e.Right.Kind == "literal" && e.Right.Value != nil {
				switch e.Op {
				case "=":
					access = &Node{Kind: "PointLookup", Key: []any{e.Right.Value}}
				case ">=":
					if access.Kind == "FullScan" {
						access = &Node{Kind: "PKRangeScan", Low: e.Right.Value}
					}
				case "<":
					if access.Kind == "FullScan" {
						access = &Node{Kind: "PKRangeScan", High: e.Right.Value}
					}
				}
			}
		}
	}
	if access.Kind != "PointLookup" {
		for _, idx := range table.Indexes {
			for _, e := range conditions {
				if e.Kind == "binary" && e.Op == "=" && e.Left.Kind == "column" &&
					e.Left.Name == table.Columns[idx.Column].Name && e.Right.Kind == "literal" && e.Right.Value != nil {
					access = &Node{Kind: "IndexScan", Index: idx.Name, Low: e.Right.Value}
					goto chosen
				}
			}
		}
	}
chosen:
	if stmt.Where != nil {
		access = &Node{Kind: "Filter", Child: access}
	}
	access = &Node{Kind: "Project", Child: access}
	if stmt.Limit != nil {
		access = &Node{Kind: "Limit", Child: access}
	}
	return access
}

func (n *Node) String() string {
	var b strings.Builder
	for depth := 0; n != nil; depth, n = depth+1, n.Child {
		fmt.Fprintf(&b, "%s%s", strings.Repeat("  ", depth), n.Kind)
		if n.Index != "" {
			fmt.Fprintf(&b, " (%s)", n.Index)
		}
		b.WriteByte('\n')
	}
	return b.String()
}
