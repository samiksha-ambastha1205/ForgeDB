package storage

import (
	"errors"
	"fmt"
	"testing"

	"forgedb/internal/vfs"
)

var errInterrupted = errors.New("simulated interruption")

// sweepFS interrupts mutating filesystem operations. A post-write fault
// writes a partial buffer, while a post-sync fault leaves the sync completed.
type sweepFS struct {
	vfs.FS
	count, at int
	after     bool
}

func (f *sweepFS) hit() bool {
	f.count++
	return f.at > 0 && f.count == f.at
}
func (f *sweepFS) create(name string, appendMode bool) (vfs.File, error) {
	hit := f.hit()
	if hit && !f.after {
		return nil, errInterrupted
	}
	var file vfs.File
	var err error
	if appendMode {
		file, err = f.FS.OpenAppend(name)
	} else {
		file, err = f.FS.Create(name)
	}
	if err != nil {
		return nil, err
	}
	if hit {
		_ = file.Close()
		return nil, errInterrupted
	}
	return &sweepFile{File: file, fs: f}, nil
}
func (f *sweepFS) Create(name string) (vfs.File, error)     { return f.create(name, false) }
func (f *sweepFS) OpenAppend(name string) (vfs.File, error) { return f.create(name, true) }
func (f *sweepFS) Rename(a, b string) error {
	hit := f.hit()
	if hit && !f.after {
		return errInterrupted
	}
	err := f.FS.Rename(a, b)
	if hit && err == nil {
		return errInterrupted
	}
	return err
}
func (f *sweepFS) Remove(name string) error {
	hit := f.hit()
	if hit && !f.after {
		return errInterrupted
	}
	err := f.FS.Remove(name)
	if hit && err == nil {
		return errInterrupted
	}
	return err
}
func (f *sweepFS) SyncDir(name string) error {
	hit := f.hit()
	if hit && !f.after {
		return errInterrupted
	}
	err := f.FS.SyncDir(name)
	if hit && err == nil {
		return errInterrupted
	}
	return err
}

type sweepFile struct {
	vfs.File
	fs *sweepFS
}

func (f *sweepFile) Write(p []byte) (int, error) {
	hit := f.fs.hit()
	if !hit {
		return f.File.Write(p)
	}
	if !f.fs.after || len(p) == 0 {
		return 0, errInterrupted
	}
	n, err := f.File.Write(p[:max(1, len(p)/2)])
	if err != nil {
		return n, err
	}
	return n, errInterrupted
}
func (f *sweepFile) Sync() error {
	hit := f.fs.hit()
	if hit && !f.fs.after {
		return errInterrupted
	}
	err := f.File.Sync()
	if hit && err == nil {
		return errInterrupted
	}
	return err
}

func runCrashSweep(t *testing.T, at int, after bool) int {
	t.Helper()
	fs := &sweepFS{FS: vfs.NewMemFS()}
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	fs.count, fs.at, fs.after = 0, at, after
	ack := map[string]string{}
	uncertain := ""
	put := func(k, v string) error {
		err := m.Put(k, []byte(v))
		if err == nil {
			ack[k] = v
		} else {
			uncertain = k
		}
		return err
	}
	// Stop at the first reported error, as a process would at a boundary.
	steps := []func() error{
		func() error { return put("a", "one") },
		func() error { return put("b", "two") },
		m.Rotate,
		func() error { _, e := m.FlushOldest(); return e },
		func() error { return put("c", "three") },
		m.Rotate,
		func() error { _, e := m.FlushOldest(); return e },
		func() error { return m.compactLevel(0, 2, 64, false) },
		func() error { return m.compactLevel(1, 2, 64, true) },
	}
	for _, step := range steps {
		if step() != nil {
			break
		}
	}
	count := fs.count
	fs.at = 0
	// Do not close the old manager before reopening. MemFS has no OS handles.
	recovered, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatalf("boundary %d after=%v: reopen: %v", at, after, err)
	}
	defer recovered.Close()
	for key, want := range ack {
		value, ok, err := recovered.Get(key)
		if err != nil || !ok || string(value) != want {
			t.Fatalf("boundary %d after=%v: %s=%q found=%v err=%v want=%q", at, after, key, value, ok, err, want)
		}
	}
	if uncertain != "" {
		value, ok, err := recovered.Get(uncertain)
		if err != nil {
			t.Fatal(err)
		}
		allowed := map[string]string{"a": "one", "b": "two", "c": "three"}
		if ok && string(value) != allowed[uncertain] {
			t.Fatalf("partial value %q", value)
		}
	}
	return count
}

func TestStorageCrashBoundarySweep(t *testing.T) {
	count := runCrashSweep(t, 0, false)
	for _, after := range []bool{false, true} {
		for at := 1; at <= count; at++ {
			t.Run(fmt.Sprintf("after=%v/operation=%d", after, at), func(t *testing.T) {
				runCrashSweep(t, at, after)
			})
		}
	}
}
