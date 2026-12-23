package mvcc

import (
	"errors"
	"fmt"
	"math/rand"
	"sync"
	"testing"

	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

func TestVersionIndexSnapshotsPruneAndReopen(t *testing.T) {
	fs := vfs.NewMemFS()
	m, err := storage.OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Put("legacy", []byte("zero")); err != nil {
		t.Fatal(err)
	}
	db, err := Open(m)
	if err != nil {
		t.Fatal(err)
	}
	model := map[string]string{"legacy": "zero"}
	type view struct {
		snap   *Snapshot
		values map[string]string
	}
	var views []view
	capture := func() {
		copy := make(map[string]string, len(model))
		for k, v := range model {
			copy[k] = v
		}
		views = append(views, view{db.NewSnapshot(), copy})
	}
	keys := []string{"", "a", "a\x00b", "\xff\x00", "legacy", "z"}
	check := func(s *Snapshot, values map[string]string) {
		t.Helper()
		for _, key := range keys {
			want, exists := values[key]
			got, ok, err := s.Get(key)
			if err != nil || ok != exists || string(got) != want {
				t.Fatalf("seq=%d key=%q got=%q,%v,%v want=%q,%v", s.Sequence(), key, got, ok, err, want, exists)
			}
		}
	}
	capture()
	rng := rand.New(rand.NewSource(42))
	for step := 0; step < 120; step++ {
		key := keys[rng.Intn(len(keys))]
		op := storage.BatchOperation{Key: key, Value: []byte(fmt.Sprint(step)), Delete: step%4 == 0}
		if err := db.WriteBatch([]storage.BatchOperation{op}); err != nil {
			t.Fatal(err)
		}
		if op.Delete {
			delete(model, key)
		} else {
			model[key] = string(op.Value)
		}
		if step%15 == 0 {
			capture()
		}
		if step%20 == 19 {
			if err := m.Rotate(); err != nil {
				t.Fatal(err)
			}
			if _, err := m.FlushOldest(); err != nil {
				t.Fatal(err)
			}
			if _, err := m.Compact(); err != nil {
				t.Fatal(err)
			}
			if err := db.Prune(); err != nil {
				t.Fatal(err)
			}
			for _, v := range views {
				check(v.snap, v.values)
			}
		}
	}
	for _, v := range views {
		check(v.snap, v.values)
		v.snap.Release()
	}
	if err := db.Prune(); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = storage.OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	}()
	db, err = Open(m)
	if err != nil {
		t.Fatal(err)
	}
	s := db.NewSnapshot()
	defer s.Release()
	check(s, model)
}

func TestDeletedVersionConflictsAfterPrune(t *testing.T) {
	m, db := openTest(t, t.TempDir())
	defer m.Close()
	put(t, db, "x", "old")
	tx := db.Begin()
	if err := tx.Put("x", []byte("private")); err != nil {
		t.Fatal(err)
	}
	if err := db.WriteBatch([]storage.BatchOperation{{Key: "x", Delete: true}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Prune(); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	deleted := db.NewSnapshot()
	defer deleted.Release()
	put(t, db, "x", "reinserted")
	if err := db.Prune(); err != nil {
		t.Fatal(err)
	}
	expect(t, deleted, "x", "", false)
}

var errUncertainSync = errors.New("injected sync failure")

type uncertainFS struct {
	vfs.FS
	fail              bool
	syncsUntilFailure int
}
type uncertainFile struct {
	vfs.File
	fs *uncertainFS
}

func (fs *uncertainFS) OpenAppend(name string) (vfs.File, error) {
	f, err := fs.FS.OpenAppend(name)
	if err != nil {
		return nil, err
	}
	return &uncertainFile{File: f, fs: fs}, nil
}
func (f *uncertainFile) Sync() error {
	if err := f.File.Sync(); err != nil {
		return err
	}
	if f.fs.fail {
		return errUncertainSync
	}
	if f.fs.syncsUntilFailure > 0 {
		f.fs.syncsUntilFailure--
		if f.fs.syncsUntilFailure == 0 {
			return errUncertainSync
		}
	}
	return nil
}

func TestVersionIndexAfterUncertainCommit(t *testing.T) {
	fs := &uncertainFS{FS: vfs.NewMemFS()}
	m, err := storage.OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(m)
	if err != nil {
		t.Fatal(err)
	}
	put(t, db, "x", "old")
	fs.fail = true
	err = db.WriteBatch([]storage.BatchOperation{{Key: "x", Value: []byte("new")}, {Key: "y", Value: []byte("new")}})
	if !errors.Is(err, errUncertainSync) {
		t.Fatalf("expected sync failure: %v", err)
	}
	if v, ok, err := db.Get("x"); err != nil || !ok || string(v) != "old" {
		t.Fatalf("unpublished x: %q %v %v", v, ok, err)
	}
	if _, ok, err := db.Get("y"); err != nil || ok {
		t.Fatalf("unpublished y: %v %v", ok, err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	fs.fail = false
	m, err = storage.OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	db, err = Open(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"x", "y"} {
		v, ok, err := db.Get(key)
		if err != nil || !ok || string(v) != "new" {
			t.Fatalf("recovered %s: %q %v %v", key, v, ok, err)
		}
	}
}

func TestVersionIndexAfterPartialPruneFailure(t *testing.T) {
	fs := &uncertainFS{FS: vfs.NewMemFS()}
	m, err := storage.OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	db, err := Open(m)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 520; i++ {
		put(t, db, "x", fmt.Sprint(i))
	}
	// The first deletion batch succeeds. The second sync has an uncertain
	// outcome, so the live index must reflect only the first batch.
	fs.syncsUntilFailure = 2
	if err := db.Prune(); !errors.Is(err, errUncertainSync) {
		t.Fatalf("prune: %v", err)
	}
	if got := len(db.versions["x"]); got != 520-256 {
		t.Fatalf("live versions=%d", got)
	}
	if v, ok, err := db.Get("x"); err != nil || !ok || string(v) != "519" {
		t.Fatalf("%q %v %v", v, ok, err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = storage.OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	db, err = Open(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Prune(); err != nil {
		t.Fatal(err)
	}
	if got := len(db.versions["x"]); got != 1 {
		t.Fatalf("remaining versions=%d", got)
	}
	if v, ok, err := db.Get("x"); err != nil || !ok || string(v) != "519" {
		t.Fatalf("%q %v %v", v, ok, err)
	}
}

func TestVersionIndexConcurrentSnapshotsAndPrune(t *testing.T) {
	m := storage.NewManager(vfs.NewMemFS(), "db")
	defer m.Close()
	db, err := Open(m)
	if err != nil {
		t.Fatal(err)
	}
	put(t, db, "x", "initial")
	var wg sync.WaitGroup
	errs := make(chan error, 5)
	for worker := 0; worker < 3; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				s := db.NewSnapshot()
				first, ok, err := s.Get("x")
				second, ok2, err2 := s.Get("x")
				s.Release()
				if err != nil || err2 != nil || !ok || !ok2 || string(first) != string(second) {
					errs <- fmt.Errorf("snapshot changed: %q %q %v %v", first, second, err, err2)
					return
				}
			}
		}()
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			if err := db.WriteBatch([]storage.BatchOperation{{Key: "x", Value: []byte(fmt.Sprint(i))}}); err != nil {
				errs <- err
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			if err := db.Prune(); err != nil {
				errs <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}
