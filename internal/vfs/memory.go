package vfs

import (
	"errors"
	"io"
	"sort"
	"strings"
	"sync"
)

var (
	ErrFileNotFound = errors.New("file not found")
	ErrFileExists   = errors.New("file already exists")
	ErrClosed       = errors.New("file is closed")
)

// MemFS stores files in memory instead of on disk.
type MemFS struct {
	mu    sync.RWMutex
	files map[string]*memFileData
}

type memFileData struct {
	mu   sync.RWMutex
	data []byte
}

// MemFile represents an opened in-memory file.
type MemFile struct {
	mu     sync.Mutex
	data   *memFileData
	offset int64
	closed bool
}

var _ FS = (*MemFS)(nil)
var _ File = (*MemFile)(nil)

// NewMemFS creates an empty in-memory filesystem.
func NewMemFS() *MemFS {
	return &MemFS{
		files: make(map[string]*memFileData),
	}
}

func cleanName(name string) string {
	return strings.TrimPrefix(name, "/")
}

// Create creates a new file or truncates an existing file.
func (fs *MemFS) Create(name string) (File, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	name = cleanName(name)
	data := &memFileData{}

	fs.files[name] = data

	return &MemFile{data: data}, nil
}

// Open opens an existing file.
func (fs *MemFS) Open(name string) (File, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	data, ok := fs.files[cleanName(name)]
	if !ok {
		return nil, ErrFileNotFound
	}

	return &MemFile{data: data}, nil
}

// OpenAppend opens a file for appending.
func (fs *MemFS) OpenAppend(name string) (File, error) {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	name = cleanName(name)

	data, ok := fs.files[name]
	if !ok {
		data = &memFileData{}
		fs.files[name] = data
	}

	data.mu.RLock()
	offset := int64(len(data.data))
	data.mu.RUnlock()

	return &MemFile{
		data:   data,
		offset: offset,
	}, nil
}

// List returns the files inside a directory.
func (fs *MemFS) List(dirname string) ([]string, error) {
	fs.mu.RLock()
	defer fs.mu.RUnlock()

	dirname = cleanName(dirname)
	if dirname != "" && !strings.HasSuffix(dirname, "/") {
		dirname += "/"
	}

	var names []string

	for name := range fs.files {
		if strings.HasPrefix(name, dirname) {
			remainder := strings.TrimPrefix(name, dirname)

			// Return only direct children.
			if remainder != "" && !strings.Contains(remainder, "/") {
				names = append(names, remainder)
			}
		}
	}

	sort.Strings(names)
	return names, nil
}

// Rename changes a file's name.
func (fs *MemFS) Rename(oldname, newname string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	oldname = cleanName(oldname)
	newname = cleanName(newname)

	data, ok := fs.files[oldname]
	if !ok {
		return ErrFileNotFound
	}

	if _, exists := fs.files[newname]; exists {
		return ErrFileExists
	}

	fs.files[newname] = data
	delete(fs.files, oldname)

	return nil
}

// Remove deletes a file.
func (fs *MemFS) Remove(name string) error {
	fs.mu.Lock()
	defer fs.mu.Unlock()

	name = cleanName(name)

	if _, ok := fs.files[name]; !ok {
		return ErrFileNotFound
	}

	delete(fs.files, name)
	return nil
}

// SyncDir is a no-op because MemFS has no persistent directory metadata.
func (fs *MemFS) SyncDir(dirname string) error {
	return nil
}

// Write writes bytes at the current file offset.
func (f *MemFile) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return 0, ErrClosed
	}

	f.data.mu.Lock()
	defer f.data.mu.Unlock()

	end := f.offset + int64(len(p))

	if end > int64(len(f.data.data)) {
		newData := make([]byte, end)
		copy(newData, f.data.data)
		f.data.data = newData
	}

	n := copy(f.data.data[f.offset:end], p)
	f.offset += int64(n)

	return n, nil
}

// Read reads bytes from the current offset.
func (f *MemFile) Read(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return 0, ErrClosed
	}

	f.data.mu.RLock()
	defer f.data.mu.RUnlock()

	if f.offset >= int64(len(f.data.data)) {
		return 0, io.EOF
	}

	n := copy(p, f.data.data[f.offset:])
	f.offset += int64(n)

	return n, nil
}

// ReadAt reads bytes starting at a specific offset.
func (f *MemFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return 0, ErrClosed
	}

	if off < 0 {
		return 0, errors.New("negative offset")
	}

	f.data.mu.RLock()
	defer f.data.mu.RUnlock()

	if off >= int64(len(f.data.data)) {
		return 0, io.EOF
	}

	n := copy(p, f.data.data[off:])

	if n < len(p) {
		return n, io.EOF
	}

	return n, nil
}

// Sync is a no-op because memory has no disk persistence.
func (f *MemFile) Sync() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return ErrClosed
	}

	return nil
}

// Close closes the file handle.
func (f *MemFile) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	f.closed = true
	return nil
}

// Size returns the current file size.
func (f *MemFile) Size() (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.closed {
		return 0, ErrClosed
	}

	f.data.mu.RLock()
	defer f.data.mu.RUnlock()

	return int64(len(f.data.data)), nil
}
