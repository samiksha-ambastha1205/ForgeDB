// Package lexer tokenizes SQL while retaining source positions.
package lexer

import (
	"fmt"
	"strings"
	"unicode"
)

type Token struct {
	Kind         string
	Text         string
	Line, Column int
}

var keywords = map[string]bool{
	"CREATE": true, "TABLE": true, "INDEX": true, "UNIQUE": true, "ON": true,
	"DROP": true, "INSERT": true, "INTO": true, "VALUES": true, "SELECT": true,
	"FROM": true, "WHERE": true, "LIMIT": true, "UPDATE": true, "SET": true,
	"DELETE": true, "PRIMARY": true, "KEY": true, "NOT": true, "NULL": true,
	"TRUE": true, "FALSE": true, "AND": true, "OR": true, "IS": true,
	"BOOLEAN": true, "INT64": true, "FLOAT64": true, "STRING": true, "BYTES": true,
	"BEGIN": true, "COMMIT": true, "ROLLBACK": true, "EXPLAIN": true, "ANALYZE": true,
}

// Scan returns an EOF token after the last token. Positions count runes.
func Scan(input string) ([]Token, error) {
	r := []rune(input)
	line, col := 1, 1
	var tokens []Token
	advance := func(i int) int {
		if r[i] == '\n' {
			line++
			col = 1
		} else {
			col++
		}
		return i + 1
	}
	for i := 0; i < len(r); {
		if unicode.IsSpace(r[i]) {
			i = advance(i)
			continue
		}
		start, l, c := i, line, col
		add := func(kind, text string) { tokens = append(tokens, Token{kind, text, l, c}) }
		if unicode.IsLetter(r[i]) || r[i] == '_' {
			i = advance(i)
			for i < len(r) && (unicode.IsLetter(r[i]) || unicode.IsDigit(r[i]) || r[i] == '_') {
				i = advance(i)
			}
			text := string(r[start:i])
			upper := strings.ToUpper(text)
			if keywords[upper] {
				add(upper, text)
			} else {
				add("IDENT", strings.ToLower(text))
			}
			continue
		}
		if r[i] >= '0' && r[i] <= '9' {
			i = advance(i)
			for i < len(r) && r[i] >= '0' && r[i] <= '9' {
				i = advance(i)
			}
			kind := "INTEGER"
			if i+1 < len(r) && r[i] == '.' && r[i+1] >= '0' && r[i+1] <= '9' {
				kind = "FLOAT"
				i = advance(i)
				for i < len(r) && r[i] >= '0' && r[i] <= '9' {
					i = advance(i)
				}
			}
			if i < len(r) && (unicode.IsLetter(r[i]) || r[i] == '_') {
				return nil, fmt.Errorf("%d:%d: invalid numeric literal", l, c)
			}
			add(kind, string(r[start:i]))
			continue
		}
		if r[i] == '\'' {
			i = advance(i)
			var value strings.Builder
			closed := false
			for i < len(r) {
				if r[i] == '\'' {
					i = advance(i)
					if i < len(r) && r[i] == '\'' {
						value.WriteRune('\'')
						i = advance(i)
						continue
					}
					closed = true
					break
				}
				value.WriteRune(r[i])
				i = advance(i)
			}
			if !closed {
				return nil, fmt.Errorf("%d:%d: unterminated string", l, c)
			}
			add("STRING_LITERAL", value.String())
			continue
		}
		if strings.ContainsRune("(),;*+-/=<>!", r[i]) {
			i = advance(i)
			if i < len(r) && ((r[start] == '<' && (r[i] == '=' || r[i] == '>')) || ((r[start] == '>' || r[start] == '!') && r[i] == '=')) {
				i = advance(i)
			}
			op := string(r[start:i])
			if op == "!" {
				return nil, fmt.Errorf("%d:%d: unexpected !", l, c)
			}
			add(op, op)
			continue
		}
		return nil, fmt.Errorf("%d:%d: unexpected character %q", l, c, r[i])
	}
	return append(tokens, Token{"EOF", "", line, col}), nil
}
