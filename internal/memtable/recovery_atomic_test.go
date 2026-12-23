package memtable

import (
	"testing"

	"forgedb/internal/vfs"
	"forgedb/internal/wal"
)

func TestReplayWALAppliesCompleteBatchOnly(t *testing.T) {
	fs := vfs.NewMemFS()
	legacy, err := wal.EncodeRecord(wal.Record{Type: wal.RecordPut, Key: []byte("legacy"), Value: []byte("kept")})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := wal.EncodeBatch([]wal.Record{
		{Type: wal.RecordPut, Key: []byte("batch-first"), Value: []byte("one")},
		{Type: wal.RecordPut, Key: []byte("batch-second"), Value: []byte("two")},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after the complete first nested operation but before
	// the outer batch frame's checksum reaches disk.
	batch = batch[:len(batch)-1]
	file, err := fs.Create("recovery.wal")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(append(legacy, batch...)); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	m := New()
	if err := ReplayWAL(fs, "recovery.wal", m); err != nil {
		t.Fatal(err)
	}
	if value, ok := m.Get("legacy"); !ok || string(value) != "kept" {
		t.Fatalf("legacy record not replayed: value=%q found=%v", value, ok)
	}
	for _, key := range []string{"batch-first", "batch-second"} {
		if _, ok := m.Get(key); ok {
			t.Fatalf("incomplete batch partially replayed key %q", key)
		}
	}
}

func TestReplayWALReplaysCompleteBatchInOrder(t *testing.T) {
	fs := vfs.NewMemFS()
	writer, err := wal.NewWriter(fs, "complete.wal")
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.AppendBatch([]wal.Record{
		{Type: wal.RecordPut, Key: []byte("key"), Value: []byte("first")},
		{Type: wal.RecordPut, Key: []byte("key"), Value: []byte("last")},
		{Type: wal.RecordDelete, Key: []byte("gone")},
	}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	m := New()
	if err := ReplayWAL(fs, "complete.wal", m); err != nil {
		t.Fatal(err)
	}
	if value, ok := m.Get("key"); !ok || string(value) != "last" {
		t.Fatalf("ordered batch replay produced %q, found=%v", value, ok)
	}
	if _, ok := m.Get("gone"); ok {
		t.Fatal("delete in batch was not replayed")
	}
}
