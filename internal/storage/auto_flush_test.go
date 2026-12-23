package storage

import (
	"errors"
	"testing"

	"forgedb/internal/vfs"
)

type maintenanceFailureFS struct {
	vfs.FS
	fail bool
	err  error
}

func (fs *maintenanceFailureFS) Create(name string) (vfs.File, error) {
	if fs.fail {
		return nil, fs.err
	}
	return fs.FS.Create(name)
}

func TestAutomaticFlushRecoversAndRetries(t *testing.T) {
	dir := t.TempDir()
	fault := errors.New("flush failed")
	fs := &maintenanceFailureFS{FS: &vfs.OSFS{}, err: fault}
	m, err := OpenManager(fs, dir)
	if err != nil {
		t.Fatal(err)
	}
	m.SetAutoFlushThreshold(4)
	if err = m.Put("key", []byte("first")); err != nil {
		t.Fatal(err)
	}
	fs.fail = true
	if err = m.Put("key", []byte("second")); !errors.Is(err, fault) {
		t.Fatalf("expected flush failure, got %v", err)
	}
	if value, ok, err := m.Get("key"); err != nil || !ok || string(value) != "first" {
		t.Fatalf("failed write changed data: %q %v %v", value, ok, err)
	}
	fs.fail = false
	if err = m.Put("key", []byte("second")); err != nil {
		t.Fatal(err)
	}
	if len(m.FlushedFiles()) != 1 {
		t.Fatal("expected one flushed table")
	}
	if err = m.Put("other", []byte("third")); err != nil {
		t.Fatal(err)
	}
	if len(m.FlushedFiles()) != 2 {
		t.Fatal("expected second automatic flush")
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for key, want := range map[string]string{"key": "second", "other": "third"} {
		value, ok, err := m.Get(key)
		if err != nil || !ok || string(value) != want {
			t.Fatalf("%s: %q %v %v", key, value, ok, err)
		}
	}
}

func TestAutomaticLevelCompaction(t *testing.T) {
	dir := t.TempDir()
	m, err := OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	m.SetAutoFlushThreshold(1)
	m.SetAutoCompaction(2, 8)
	for _, value := range []string{"one", "two", "three"} {
		if err = m.Put("key", []byte(value)); err != nil {
			t.Fatal(err)
		}
	}
	levels := m.Levels()
	if len(levels) != 1 {
		t.Fatalf("expected one compacted table, got %v", levels)
	}
	for _, level := range levels {
		if level != 1 {
			t.Fatalf("expected L1, got %v", levels)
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
	value, ok, err := m.Get("key")
	if err != nil || !ok || string(value) != "three" {
		t.Fatalf("recovered %q %v %v", value, ok, err)
	}
}
