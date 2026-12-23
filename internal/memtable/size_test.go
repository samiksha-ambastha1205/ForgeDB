package memtable

import "testing"

func TestSizeTracksReplacementsAndTombstones(t *testing.T) {
	m := New()
	m.Set("abc", []byte("12345"))
	if got := m.Size(); got != 8 {
		t.Fatal(got)
	}
	m.Set("abc", []byte("x"))
	if got := m.Size(); got != 4 {
		t.Fatal(got)
	}
	m.Delete("abc")
	m.Delete("xy")
	if got := m.Size(); got != 5 {
		t.Fatal(got)
	}
	m.Set("xy", []byte("123"))
	if got := m.Size(); got != 8 {
		t.Fatal(got)
	}
}
