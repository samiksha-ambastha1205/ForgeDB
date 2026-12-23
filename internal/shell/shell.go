// Package shell runs SQL statements and dot commands against a ForgeDB.
package shell

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"

	"forgedb"
)

type Options struct {
	Interactive bool
	Timing      bool
}

// Run reads semicolon-terminated statements. Interactive mode continues
// after errors; script mode returns the first error.
func Run(db *forgedb.DB, input io.Reader, output, diagnostics io.Writer, options Options) error {
	session := db.NewSession()
	defer session.Close()
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 4096), 16<<20)
	var pending strings.Builder
	quoted := false
	handle := func(err error) error {
		if err == nil {
			return nil
		}
		if !options.Interactive {
			return err
		}
		_, _ = fmt.Fprintln(diagnostics, "error:", err)
		return nil
	}
	for {
		if options.Interactive {
			prompt := "forgedb> "
			if pending.Len() > 0 {
				prompt = "     ... "
			}
			if _, err := fmt.Fprint(output, prompt); err != nil {
				return err
			}
		}
		if !scanner.Scan() {
			break
		}
		line := scanner.Text()
		if pending.Len() == 0 && strings.HasPrefix(strings.TrimSpace(line), ".") {
			quit, err := command(db, strings.TrimSpace(line), output)
			if err = handle(err); err != nil {
				return err
			}
			if quit {
				return nil
			}
			continue
		}
		for i := 0; i < len(line); i++ {
			c := line[i]
			if c == '\'' {
				if quoted && i+1 < len(line) && line[i+1] == '\'' {
					pending.WriteString("''")
					i++
					continue
				}
				quoted = !quoted
			}
			pending.WriteByte(c)
			if c == ';' && !quoted {
				sql := strings.TrimSpace(pending.String())
				pending.Reset()
				if sql == ";" {
					continue
				}
				if err := handle(execute(session, sql, output, options.Timing)); err != nil {
					return err
				}
			}
		}
		if strings.TrimSpace(pending.String()) == "" {
			pending.Reset()
		} else {
			pending.WriteByte('\n')
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(pending.String()) != "" {
		return handle(fmt.Errorf("unfinished statement: expected semicolon"))
	}
	return nil
}

func command(db *forgedb.DB, line string, out io.Writer) (bool, error) {
	args := strings.Fields(line)
	switch args[0] {
	case ".quit":
		if len(args) != 1 {
			return false, fmt.Errorf("usage: .quit")
		}
		return true, nil
	case ".tables":
		if len(args) != 1 {
			return false, fmt.Errorf("usage: .tables")
		}
		names, err := db.Tables()
		if err != nil {
			return false, err
		}
		for _, name := range names {
			if _, err = fmt.Fprintln(out, name); err != nil {
				return false, err
			}
		}
	case ".schema":
		if len(args) > 2 {
			return false, fmt.Errorf("usage: .schema [table]")
		}
		names, err := db.Tables()
		if err != nil {
			return false, err
		}
		if len(args) == 2 {
			names = []string{strings.ToLower(args[1])}
		}
		for _, name := range names {
			table, err := db.Schema(name)
			if err != nil {
				return false, err
			}
			if err = writeJSON(out, table); err != nil {
				return false, err
			}
		}
	case ".stats":
		if len(args) != 1 {
			return false, fmt.Errorf("usage: .stats")
		}
		s, err := db.Metrics()
		if err != nil {
			return false, err
		}
		return false, writeJSON(out, s)
	case ".advise":
		if len(args) != 1 {
			return false, fmt.Errorf("usage: .advise")
		}
		a, err := db.Advise()
		if err != nil {
			return false, err
		}
		return false, writeJSON(out, a)
	default:
		return false, fmt.Errorf("unknown command %s", args[0])
	}
	return false, nil
}

func writeJSON(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func execute(db interface {
	Exec(string) (forgedb.Result, error)
}, sql string, out io.Writer, timing bool) error {
	r, err := db.Exec(sql)
	if err != nil {
		return err
	}
	words := strings.Fields(sql)
	if len(words) > 0 && strings.EqualFold(words[0], "EXPLAIN") {
		if _, err = fmt.Fprint(out, r.Plan); err != nil {
			return err
		}
		if len(words) > 1 && strings.EqualFold(words[1], "ANALYZE") {
			if _, err = fmt.Fprintf(out, "scanned=%d returned=%d index=%s elapsed=%s\n", r.Stats.RowsScanned, r.Stats.RowsReturned, r.Stats.Index, r.Stats.Elapsed); err != nil {
				return err
			}
		}
		return nil
	}
	if r.Columns != nil {
		w := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
		if _, err = fmt.Fprintln(w, strings.Join(r.Columns, "\t")); err != nil {
			return err
		}
		for _, row := range r.Rows {
			values := make([]string, len(row))
			for i, v := range row {
				switch x := v.(type) {
				case nil:
					values[i] = "NULL"
				case []byte:
					values[i] = fmt.Sprintf("%x", x)
				default:
					values[i] = fmt.Sprint(x)
				}
			}
			if _, err = fmt.Fprintln(w, strings.Join(values, "\t")); err != nil {
				return err
			}
		}
		if err = w.Flush(); err != nil {
			return err
		}
		if _, err = fmt.Fprintf(out, "%d rows", len(r.Rows)); err != nil {
			return err
		}
	} else {
		if _, err = fmt.Fprintf(out, "%d rows affected", r.Affected); err != nil {
			return err
		}
	}
	if timing {
		if _, err = fmt.Fprintf(out, " (%s)", r.Stats.Elapsed); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(out)
	return err
}
