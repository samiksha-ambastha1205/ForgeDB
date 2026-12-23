package storage

import (
	"bytes"
	"testing"

	"forgedb/internal/vfs"
)

func TestGetAcrossStorageLayers(t *testing.T) {
	fs := vfs.NewMemFS()
	m := NewManager(fs, "db")

	// First version reaches SSTable 1.
	m.Put("name", []byte("Alice"))
	m.Rotate()

	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	// Second version reaches SSTable 2.
	m.Put("name", []byte("Bob"))
	m.Rotate()

	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	// Newest version remains in the active Memtable.
	m.Put("name", []byte("Charlie"))

	value, found, err := m.Get("name")
	if err != nil {
		t.Fatal(err)
	}

	if !found {
		t.Fatal("expected key to be found")
	}

	if !bytes.Equal(value, []byte("Charlie")) {
		t.Fatalf("expected Charlie, got %s", value)
	}
}

func TestGetFromFrozenMemtable(t *testing.T) {
	fs := vfs.NewMemFS()
	m := NewManager(fs, "db")

	m.Put("name", []byte("Alice"))
	m.Rotate()

	// The key is now in a frozen Memtable.
	value, found, err := m.Get("name")
	if err != nil {
		t.Fatal(err)
	}

	if !found || !bytes.Equal(value, []byte("Alice")) {
		t.Fatalf("expected Alice, got %s (found=%v)", value, found)
	}
}

func TestGetFrozenMemtableOverridesSSTable(t *testing.T) {
	fs := vfs.NewMemFS()
	m := NewManager(fs, "db")

	m.Put("name", []byte("Alice"))
	m.Rotate()

	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	m.Put("name", []byte("Bob"))
	m.Rotate()

	value, found, err := m.Get("name")
	if err != nil {
		t.Fatal(err)
	}

	if !found || !bytes.Equal(value, []byte("Bob")) {
		t.Fatalf("expected Bob, got %s (found=%v)", value, found)
	}
}

func TestGetTombstoneHidesSSTableValue(t *testing.T) {
	fs := vfs.NewMemFS()
	m := NewManager(fs, "db")

	m.Put("name", []byte("Alice"))
	m.Rotate()

	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	// Delete the key in the newer active Memtable.
	m.Delete("name")

	value, found, err := m.Get("name")
	if err != nil {
		t.Fatal(err)
	}

	if found {
		t.Fatalf("deleted key should not be found, got %s", value)
	}
}

func TestGetFrozenTombstoneHidesSSTableValue(t *testing.T) {
	fs := vfs.NewMemFS()
	m := NewManager(fs, "db")

	m.Put("name", []byte("Alice"))
	m.Rotate()

	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	// Tombstone moves into a frozen Memtable.
	m.Delete("name")
	m.Rotate()

	value, found, err := m.Get("name")
	if err != nil {
		t.Fatal(err)
	}

	if found {
		t.Fatalf("deleted key should not be found, got %s", value)
	}
}

func TestGetMissingKey(t *testing.T) {
	fs := vfs.NewMemFS()
	m := NewManager(fs, "db")

	value, found, err := m.Get("missing")
	if err != nil {
		t.Fatal(err)
	}

	if found {
		t.Fatalf("expected missing key, got %s", value)
	}
}
