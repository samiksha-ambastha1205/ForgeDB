package sstable

import (
	"forgedb/internal/cache"
	"forgedb/internal/memtable"
	"forgedb/internal/vfs"
	"testing"
)

func TestReaderUsesSharedBlockCache(t *testing.T) {
	fs := vfs.NewMemFS()
	if err := Create(fs, "cache.sst", []memtable.Item{{Key: "a", Value: []byte("one")}}); err != nil {
		t.Fatal(err)
	}
	c := cache.New(4)
	r, err := OpenWithCache(fs, "cache.sst", c)
	if err != nil {
		t.Fatal(err)
	}
	if _, found, _, err := r.Get("a"); err != nil || !found {
		t.Fatalf("first get: found=%v err=%v", found, err)
	}
	if c.Len() != 1 {
		t.Fatalf("expected one cached block, got %d", c.Len())
	}
	if _, found, _, err := r.Get("a"); err != nil || !found {
		t.Fatalf("second get: found=%v err=%v", found, err)
	}
}
