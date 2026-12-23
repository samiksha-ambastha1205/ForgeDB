package relational

import (
	"strings"

	"forgedb/internal/keyrange"
)

func (s *statementStore) ScanRange(bounds keyrange.Bounds) ([]KV, error) {
	items, err := scanStoreRange(s.base, bounds)
	if err != nil {
		return nil, err
	}
	merged := make(map[string][]byte, len(items))
	for _, item := range items {
		merged[item.Key] = item.Value
	}
	for key, op := range s.changes {
		if !bounds.Contains(key) {
			continue
		}
		if op.Delete {
			delete(merged, key)
		} else {
			merged[key] = append([]byte(nil), op.Value...)
		}
	}
	out := make([]KV, 0, len(merged))
	for key, value := range merged {
		out = append(out, KV{key, value})
	}
	SortKeys(out)
	return out, nil
}

// Atomic executes a statement against a private overlay and publishes all
// mutations together. The callback must not retain the supplied database.
func (db *Database) Atomic(fn func(*Database) error) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	overlay := &statementStore{base: db.store, changes: map[string]Mutation{}}
	if err := fn(&Database{store: overlay}); err != nil {
		return err
	}
	var ops []Mutation
	for _, op := range overlay.changes {
		ops = append(ops, op)
	}
	if len(ops) == 0 {
		return nil
	}
	return db.store.Apply(ops)
}

type statementStore struct {
	base    Store
	changes map[string]Mutation
}

func (s *statementStore) Get(key string) ([]byte, bool, error) {
	if op, ok := s.changes[key]; ok {
		return append([]byte(nil), op.Value...), !op.Delete, nil
	}
	return s.base.Get(key)
}
func (s *statementStore) Scan(prefix string) ([]KV, error) {
	items, err := s.base.Scan(prefix)
	if err != nil {
		return nil, err
	}
	merged := make(map[string][]byte, len(items))
	for _, item := range items {
		merged[item.Key] = item.Value
	}
	for key, op := range s.changes {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		if op.Delete {
			delete(merged, key)
		} else {
			merged[key] = op.Value
		}
	}
	out := make([]KV, 0, len(merged))
	for key, value := range merged {
		out = append(out, KV{key, append([]byte(nil), value...)})
	}
	SortKeys(out)
	return out, nil
}
func (s *statementStore) Apply(ops []Mutation) error {
	for _, op := range ops {
		op.Value = append([]byte(nil), op.Value...)
		s.changes[op.Key] = op
	}
	return nil
}
