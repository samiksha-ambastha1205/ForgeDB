package sstable

import (
	"bytes"
	"fmt"
	"testing"

	"forgedb/internal/memtable"
	"forgedb/internal/vfs"
)

func TestBlockSSTableRoundTrip(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "banana", Value: []byte("yellow")},
		{Key: "carrot", Value: []byte("orange")},
		{Key: "date", Value: []byte("brown")},
	}

	if err := Create(fs, "test.sst", items); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "test.sst")
	if err != nil {
		t.Fatal(err)
	}

	for _, item := range items {
		value, found, deleted, err := reader.Get(item.Key)
		if err != nil {
			t.Fatal(err)
		}
		if !found || deleted || !bytes.Equal(value, item.Value) {
			t.Fatalf("incorrect result for %s", item.Key)
		}
	}
}

func TestBlockSSTableMultipleBlocks(t *testing.T) {
	fs := vfs.NewMemFS()

	items := make([]memtable.Item, 0, 300)
	for i := 0; i < 300; i++ {
		items = append(items, memtable.Item{
			Key:   fmt.Sprintf("key-%04d", i),
			Value: bytes.Repeat([]byte("x"), 100),
		})
	}

	if err := Create(fs, "many.sst", items); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "many.sst")
	if err != nil {
		t.Fatal(err)
	}

	for _, index := range []int{0, 20, 45, 100, 150, 200, 299} {
		key := items[index].Key

		value, found, deleted, err := reader.Get(key)
		if err != nil {
			t.Fatalf("Get(%s): %v", key, err)
		}
		if !found || deleted || !bytes.Equal(value, items[index].Value) {
			t.Fatalf("incorrect result for %s", key)
		}
	}
}

func TestBlockSSTableTombstone(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "alpha", Value: []byte("one")},
		{Key: "beta", Deleted: true},
		{Key: "gamma", Value: []byte("three")},
	}

	if err := Create(fs, "deleted.sst", items); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "deleted.sst")
	if err != nil {
		t.Fatal(err)
	}

	value, found, deleted, err := reader.Get("beta")
	if err != nil {
		t.Fatal(err)
	}
	if !found || !deleted || len(value) != 0 {
		t.Fatalf("expected tombstone, got value=%q found=%v deleted=%v",
			value, found, deleted)
	}
}

func TestBlockSSTableMissingKey(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "alpha", Value: []byte("one")},
		{Key: "gamma", Value: []byte("three")},
	}

	if err := Create(fs, "missing.sst", items); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "missing.sst")
	if err != nil {
		t.Fatal(err)
	}

	_, found, _, err := reader.Get("beta")
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("expected missing key")
	}
}

func TestBlockSSTableOversizedRecord(t *testing.T) {
	fs := vfs.NewMemFS()

	largeValue := bytes.Repeat([]byte("z"), 10*1024)
	items := []memtable.Item{
		{Key: "large", Value: largeValue},
		{Key: "next", Value: []byte("value")},
	}

	if err := Create(fs, "large.sst", items); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "large.sst")
	if err != nil {
		t.Fatal(err)
	}

	value, found, _, err := reader.Get("large")
	if err != nil {
		t.Fatal(err)
	}
	if !found || !bytes.Equal(value, largeValue) {
		t.Fatal("oversized record was not preserved")
	}
}

func TestBlockSSTableEmpty(t *testing.T) {
	fs := vfs.NewMemFS()

	if err := Create(fs, "empty.sst", nil); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "empty.sst")
	if err != nil {
		t.Fatal(err)
	}

	_, found, _, err := reader.Get("anything")
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("empty SSTable should not contain keys")
	}
}
