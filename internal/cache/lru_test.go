package cache

import "testing"

func TestLRUEvictionAndCopySafety(t *testing.T) {
	c := New(2)
	c.Add("a", []byte("one"))
	c.Add("b", []byte("two"))
	got, ok := c.Get("a")
	if !ok {
		t.Fatal("missing a")
	}
	got[0] = 'X'
	c.Add("c", []byte("three"))
	if _, ok := c.Get("b"); ok {
		t.Fatal("b should be evicted")
	}
	if v, ok := c.Get("a"); !ok || string(v) != "one" {
		t.Fatal("cached value mutated")
	}
}
