package memtable

import (
	"bytes"
	"testing"
)

func TestSetAndGet(t *testing.T) {
	m := New()

	m.Set("name", []byte("ForgeDB"))

	value, ok := m.Get("name")

	if !ok {
		t.Fatal("expected key to exist")
	}

	if !bytes.Equal(value, []byte("ForgeDB")) {
		t.Fatalf("expected ForgeDB, got %s", value)
	}
}

func TestSetUpdatesExistingKey(t *testing.T) {
	m := New()

	m.Set("name", []byte("OldValue"))
	m.Set("name", []byte("NewValue"))

	value, ok := m.Get("name")

	if !ok {
		t.Fatal("expected key to exist")
	}

	if !bytes.Equal(value, []byte("NewValue")) {
		t.Fatalf("expected NewValue, got %s", value)
	}
}

func TestDelete(t *testing.T) {
	m := New()

	m.Set("name", []byte("ForgeDB"))
	m.Delete("name")

	_, ok := m.Get("name")

	if ok {
		t.Fatal("expected deleted key to be unavailable")
	}
}

func TestGetMissingKey(t *testing.T) {
	m := New()

	_, ok := m.Get("unknown")

	if ok {
		t.Fatal("expected missing key to return false")
	}
}
func TestSnapshotSorted(t *testing.T) {
	m := New()

	m.Set("mango", []byte("orange"))
	m.Set("apple", []byte("red"))
	m.Set("banana", []byte("yellow"))
	m.Delete("grape")

	items := m.Snapshot()

	expected := []string{
		"apple",
		"banana",
		"grape",
		"mango",
	}

	if len(items) != len(expected) {
		t.Fatalf("expected %d items, got %d", len(expected), len(items))
	}

	for i, item := range items {
		if item.Key != expected[i] {
			t.Fatalf("position %d: expected %s, got %s",
				i, expected[i], item.Key)
		}
	}

	if !items[2].Deleted {
		t.Fatal("expected grape to retain its tombstone")
	}
}
