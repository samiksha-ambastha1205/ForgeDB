package manifest

import (
	"encoding/binary"
	"forgedb/internal/vfs"
	"hash/crc32"
	"testing"
)

func TestManifestReplayBoundaryCompatibility(t *testing.T) {
	through := uint64(42)
	data, err := encode(State{Version: 3, FlushedWALThrough: &through})
	if err != nil {
		t.Fatal(err)
	}
	state, err := decode(data)
	if err != nil || state.FlushedWALThrough == nil || *state.FlushedWALThrough != through {
		t.Fatalf("round trip: %+v, %v", state, err)
	}
	// Version 1 has no trustworthy replay boundary.
	binary.BigEndian.PutUint32(data[4:8], 1)
	binary.BigEndian.PutUint32(data[len(data)-4:], crc32.Checksum(data[:len(data)-4], table))
	state, err = decode(data)
	if err != nil || state.FlushedWALThrough != nil {
		t.Fatalf("legacy decode: %+v, %v", state, err)
	}
}

func TestSaveLoadAndChecksum(t *testing.T) {
	fs := vfs.NewMemFS()
	state, err := Save(fs, "db", State{NextFileID: 4, Files: []File{{Name: "sstable-000003.sst", Level: 0, Sequence: 3}}})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(fs, "db")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Version != state.Version || loaded.NextFileID != 4 || len(loaded.Files) != 1 {
		t.Fatalf("unexpected loaded state: %+v", loaded)
	}
	f, err := fs.Open("db/MANIFEST-000001")
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 128)
	n, _ := f.Read(data)
	_ = f.Close()
	data = data[:n]
	data[len(data)-1] ^= 0xFF
	bad, err := fs.Create("db/MANIFEST-BAD")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = bad.Write(data)
	_ = bad.Close()
	if _, err := decode(data); err == nil {
		t.Fatal("expected checksum failure")
	}
}

func TestParseFileID(t *testing.T) {
	id, ok := ParseFileID("sstable-000042.sst")
	if !ok || id != 42 {
		t.Fatalf("got %d, %v", id, ok)
	}
	if _, ok := ParseFileID("not-a-table"); ok {
		t.Fatal("unexpected parse success")
	}
}
