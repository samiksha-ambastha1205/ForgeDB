package sstable

import (
	"fmt"
	"io"
	"sort"

	"forgedb/internal/cache"
	"forgedb/internal/vfs"
)

type Reader struct {
	fs          vfs.FS
	path        string
	index       []blockIndex
	recordCount uint64
	blockCache  *cache.Cache
}

// Open reads the SSTable header, footer, and index.
// Data blocks are loaded only when requested.
func Open(fs vfs.FS, path string) (*Reader, error) { return OpenWithCache(fs, path, nil) }

func OpenWithCache(fs vfs.FS, path string, blockCache *cache.Cache) (*Reader, error) {
	file, err := fs.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	size, err := file.Size()
	if err != nil {
		return nil, err
	}
	if size < int64(headerSize+footerSize) {
		return nil, fmt.Errorf("SSTable file is too small")
	}

	header := make([]byte, headerSize)
	if err := readAtFull(file, header, 0); err != nil {
		return nil, err
	}
	if err := decodeHeader(header); err != nil {
		return nil, err
	}

	footerData := make([]byte, footerSize)
	if err := readAtFull(file, footerData, size-footerSize); err != nil {
		return nil, err
	}
	footer, err := decodeFooter(footerData)
	if err != nil {
		return nil, err
	}

	indexOffset := footer.IndexOffset
	indexLength := uint64(footer.IndexLength)

	if indexOffset < headerSize ||
		indexLength == 0 ||
		indexOffset+indexLength != uint64(size-footerSize) {
		return nil, ErrCorruptedIndex
	}

	indexData := make([]byte, int(indexLength))
	if err := readAtFull(file, indexData, int64(indexOffset)); err != nil {
		return nil, err
	}

	entries, err := decodeIndex(indexData)
	if err != nil {
		return nil, err
	}

	var totalRecords uint64
	var previousEnd uint64 = headerSize

	for _, entry := range entries {
		start := entry.Offset
		end := start + uint64(entry.Length)

		if start < previousEnd || end < start || end > indexOffset {
			return nil, ErrCorruptedIndex
		}

		previousEnd = end
		totalRecords += uint64(entry.Records)
	}

	if totalRecords != footer.RecordCount {
		return nil, ErrCorruptedIndex
	}

	if len(entries) == 0 && footer.RecordCount != 0 {
		return nil, ErrCorruptedIndex
	}

	if len(entries) > 0 && previousEnd != indexOffset {
		return nil, ErrCorruptedIndex
	}

	return &Reader{
		fs:          fs,
		path:        path,
		index:       entries,
		recordCount: footer.RecordCount,
		blockCache:  blockCache,
	}, nil
}

// Get uses the index to locate one data block.
// found is true even when the matching record is a tombstone.

func (r *Reader) Get(key string) (
	value []byte,
	found bool,
	deleted bool,
	err error,
) {
	i := sort.Search(len(r.index), func(i int) bool {
		return string(r.index[i].LastKey) >= key
	})

	if i == len(r.index) {
		return nil, false, false, nil
	}

	entry := r.index[i]
	if key < string(entry.FirstKey) {
		return nil, false, false, nil
	}

	blockData, err := r.readBlock(entry)
	if err != nil {
		return nil, false, false, err
	}
	payload, err := decodeBlock(blockData)
	if err != nil {
		return nil, false, false, err
	}

	offset := 0
	var count uint32
	previousKey := ""
	var matched *diskRecord

	for offset < len(payload) {
		record, consumed, err := decodeRecord(payload[offset:])
		if err != nil || consumed <= 0 {
			return nil, false, false, ErrCorruptedBlock
		}

		currentKey := string(record.Key)
		if count > 0 && currentKey <= previousKey {
			return nil, false, false, ErrCorruptedBlock
		}
		if count == 0 && currentKey != string(entry.FirstKey) {
			return nil, false, false, ErrCorruptedIndex
		}

		if currentKey == key {
			copyRecord := record
			matched = &copyRecord
		}

		previousKey = currentKey
		count++
		offset += consumed
	}

	if count != entry.Records || previousKey != string(entry.LastKey) {
		return nil, false, false, ErrCorruptedIndex
	}

	if matched == nil {
		return nil, false, false, nil
	}

	return append([]byte(nil), matched.Value...), true, matched.Deleted, nil
}
func readAtFull(file vfs.File, data []byte, offset int64) error {
	n, err := file.ReadAt(data, offset)
	if err != nil && err != io.EOF {
		return err
	}
	if n != len(data) {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func (r *Reader) readBlock(entry blockIndex) ([]byte, error) {
	key := fmt.Sprintf("%s:%d:%d", r.path, entry.Offset, entry.Length)
	if data, ok := r.blockCache.Get(key); ok {
		return data, nil
	}
	file, err := r.fs.Open(r.path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data := make([]byte, int(entry.Length))
	if err := readAtFull(file, data, int64(entry.Offset)); err != nil {
		return nil, err
	}
	if _, err := decodeBlock(data); err != nil {
		return nil, err
	}
	r.blockCache.Add(key, data)
	return data, nil
}

// RecordCount returns the number of records declared by the validated footer and index.
func (r *Reader) RecordCount() uint64 { return r.recordCount }

// KeyRange returns the inclusive bounds recorded in the table index.
func (r *Reader) KeyRange() (first, last string, ok bool) {
	if len(r.index) == 0 {
		return "", "", false
	}
	return string(r.index[0].FirstKey), string(r.index[len(r.index)-1].LastKey), true
}
