package storage

import (
	"forgedb/internal/metrics"
	"forgedb/internal/vfs"
)

// countingFS measures bytes returned by file reads, including metadata and
// compaction reads. Operating-system cache hits are included.
type countingFS struct {
	vfs.FS
	metrics *metrics.Metrics
}

func (fs *countingFS) Open(name string) (vfs.File, error) {
	f, err := fs.FS.Open(name)
	if err != nil {
		return nil, err
	}
	return &countingFile{File: f, metrics: fs.metrics}, nil
}

type countingFile struct {
	vfs.File
	metrics *metrics.Metrics
}

func (f *countingFile) Read(p []byte) (int, error) {
	n, err := f.File.Read(p)
	if n > 0 {
		f.metrics.AddFileBytesRead(uint64(n))
	}
	return n, err
}
func (f *countingFile) ReadAt(p []byte, off int64) (int, error) {
	n, err := f.File.ReadAt(p, off)
	if n > 0 {
		f.metrics.AddFileBytesRead(uint64(n))
	}
	return n, err
}
