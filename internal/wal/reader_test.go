package wal

import (
	"bytes"
	"testing"

	"forgedb/internal/vfs"
)

func TestReadAll(t *testing.T) {
	fs := vfs.NewMemFS()

	writer, err := NewWriter(fs, "test.wal")
	if err != nil {
		t.Fatal(err)
	}

	expected := []Record{
		{Type: RecordPut, Key: []byte("name"), Value: []byte("Sam")},
		{Type: RecordPut, Key: []byte("age"), Value: []byte("21")},
		{Type: RecordDelete, Key: []byte("age")},
	}

	for _, record := range expected {
		if err := writer.Append(record); err != nil {
			t.Fatal(err)
		}
	}

	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	actual, err := ReadAll(fs, "test.wal")
	if err != nil {
		t.Fatal(err)
	}

	if len(actual) != len(expected) {
		t.Fatalf("expected %d records, got %d", len(expected), len(actual))
	}

	for i := range expected {
		if actual[i].Type != expected[i].Type ||
			!bytes.Equal(actual[i].Key, expected[i].Key) ||
			!bytes.Equal(actual[i].Value, expected[i].Value) {
			t.Errorf("record %d does not match", i)
		}
	}
}

func TestReadAllIncompleteTail(t *testing.T) {
	fs := vfs.NewMemFS()

	validRecord, err := EncodeRecord(Record{
		Type:  RecordPut,
		Key:   []byte("name"),
		Value: []byte("Sam"),
	})
	if err != nil {
		t.Fatal(err)
	}

	file, err := fs.Create("test.wal")
	if err != nil {
		t.Fatal(err)
	}

	data := append(validRecord, 0x00, 0x00)
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	file.Close()

	records, err := ReadAll(fs, "test.wal")
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 {
		t.Fatalf("expected 1 recovered record, got %d", len(records))
	}
}

func TestReadAllCorruptedRecord(t *testing.T) {
	fs := vfs.NewMemFS()

	data, err := EncodeRecord(Record{
		Type:  RecordPut,
		Key:   []byte("name"),
		Value: []byte("Sam"),
	})
	if err != nil {
		t.Fatal(err)
	}

	data[len(data)-5] ^= 0xFF

	file, err := fs.Create("test.wal")
	if err != nil {
		t.Fatal(err)
	}

	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
	file.Close()

	_, err = ReadAll(fs, "test.wal")
	if err == nil {
		t.Fatal("expected corruption error, got nil")
	}
}
