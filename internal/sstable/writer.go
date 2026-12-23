package sstable

import (
	"fmt"

	"forgedb/internal/memtable"
	"forgedb/internal/vfs"
)

// Create writes sorted Memtable entries into a block-based SSTable.
func Create(fs vfs.FS, path string, items []memtable.Item) error {
	for i, item := range items {
		if i > 0 && items[i-1].Key >= item.Key {
			return fmt.Errorf("SSTable entries must have strictly increasing keys")
		}
		if item.Deleted && len(item.Value) != 0 {
			return fmt.Errorf("deleted entry %q must not have a value", item.Key)
		}
	}

	file, err := fs.Create(path)
	if err != nil {
		return err
	}

	writeErr := writeFull(file, encodeHeader())
	var entries []blockIndex
	var blockPayload []byte
	var firstKey, lastKey []byte
	var blockRecords uint32
	var fileOffset uint64 = headerSize

	flushBlock := func() error {
		if blockRecords == 0 {
			return nil
		}

		encoded, err := encodeBlock(blockPayload)
		if err != nil {
			return err
		}
		if err := writeFull(file, encoded); err != nil {
			return err
		}

		entries = append(entries, blockIndex{
			FirstKey: append([]byte(nil), firstKey...),
			LastKey:  append([]byte(nil), lastKey...),
			Offset:   fileOffset,
			Length:   uint32(len(encoded)),
			Records:  blockRecords,
		})

		fileOffset += uint64(len(encoded))
		blockPayload = nil
		firstKey = nil
		lastKey = nil
		blockRecords = 0
		return nil
	}

	if writeErr == nil {
		for _, item := range items {
			record, err := encodeRecord(diskRecord{
				Key:     []byte(item.Key),
				Value:   item.Value,
				Deleted: item.Deleted,
			})
			if err != nil {
				writeErr = err
				break
			}

			// Do not split records across blocks.
			if blockRecords > 0 &&
				len(blockPayload)+len(record) > targetBlockSize {
				if err := flushBlock(); err != nil {
					writeErr = err
					break
				}
			}

			if blockRecords == 0 {
				firstKey = []byte(item.Key)
			}
			lastKey = []byte(item.Key)
			blockPayload = append(blockPayload, record...)
			blockRecords++
		}
	}

	if writeErr == nil {
		writeErr = flushBlock()
	}

	if writeErr == nil {
		indexData, err := encodeIndex(entries)
		if err != nil {
			writeErr = err
		} else {
			indexOffset := fileOffset
			writeErr = writeFull(file, indexData)
			if writeErr == nil {
				fileOffset += uint64(len(indexData))
				footer := encodeFooter(tableFooter{
					IndexOffset: indexOffset,
					IndexLength: uint32(len(indexData)),
					RecordCount: uint64(len(items)),
				})
				writeErr = writeFull(file, footer)
			}
		}
	}

	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()

	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func writeFull(file vfs.File, data []byte) error {
	for len(data) > 0 {
		n, err := file.Write(data)
		if err != nil {
			return err
		}
		if n <= 0 {
			return fmt.Errorf("write made no progress")
		}
		data = data[n:]
	}
	return nil
}

// Keep binary imported here for compatibility with the block format's
// fixed-width integer conventions.
