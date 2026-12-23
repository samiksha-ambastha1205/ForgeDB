package relational

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

func (db *Database) Tables() ([]string, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	entries, err := db.store.Scan("m|table|")
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, strings.TrimPrefix(entry.Key, "m|table|"))
	}
	sort.Strings(names)
	return names, nil
}

// Initialize validates the catalog and its rows and indexes before opening the
// relational database. The format marker is installed atomically for a new
// or legacy store. This check scans the relational namespace on open.
func (db *Database) Initialize() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	format, exists, err := db.store.Get("m|format")
	if err != nil {
		return err
	}
	if exists && (len(format) != 4 || binary.BigEndian.Uint32(format) != 1) {
		return fmt.Errorf("unsupported relational format")
	}
	entries, err := db.store.Scan("m|table|")
	if err != nil {
		return err
	}
	ids := map[uint64]bool{}
	tables := map[uint64]map[uint64]bool{}
	var maxID uint64
	var migration []Mutation
	for _, entry := range entries {
		name := strings.TrimPrefix(entry.Key, "m|table|")
		var stored Table
		if err := json.Unmarshal(entry.Value, &stored); err != nil {
			return fmt.Errorf("decode table %s: %w", name, err)
		}
		if exists && stored.SchemaVersion != 1 {
			return fmt.Errorf("invalid schema version for %s", name)
		}
		t, err := db.table(name)
		if err != nil {
			return err
		}
		if ids[t.ID] {
			return fmt.Errorf("duplicate catalog ID %d", t.ID)
		}
		ids[t.ID] = true
		maxID = max(maxID, t.ID)
		tables[t.ID] = map[uint64]bool{}
		for _, idx := range t.Indexes {
			if ids[idx.ID] {
				return fmt.Errorf("duplicate catalog ID %d", idx.ID)
			}
			ids[idx.ID] = true
			tables[t.ID][idx.ID] = true
			maxID = max(maxID, idx.ID)
		}
		if err := db.verifyTable(t); err != nil {
			return fmt.Errorf("verify %s: %w", name, err)
		}
		if !exists && stored.SchemaVersion == 0 {
			data, err := json.Marshal(t)
			if err != nil {
				return err
			}
			migration = append(migration, Mutation{Key: entry.Key, Value: data})
		}
	}
	next, hasNext, err := db.store.Get("m|next-id")
	if err != nil {
		return err
	}
	if hasNext && (len(next) != 8 || binary.BigEndian.Uint64(next) <= maxID) || !hasNext && maxID != 0 {
		return fmt.Errorf("invalid catalog ID counter")
	}
	for _, prefix := range []string{"r|", "i|"} {
		items, err := db.store.Scan(prefix)
		if err != nil {
			return err
		}
		for _, item := range items {
			if len(item.Key) < 10 {
				return fmt.Errorf("invalid %s key", prefix)
			}
			id := binary.BigEndian.Uint64([]byte(item.Key[2:10]))
			indexes, ok := tables[id]
			if !ok {
				return fmt.Errorf("orphan %s key for table %d", prefix, id)
			}
			if prefix == "i|" {
				if len(item.Key) < 18 || !indexes[binary.BigEndian.Uint64([]byte(item.Key[10:18]))] {
					return fmt.Errorf("orphan index key for table %d", id)
				}
			}
		}
	}
	if !exists {
		migration = append(migration, Mutation{Key: "m|format", Value: binary.BigEndian.AppendUint32(nil, 1)})
		return db.store.Apply(migration)
	}
	return nil
}
