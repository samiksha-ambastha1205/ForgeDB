package sstable

import (
	"testing"

	"forgedb/internal/memtable"
	"forgedb/internal/vfs"
)

func TestCreateAndOpenRoundTrip(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "banana", Value: []byte("yellow")},
		{Key: "grape", Value: []byte("purple")},
	}

	if err := Create(fs, "data.sst", items); err != nil {
		t.Fatalf("Create failed: %v", err)
	}

	reader, err := Open(fs, "data.sst")
	if err != nil {
		t.Fatalf("Open failed: %v", err)
	}

	tests := []struct {
		key      string
		expected string
	}{
		{"apple", "red"},
		{"banana", "yellow"},
		{"grape", "purple"},
	}

	for _, test := range tests {
		value, found, deleted, err := reader.Get(test.key)

		if err != nil {
			t.Fatalf("Get failed: %v", err)
		}
		if !found {
			t.Fatalf("expected key %q to exist", test.key)
		}
		if deleted {
			t.Fatalf("key %q should not be deleted", test.key)
		}
		if string(value) != test.expected {
			t.Fatalf("key %q: expected %q, got %q",
				test.key, test.expected, value)
		}
	}
}

func TestGetMissingKey(t *testing.T) {
	fs := vfs.NewMemFS()

	if err := Create(fs, "data.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
	}); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "data.sst")
	if err != nil {
		t.Fatal(err)
	}

	value, found, deleted, err := reader.Get("mango")

	if err != nil {
		t.Fatal(err)
	}
	if found || deleted || value != nil {
		t.Fatal("expected missing key to return nil, false, false")
	}
}

func TestTombstonePreserved(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "banana", Deleted: true},
	}

	if err := Create(fs, "data.sst", items); err != nil {
		t.Fatal(err)
	}

	reader, err := Open(fs, "data.sst")
	if err != nil {
		t.Fatal(err)
	}

	value, found, deleted, err := reader.Get("banana")

	if err != nil {
		t.Fatal(err)
	}
	if !found || !deleted {
		t.Fatal("expected banana to be present as a tombstone")
	}
	if len(value) != 0 {
		t.Fatal("tombstone should not contain a value")
	}
}

func TestCreateRejectsUnsortedEntries(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "banana", Value: []byte("yellow")},
		{Key: "apple", Value: []byte("red")},
	}

	if err := Create(fs, "data.sst", items); err == nil {
		t.Fatal("expected unsorted entries to be rejected")
	}

	if _, err := fs.Open("data.sst"); err == nil {
		t.Fatal("file should not be created for invalid input")
	}
}

func TestCreateRejectsDuplicateKeys(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "apple", Value: []byte("red")},
		{Key: "apple", Value: []byte("green")},
	}

	if err := Create(fs, "data.sst", items); err == nil {
		t.Fatal("expected duplicate keys to be rejected")
	}
}

func TestCreateRejectsTombstoneWithValue(t *testing.T) {
	fs := vfs.NewMemFS()

	items := []memtable.Item{
		{Key: "apple", Value: []byte("red"), Deleted: true},
	}

	if err := Create(fs, "data.sst", items); err == nil {
		t.Fatal("expected invalid tombstone to be rejected")
	}
}

func TestEmptySSTable(t *testing.T) {
	fs := vfs.NewMemFS()

	if err := Create(fs, "empty.sst", nil); err != nil {
		t.Fatalf("Create empty SSTable failed: %v", err)
	}

	reader, err := Open(fs, "empty.sst")
	if err != nil {
		t.Fatalf("Open empty SSTable failed: %v", err)
	}

	_, found, _, err := reader.Get("anything")
	if err != nil {
		t.Fatal(err)
	}
	if found {
		t.Fatal("empty SSTable should not contain any keys")
	}
}

// Replaces an existing file with modified bytes.
// Used to simulate disk corruption in tests.
func overwriteFile(t *testing.T, fs vfs.FS, path string, data []byte) {
	t.Helper()

	file, err := fs.Create(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := writeFull(file, data); err != nil {
		file.Close()
		t.Fatal(err)
	}

	if err := file.Sync(); err != nil {
		file.Close()
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, fs vfs.FS, path string) []byte {
	t.Helper()

	file, err := fs.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	size, err := file.Size()
	if err != nil {
		t.Fatal(err)
	}

	data := make([]byte, int(size))
	n, err := file.ReadAt(data, 0)
	if err != nil && n != len(data) {
		t.Fatal(err)
	}
	if n != len(data) {
		t.Fatal("incomplete test file read")
	}

	return data
}

func TestOpenDetectsCorruptedRecord(t *testing.T) {
	fs := vfs.NewMemFS()

	if err := Create(fs, "data.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
	}); err != nil {
		t.Fatal(err)
	}

	data := readFile(t, fs, "data.sst")

	// Corrupt the first data block's payload.
	// Layout: header (8 bytes), block length (4 bytes),
	// then the encoded record payload.
	data[headerSize+4+9] ^= 0x01

	overwriteFile(t, fs, "data.sst", data)

	// Opening validates metadata but does not read every data block.
	reader, err := Open(fs, "data.sst")
	if err != nil {
		t.Fatalf("Open should succeed because metadata is valid: %v", err)
	}

	// Accessing the corrupted block must detect its checksum failure.
	_, _, _, err = reader.Get("apple")
	if err == nil {
		t.Fatal("expected corrupted data block to be rejected")
	}
}

func TestOpenRejectsInvalidHeader(t *testing.T) {
	fs := vfs.NewMemFS()

	if err := Create(fs, "data.sst", nil); err != nil {
		t.Fatal(err)
	}

	data := readFile(t, fs, "data.sst")
	data[0] ^= 0xFF

	overwriteFile(t, fs, "data.sst", data)

	if _, err := Open(fs, "data.sst"); err != ErrInvalidMagic {
		t.Fatalf("expected ErrInvalidMagic, got %v", err)
	}
}

func TestOpenRejectsIncorrectRecordCount(t *testing.T) {
	fs := vfs.NewMemFS()

	if err := Create(fs, "data.sst", []memtable.Item{
		{Key: "apple", Value: []byte("red")},
	}); err != nil {
		t.Fatal(err)
	}

	data := readFile(t, fs, "data.sst")

	// Change footer record count from 1 to 2.
	data[len(data)-1] = 2

	overwriteFile(t, fs, "data.sst", data)

	if _, err := Open(fs, "data.sst"); err == nil {
		t.Fatal("expected incorrect record count to be rejected")
	}
}
