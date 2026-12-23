package storage

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"forgedb/internal/vfs"
)

type syncCountingFS struct {
	vfs.FS
	walSyncs atomic.Uint64
}

type syncCountingFile struct {
	vfs.File
	counter *atomic.Uint64
}

func (f syncCountingFile) Sync() error {
	f.counter.Add(1)
	return f.File.Sync()
}

func (fs *syncCountingFS) OpenAppend(name string) (vfs.File, error) {
	file, err := fs.FS.OpenAppend(name)
	if err != nil {
		return nil, err
	}
	return syncCountingFile{File: file, counter: &fs.walSyncs}, nil
}

func TestWriteBatchUsesOneWALSync(t *testing.T) {
	fs := &syncCountingFS{FS: vfs.NewMemFS()}
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	fs.walSyncs.Store(0)
	err = manager.WriteBatch([]BatchOperation{
		{Key: "alpha", Value: []byte("one")},
		{Key: "beta", Value: []byte("two")},
		{Key: "gamma", Value: []byte("three")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := fs.walSyncs.Load(); got != 1 {
		t.Fatalf("expected one WAL sync for batch, got %d", got)
	}
	for key, want := range map[string]string{"alpha": "one", "beta": "two", "gamma": "three"} {
		value, found, err := manager.Get(key)
		if err != nil || !found || string(value) != want {
			t.Fatalf("Get(%q) = %q, %v, %v; want %q", key, value, found, err, want)
		}
	}
}

func TestWriteBatchPreservesOperationOrderAndDelete(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	err = manager.WriteBatch([]BatchOperation{
		{Key: "same", Value: []byte("first")},
		{Key: "same", Value: []byte("second")},
		{Key: "gone", Value: []byte("temporary")},
		{Key: "gone", Delete: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	value, found, err := manager.Get("same")
	if err != nil || !found || string(value) != "second" {
		t.Fatalf("same = %q, %v, %v", value, found, err)
	}
	if _, found, err := manager.Get("gone"); err != nil || found {
		t.Fatalf("gone should be deleted; found=%v err=%v", found, err)
	}
}

func TestWriteBatchRecoversAfterReopen(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.WriteBatch([]BatchOperation{
		{Key: "persist-a", Value: []byte("A")},
		{Key: "persist-b", Value: []byte("B")},
		{Key: "persist-c", Delete: true},
	}); err != nil {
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
	for key, want := range map[string]string{"persist-a": "A", "persist-b": "B"} {
		value, found, err := reopened.Get(key)
		if err != nil || !found || string(value) != want {
			t.Fatalf("recovered %s = %q, %v, %v", key, value, found, err)
		}
	}
	if _, found, err := reopened.Get("persist-c"); err != nil || found {
		t.Fatalf("persist-c should remain deleted; found=%v err=%v", found, err)
	}
}

func TestWriteBatchEmptyIsNoOp(t *testing.T) {
	fs := &syncCountingFS{FS: vfs.NewMemFS()}
	manager, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	fs.walSyncs.Store(0)
	if err := manager.WriteBatch(nil); err != nil {
		t.Fatal(err)
	}
	if got := fs.walSyncs.Load(); got != 0 {
		t.Fatalf("empty batch performed %d WAL syncs", got)
	}
}

func TestAutomaticGroupCommitBatchesConcurrentWrites(t *testing.T) {
	fs := &syncCountingFS{FS: vfs.NewMemFS()}
	manager, err := OpenManagerWithOptions(fs, "db", GroupCommitOptions{
		MaxBatchSize: 32,
		MaxDelay:     30 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	const writers = 24
	start := make(chan struct{})
	results := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			results <- manager.Put(fmt.Sprintf("key-%02d", i), []byte("value"))
		}(i)
	}
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := fs.walSyncs.Load(); got >= writers {
		t.Fatalf("expected concurrent writes to share WAL syncs; got %d syncs for %d writes", got, writers)
	}
	for i := 0; i < writers; i++ {
		value, found, err := manager.Get(fmt.Sprintf("key-%02d", i))
		if err != nil || !found || string(value) != "value" {
			t.Fatalf("write %d missing: value=%q found=%v err=%v", i, value, found, err)
		}
	}
}

func TestAutomaticGroupCommitCloseDrainsAcceptedWrites(t *testing.T) {
	fs := &syncCountingFS{FS: vfs.NewMemFS()}
	manager, err := OpenManagerWithOptions(fs, "db", GroupCommitOptions{
		MaxBatchSize: 16,
		MaxDelay:     time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}

	const writers = 12
	results := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results <- manager.Put(fmt.Sprintf("close-%02d", i), []byte("ok"))
		}(i)
	}
	// Wait until every caller has either queued or is waiting to queue by
	// allowing the bounded queue to accept all writes before shutdown.
	time.Sleep(10 * time.Millisecond)
	closeErr := manager.Close()
	wg.Wait()
	close(results)
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	for err := range results {
		if err != nil {
			t.Fatalf("accepted write failed during close: %v", err)
		}
	}
}

func TestAutomaticGroupCommitRejectsInvalidOptions(t *testing.T) {
	if _, err := OpenManagerWithOptions(vfs.NewMemFS(), "db", GroupCommitOptions{}); err == nil {
		t.Fatal("expected invalid options error")
	}
}

type syncFailFS struct {
	vfs.FS
	err error
}

type syncFailFile struct {
	vfs.File
	err error
}

func (fs syncFailFS) OpenAppend(name string) (vfs.File, error) {
	file, err := fs.FS.OpenAppend(name)
	if err != nil {
		return nil, err
	}
	return syncFailFile{File: file, err: fs.err}, nil
}

func (f syncFailFile) Sync() error { return f.err }

func TestAutomaticGroupCommitSyncFailureDoesNotApplyWrites(t *testing.T) {
	diskErr := errors.New("injected WAL sync failure")
	manager, err := OpenManagerWithOptions(syncFailFS{FS: vfs.NewMemFS(), err: diskErr}, "db", GroupCommitOptions{
		MaxBatchSize: 8,
		MaxDelay:     5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	if err := manager.Put("not-applied", []byte("value")); !errors.Is(err, diskErr) {
		t.Fatalf("expected sync error, got %v", err)
	}
	if value, found, err := manager.Get("not-applied"); err != nil || found {
		t.Fatalf("failed write became visible: value=%q found=%v err=%v", value, found, err)
	}
	if err := manager.Put("later", []byte("value")); err == nil {
		t.Fatal("expected subsequent write to fail after WAL sync error")
	}
}

func TestAutomaticGroupCommitHonorsMaximumBatchSize(t *testing.T) {
	fs := &syncCountingFS{FS: vfs.NewMemFS()}
	manager, err := OpenManagerWithOptions(fs, "db", GroupCommitOptions{
		MaxBatchSize: 8,
		MaxDelay:     time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	const writers = 24
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if err := manager.Put(fmt.Sprintf("limit-%02d", i), []byte("value")); err != nil {
				t.Errorf("Put failed: %v", err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if got := fs.walSyncs.Load(); got != 3 {
		t.Fatalf("expected 3 syncs for 24 writes at max batch size 8, got %d", got)
	}
}

func TestAutomaticGroupCommitSupportsDelete(t *testing.T) {
	manager, err := OpenManagerWithOptions(vfs.NewMemFS(), "db", GroupCommitOptions{
		MaxBatchSize: 4,
		MaxDelay:     5 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()
	if err := manager.Put("temporary", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Delete("temporary"); err != nil {
		t.Fatal(err)
	}
	if _, found, err := manager.Get("temporary"); err != nil || found {
		t.Fatalf("deleted key should be absent; found=%v err=%v", found, err)
	}
}

func TestWriteMetricsTrackDurableBatch(t *testing.T) {
	manager, err := OpenManager(vfs.NewMemFS(), "db")
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Close()

	if err := manager.WriteBatch([]BatchOperation{
		{Key: "alpha", Value: []byte("one")},
		{Key: "beta", Value: []byte("two-two")},
	}); err != nil {
		t.Fatal(err)
	}
	snapshot := manager.MetricsSnapshot()
	if snapshot.WriteBatches != 1 || snapshot.WriteOperations != 2 {
		t.Fatalf("write batch/operation metrics = %d/%d, want 1/2", snapshot.WriteBatches, snapshot.WriteOperations)
	}
	if snapshot.UserBytesWritten != uint64(len("alpha")+len("one")+len("beta")+len("two-two")) {
		t.Fatalf("UserBytesWritten = %d, unexpected value", snapshot.UserBytesWritten)
	}
	if snapshot.WALSyncs != 1 || snapshot.WALBytesWritten == 0 {
		t.Fatalf("WAL metrics: syncs=%d bytes=%d, want one sync and nonzero bytes", snapshot.WALSyncs, snapshot.WALBytesWritten)
	}
}

func TestAutomaticGroupCommitMetrics(t *testing.T) {
	manager, err := OpenManagerWithOptions(vfs.NewMemFS(), "db", GroupCommitOptions{
		MaxBatchSize: 16,
		MaxDelay:     20 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	const writers = 12
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			if err := manager.Put(fmt.Sprintf("metric-%02d", i), []byte("value")); err != nil {
				t.Errorf("Put: %v", err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	snapshot := manager.MetricsSnapshot()
	if snapshot.GroupCommitOperations != writers || snapshot.GroupCommitBatches == 0 {
		t.Fatalf("group metrics: operations=%d batches=%d", snapshot.GroupCommitOperations, snapshot.GroupCommitBatches)
	}
	if snapshot.GroupCommitMaxBatchSize > 16 {
		t.Fatalf("maximum group size = %d, exceeds configured limit", snapshot.GroupCommitMaxBatchSize)
	}
	if snapshot.WALSyncs != snapshot.GroupCommitBatches {
		t.Fatalf("WAL syncs=%d, group batches=%d; expected one sync per group", snapshot.WALSyncs, snapshot.GroupCommitBatches)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
}
