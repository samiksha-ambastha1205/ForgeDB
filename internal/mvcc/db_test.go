package mvcc

import (
	"errors"
	"fmt"
	"sync"
	"testing"

	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

func openTest(t *testing.T, dir string) (*storage.Manager, *DB) {
	t.Helper()
	m, err := storage.OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(m)
	if err != nil {
		_ = m.Close()
		t.Fatal(err)
	}
	return m, db
}
func put(t *testing.T, db *DB, key, value string) {
	t.Helper()
	if err := db.WriteBatch([]storage.BatchOperation{{Key: key, Value: []byte(value)}}); err != nil {
		t.Fatal(err)
	}
}
func expect(t *testing.T, s *Snapshot, key, want string, found bool) {
	t.Helper()
	v, ok, err := s.Get(key)
	if err != nil || ok != found || string(v) != want {
		t.Fatalf("%q = %q,%v,%v", key, v, ok, err)
	}
}

func TestSnapshotAcrossCompactionAndRestart(t *testing.T) {
	dir := t.TempDir()
	m, err := storage.OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Put("legacy", []byte("zero")); err != nil {
		t.Fatal(err)
	}
	db, err := Open(m)
	if err != nil {
		t.Fatal(err)
	}
	first := db.NewSnapshot()
	put(t, db, "key", "one")
	second := db.NewSnapshot()
	put(t, db, "key", "two")
	if err = db.WriteBatch([]storage.BatchOperation{{Key: "key", Delete: true}, {Key: "legacy", Delete: true}}); err != nil {
		t.Fatal(err)
	}
	if err = m.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err = m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Compact(); err != nil {
		t.Fatal(err)
	}
	if err = db.Prune(); err != nil {
		t.Fatal(err)
	}
	expect(t, first, "legacy", "zero", true)
	expect(t, first, "key", "", false)
	expect(t, second, "key", "one", true)
	second.Release()
	first.Release()
	if _, _, err = first.Get("legacy"); !errors.Is(err, ErrReleased) {
		t.Fatal(err)
	}
	if err = db.Prune(); err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m, db = openTest(t, dir)
	defer m.Close()
	if _, ok, err := db.Get("legacy"); err != nil || ok {
		t.Fatalf("legacy resurrected: %v %v", ok, err)
	}
	if _, ok, err := db.Get("key"); err != nil || ok {
		t.Fatalf("key resurrected: %v %v", ok, err)
	}
	put(t, db, "key", "after restart")
	v, ok, err := db.Get("key")
	if err != nil || !ok || string(v) != "after restart" {
		t.Fatalf("%q %v %v", v, ok, err)
	}
}

func TestTransactionsConflictAndRollback(t *testing.T) {
	m, db := openTest(t, t.TempDir())
	defer m.Close()
	put(t, db, "x", "old")
	a, b := db.Begin(), db.Begin()
	if err := a.Put("x", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := b.Delete("x"); err != nil {
		t.Fatal(err)
	}
	if v, ok, err := a.Get("x"); err != nil || !ok || string(v) != "new" {
		t.Fatal(string(v), ok, err)
	}
	if err := a.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := b.Commit(); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict: %v", err)
	}
	if err := b.Put("x", nil); !errors.Is(err, ErrTransactionClosed) {
		t.Fatal(err)
	}
	c := db.Begin()
	if err := c.Put("other", []byte("hidden")); err != nil {
		t.Fatal(err)
	}
	if err := c.Rollback(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := db.Get("other"); err != nil || ok {
		t.Fatal(ok, err)
	}
	if err := db.WriteBatch([]storage.BatchOperation{{Key: "v|bad"}}); err == nil {
		t.Fatal("reserved key accepted")
	}
}

func TestConcurrentTransactions(t *testing.T) {
	m, db := openTest(t, t.TempDir())
	defer m.Close()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			tx := db.Begin()
			if err := tx.Put(fmt.Sprintf("key%02d", i), []byte("value")); err != nil {
				errs <- err
				return
			}
			if err := tx.Commit(); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	rows, err := db.Scan("key")
	if err != nil || len(rows) != 8 {
		t.Fatalf("%d %v", len(rows), err)
	}
}

func TestVersionKeyRoundTrip(t *testing.T) {
	for _, key := range []string{"", "a", "a\x00b", "\xff\x00"} {
		k := versionKey(key, 123)
		got, seq, err := decodeVersion(k)
		if err != nil || got != key || seq != 123 {
			t.Fatalf("%q %d %v", got, seq, err)
		}
		if _, _, err = decodeVersion(k[:len(k)-1]); err == nil {
			t.Fatal("accepted truncated key")
		}
	}
}

func TestTransactionScanAndWriteSkew(t *testing.T) {
	m, db := openTest(t, t.TempDir())
	defer m.Close()
	if err := db.WriteBatch([]storage.BatchOperation{{Key: "a", Value: []byte("1")}, {Key: "b", Value: []byte("1")}}); err != nil {
		t.Fatal(err)
	}
	a, b := db.Begin(), db.Begin()
	for _, tx := range []*Tx{a, b} {
		rows, err := tx.Scan("")
		if err != nil || len(rows) != 2 {
			t.Fatalf("%v %v", rows, err)
		}
	}
	if err := a.Put("a", []byte("0")); err != nil {
		t.Fatal(err)
	}
	if err := b.Put("b", []byte("0")); err != nil {
		t.Fatal(err)
	}
	if err := a.Commit(); err != nil {
		t.Fatal(err)
	}
	// Snapshot isolation permits disjoint writes after a shared read.
	rows, err := b.Scan("")
	if err != nil || string(rows[0].Value) != "1" || string(rows[1].Value) != "0" {
		t.Fatalf("%v %v", rows, err)
	}
	if err = b.Commit(); err != nil {
		t.Fatal(err)
	}
}
