package sstable

import (
	"fmt"
	"sort"

	"forgedb/internal/keyrange"
)

// Item is one key-value entry returned by an SSTable iterator.
type Item struct {
	Key     []byte
	Value   []byte
	Deleted bool
}

// Iterator is the common interface for table and merging iterators.
type Iterator interface {
	Next() bool
	Item() Item
	Error() error
	Close() error
}

// BlockIterator iterates over records in one data block.
type BlockIterator struct {
	items  []Item
	pos    int
	closed bool
	err    error
}

// NewBlockIterator loads and validates one block by its index position.
func (r *Reader) NewBlockIterator(blockIndex int) (*BlockIterator, error) {
	if blockIndex < 0 || blockIndex >= len(r.index) {
		return nil, fmt.Errorf("block index out of range")
	}

	entry := r.index[blockIndex]

	blockData, err := r.readBlock(entry)
	if err != nil {
		return nil, err
	}
	payload, err := decodeBlock(blockData)
	if err != nil {
		return nil, err
	}

	items := make([]Item, 0, entry.Records)
	offset := 0
	previousKey := ""

	for offset < len(payload) {
		record, consumed, err := decodeRecord(payload[offset:])
		if err != nil || consumed <= 0 {
			return nil, ErrCorruptedBlock
		}

		key := string(record.Key)
		if len(items) > 0 && key <= previousKey {
			return nil, ErrCorruptedBlock
		}
		if len(items) == 0 && key != string(entry.FirstKey) {
			return nil, ErrCorruptedIndex
		}

		items = append(items, Item{
			Key:     append([]byte(nil), record.Key...),
			Value:   append([]byte(nil), record.Value...),
			Deleted: record.Deleted,
		})

		previousKey = key
		offset += consumed
	}

	if uint32(len(items)) != entry.Records ||
		len(items) == 0 ||
		previousKey != string(entry.LastKey) {
		return nil, ErrCorruptedIndex
	}

	return &BlockIterator{items: items, pos: -1}, nil
}

func (it *BlockIterator) Next() bool {
	if it == nil || it.closed || it.err != nil {
		return false
	}

	if it.pos+1 >= len(it.items) {
		return false
	}

	it.pos++
	return true
}

func (it *BlockIterator) Item() Item {
	if it == nil || it.pos < 0 || it.pos >= len(it.items) {
		return Item{}
	}

	item := it.items[it.pos]
	return Item{
		Key:     append([]byte(nil), item.Key...),
		Value:   append([]byte(nil), item.Value...),
		Deleted: item.Deleted,
	}
}

func (it *BlockIterator) Error() error {
	if it == nil {
		return nil
	}
	return it.err
}

func (it *BlockIterator) Close() error {
	if it != nil {
		it.closed = true
		it.items = nil
	}
	return nil
}

// TableIterator walks through all blocks in an SSTable.
type TableIterator struct {
	reader     *Reader
	blockIndex int
	block      *BlockIterator
	current    Item
	closed     bool
	err        error
	bounds     keyrange.Bounds
	done       bool
}

func (r *Reader) NewIterator() *TableIterator {
	return &TableIterator{
		reader:     r,
		blockIndex: -1,
	}
}

// NewRangeIterator seeks to the first block intersecting the half-open range.
func (r *Reader) NewRangeIterator(bounds keyrange.Bounds) *TableIterator {
	start := 0
	if bounds.HasStart {
		start = sort.Search(len(r.index), func(i int) bool { return string(r.index[i].LastKey) >= bounds.Start })
	}
	if bounds.Empty() {
		start = len(r.index)
	}
	return &TableIterator{reader: r, blockIndex: start - 1, bounds: bounds}
}

func (it *TableIterator) Next() bool {
	if it == nil || it.closed || it.done || it.err != nil {
		return false
	}

	for {
		if it.block != nil && it.block.Next() {
			it.current = it.block.Item()
			if it.bounds.HasEnd && string(it.current.Key) >= it.bounds.End {
				it.done = true
				return false
			}
			return true
		}

		if it.block != nil {
			if err := it.block.Error(); err != nil {
				it.err = err
				return false
			}
			_ = it.block.Close()
			it.block = nil
		}

		it.blockIndex++
		if it.blockIndex >= len(it.reader.index) {
			it.done = true
			return false
		}
		if it.bounds.HasEnd && string(it.reader.index[it.blockIndex].FirstKey) >= it.bounds.End {
			it.done = true
			return false
		}

		block, err := it.reader.NewBlockIterator(it.blockIndex)
		if err != nil {
			it.err = err
			return false
		}
		it.block = block
		if it.bounds.HasStart {
			start := it.bounds.Start
			block.pos = sort.Search(len(block.items), func(i int) bool { return string(block.items[i].Key) >= start }) - 1
		}
	}
}

func (it *TableIterator) Item() Item {
	if it == nil {
		return Item{}
	}
	return Item{
		Key:     append([]byte(nil), it.current.Key...),
		Value:   append([]byte(nil), it.current.Value...),
		Deleted: it.current.Deleted,
	}
}

func (it *TableIterator) Error() error {
	if it == nil {
		return nil
	}
	return it.err
}

func (it *TableIterator) Close() error {
	if it != nil {
		it.closed = true
		if it.block != nil {
			_ = it.block.Close()
			it.block = nil
		}
	}
	return nil
}
