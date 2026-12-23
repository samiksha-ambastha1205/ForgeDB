package memtable

import (
	"fmt"
	"sync"

	"forgedb/internal/wal"
)

type Entry struct {
	Value   []byte
	Deleted bool
}

type Memtable struct {
	mu      sync.RWMutex
	entries map[string]Entry
	bytes   uint64
	keys    *keyNode
}

func New() *Memtable {
	return &Memtable{
		entries: make(map[string]Entry),
	}
}

func (m *Memtable) Set(key string, value []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.replaceLocked(key, Entry{
		Value:   append([]byte(nil), value...),
		Deleted: false,
	})
}

// Size reports logical key and value bytes, including keys of tombstones.
func (m *Memtable) Size() uint64 {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.bytes
}

func (m *Memtable) replaceLocked(key string, entry Entry) {
	if old, ok := m.entries[key]; ok {
		m.bytes -= uint64(len(key) + len(old.Value))
	} else {
		m.keys = insertKey(m.keys, key)
	}
	m.entries[key] = entry
	m.bytes += uint64(len(key) + len(entry.Value))
}

// Lookup distinguishes a missing key from a deleted key.
func (m *Memtable) Lookup(key string) (Entry, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, exists := m.entries[key]
	if !exists {
		return Entry{}, false
	}

	entry.Value = append([]byte(nil), entry.Value...)
	return entry, true
}

// Get returns only live values.
// It preserves the original API for existing callers.
func (m *Memtable) Get(key string) ([]byte, bool) {
	entry, exists := m.Lookup(key)

	if !exists || entry.Deleted {
		return nil, false
	}

	return entry.Value, true
}

func (m *Memtable) Delete(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.replaceLocked(key, Entry{
		Value:   nil,
		Deleted: true,
	})
}

func (m *Memtable) Apply(record wal.Record) error {
	switch record.Type {
	case wal.RecordPut:
		m.Set(string(record.Key), record.Value)

	case wal.RecordDelete:
		m.Delete(string(record.Key))

	default:
		return fmt.Errorf("unknown WAL record type: %d", record.Type)
	}

	return nil
}
