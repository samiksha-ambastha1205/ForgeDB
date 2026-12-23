package storage

import (
	"errors"
	"path"
	"strings"
	"testing"

	"forgedb/internal/vfs"
)

var errBoundary = errors.New("injected storage boundary failure")

type boundaryFS struct {
	vfs.FS
	failRemove string
	failRename string
	failSync   string
	syncFirst  bool
}

func (fs *boundaryFS) Remove(name string) error {
	if fs.failRemove != "" && path.Base(name) == fs.failRemove {
		return errBoundary
	}
	return fs.FS.Remove(name)
}

func (fs *boundaryFS) Rename(old, new string) error {
	if fs.failRename != "" && path.Base(new) == fs.failRename {
		return errBoundary
	}
	return fs.FS.Rename(old, new)
}

func (fs *boundaryFS) Create(name string) (vfs.File, error) {
	f, err := fs.FS.Create(name)
	if err != nil {
		return nil, err
	}
	if fs.failSync != "" && strings.HasPrefix(path.Base(name), fs.failSync) {
		return &boundaryFile{File: f, syncFirst: fs.syncFirst}, nil
	}
	return f, nil
}

type boundaryFile struct {
	vfs.File
	syncFirst bool
}

func (f *boundaryFile) Sync() error {
	if f.syncFirst {
		if err := f.File.Sync(); err != nil {
			return err
		}
	}
	return errBoundary
}

func TestCrashBoundaryRetainedWALDoesNotOverrideNewerTable(t *testing.T) {
	fs := &boundaryFS{FS: vfs.NewMemFS()}
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Put("key", []byte("old")); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	fs.failRemove = "WAL-000000.log"
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	if err := m.Put("key", []byte("new")); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); !errors.Is(err, errBoundary) {
		t.Fatalf("expected retained WAL cleanup error: %v", err)
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	value, found, err := reopened.Get("key")
	if err != nil || !found || string(value) != "new" {
		t.Fatalf("recovered %q, found=%v err=%v", value, found, err)
	}
}

func TestCrashBoundaryManifestSyncErrorRequiresReopen(t *testing.T) {
	fs := &boundaryFS{FS: vfs.NewMemFS()}
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	fs.failSync, fs.syncFirst = "MANIFEST-", true
	if _, err := m.FlushOldest(); !errors.Is(err, errBoundary) {
		t.Fatalf("expected manifest sync failure, got %v", err)
	}
	fs.failSync = ""
	if _, err := m.FlushOldest(); err == nil {
		t.Fatal("retry after uncertain manifest outcome must require reopen")
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	value, found, err := reopened.Get("key")
	if err != nil || !found || string(value) != "value" {
		t.Fatalf("recovered %q, found=%v err=%v", value, found, err)
	}
}

func TestCrashBoundarySSTSyncFailureKeepsWAL(t *testing.T) {
	fs := &boundaryFS{FS: vfs.NewMemFS()}
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	fs.failSync = "sstable-"
	if _, err := m.FlushOldest(); !errors.Is(err, errBoundary) {
		t.Fatalf("expected SST sync failure, got %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	value, found, err := reopened.Get("key")
	if err != nil || !found || string(value) != "value" {
		t.Fatalf("recovered %q, found=%v err=%v", value, found, err)
	}
}

func TestCrashBoundaryCurrentRenameFailureRecoversManifest(t *testing.T) {
	fs := &boundaryFS{FS: vfs.NewMemFS()}
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	fs.failRename = "CURRENT"
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	value, found, err := reopened.Get("key")
	if err != nil || !found || string(value) != "value" {
		t.Fatalf("recovered %q, found=%v err=%v", value, found, err)
	}
}

func TestCrashBoundaryCompactionCleanupFailureKeepsDeletes(t *testing.T) {
	fs := &boundaryFS{FS: vfs.NewMemFS()}
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	old, err := m.FlushOldest()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Delete("key"); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	fs.failRemove = path.Base(old)
	if _, err := m.Compact(); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); !errors.Is(err, errBoundary) {
		t.Fatalf("expected obsolete table cleanup error: %v", err)
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if value, found, err := reopened.Get("key"); err != nil || found {
		t.Fatalf("deleted key resurrected: %q, %v, %v", value, found, err)
	}
}

func TestCrashBoundaryWALGenerationAfterCleanup(t *testing.T) {
	fs := vfs.NewMemFS()
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if reopened.nextWALID <= 1 {
		t.Fatalf("WAL generation did not advance: %d", reopened.nextWALID)
	}
}
