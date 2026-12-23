package sstable

import (
	"fmt"
	"testing"

	"forgedb/internal/memtable"
	"forgedb/internal/vfs"
)

func createTestTable(
	t *testing.T,
	fs vfs.FS,
	path string,
	items []memtable.Item,
) *Reader {
	t.Helper()

	if err := Create(fs, path, items); err != nil {
		t.Fatalf("Create(%s): %v", path, err)
	}

	reader, err := Open(fs, path)
	if err != nil {
		t.Fatalf("Open(%s): %v", path, err)
	}
	return reader
}

func collectItems(t *testing.T, iterator Iterator) []Item {
	t.Helper()
	defer iterator.Close()

	var result []Item
	for iterator.Next() {
		result = append(result, iterator.Item())
	}

	if err := iterator.Error(); err != nil {
		t.Fatalf("iterator error: %v", err)
	}
	return result
}

func TestBlockIterator(t *testing.T) {
	fs := vfs.NewMemFS()
	reader := createTestTable(t, fs, "block.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "banana", Value: []byte("yellow")},
	})

	iterator, err := reader.NewBlockIterator(0)
	if err != nil {
		t.Fatal(err)
	}
	defer iterator.Close()

	var keys []string
	for iterator.Next() {
		keys = append(keys, string(iterator.Item().Key))
	}

	if err := iterator.Error(); err != nil {
		t.Fatal(err)
	}

	if len(keys) != 2 || keys[0] != "apple" || keys[1] != "banana" {
		t.Fatalf("unexpected block iteration: %v", keys)
	}
}

func TestTableIteratorAcrossBlocks(t *testing.T) {
	fs := vfs.NewMemFS()

	var input []memtable.Item
	for i := 0; i < 30; i++ {
		input = append(input, memtable.Item{
			Key:   fmt.Sprintf("key-%03d", i),
			Value: make([]byte, 300),
		})
	}

	reader := createTestTable(t, fs, "multiple.sst", input)

	if len(reader.index) < 2 {
		t.Fatal("test data should produce multiple blocks")
	}

	items := collectItems(t, reader.NewIterator())

	if len(items) != len(input) {
		t.Fatalf("expected %d items, got %d", len(input), len(items))
	}

	for i, item := range items {
		expected := fmt.Sprintf("key-%03d", i)
		if string(item.Key) != expected {
			t.Fatalf("item %d: expected %q, got %q", i, expected, item.Key)
		}
	}
}

func TestTableIteratorEmptyTable(t *testing.T) {
	fs := vfs.NewMemFS()
	reader := createTestTable(t, fs, "empty.sst", nil)

	items := collectItems(t, reader.NewIterator())
	if len(items) != 0 {
		t.Fatalf("expected empty result, got %d items", len(items))
	}
}

func TestMergeIteratorSortedOutput(t *testing.T) {
	fs := vfs.NewMemFS()

	newer := createTestTable(t, fs, "newer.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "grape", Value: []byte("purple")},
	})

	older := createTestTable(t, fs, "older.sst", []memtable.Item{
		{Key: "banana", Value: []byte("yellow")},
		{Key: "mango", Value: []byte("orange")},
	})

	merged := NewMergeIterator(
		newer.NewIterator(),
		older.NewIterator(),
	)

	items := collectItems(t, merged)

	expected := []string{"apple", "banana", "grape", "mango"}
	if len(items) != len(expected) {
		t.Fatalf("expected %d items, got %d", len(expected), len(items))
	}

	for i, item := range items {
		if string(item.Key) != expected[i] {
			t.Fatalf("position %d: expected %q, got %q",
				i, expected[i], item.Key)
		}
	}
}

func TestMergeIteratorNewestVersionWins(t *testing.T) {
	fs := vfs.NewMemFS()

	newer := createTestTable(t, fs, "newer.sst", []memtable.Item{
		{Key: "apple", Value: []byte("green")},
		{Key: "banana", Value: []byte("blue")},
	})

	older := createTestTable(t, fs, "older.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "banana", Value: []byte("yellow")},
	})

	items := collectItems(t, NewMergeIterator(
		newer.NewIterator(),
		older.NewIterator(),
	))

	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}

	if string(items[0].Value) != "green" {
		t.Fatalf("expected newest apple value green, got %q", items[0].Value)
	}
	if string(items[1].Value) != "blue" {
		t.Fatalf("expected newest banana value blue, got %q", items[1].Value)
	}
}

func TestMergeIteratorTombstoneHidesOlderValue(t *testing.T) {
	fs := vfs.NewMemFS()

	newer := createTestTable(t, fs, "newer.sst", []memtable.Item{
		{Key: "apple", Deleted: true},
		{Key: "banana", Value: []byte("blue")},
	})

	older := createTestTable(t, fs, "older.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "banana", Value: []byte("yellow")},
		{Key: "cherry", Value: []byte("red")},
	})

	items := collectItems(t, NewMergeIterator(
		newer.NewIterator(),
		older.NewIterator(),
	))

	if len(items) != 2 {
		t.Fatalf("expected 2 visible items, got %d", len(items))
	}

	if string(items[0].Key) != "banana" ||
		string(items[0].Value) != "blue" {
		t.Fatalf("unexpected banana result: %+v", items[0])
	}

	if string(items[1].Key) != "cherry" {
		t.Fatalf("expected cherry, got %q", items[1].Key)
	}
}

func TestMergeIteratorWithEmptySource(t *testing.T) {
	fs := vfs.NewMemFS()

	empty := createTestTable(t, fs, "empty.sst", nil)
	nonEmpty := createTestTable(t, fs, "data.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
	})

	items := collectItems(t, NewMergeIterator(
		empty.NewIterator(),
		nonEmpty.NewIterator(),
	))

	if len(items) != 1 || string(items[0].Key) != "apple" {
		t.Fatalf("unexpected merged output: %+v", items)
	}
}
