package wal

import (
	"errors"
	"fmt"
	"io"
	"sync"

	"forgedb/internal/vfs"
)

// Writer appends records to a WAL file.
type Writer struct {
	mu       sync.Mutex
	file     vfs.File
	closed   bool
	writeErr error
}

// NewWriter opens a WAL file for appending.
func NewWriter(fs vfs.FS, path string) (*Writer, error) {
	file, err := fs.OpenAppend(path)
	if err != nil {
		return nil, fmt.Errorf("open WAL file: %w", err)
	}

	return &Writer{
		file: file,
	}, nil
}

// Append encodes a record and writes it to the WAL.
func (w *Writer) Append(record Record) error {
	data, err := EncodeRecord(record)
	if err != nil {
		return err
	}

	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return errors.New("WAL writer is closed")
	}

	if w.writeErr != nil {
		return fmt.Errorf("WAL writer has a previous write error: %w", w.writeErr)
	}

	if err := writeFull(w.file, data); err != nil {
		w.writeErr = err
		return fmt.Errorf("append WAL record: %w", err)
	}

	return nil
}

// AppendBatch appends one atomic batch frame and performs exactly one Sync.
// An empty batch is a no-op.
func (w *Writer) AppendBatch(records []Record) error {
	_, err := w.AppendBatchWithStats(records)
	return err
}

// AppendBatchWithStats writes one checksummed batch frame, performs one Sync,
// and returns the exact number of WAL bytes after a successful sync.
func (w *Writer) AppendBatchWithStats(records []Record) (uint64, error) {
	if len(records) == 0 {
		return 0, nil
	}
	encoded, err := EncodeBatch(records)
	if err != nil {
		return 0, err
	}

	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, errors.New("WAL writer is closed")
	}
	if w.writeErr != nil {
		return 0, fmt.Errorf("WAL writer has a previous write error: %w", w.writeErr)
	}
	if err := writeFull(w.file, encoded); err != nil {
		w.writeErr = err
		return 0, fmt.Errorf("append WAL batch frame: %w", err)
	}
	if err := w.file.Sync(); err != nil {
		w.writeErr = err
		return 0, fmt.Errorf("sync WAL batch frame: %w", err)
	}
	return uint64(len(encoded)), nil
}

// Sync flushes WAL data to stable storage.
func (w *Writer) Sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return errors.New("WAL writer is closed")
	}

	if w.writeErr != nil {
		return fmt.Errorf("WAL writer has a previous write error: %w", w.writeErr)
	}

	return w.file.Sync()
}

// Close closes the WAL file.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.closed {
		return nil
	}

	w.closed = true
	return w.file.Close()
}

// writeFull ensures all bytes are written.
func writeFull(file vfs.File, data []byte) error {
	for len(data) > 0 {
		n, err := file.Write(data)

		if n > 0 {
			data = data[n:]
		}

		if err != nil {
			return err
		}

		if n == 0 {
			return io.ErrShortWrite
		}
	}

	return nil
}
