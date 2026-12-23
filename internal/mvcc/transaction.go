package mvcc

import (
	"sort"
	"sync"

	"forgedb/internal/keyrange"
	"forgedb/internal/storage"
)

type Tx struct {
	mu            sync.Mutex
	snapshot      *Snapshot
	writes        map[string]storage.BatchOperation
	guardKeys     map[string]bool
	guardPrefixes map[string]bool
	guardRanges   []keyrange.Bounds
	closed        bool
}

// GuardRange rejects commits if a key in the range changed since Begin.
func (tx *Tx) GuardRange(bounds keyrange.Bounds) error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return ErrTransactionClosed
	}
	if !bounds.Empty() {
		tx.guardRanges = append(tx.guardRanges, bounds)
	}
	return nil
}

func (db *DB) Begin() *Tx {
	return &Tx{snapshot: db.NewSnapshot(), writes: make(map[string]storage.BatchOperation), guardKeys: make(map[string]bool), guardPrefixes: make(map[string]bool)}
}

// Guard and GuardPrefix require the specified key or range to remain
// unchanged since the snapshot. They support catalog and index maintenance.
func (tx *Tx) Guard(key string) error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return ErrTransactionClosed
	}
	if !validKey(key) {
		return ErrReservedKey
	}
	tx.guardKeys[key] = true
	return nil
}
func (tx *Tx) GuardPrefix(prefix string) error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return ErrTransactionClosed
	}
	if !validKey(prefix) {
		return ErrReservedKey
	}
	tx.guardPrefixes[prefix] = true
	return nil
}

// WriteBatch stages all operations or none if a key is invalid.
func (tx *Tx) WriteBatch(ops []storage.BatchOperation) error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return ErrTransactionClosed
	}
	for _, op := range ops {
		if !validKey(op.Key) {
			return ErrReservedKey
		}
	}
	for _, op := range ops {
		op.Value = append([]byte(nil), op.Value...)
		tx.writes[op.Key] = op
	}
	return nil
}

func (tx *Tx) Get(key string) ([]byte, bool, error) {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return nil, false, ErrTransactionClosed
	}
	if op, ok := tx.writes[key]; ok {
		return append([]byte(nil), op.Value...), !op.Delete, nil
	}
	return tx.snapshot.Get(key)
}
func (tx *Tx) Put(key string, value []byte) error {
	return tx.write(storage.BatchOperation{Key: key, Value: value})
}
func (tx *Tx) Delete(key string) error {
	return tx.write(storage.BatchOperation{Key: key, Delete: true})
}
func (tx *Tx) write(op storage.BatchOperation) error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return ErrTransactionClosed
	}
	if !validKey(op.Key) {
		return ErrReservedKey
	}
	op.Value = append([]byte(nil), op.Value...)
	tx.writes[op.Key] = op
	return nil
}
func (tx *Tx) Scan(prefix string) ([]Entry, error) {
	if !validKey(prefix) {
		return nil, ErrReservedKey
	}
	return tx.ScanRange(keyrange.Prefix(prefix))
}

func (tx *Tx) ScanRange(bounds keyrange.Bounds) ([]Entry, error) {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return nil, ErrTransactionClosed
	}
	rows, err := tx.snapshot.ScanRange(bounds)
	if err != nil {
		return nil, err
	}
	merged := make(map[string][]byte, len(rows))
	for _, row := range rows {
		merged[row.Key] = row.Value
	}
	for k, op := range tx.writes {
		if !bounds.Contains(k) {
			continue
		}
		if op.Delete {
			delete(merged, k)
		} else {
			merged[k] = append([]byte(nil), op.Value...)
		}
	}
	out := make([]Entry, 0, len(merged))
	for k, v := range merged {
		out = append(out, Entry{k, v})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// Commit serializes validation with publication. Only written keys are
// checked, so disjoint writes can exhibit write skew.
func (tx *Tx) Commit() error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return ErrTransactionClosed
	}
	tx.closed = true
	db := tx.snapshot.db
	db.mu.Lock()
	defer db.mu.Unlock()
	defer tx.snapshot.releaseLocked()
	for key := range tx.guardKeys {
		_, _, seq, err := db.getAt(key, db.sequence)
		if err != nil {
			return err
		}
		if seq > tx.snapshot.sequence {
			return ErrConflict
		}
	}
	if len(tx.guardPrefixes) > 0 {
		changed, err := db.changedPrefixes(tx.guardPrefixes, tx.snapshot.sequence)
		if err != nil {
			return err
		}
		if changed {
			return ErrConflict
		}
	}
	for _, bounds := range tx.guardRanges {
		changed, err := db.changedRange(bounds, tx.snapshot.sequence)
		if err != nil {
			return err
		}
		if changed {
			return ErrConflict
		}
	}
	for key := range tx.writes {
		_, _, seq, err := db.getAt(key, db.sequence)
		if err != nil {
			return err
		}
		if seq > tx.snapshot.sequence {
			return ErrConflict
		}
	}
	ops := make([]storage.BatchOperation, 0, len(tx.writes))
	for _, op := range tx.writes {
		ops = append(ops, op)
	}
	return db.commit(ops)
}
func (tx *Tx) Rollback() error {
	tx.mu.Lock()
	defer tx.mu.Unlock()
	if tx.closed {
		return ErrTransactionClosed
	}
	tx.closed = true
	tx.snapshot.Release()
	return nil
}
