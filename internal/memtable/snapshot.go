package memtable

import (
	"sort"
)

type Item struct {
	Key     string
	Value   []byte
	Deleted bool
}

func (m *Memtable) Snapshot() []Item {
	m.mu.RLock()
	defer m.mu.RUnlock()

	items := make([]Item, 0, len(m.entries))

	for key, entry := range m.entries {
		items = append(items, Item{
			Key:     key,
			Value:   append([]byte(nil), entry.Value...),
			Deleted: entry.Deleted,
		})
	}

	sort.Slice(items, func(i, j int) bool {
		return items[i].Key < items[j].Key
	})

	return items
}
