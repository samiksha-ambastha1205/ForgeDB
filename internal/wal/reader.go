package wal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"forgedb/internal/vfs"
)

// ReadBatches reads all complete committed units from a WAL file. Legacy
// single-record entries are exposed as one-operation batches. An incomplete
// final record or batch frame is ignored as a whole.
func ReadBatches(fs vfs.FS, path string) ([][]Record, error) {
	file, err := fs.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open WAL file: %w", err)
	}
	defer file.Close()

	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read WAL file: %w", err)
	}

	var batches [][]Record
	offset := 0
	for offset < len(data) {
		var records []Record
		var consumed int
		if len(data[offset:]) >= 4 && binary.BigEndian.Uint32(data[offset:offset+4]) == 0 {
			records, consumed, err = DecodeBatch(data[offset:])
		} else {
			var record Record
			record, consumed, err = DecodeRecord(data[offset:])
			if err == nil {
				records = []Record{record}
			}
		}

		if errors.Is(err, io.ErrUnexpectedEOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("decode WAL unit at offset %d: %w", offset, err)
		}
		if consumed <= 0 {
			return nil, fmt.Errorf("invalid WAL unit size at offset %d", offset)
		}
		batches = append(batches, records)
		offset += consumed
	}
	return batches, nil
}

// ReadAll is retained for callers that need a flattened view of the WAL.
// Recovery code should use ReadBatches to preserve atomic batch boundaries.
func ReadAll(fs vfs.FS, path string) ([]Record, error) {
	batches, err := ReadBatches(fs, path)
	if err != nil {
		return nil, err
	}
	var records []Record
	for _, batch := range batches {
		records = append(records, batch...)
	}
	return records, nil
}
