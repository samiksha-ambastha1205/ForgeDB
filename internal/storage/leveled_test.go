package storage

import (
	"fmt"
	"reflect"
	"testing"

	"forgedb/internal/vfs"
)

func flushTestTable(t *testing.T, m *Manager) {
	t.Helper()
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
}

func TestLeveledCompactionPreservesReadPrecedence(t *testing.T) {
	dir := t.TempDir()
	m, err := OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	put := func(k, v string) {
		t.Helper()
		if err := m.Put(k, []byte(v)); err != nil {
			t.Fatal(err)
		}
	}
	put("a", "old")
	put("c", "untouched")
	put("z", "far")
	flushTestTable(t, m)
	if err = m.CompactLevel0(1, 3); err != nil {
		t.Fatal(err)
	}
	if len(m.FlushedFiles()) != 3 {
		t.Fatal("expected split L1 outputs")
	}
	if err = m.Delete("a"); err != nil {
		t.Fatal(err)
	}
	put("b", "middle")
	flushTestTable(t, m)
	put("a", "new")
	flushTestTable(t, m)
	it, err := m.NewIterator()
	if err != nil {
		t.Fatal(err)
	}
	if err = m.CompactLevel0(1, 5); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for it.Next() {
		item := it.Item()
		seen[string(item.Key)] = string(item.Value)
	}
	if err = it.Error(); err != nil {
		t.Fatal(err)
	}
	if err = it.Close(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"a": "new", "b": "middle", "c": "untouched", "z": "far"}
	if !reflect.DeepEqual(seen, want) {
		t.Fatalf("pinned iterator: %v", seen)
	}
	check := func() {
		t.Helper()
		for k, v := range want {
			got, ok, err := m.Get(k)
			if err != nil || !ok || string(got) != v {
				t.Fatalf("%s: %q %v %v", k, got, ok, err)
			}
		}
	}
	check()
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	check()
	if err = m.CompactLevel0(1, 4); err != nil {
		t.Fatal(err)
	}
	check()
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLeveledCompactionKeepsDeletesAndUnselectedTables(t *testing.T) {
	dir := t.TempDir()
	m, err := OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 8; round++ {
		for i := 0; i < 8; i++ {
			key := fmt.Sprintf("k%d", i)
			if round%2 == 1 && i%2 == 0 {
				err = m.Delete(key)
			} else {
				err = m.Put(key, []byte(fmt.Sprintf("%d", round)))
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		flushTestTable(t, m)
		if round%2 == 1 {
			if err = m.CompactLevel0(1, 16); err != nil {
				t.Fatal(err)
			}
		}
	}
	for i := 0; i < 8; i++ {
		v, ok, err := m.Get(fmt.Sprintf("k%d", i))
		if err != nil || ok != (i%2 == 1) || (ok && string(v) != "7") {
			t.Fatalf("key %d: %q %v %v", i, v, ok, err)
		}
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, err = m.Compact(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 8; i++ {
		v, ok, err := m.Get(fmt.Sprintf("k%d", i))
		if err != nil || ok != (i%2 == 1) || (ok && string(v) != "7") {
			t.Fatalf("after full compaction key %d: %q %v %v", i, v, ok, err)
		}
	}
}
