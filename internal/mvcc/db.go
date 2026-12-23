// Package mvcc provides versioned reads and snapshot-isolated transactions
// over an exclusively owned ForgeDB storage manager.
package mvcc

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"forgedb/internal/storage"
)

var ErrConflict = errors.New("transaction write conflict")
var ErrReleased = errors.New("snapshot released")
var ErrTransactionClosed = errors.New("transaction closed")
var ErrReservedKey = errors.New("reserved key")
var ErrInvalidVersion = errors.New("invalid version")

type Entry struct {
	Key   string
	Value []byte
}

type DB struct {
	mu        sync.Mutex
	manager   *storage.Manager
	sequence  uint64
	snapshots map[uint64]int
	// versions contains ascending committed sequences for each logical key.
	// Values remain in storage. All access is protected by mu.
	versions map[string][]uint64
}

// Open reserves the v| namespace. Existing unversioned keys remain visible
// at sequence zero. The caller must own all writes to the manager.
func Open(manager *storage.Manager) (*DB, error) {
	db := &DB{manager: manager, snapshots: make(map[uint64]int), versions: make(map[string][]uint64)}
	format, ok, err := manager.Get(formatKey)
	if err != nil {
		return nil, err
	}
	if !ok {
		it, err := manager.NewIterator()
		if err != nil {
			return nil, err
		}
		for it.Next() {
			if strings.HasPrefix(string(it.Item().Key), "v|") {
				_ = it.Close()
				return nil, errors.New("reserved version namespace already in use")
			}
		}
		err = it.Error()
		closeErr := it.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
		err = manager.WriteBatch([]storage.BatchOperation{
			{Key: formatKey, Value: binary.BigEndian.AppendUint32(nil, 1)},
			{Key: sequenceKey, Value: binary.BigEndian.AppendUint64(nil, 0)},
		})
		if err != nil {
			return nil, err
		}
		return db, nil
	}
	if len(format) != 4 || binary.BigEndian.Uint32(format) != 1 {
		return nil, errors.New("unsupported MVCC format")
	}
	seq, ok, err := manager.Get(sequenceKey)
	if err != nil {
		return nil, err
	}
	if !ok || len(seq) != 8 {
		return nil, errors.New("invalid MVCC sequence")
	}
	db.sequence = binary.BigEndian.Uint64(seq)
	if err := db.loadVersions(); err != nil {
		return nil, err
	}
	return db, nil
}

func validKey(key string) bool { return !strings.HasPrefix(key, "v|") }

func (db *DB) getAt(key string, seq uint64) ([]byte, bool, uint64, error) {
	if !validKey(key) {
		return nil, false, 0, errors.New("reserved key")
	}
	versions := db.versions[key]
	i := sort.Search(len(versions), func(i int) bool { return versions[i] > seq })
	if i > 0 {
		version := versions[i-1]
		data, ok, err := db.manager.Get(versionKey(key, version))
		if err != nil {
			return nil, false, 0, err
		}
		if !ok {
			return nil, false, 0, fmt.Errorf("%w: indexed version missing", ErrInvalidVersion)
		}
		value, deleted, err := decodeValue(data)
		if err != nil {
			return nil, false, 0, err
		}
		return value, !deleted, version, nil
	}
	value, ok, err := db.manager.Get(key)
	return value, ok, 0, err
}

func (db *DB) scanAt(prefix string, seq uint64) ([]Entry, error) {
	if !validKey(prefix) {
		return nil, errors.New("reserved key prefix")
	}
	it, err := db.manager.NewIterator()
	if err != nil {
		return nil, err
	}
	defer it.Close()
	type candidate struct {
		value   []byte
		seq     uint64
		deleted bool
	}
	found := map[string]candidate{}
	for it.Next() {
		item := it.Item()
		k := string(item.Key)
		version := uint64(0)
		value := item.Value
		deleted := false
		if strings.HasPrefix(k, dataPrefix) {
			k, version, err = decodeVersion(k)
			if err != nil {
				return nil, err
			}
			if version > db.sequence {
				return nil, errors.New("version exceeds committed sequence")
			}
			if version > seq {
				continue
			}
			value, deleted, err = decodeValue(value)
			if err != nil {
				return nil, err
			}
		} else if strings.HasPrefix(k, "v|") {
			continue
		}
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		if prev, ok := found[k]; !ok || version > prev.seq {
			found[k] = candidate{value: append([]byte(nil), value...), seq: version, deleted: deleted}
		}
	}
	if err = it.Error(); err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(found))
	for key, c := range found {
		if !c.deleted {
			out = append(out, Entry{key, c.value})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

func (db *DB) commit(ops []storage.BatchOperation) error {
	if len(ops) == 0 {
		return nil
	}
	if db.sequence == ^uint64(0) {
		return errors.New("sequence exhausted")
	}
	seq := db.sequence + 1
	latest := make(map[string]storage.BatchOperation, len(ops))
	for _, op := range ops {
		if !validKey(op.Key) {
			return fmt.Errorf("reserved key %q", op.Key)
		}
		latest[op.Key] = op
	}
	batch := make([]storage.BatchOperation, 0, len(latest)+1)
	for key, op := range latest {
		batch = append(batch, storage.BatchOperation{Key: versionKey(key, seq), Value: encodeValue(op.Value, op.Delete)})
	}
	batch = append(batch, storage.BatchOperation{Key: sequenceKey, Value: binary.BigEndian.AppendUint64(nil, seq)})
	if err := db.manager.WriteBatch(batch); err != nil {
		return err
	}
	for key := range latest {
		db.versions[key] = append(db.versions[key], seq)
	}
	db.sequence = seq
	return nil
}

func (db *DB) WriteBatch(ops []storage.BatchOperation) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.commit(ops)
}
func (db *DB) Get(key string) ([]byte, bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	v, ok, _, err := db.getAt(key, db.sequence)
	return v, ok, err
}
func (db *DB) Scan(prefix string) ([]Entry, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.scanAt(prefix, db.sequence)
}

type Snapshot struct {
	db       *DB
	sequence uint64
	released bool
}

func (db *DB) NewSnapshot() *Snapshot {
	db.mu.Lock()
	defer db.mu.Unlock()
	db.snapshots[db.sequence]++
	return &Snapshot{db: db, sequence: db.sequence}
}
func (s *Snapshot) Sequence() uint64 { return s.sequence }
func (s *Snapshot) releaseLocked() {
	if s.released {
		return
	}
	s.released = true
	s.db.snapshots[s.sequence]--
	if s.db.snapshots[s.sequence] == 0 {
		delete(s.db.snapshots, s.sequence)
	}
}
func (s *Snapshot) Release() {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	s.releaseLocked()
}
func (s *Snapshot) Get(key string) ([]byte, bool, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if s.released {
		return nil, false, ErrReleased
	}
	v, ok, _, err := s.db.getAt(key, s.sequence)
	return v, ok, err
}
func (s *Snapshot) Scan(prefix string) ([]Entry, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if s.released {
		return nil, ErrReleased
	}
	return s.db.scanAt(prefix, s.sequence)
}
