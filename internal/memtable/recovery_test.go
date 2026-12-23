package memtable

import (
	"testing"

	"forgedb/internal/vfs"
	"forgedb/internal/wal"
)

func TestReplayWAL(t *testing.T) {
	fs := vfs.NewMemFS()

	writer, err := wal.NewWriter(fs, "test.wal")
	if err != nil {
		t.Fatal(err)
	}

	records := []wal.Record{
		{Type: wal.RecordPut, Key: []byte("name"), Value: []byte("ForgeDB")},
		{Type: wal.RecordPut, Key: []byte("name"), Value: []byte("NewForgeDB")},
		{Type: wal.RecordDelete, Key: []byte("name")},
		{Type: wal.RecordPut, Key: []byte("version"), Value: []byte("1")},
	}

	for _, record := range records {
		if err := writer.Append(record); err != nil {
			t.Fatal(err)
		}
	}

	if err := writer.Sync(); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	m := New()

	if err := ReplayWAL(fs, "test.wal", m); err != nil {
		t.Fatal(err)
	}

	if _, ok := m.Get("name"); ok {
		t.Fatal("expected name to be deleted after replay")
	}

	value, ok := m.Get("version")
	if !ok || string(value) != "1" {
		t.Fatalf("expected version=1, got %s", value)
	}
}

func TestApplyUnknownRecord(t *testing.T) {
	m := New()

	err := m.Apply(wal.Record{
		Type: 99,
		Key:  []byte("name"),
	})

	if err == nil {
		t.Fatal("expected error for unknown record type")
	}
}
