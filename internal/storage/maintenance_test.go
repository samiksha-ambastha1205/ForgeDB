package storage

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"forgedb/internal/vfs"
)

func TestMultiLevelCompactionRecovery(t *testing.T) {
	dir := t.TempDir()
	fs := &boundaryFS{FS: &vfs.OSFS{}}
	m, err := OpenManager(fs, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Put("key", []byte("old")); err != nil {
		t.Fatal(err)
	}
	flushTestTable(t, m)
	if err = m.compactLevel(0, 1, 100, false); err != nil {
		t.Fatal(err)
	}
	if err = m.compactLevel(1, 1, 100, true); err != nil {
		t.Fatal(err)
	}
	if err = m.Delete("key"); err != nil {
		t.Fatal(err)
	}
	flushTestTable(t, m)
	if err = m.compactLevel(0, 1, 100, false); err != nil {
		t.Fatal(err)
	}
	fs.failSync, fs.syncFirst = "MANIFEST-", true
	if err = m.compactLevel(1, 1, 100, true); !errors.Is(err, errBoundary) {
		t.Fatalf("expected uncertain manifest failure: %v", err)
	}
	fs.failSync = ""
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = OpenManager(fs, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if _, ok, err := m.Get("key"); err != nil || ok {
		t.Fatalf("resurrected: %v %v", ok, err)
	}
}

func TestBackgroundMaintenanceConcurrent(t *testing.T) {
	dir := t.TempDir()
	m, err := OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	err = m.StartMaintenance(MaintenanceOptions{
		MemtableBytes: 128, MaxFrozen: 2, L0Trigger: 2,
		LevelTargetBytes: []uint64{128, 256, 512},
		LevelMaxBytes:    []uint64{256, 512, 0},
	})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				key := fmt.Sprintf("%d-%02d", worker, i)
				if err := m.Put(key, []byte(key)); err != nil {
					errs <- err
					return
				}
				if v, ok, err := m.Get(key); err != nil || !ok || string(v) != key {
					errs <- fmt.Errorf("read %s: %q %v %v", key, v, ok, err)
					return
				}
			}
		}(worker)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	m, err = OpenManager(&vfs.OSFS{}, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	for worker := 0; worker < 4; worker++ {
		for i := 0; i < 20; i++ {
			key := fmt.Sprintf("%d-%02d", worker, i)
			v, ok, err := m.Get(key)
			if err != nil || !ok || string(v) != key {
				t.Fatalf("%s: %q %v %v", key, v, ok, err)
			}
		}
	}
}

func TestBackgroundFailureIsObservable(t *testing.T) {
	fs := &boundaryFS{FS: vfs.NewMemFS(), failSync: "sstable-"}
	m, err := OpenManager(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if err = m.StartMaintenance(MaintenanceOptions{MemtableBytes: 1, MaxFrozen: 1, L0Trigger: 2,
		LevelTargetBytes: []uint64{10, 10}, LevelMaxBytes: []uint64{20, 0}}); err != nil {
		t.Fatal(err)
	}
	if err = m.Put("a", []byte("a")); err != nil {
		t.Fatal(err)
	}
	if err = m.Put("b", []byte("b")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-m.background.done:
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not stop")
	}
	if err = m.Put("c", []byte("c")); !errors.Is(err, errBoundary) {
		t.Fatalf("write: %v", err)
	}
	if err = m.Close(); !errors.Is(err, errBoundary) {
		t.Fatalf("close: %v", err)
	}
}

func TestBackgroundCloseConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	for cycle := 0; cycle < 3; cycle++ {
		m, err := OpenManager(&vfs.OSFS{}, dir)
		if err != nil {
			t.Fatal(err)
		}
		err = m.StartMaintenance(MaintenanceOptions{MemtableBytes: 32, MaxFrozen: 2, L0Trigger: 2,
			LevelTargetBytes: []uint64{32, 64, 128}, LevelMaxBytes: []uint64{64, 128, 0}})
		if err != nil {
			t.Fatal(err)
		}
		ack := make(chan string, 40)
		var wg sync.WaitGroup
		for worker := 0; worker < 2; worker++ {
			wg.Add(1)
			go func(worker int) {
				defer wg.Done()
				for i := 0; i < 20; i++ {
					key := fmt.Sprintf("%d/%d/%d", cycle, worker, i)
					if m.Put(key, []byte(key)) != nil {
						return
					}
					ack <- key
				}
			}(worker)
		}
		first := <-ack
		if err = m.Close(); err != nil {
			t.Fatal(err)
		}
		wg.Wait()
		close(ack)
		recovered, err := OpenManager(&vfs.OSFS{}, dir)
		if err != nil {
			t.Fatal(err)
		}
		check := func(key string) {
			t.Helper()
			v, ok, err := recovered.Get(key)
			if err != nil || !ok || string(v) != key {
				t.Fatalf("%s: %q %v %v", key, v, ok, err)
			}
		}
		check(first)
		for key := range ack {
			check(key)
		}
		if err = recovered.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
