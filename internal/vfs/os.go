package vfs

import (
	"errors"
	"os"
	"runtime"
)

// ErrDirSyncUnsupported means the operating system does not
// support directory syncing through this implementation.
var ErrDirSyncUnsupported = errors.New(
	"directory syncing is unsupported on this operating system",
)

// OSFS implements FS using the operating system's filesystem.
type OSFS struct{}

// Compile-time check: OSFS must implement FS.
var _ FS = (*OSFS)(nil)

// OSFile wraps an operating system file.
type OSFile struct {
	file *os.File
}

// Compile-time check: OSFile must implement File.
var _ File = (*OSFile)(nil)

// Create creates a new file or truncates an existing file.
func (fs *OSFS) Create(name string) (File, error) {
	f, err := os.OpenFile(
		name,
		os.O_CREATE|os.O_RDWR|os.O_TRUNC,
		0644,
	)
	if err != nil {
		return nil, err
	}

	return &OSFile{file: f}, nil
}

// Open opens an existing file for reading and writing.
func (fs *OSFS) Open(name string) (File, error) {
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}

	return &OSFile{file: f}, nil
}

// OpenAppend opens a file for appending.
// It creates the file if it does not exist.
func (fs *OSFS) OpenAppend(name string) (File, error) {
	f, err := os.OpenFile(
		name,
		os.O_CREATE|os.O_RDWR|os.O_APPEND,
		0644,
	)
	if err != nil {
		return nil, err
	}

	return &OSFile{file: f}, nil
}

// List returns the names of entries inside a directory.
func (fs *OSFS) List(dirname string) ([]string, error) {
	entries, err := os.ReadDir(dirname)
	if err != nil {
		return nil, err
	}

	names := make([]string, 0, len(entries))

	for _, entry := range entries {
		names = append(names, entry.Name())
	}

	return names, nil
}

// Rename renames or moves a file.
func (fs *OSFS) Rename(oldname, newname string) error {
	return os.Rename(oldname, newname)
}

// Remove deletes a file.
func (fs *OSFS) Remove(name string) error {
	return os.Remove(name)
}

// SyncDir requests persistence of directory metadata.
// Go does not provide portable directory syncing on Windows.
func (fs *OSFS) SyncDir(dirname string) error {
	if runtime.GOOS == "windows" {
		return ErrDirSyncUnsupported
	}

	dir, err := os.Open(dirname)
	if err != nil {
		return err
	}
	defer dir.Close()

	return dir.Sync()
}

// Write writes bytes to the file.
func (f *OSFile) Write(p []byte) (int, error) {
	return f.file.Write(p)
}

// Read reads bytes from the file's current position.
func (f *OSFile) Read(p []byte) (int, error) {
	return f.file.Read(p)
}

// ReadAt reads bytes starting at a specific offset.
func (f *OSFile) ReadAt(p []byte, off int64) (int, error) {
	return f.file.ReadAt(p, off)
}

// Sync requests that pending file changes be persisted.
func (f *OSFile) Sync() error {
	return f.file.Sync()
}

// Close closes the file.
func (f *OSFile) Close() error {
	return f.file.Close()
}

// Size returns the current file size in bytes.
func (f *OSFile) Size() (int64, error) {
	info, err := f.file.Stat()
	if err != nil {
		return 0, err
	}

	return info.Size(), nil
}
