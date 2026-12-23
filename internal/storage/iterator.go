package storage

import (
	"errors"
	"sync"

	"forgedb/internal/keyrange"
	"forgedb/internal/memtable"
	"forgedb/internal/sstable"
)

type pinnedIterator struct {
	sstable.Iterator
	manager  *Manager
	files    []string
	once     sync.Once
	closeErr error
}

func (it *pinnedIterator) Next() bool {
	if !it.Iterator.Next() {
		return false
	}
	item := it.Iterator.Item()
	it.manager.runtimeMetrics.AddLogicalBytesRead(uint64(len(item.Key) + len(item.Value)))
	return true
}

func (it *pinnedIterator) Close() error {
	it.once.Do(func() {
		it.closeErr = it.Iterator.Close()
		it.manager.releaseFiles(it.files)
	})
	return it.closeErr
}

// snapshotIterator adapts an immutable Memtable snapshot to the SSTable iterator API.
type snapshotIterator struct {
	items  []sstable.Item
	pos    int
	closed bool
}

func newSnapshotIterator(items []memtable.Item) *snapshotIterator {
	out := make([]sstable.Item, len(items))
	for i, item := range items {
		out[i] = sstable.Item{Key: []byte(item.Key), Value: append([]byte(nil), item.Value...), Deleted: item.Deleted}
	}
	return &snapshotIterator{items: out, pos: -1}
}
func (it *snapshotIterator) Next() bool {
	if it == nil || it.closed || it.pos+1 >= len(it.items) {
		return false
	}
	it.pos++
	return true
}
func (it *snapshotIterator) Item() sstable.Item {
	if it == nil || it.pos < 0 || it.pos >= len(it.items) {
		return sstable.Item{}
	}
	v := it.items[it.pos]
	return sstable.Item{Key: append([]byte(nil), v.Key...), Value: append([]byte(nil), v.Value...), Deleted: v.Deleted}
}
func (it *snapshotIterator) Error() error { return nil }
func (it *snapshotIterator) Close() error {
	if it != nil {
		it.closed = true
		it.items = nil
	}
	return nil
}

// NewIterator returns one sorted, version-resolved scan over all storage layers.
// Sources are ordered newest to oldest: active, frozen newest-first, SSTables newest-first.
func (m *Manager) NewIterator() (sstable.Iterator, error) {
	return m.newIterator(nil)
}

// NewRangeIterator returns a consistent physical scan over [Start, End).
func (m *Manager) NewRangeIterator(bounds keyrange.Bounds) (sstable.Iterator, error) {
	return m.newIterator(&bounds)
}

func (m *Manager) newIterator(bounds *keyrange.Bounds) (sstable.Iterator, error) {
	m.runtimeMetrics.RecordScan()
	// Exclude writes and rotations while taking the in-memory snapshots so
	// the scan has one consistent boundary across active/frozen Memtables.
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, errors.New("database is closed")
	}
	snapshot := func(table *memtable.Memtable) []memtable.Item {
		if bounds != nil {
			return table.RangeSnapshot(*bounds)
		}
		return table.Snapshot()
	}
	activeSnapshot := snapshot(m.active)
	frozenSnapshots := make([][]memtable.Item, len(m.frozen))
	for i, table := range m.frozen {
		frozenSnapshots[i] = snapshot(table)
	}
	files := append([]string(nil), m.flushedFiles...)
	m.pinFilesLocked(files)
	m.mu.Unlock()

	sources := make([]sstable.Iterator, 0, 1+len(frozenSnapshots)+len(files))
	sources = append(sources, newSnapshotIterator(activeSnapshot))
	for i := len(frozenSnapshots) - 1; i >= 0; i-- {
		sources = append(sources, newSnapshotIterator(frozenSnapshots[i]))
	}
	for i := len(files) - 1; i >= 0; i-- {
		reader, err := sstable.OpenWithCache(m.fs, files[i], m.blockCache)
		if err != nil {
			for _, source := range sources {
				_ = source.Close()
			}
			m.releaseFiles(files)
			return nil, err
		}
		if bounds != nil {
			sources = append(sources, reader.NewRangeIterator(*bounds))
		} else {
			sources = append(sources, reader.NewIterator())
		}
	}
	return &pinnedIterator{Iterator: sstable.NewMergeIterator(sources...), manager: m, files: files}, nil
}
