package storage

import (
	"fmt"
	"forgedb/internal/vfs"
	"strings"
	"testing"
)

func TestIteratorPinsFilesAcrossCompaction(t *testing.T) {
	fs := vfs.NewMemFS()
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for i := 0; i < 200; i++ {
		if err := m.Put(fmt.Sprintf("%04d", i), []byte(strings.Repeat("v", 100))); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	old, err := m.FlushOldest()
	if err != nil {
		t.Fatal(err)
	}
	it, err := m.NewIterator()
	if err != nil {
		t.Fatal(err)
	}
	defer it.Close()
	if _, err = m.Compact(); err != nil {
		t.Fatal(err)
	}
	f, err := fs.Open(old)
	if err != nil {
		t.Fatalf("pinned file removed: %v", err)
	}
	_ = f.Close()
	count := 0
	for it.Next() {
		count++
	}
	if err = it.Error(); err != nil || count != 200 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	if err = it.Close(); err != nil {
		t.Fatal(err)
	}
	if f, err = fs.Open(old); err == nil {
		_ = f.Close()
		t.Fatal("obsolete file retained after close")
	}
}

func TestUnifiedIteratorAcrossStorageLayers(t *testing.T) {
	m := NewManager(vfs.NewMemFS(), "db")
	m.Put("apple", []byte("old"))
	m.Put("banana", []byte("yellow"))
	m.Rotate()
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	m.Put("apple", []byte("new"))
	m.Delete("banana")
	m.Put("cherry", []byte("red"))
	it, err := m.NewIterator()
	if err != nil {
		t.Fatal(err)
	}
	defer it.Close()
	var got []string
	for it.Next() {
		item := it.Item()
		got = append(got, string(item.Key)+"="+string(item.Value))
	}
	if err := it.Error(); err != nil {
		t.Fatal(err)
	}
	want := []string{"apple=new", "cherry=red"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestUnifiedIteratorNewestFrozenAndTombstone(t *testing.T) {
	m := NewManager(vfs.NewMemFS(), "db")
	m.Put("x", []byte("old"))
	m.Put("gone", []byte("older"))
	m.Rotate()
	m.Put("x", []byte("new"))
	m.Delete("gone")
	m.Rotate()
	it, err := m.NewIterator()
	if err != nil {
		t.Fatal(err)
	}
	defer it.Close()
	if !it.Next() || string(it.Item().Key) != "x" || string(it.Item().Value) != "new" {
		t.Fatalf("unexpected first item: %+v", it.Item())
	}
	if it.Next() {
		t.Fatalf("unexpected extra item: %+v", it.Item())
	}
	if err := it.Error(); err != nil {
		t.Fatal(err)
	}
}
