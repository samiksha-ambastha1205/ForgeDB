package sstable

import (
	"fmt"
	"testing"

	"forgedb/internal/keyrange"
	"forgedb/internal/memtable"
	"forgedb/internal/vfs"
)

type countingRangeFS struct {
	vfs.FS
	offsets []int64
}
type countingRangeFile struct {
	vfs.File
	fs *countingRangeFS
}

func (fs *countingRangeFS) Open(name string) (vfs.File, error) {
	f, err := fs.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return &countingRangeFile{f, fs}, nil
}
func (f *countingRangeFile) ReadAt(p []byte, off int64) (int, error) {
	f.fs.offsets = append(f.fs.offsets, off)
	return f.File.ReadAt(p, off)
}

func TestRangeIteratorReadsOnlyIntersectingBlocks(t *testing.T) {
	fs := &countingRangeFS{FS: vfs.NewMemFS()}
	items := make([]memtable.Item, 1000)
	for i := range items {
		items[i] = memtable.Item{Key: fmt.Sprintf("k%06d", i), Value: make([]byte, 200), Deleted: i%11 == 0}
		if items[i].Deleted {
			items[i].Value = nil
		}
	}
	if err := Create(fs, "table", items); err != nil {
		t.Fatal(err)
	}
	r, err := Open(fs, "table")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.index) < 4 {
		t.Fatalf("need multiple blocks, got %d", len(r.index))
	}
	start := string(r.index[2].FirstKey)
	end := string(r.index[3].FirstKey)
	fs.offsets = nil
	it := r.NewRangeIterator(keyrange.Bounds{Start: start, End: end, HasStart: true, HasEnd: true})
	var count int
	for it.Next() {
		key := string(it.Item().Key)
		if key < start || key >= end {
			t.Fatalf("out of range %q", key)
		}
		count++
	}
	if err := it.Error(); err != nil {
		t.Fatal(err)
	}
	if err := it.Close(); err != nil {
		t.Fatal(err)
	}
	if count != int(r.index[2].Records) {
		t.Fatalf("records=%d", count)
	}
	if len(fs.offsets) != 1 || fs.offsets[0] != int64(r.index[2].Offset) {
		t.Fatalf("read offsets %v, wanted only %d", fs.offsets, r.index[2].Offset)
	}
	fs.offsets = nil
	it = r.NewRangeIterator(keyrange.Bounds{Start: "z", HasStart: true})
	if it.Next() || it.Error() != nil || len(fs.offsets) != 0 {
		t.Fatalf("outside range: %v %v", fs.offsets, it.Error())
	}
	if err := it.Close(); err != nil {
		t.Fatal(err)
	}
}
