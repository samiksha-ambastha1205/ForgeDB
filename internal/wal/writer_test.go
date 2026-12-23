package wal

import (
	"bytes"
	"io"
	"path/filepath"
	"testing"

	"forgedb/internal/vfs"
)

func TestWriterImplementations(t *testing.T) {
	tests := []struct {
		name string
		fs   vfs.FS
		path string
	}{
		{
			name: "MemFS",
			fs:   vfs.NewMemFS(),
			path: "test.wal",
		},
		{
			name: "OSFS",
			fs:   &vfs.OSFS{},
			path: filepath.Join(t.TempDir(), "test.wal"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Create a new WAL writer.
			writer, err := NewWriter(tt.fs, tt.path)
			if err != nil {
				t.Fatalf("NewWriter failed: %v", err)
			}

			first := Record{
				Type:  RecordPut,
				Key:   []byte("name"),
				Value: []byte("Sam"),
			}

			second := Record{
				Type:  RecordDelete,
				Key:   []byte("age"),
				Value: nil,
			}

			// Append two records.
			if err := writer.Append(first); err != nil {
				t.Fatalf("first Append failed: %v", err)
			}

			if err := writer.Append(second); err != nil {
				t.Fatalf("second Append failed: %v", err)
			}

			// Sync and close the WAL.
			if err := writer.Sync(); err != nil {
				t.Fatalf("Sync failed: %v", err)
			}

			if err := writer.Close(); err != nil {
				t.Fatalf("Close failed: %v", err)
			}

			// Appending after close should fail.
			if err := writer.Append(first); err == nil {
				t.Fatal("expected error when appending after close")
			}

			// Reopen the WAL file and read its contents.
			file, err := tt.fs.Open(tt.path)
			if err != nil {
				t.Fatalf("reopening WAL failed: %v", err)
			}

			data, err := io.ReadAll(file)
			if err != nil {
				t.Fatalf("reading WAL failed: %v", err)
			}

			if err := file.Close(); err != nil {
				t.Fatalf("closing reopened WAL failed: %v", err)
			}

			// Decode the records one by one.
			expected := []Record{first, second}
			offset := 0

			for i, want := range expected {
				got, consumed, err := DecodeRecord(data[offset:])
				if err != nil {
					t.Fatalf("decoding record %d failed: %v", i, err)
				}

				if got.Type != want.Type ||
					!bytes.Equal(got.Key, want.Key) ||
					!bytes.Equal(got.Value, want.Value) {
					t.Fatalf("record %d mismatch: got %+v, want %+v", i, got, want)
				}

				offset += consumed
			}

			if offset != len(data) {
				t.Fatalf("unexpected extra WAL bytes: %d", len(data)-offset)
			}
		})
	}
}

func TestWriterAppendAfterReopen(t *testing.T) {
	fs := vfs.NewMemFS()
	path := "reopen.wal"

	// First writer.
	writer, err := NewWriter(fs, path)
	if err != nil {
		t.Fatal(err)
	}

	first := Record{
		Type:  RecordPut,
		Key:   []byte("first"),
		Value: []byte("one"),
	}

	if err := writer.Append(first); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	// Open the same WAL file with a new writer.
	writer, err = NewWriter(fs, path)
	if err != nil {
		t.Fatal(err)
	}

	second := Record{
		Type:  RecordPut,
		Key:   []byte("second"),
		Value: []byte("two"),
	}

	if err := writer.Append(second); err != nil {
		t.Fatal(err)
	}

	if err := writer.Sync(); err != nil {
		t.Fatal(err)
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	// Verify that both records still exist.
	file, err := fs.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	offset := 0
	for i, want := range []Record{first, second} {
		got, consumed, err := DecodeRecord(data[offset:])
		if err != nil {
			t.Fatalf("decoding record %d: %v", i, err)
		}

		if got.Type != want.Type ||
			!bytes.Equal(got.Key, want.Key) ||
			!bytes.Equal(got.Value, want.Value) {
			t.Fatalf("record %d mismatch", i)
		}

		offset += consumed
	}

	if offset != len(data) {
		t.Fatalf("unexpected extra WAL bytes")
	}
}

func TestAppendBatchWithStatsReturnsEncodedBytes(t *testing.T) {
	fs := vfs.NewMemFS()
	writer, err := NewWriter(fs, "stats.wal")
	if err != nil {
		t.Fatal(err)
	}
	records := []Record{
		{Type: RecordPut, Key: []byte("alpha"), Value: []byte("one")},
		{Type: RecordDelete, Key: []byte("beta")},
	}
	encoded, err := EncodeBatch(records)
	if err != nil {
		t.Fatal(err)
	}
	want := uint64(len(encoded))
	got, err := writer.AppendBatchWithStats(records)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("encoded byte count = %d, want %d", got, want)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}
