package storage

import (
	"errors"
	"testing"

	"forgedb/internal/memtable"
	"forgedb/internal/sstable"
	"forgedb/internal/vfs"
)

func TestRotatePreservesData(t *testing.T) {
	fs := vfs.NewMemFS()
	manager := NewManager(fs, "data")

	manager.Put("apple", []byte("red"))
	manager.Put("banana", []byte("yellow"))

	manager.Rotate()

	if manager.FrozenCount() != 1 {
		t.Fatalf("expected 1 frozen memtable, got %d", manager.FrozenCount())
	}

	manager.Put("mango", []byte("green"))

	file, err := manager.FlushOldest()
	if err != nil {
		t.Fatalf("flush failed: %v", err)
	}

	reader, err := sstable.Open(fs, file)
	if err != nil {
		t.Fatal(err)
	}

	value, found, _, err := reader.Get("apple")
	if err != nil || !found || string(value) != "red" {
		t.Fatal("expected apple=red in SSTable")
	}

	// The new active Memtable must remain independent.
	if manager.activeSnapshotContains("mango") != true {
		t.Fatal("new active memtable lost mango")
	}

	if manager.FrozenCount() != 0 {
		t.Fatal("expected frozen memtable to be removed after flush")
	}
}

func (m *Manager) activeSnapshotContains(key string) bool {
	items := m.active.Snapshot()
	for _, item := range items {
		if item.Key == key && !item.Deleted {
			return true
		}
	}
	return false
}

func TestFlushWithoutFrozenMemtable(t *testing.T) {
	manager := NewManager(vfs.NewMemFS(), "data")

	_, err := manager.FlushOldest()

	if !errors.Is(err, ErrNoFrozenMemtable) {
		t.Fatalf("expected ErrNoFrozenMemtable, got %v", err)
	}
}

func TestMultipleRotationsAndFlushes(t *testing.T) {
	fs := vfs.NewMemFS()
	manager := NewManager(fs, "data")

	manager.Put("apple", []byte("red"))
	manager.Rotate()

	manager.Put("banana", []byte("yellow"))
	manager.Rotate()

	manager.Put("mango", []byte("green"))
	manager.Rotate()

	if manager.FrozenCount() != 3 {
		t.Fatalf("expected 3 frozen memtables, got %d", manager.FrozenCount())
	}

	for i := 0; i < 3; i++ {
		if _, err := manager.FlushOldest(); err != nil {
			t.Fatalf("flush %d failed: %v", i, err)
		}
	}

	if manager.FrozenCount() != 0 {
		t.Fatal("expected all frozen memtables to be flushed")
	}

	files := manager.FlushedFiles()
	if len(files) != 3 {
		t.Fatalf("expected 3 flushed files, got %d", len(files))
	}

	expected := []string{
		"data/sstable-000000.sst",
		"data/sstable-000001.sst",
		"data/sstable-000002.sst",
	}

	for i := range expected {
		if files[i] != expected[i] {
			t.Fatalf("file %d: expected %s, got %s",
				i, expected[i], files[i])
		}
	}
}

func TestFailedFlushRetainsFrozenMemtable(t *testing.T) {
	baseFS := vfs.NewMemFS()

	diskErr := errors.New("simulated disk failure")
	fs := failCreateFS{
		FS:  baseFS,
		err: diskErr,
	}

	manager := NewManager(fs, "data")

	manager.Put("apple", []byte("red"))
	manager.Rotate()

	// Attempt to flush the frozen Memtable.
	_, err := manager.FlushOldest()

	if !errors.Is(err, diskErr) {
		t.Fatalf("expected disk error, got: %v", err)
	}

	// Failed flush must not discard the frozen Memtable.
	if manager.FrozenCount() != 1 {
		t.Fatalf("expected 1 frozen memtable, got %d",
			manager.FrozenCount())
	}

	// Active Memtable must still accept new writes.
	manager.Put("mango", []byte("yellow"))

	value, exists := manager.active.Get("mango")
	if !exists || string(value) != "yellow" {
		t.Fatal("active memtable did not preserve new write")
	}
}

// Ensure the test package still uses the same Memtable item type
// as the manager's snapshot and SSTable writer.
var _ = memtable.Item{}

type failCreateFS struct {
	vfs.FS
	err error
}

func (f failCreateFS) Create(name string) (vfs.File, error) {
	return nil, f.err
}
