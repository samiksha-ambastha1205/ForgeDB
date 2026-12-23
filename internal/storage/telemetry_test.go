package storage

import (
	"testing"

	"forgedb/internal/vfs"
)

func TestStorageTelemetry(t *testing.T) {
	m, err := OpenManager(vfs.NewMemFS(), "db")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Put("key", []byte("value")); err != nil {
		t.Fatal(err)
	}
	if err = m.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err = m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	_, _, err = m.Get("key")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = m.Get("absent")
	if err != nil {
		t.Fatal(err)
	}
	it, err := m.NewIterator()
	if err != nil {
		t.Fatal(err)
	}
	if err = it.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = m.Compact(); err != nil {
		t.Fatal(err)
	}
	s := m.MetricsSnapshot()
	if s.PointReads != 2 || s.Scans != 1 || s.BloomChecks != 2 ||
		s.FlushBytesWritten == 0 || s.CompactionBytesRead == 0 ||
		s.CompactionBytesWritten == 0 || s.CacheMisses == 0 ||
		s.FileBytesRead == 0 || s.LogicalBytesRead == 0 ||
		s.CompactionCount != 1 || s.CompactionFiles != 1 {
		t.Fatalf("unexpected telemetry: %+v", s)
	}
}
