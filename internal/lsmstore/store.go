// Package lsmstore adapts the persistent storage manager to relational keys.
package lsmstore

import (
	"errors"
	"strings"

	"forgedb/internal/keyrange"
	"forgedb/internal/mvcc"
	"forgedb/internal/relational"
	"forgedb/internal/storage"
)

type Store struct {
	Manager  *storage.Manager
	Versions *mvcc.DB
	Tx       *mvcc.Tx
}

var _ relational.Store = (*Store)(nil)
var _ relational.RangeStore = (*Store)(nil)

func (s *Store) ScanRange(bounds keyrange.Bounds) ([]relational.KV, error) {
	var rows []mvcc.Entry
	var err error
	if s.Tx != nil {
		if err = s.Tx.GuardRange(bounds); err != nil {
			return nil, err
		}
		rows, err = s.Tx.ScanRange(bounds)
	} else if s.Versions != nil {
		rows, err = s.Versions.ScanRange(bounds)
	} else {
		it, openErr := s.Manager.NewRangeIterator(bounds)
		if openErr != nil {
			return nil, openErr
		}
		for it.Next() {
			item := it.Item()
			rows = append(rows, mvcc.Entry{Key: string(item.Key), Value: item.Value})
		}
		err = errors.Join(it.Error(), it.Close())
	}
	if err != nil {
		return nil, err
	}
	out := make([]relational.KV, 0, len(rows))
	for _, row := range rows {
		out = append(out, relational.KV{Key: row.Key, Value: row.Value})
	}
	return out, nil
}

func (s *Store) Get(key string) ([]byte, bool, error) {
	if s.Tx != nil {
		// A schema change must conflict with statements using the old schema.
		if strings.HasPrefix(key, "m|table|") {
			if err := s.Tx.Guard(key); err != nil {
				return nil, false, err
			}
		}
		return s.Tx.Get(key)
	}
	if s.Versions != nil {
		return s.Versions.Get(key)
	}
	return s.Manager.Get(key)
}

// Scan copies the visible entries with the requested prefix in key order.
func (s *Store) Scan(prefix string) (items []relational.KV, err error) {
	if s.Tx != nil || s.Versions != nil {
		var rows []mvcc.Entry
		if s.Tx != nil {
			// Protect backfills and range-based DML against concurrent changes.
			if err = s.Tx.GuardPrefix(prefix); err != nil {
				return nil, err
			}
			rows, err = s.Tx.Scan(prefix)
		} else {
			rows, err = s.Versions.Scan(prefix)
		}
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			items = append(items, relational.KV{Key: row.Key, Value: row.Value})
		}
		return items, nil
	}
	it, err := s.Manager.NewIterator()
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := it.Close(); err == nil {
			err = closeErr
		}
	}()
	for it.Next() {
		item := it.Item()
		key := string(item.Key)
		if !strings.HasPrefix(key, prefix) {
			if key > prefix {
				break
			}
			continue
		}
		items = append(items, relational.KV{Key: key, Value: item.Value})
	}
	if err = it.Error(); err != nil {
		return nil, err
	}
	return items, nil
}

// Apply writes the entire statement as one checksummed WAL batch.
func (s *Store) Apply(ops []relational.Mutation) error {
	batch := make([]storage.BatchOperation, len(ops))
	for i, op := range ops {
		batch[i] = storage.BatchOperation{Key: op.Key, Value: op.Value, Delete: op.Delete}
	}
	if s.Tx != nil {
		return s.Tx.WriteBatch(batch)
	}
	if s.Versions != nil {
		return s.Versions.WriteBatch(batch)
	}
	return s.Manager.WriteBatch(batch)
}
