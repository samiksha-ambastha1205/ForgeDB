package storage

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"forgedb/internal/vfs"
)

var errInjectedAppend = errors.New("injected WAL append failure")

type appendFailFS struct {
	vfs.FS
	mu   sync.Mutex
	fail bool
}

func (fs *appendFailFS) OpenAppend(name string) (vfs.File, error) {
	file, err := fs.FS.OpenAppend(name)
	if err != nil {
		return nil, err
	}
	if len(name) >= 4 && name[len(name)-4:] == ".log" {
		return &appendFailFile{File: file, fs: fs}, nil
	}
	return file, nil
}
func (fs *appendFailFS) setFail(fail bool) { fs.mu.Lock(); fs.fail = fail; fs.mu.Unlock() }

type appendFailFile struct {
	vfs.File
	fs     *appendFailFS
	failed bool
}

func (f *appendFailFile) Write(p []byte) (int, error) {
	f.fs.mu.Lock()
	fail := f.fs.fail
	f.fs.mu.Unlock()
	if !fail {
		return f.File.Write(p)
	}
	if f.failed {
		return 0, errInjectedAppend
	}
	f.failed = true
	if len(p) == 0 {
		return 0, errInjectedAppend
	}
	n := len(p) / 2
	if n == 0 {
		n = 1
	}
	written, err := f.File.Write(p[:n])
	if err != nil {
		return written, err
	}
	return written, errInjectedAppend
}

func TestAutomaticGroupCommitAppendFailureDoesNotApplyWrites(t *testing.T) {
	fs := &appendFailFS{FS: vfs.NewMemFS()}
	manager, err := OpenManagerWithOptions(fs, "db", GroupCommitOptions{MaxBatchSize: 8, MaxDelay: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	fs.setFail(true)
	err = manager.Put("must-not-appear", []byte("value"))
	if err == nil {
		t.Fatal("expected injected append failure")
	}
	if _, found, getErr := manager.Get("must-not-appear"); getErr != nil || found {
		t.Fatalf("failed write reached Memtable: found=%v err=%v", found, getErr)
	}
	if closeErr := manager.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	fs.setFail(false)
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if _, found, getErr := reopened.Get("must-not-appear"); getErr != nil || found {
		t.Fatalf("partial WAL append was recovered: found=%v err=%v", found, getErr)
	}
}

func TestAutomaticGroupCommitRotationAndRecovery(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManagerWithOptions(fs, "db", GroupCommitOptions{MaxBatchSize: 8, MaxDelay: 2 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 12; i++ {
		if err := manager.Put(fmt.Sprintf("key-%02d", i), []byte(fmt.Sprintf("value-%02d", i))); err != nil {
			t.Fatal(err)
		}
		if i == 3 || i == 7 {
			if err := manager.Rotate(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for i := 0; i < 12; i++ {
		key := fmt.Sprintf("key-%02d", i)
		want := fmt.Sprintf("value-%02d", i)
		got, found, err := reopened.Get(key)
		if err != nil || !found || string(got) != want {
			t.Fatalf("recovered %s = %q, found=%v err=%v; want %q", key, got, found, err, want)
		}
	}
}

func TestAutomaticGroupCommitConcurrentWritesAndRotationsRecover(t *testing.T) {
	fs := vfs.NewMemFS()
	manager, err := OpenManagerWithOptions(fs, "db", GroupCommitOptions{MaxBatchSize: 16, MaxDelay: 3 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	const workers = 8
	const writesPerWorker = 40
	var wg sync.WaitGroup
	errCh := make(chan error, workers+1)
	for worker := 0; worker < workers; worker++ {
		worker := worker
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sequence := 0; sequence < writesPerWorker; sequence++ {
				key := fmt.Sprintf("worker-%02d-key-%03d", worker, sequence)
				if err := manager.Put(key, []byte("durable")); err != nil {
					errCh <- err
					return
				}
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 8; i++ {
			time.Sleep(time.Millisecond)
			if err := manager.Rotate(); err != nil {
				errCh <- err
				return
			}
		}
	}()
	wg.Wait()
	close(errCh)
	for err := range errCh {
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
	for worker := 0; worker < workers; worker++ {
		for sequence := 0; sequence < writesPerWorker; sequence++ {
			key := fmt.Sprintf("worker-%02d-key-%03d", worker, sequence)
			value, found, err := reopened.Get(key)
			if err != nil || !found || string(value) != "durable" {
				t.Fatalf("recovery lost %s: value=%q found=%v err=%v", key, value, found, err)
			}
		}
	}
}

func TestAutomaticGroupCommitCloseIsIdempotentAndRejectsNewWrites(t *testing.T) {
	manager, err := OpenManagerWithOptions(vfs.NewMemFS(), "db", GroupCommitOptions{MaxBatchSize: 4, MaxDelay: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if err := manager.Put("before-close", []byte("ok")); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatal(err)
	}
	if err := manager.Close(); err != nil {
		t.Fatalf("second Close should be harmless: %v", err)
	}
	if err := manager.Put("after-close", []byte("no")); !errors.Is(err, ErrGroupCommitClosed) {
		t.Fatalf("Put after Close error = %v; want %v", err, ErrGroupCommitClosed)
	}
}

func TestDeleteMetricsIgnoreProvidedValue(t *testing.T) {
	manager := NewManager(vfs.NewMemFS(), "db")
	if err := manager.WriteBatch([]BatchOperation{{Key: "deleted-key", Value: []byte("ignored-payload"), Delete: true}}); err != nil {
		t.Fatal(err)
	}
	got := manager.MetricsSnapshot().UserBytesWritten
	want := uint64(len("deleted-key"))
	if got != want {
		t.Fatalf("UserBytesWritten = %d; want key-only count %d", got, want)
	}
}
