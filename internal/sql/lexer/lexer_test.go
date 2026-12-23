package lexer

import "testing"

func TestPositionsAndEscapes(t *testing.T) {
	tokens, err := Scan("select\n 'a''b', x <= 12")
	if err != nil {
		t.Fatal(err)
	}
	if tokens[0].Kind != "SELECT" || tokens[1].Text != "a'b" ||
		tokens[1].Line != 2 || tokens[1].Column != 2 || tokens[4].Kind != "<=" {
		t.Fatalf("%+v", tokens)
	}
	for _, s := range []string{"'bad", "12abc", "!"} {
		if _, err := Scan(s); err == nil {
			t.Errorf("accepted %q", s)
		}
	}
}
