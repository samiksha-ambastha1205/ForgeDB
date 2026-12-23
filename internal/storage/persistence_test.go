package storage

import (
	"errors"
	"sync"
	"testing"

	"forgedb/internal/vfs"
)

func TestPersistentManagerRecoversFlushedTables(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}

	manager.Put("apple", []byte("red"))
	manager.Rotate()
	if _, err := manager.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	value, found, err := reopened.Get("apple")
	if err != nil || !found || string(value) != "red" {
		t.Fatalf("recovered Get = %q, %v, %v", value, found, err)
	}
	if got := len(reopened.FlushedFiles()); got != 1 {
		t.Fatalf("expected one recovered table, got %d", got)
	}
}

func TestCompactionKeepsNewestValueAndDropsDeletedKeys(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}

	manager.Put("apple", []byte("old"))
	manager.Put("banana", []byte("yellow"))
	manager.Rotate()
	if _, err := manager.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	manager.Put("apple", []byte("new"))
	manager.Delete("banana")
	manager.Put("cherry", []byte("red"))
	manager.Rotate()
	if _, err := manager.FlushOldest(); err != nil {
		t.Fatal(err)
	}

	output, err := manager.Compact()
	if err != nil {
		t.Fatal(err)
	}
	if output == "" {
		t.Fatal("expected compacted output table")
	}
	if got := manager.Levels()[output]; got != 1 {
		t.Fatalf("expected compacted table at L1, got L%d", got)
	}

	value, found, err := manager.Get("apple")
	if err != nil || !found || string(value) != "new" {
		t.Fatalf("apple = %q, %v, %v", value, found, err)
	}
	if _, found, err := manager.Get("banana"); err != nil || found {
		t.Fatalf("banana should be deleted; found=%v err=%v", found, err)
	}
	if value, found, err := manager.Get("cherry"); err != nil || !found || string(value) != "red" {
		t.Fatalf("cherry = %q, %v, %v", value, found, err)
	}

	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.FlushedFiles()) != 1 {
		t.Fatalf("expected one compacted table after reopen, got %d", len(reopened.FlushedFiles()))
	}
	value, found, err = reopened.Get("apple")
	if err != nil || !found || string(value) != "new" {
		t.Fatalf("reopened apple = %q, %v, %v", value, found, err)
	}
}

func TestPersistentManagerRecoversUnflushedWALWrites(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Put("alpha", []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Put("alpha", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Put("beta", []byte("keep")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	value, found, err := reopened.Get("alpha")
	if err != nil || !found || string(value) != "two" {
		t.Fatalf("alpha = %q, %v, %v", value, found, err)
	}
	value, found, err = reopened.Get("beta")
	if err != nil || !found || string(value) != "keep" {
		t.Fatalf("beta = %q, %v, %v", value, found, err)
	}
}

func TestPersistentManagerRecoversWALDelete(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Delete("key"); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, found, err := reopened.Get("key"); err != nil || found {
		t.Fatalf("deleted key found=%v err=%v", found, err)
	}
}

func TestWALCleanupAfterManifestCommittedFlush(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}

	names, err := fs.List("db")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if _, ok := parseWALID(name); ok && name == "WAL-000000.log" {
			t.Fatalf("flushed WAL was not cleaned up: %s", name)
		}
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	value, found, err := reopened.Get("key")
	if err != nil || !found || string(value) != "value" {
		t.Fatalf("recovered value = %q, %v, %v", value, found, err)
	}
}

func TestPersistentManagerWritesAfterReopen(t *testing.T) {
	fs := vfs.NewMemFS()
	first, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Put("before", []byte("restart")); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	if err := second.Put("after", []byte("reopen")); err != nil {
		t.Fatal(err)
	}
	value, found, err := second.Get("after")
	if err != nil || !found || string(value) != "reopen" {
		t.Fatalf("after = %q, %v, %v", value, found, err)
	}
}

func TestRecoveryUsesFreshWALAfterIncompleteTail(t *testing.T) {
	fs := vfs.NewMemFS()
	first, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Put("before", []byte("safe")); err != nil {
		t.Fatal(err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}

	// Simulate a process crash halfway through the next WAL record.
	f, err := fs.OpenAppend("db/WAL-000000.log")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte{0, 0, 0, 20, 1}); err != nil {
		t.Fatal(err)
	}
	if err := f.Sync(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	second, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := second.Put("after", []byte("recoverable")); err != nil {
		t.Fatal(err)
	}
	if err := second.Close(); err != nil {
		t.Fatal(err)
	}

	third, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer third.Close()
	for key, want := range map[string]string{"before": "safe", "after": "recoverable"} {
		value, found, err := third.Get(key)
		if err != nil || !found || string(value) != want {
			t.Fatalf("%s = %q, %v, %v", key, value, found, err)
		}
	}
}

type failNextWALSyncFS struct {
	vfs.FS
	mu       sync.Mutex
	failNext bool
}

type failNextWALSyncFile struct {
	vfs.File
	fs *failNextWALSyncFS
}

func (fs *failNextWALSyncFS) OpenAppend(name string) (vfs.File, error) {
	file, err := fs.FS.OpenAppend(name)
	if err != nil {
		return nil, err
	}
	return &failNextWALSyncFile{File: file, fs: fs}, nil
}

func (f *failNextWALSyncFile) Sync() error {
	f.fs.mu.Lock()
	defer f.fs.mu.Unlock()
	if f.fs.failNext {
		f.fs.failNext = false
		return errors.New("injected one-time WAL sync failure")
	}
	return f.File.Sync()
}

func TestSyncErrorMayRecoverWholeBatchButNeverPartialBatch(t *testing.T) {
	base := vfs.NewMemFS()
	fs := &failNextWALSyncFS{FS: base, failNext: false}
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	// The manifest initialization has already completed. Fail the next Sync,
	// which belongs to the WAL batch frame.
	fs.mu.Lock()
	fs.failNext = true
	fs.mu.Unlock()

	operations := []BatchOperation{
		{Key: "atomic-a", Value: []byte("one")},
		{Key: "atomic-b", Value: []byte("two")},
	}
	if err := manager.WriteBatch(operations); err == nil {
		t.Fatal("expected injected Sync error")
	}
	if _, found, err := manager.Get("atomic-a"); err != nil || found {
		t.Fatalf("failed batch became visible in current process: found=%v err=%v", found, err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}

	// Sync failure has an uncertain durability outcome: the complete frame may
	// already be present. Recovery is allowed to replay it, but only in full.
	reopened, err := OpenManager(base, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for key, want := range map[string]string{"atomic-a": "one", "atomic-b": "two"} {
		value, found, err := reopened.Get(key)
		if err != nil || !found || string(value) != want {
			t.Fatalf("recovered %s = %q, found=%v err=%v; want %q", key, value, found, err, want)
		}
	}
}
