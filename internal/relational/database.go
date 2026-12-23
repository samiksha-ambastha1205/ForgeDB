package relational

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"

	"forgedb/internal/keyrange"
)

// Store provides ordered prefix scans and atomic mutations. Scan returns
// independent copies in key order. A Database must own writes to its namespace.
type Store interface {
	Get(key string) ([]byte, bool, error)
	Scan(prefix string) ([]KV, error)
	Apply([]Mutation) error
}

// RangeStore is an optional bounded-scan capability of a Store.
type RangeStore interface {
	ScanRange(keyrange.Bounds) ([]KV, error)
}

func scanStoreRange(store Store, bounds keyrange.Bounds) ([]KV, error) {
	if ranged, ok := store.(RangeStore); ok {
		return ranged.ScanRange(bounds)
	}
	items, err := store.Scan("")
	if err != nil {
		return nil, err
	}
	out := make([]KV, 0)
	for _, item := range items {
		if bounds.Contains(item.Key) {
			out = append(out, item)
		}
	}
	return out, nil
}

type KV struct {
	Key   string
	Value []byte
}
type Mutation struct {
	Key    string
	Value  []byte
	Delete bool
}
type Index struct {
	ID     uint64
	Name   string
	Column int
	Unique bool
}
type Table struct {
	SchemaVersion uint32
	ID            uint64
	Name          string
	Columns       []Column
	PrimaryKey    []int
	Indexes       []Index
}

// Database serializes catalog and row changes so constraint checks and their
// atomic writes cannot race within this instance.
type Database struct {
	mu    sync.Mutex
	store Store
}

func Open(store Store) *Database { return &Database{store: store} }

func catalogKey(name string) string { return "m|table|" + name }
func idPrefix(kind string, ids ...uint64) string {
	b := []byte(kind)
	for _, id := range ids {
		b = binary.BigEndian.AppendUint64(b, id)
	}
	return string(b)
}
func rowPrefix(t Table) string              { return idPrefix("r|", t.ID) }
func indexPrefix(t Table, idx Index) string { return idPrefix("i|", t.ID, idx.ID) }
func validName(s string) bool {
	return s != "" && !strings.ContainsAny(s, "|\x00") && s == strings.ToLower(s)
}
func (db *Database) table(name string) (Table, error) {
	var t Table
	data, ok, err := db.store.Get(catalogKey(name))
	if err != nil {
		return t, err
	}
	if !ok {
		return t, fmt.Errorf("table %q not found", name)
	}
	if err = json.Unmarshal(data, &t); err != nil {
		return t, fmt.Errorf("decode table: %w", err)
	}
	if t.SchemaVersion == 0 {
		t.SchemaVersion = 1
	} // legacy catalog
	if t.SchemaVersion != 1 || t.Name != name || t.ID == 0 {
		return Table{}, fmt.Errorf("invalid or unsupported table metadata for %q", name)
	}
	if err := validateDefinition(t.Name, t.Columns, t.PrimaryKey); err != nil {
		return Table{}, err
	}
	ids := map[uint64]bool{t.ID: true}
	names := map[string]bool{}
	for _, idx := range t.Indexes {
		if idx.ID == 0 || ids[idx.ID] || !validName(idx.Name) || names[idx.Name] ||
			idx.Column < 0 || idx.Column >= len(t.Columns) || !keyType(t.Columns[idx.Column].Type) {
			return Table{}, fmt.Errorf("invalid index metadata for %q", name)
		}
		ids[idx.ID], names[idx.Name] = true, true
	}
	return t, nil
}

func keyType(t Type) bool { return t == Boolean || t == Int64 || t == String }

func validateDefinition(name string, columns []Column, primary []int) error {
	if !validName(name) || len(columns) == 0 || len(primary) == 0 {
		return errors.New("invalid table definition")
	}
	seen := map[string]bool{}
	for _, c := range columns {
		if !validName(c.Name) || seen[c.Name] || c.Type < Boolean || c.Type > Bytes {
			return errors.New("invalid column definition")
		}
		seen[c.Name] = true
	}
	used := map[int]bool{}
	for _, i := range primary {
		if i < 0 || i >= len(columns) || used[i] || columns[i].Nullable || !keyType(columns[i].Type) {
			return errors.New("invalid primary key column")
		}
		used[i] = true
	}
	return nil
}
func (db *Database) nextID() (uint64, error) {
	data, ok, err := db.store.Get("m|next-id")
	if err != nil {
		return 0, err
	}
	if !ok {
		return 1, nil
	}
	if len(data) != 8 {
		return 0, errors.New("invalid catalog ID counter")
	}
	id := binary.BigEndian.Uint64(data)
	if id == 0 || id == ^uint64(0) {
		return 0, errors.New("catalog ID exhausted")
	}
	return id, nil
}
func catalogChanges(t Table, next uint64) ([]Mutation, error) {
	b, err := json.Marshal(t)
	if err != nil {
		return nil, err
	}
	return []Mutation{{Key: catalogKey(t.Name), Value: b}, {Key: "m|next-id", Value: binary.BigEndian.AppendUint64(nil, next)}}, nil
}

func (db *Database) CreateTable(name string, columns []Column, primary []int) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	if err := validateDefinition(name, columns, primary); err != nil {
		return err
	}
	if _, ok, err := db.store.Get(catalogKey(name)); err != nil {
		return err
	} else if ok {
		return fmt.Errorf("table %q already exists", name)
	}
	id, err := db.nextID()
	if err != nil {
		return err
	}
	t := Table{SchemaVersion: 1, ID: id, Name: name, Columns: columns, PrimaryKey: primary}
	ops, err := catalogChanges(t, id+1)
	if err != nil {
		return err
	}
	return db.store.Apply(ops)
}
func (db *Database) DescribeTable(name string) (Table, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.table(name)
}
func (db *Database) DropTable(name string) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(name)
	if err != nil {
		return err
	}
	var ops []Mutation
	for _, prefix := range []string{rowPrefix(t), idPrefix("i|", t.ID)} {
		items, err := db.store.Scan(prefix)
		if err != nil {
			return err
		}
		for _, item := range items {
			ops = append(ops, Mutation{Key: item.Key, Delete: true})
		}
	}
	ops = append(ops, Mutation{Key: catalogKey(name), Delete: true})
	return db.store.Apply(ops)
}
func primaryBytes(t Table, values []any) ([]byte, error) {
	if len(values) != len(t.PrimaryKey) {
		return nil, errors.New("primary key length mismatch")
	}
	for i, col := range t.PrimaryKey {
		if _, err := EncodeRow([]Column{t.Columns[col]}, []any{values[i]}); err != nil {
			return nil, err
		}
	}
	return EncodeKey(values...)
}
func rowKey(t Table, values []any) (string, error) {
	if len(values) != len(t.Columns) {
		return "", errors.New("row column count mismatch")
	}
	pk := make([]any, len(t.PrimaryKey))
	for i, col := range t.PrimaryKey {
		pk[i] = values[col]
	}
	b, err := primaryBytes(t, pk)
	return rowPrefix(t) + string(b), err
}
func indexEntry(t Table, idx Index, values []any, key string) (Mutation, bool, error) {
	v := values[idx.Column]
	// NULL values are omitted from indexes and do not conflict in unique indexes.
	if v == nil {
		return Mutation{}, false, nil
	}
	b, err := EncodeKey(v)
	if err != nil {
		return Mutation{}, false, err
	}
	k := indexPrefix(t, idx) + string(b)
	if !idx.Unique {
		k += strings.TrimPrefix(key, rowPrefix(t))
	}
	return Mutation{Key: k, Value: []byte(key)}, true, nil
}
func (db *Database) insertOps(t Table, row []any) ([]Mutation, error) {
	data, err := EncodeRow(t.Columns, row)
	if err != nil {
		return nil, err
	}
	key, err := rowKey(t, row)
	if err != nil {
		return nil, err
	}
	if _, ok, err := db.store.Get(key); err != nil {
		return nil, err
	} else if ok {
		return nil, errors.New("duplicate primary key")
	}
	ops := []Mutation{{Key: key, Value: data}}
	for _, idx := range t.Indexes {
		op, ok, err := indexEntry(t, idx, row, key)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if idx.Unique {
			if _, exists, err := db.store.Get(op.Key); err != nil {
				return nil, err
			} else if exists {
				return nil, errors.New("duplicate unique index value")
			}
		}
		ops = append(ops, op)
	}
	return ops, nil
}
func (db *Database) Insert(name string, row []any) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(name)
	if err != nil {
		return err
	}
	ops, err := db.insertOps(t, row)
	if err != nil {
		return err
	}
	return db.store.Apply(ops)
}
func (db *Database) Get(name string, pk []any) ([]any, bool, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(name)
	if err != nil {
		return nil, false, err
	}
	b, err := primaryBytes(t, pk)
	if err != nil {
		return nil, false, err
	}
	data, ok, err := db.store.Get(rowPrefix(t) + string(b))
	if err != nil || !ok {
		return nil, ok, err
	}
	row, err := DecodeRow(t.Columns, data)
	return row, err == nil, err
}
func (db *Database) removeOps(t Table, key string, row []any) ([]Mutation, error) {
	ops := []Mutation{{Key: key, Delete: true}}
	for _, idx := range t.Indexes {
		op, ok, err := indexEntry(t, idx, row, key)
		if err != nil {
			return nil, err
		}
		if ok {
			ops = append(ops, Mutation{Key: op.Key, Delete: true})
		}
	}
	return ops, nil
}
func (db *Database) Delete(name string, pk []any) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(name)
	if err != nil {
		return err
	}
	b, err := primaryBytes(t, pk)
	if err != nil {
		return err
	}
	key := rowPrefix(t) + string(b)
	data, ok, err := db.store.Get(key)
	if err != nil || !ok {
		return err
	}
	row, err := DecodeRow(t.Columns, data)
	if err != nil {
		return err
	}
	ops, err := db.removeOps(t, key, row)
	if err != nil {
		return err
	}
	return db.store.Apply(ops)
}

// Update replaces a row. Its primary key must remain unchanged.
func (db *Database) Update(name string, pk []any, row []any) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(name)
	if err != nil {
		return err
	}
	b, err := primaryBytes(t, pk)
	if err != nil {
		return err
	}
	key := rowPrefix(t) + string(b)
	data, ok, err := db.store.Get(key)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("row not found")
	}
	old, err := DecodeRow(t.Columns, data)
	if err != nil {
		return err
	}
	newKey, err := rowKey(t, row)
	if err != nil {
		return err
	}
	if newKey != key {
		return errors.New("primary key update is not supported")
	}
	encoded, err := EncodeRow(t.Columns, row)
	if err != nil {
		return err
	}
	ops, err := db.removeOps(t, key, old)
	if err != nil {
		return err
	}
	ops = append(ops, Mutation{Key: key, Value: encoded})
	for _, idx := range t.Indexes {
		op, ok, err := indexEntry(t, idx, row, key)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if idx.Unique {
			existing, exists, err := db.store.Get(op.Key)
			if err != nil {
				return err
			}
			if exists && string(existing) != key {
				return errors.New("duplicate unique index value")
			}
		}
		ops = append(ops, op)
	}
	return db.store.Apply(ops)
}

// Scan returns rows in primary-key order over [start,end). Nil bounds are open.
func (db *Database) Scan(name string, start, end []any) ([][]any, error) {
	return db.ScanWithBounds(name, start, end, false, false)
}

// ScanWithBounds supports inclusive and exclusive primary-key endpoints.
func (db *Database) ScanWithBounds(name string, start, end []any, exclusiveStart, inclusiveEnd bool) ([][]any, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(name)
	if err != nil {
		return nil, err
	}
	bounds := keyrange.Prefix(rowPrefix(t))
	if start != nil {
		b, err := primaryBytes(t, start)
		if err != nil {
			return nil, err
		}
		bounds.Start = rowPrefix(t) + string(b)
		if exclusiveStart {
			bounds.Start += "\x00"
		}
	}
	if end != nil {
		b, err := primaryBytes(t, end)
		if err != nil {
			return nil, err
		}
		bounds.End = rowPrefix(t) + string(b)
		if inclusiveEnd {
			bounds.End += "\x00"
		}
	}
	if bounds.Empty() {
		return nil, nil
	}
	items, err := scanStoreRange(db.store, bounds)
	if err != nil {
		return nil, err
	}
	var rows [][]any
	for _, item := range items {
		row, err := DecodeRow(t.Columns, item.Value)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}
func (db *Database) ScanAll(name string) ([][]any, error) { return db.Scan(name, nil, nil) }

func (db *Database) CreateIndex(table, name, column string, unique bool) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(table)
	if err != nil {
		return err
	}
	if !validName(name) {
		return errors.New("invalid index name")
	}
	for _, idx := range t.Indexes {
		if idx.Name == name {
			return errors.New("index already exists")
		}
	}
	col := -1
	for i, c := range t.Columns {
		if c.Name == column {
			col = i
		}
	}
	if col < 0 || (t.Columns[col].Type != Boolean && t.Columns[col].Type != Int64 && t.Columns[col].Type != String) {
		return errors.New("index requires a boolean, integer or string column")
	}
	id, err := db.nextID()
	if err != nil {
		return err
	}
	idx := Index{ID: id, Name: name, Column: col, Unique: unique}
	items, err := db.store.Scan(rowPrefix(t))
	if err != nil {
		return err
	}
	var ops []Mutation
	seen := map[string]bool{}
	for _, item := range items {
		row, err := DecodeRow(t.Columns, item.Value)
		if err != nil {
			return err
		}
		op, ok, err := indexEntry(t, idx, row, item.Key)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if seen[op.Key] {
			return errors.New("duplicate unique index value")
		}
		seen[op.Key] = true
		ops = append(ops, op)
	}
	t.Indexes = append(t.Indexes, idx)
	meta, err := catalogChanges(t, id+1)
	if err != nil {
		return err
	}
	return db.store.Apply(append(ops, meta...))
}

// IndexScan returns rows whose indexed value is in [lo,hi). Nil bounds are open.
func (db *Database) IndexScan(table, name string, lo, hi any) ([][]any, error) {
	return db.indexScan(table, name, lo, hi, false)
}

// IndexLookup returns rows with exactly the supplied non-null indexed value.
func (db *Database) IndexLookup(table, name string, value any) ([][]any, error) {
	if value == nil {
		return nil, nil
	}
	return db.indexScan(table, name, value, nil, true)
}

func (db *Database) indexScan(table, name string, lo, hi any, equal bool) ([][]any, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(table)
	if err != nil {
		return nil, err
	}
	var idx Index
	found := false
	for _, i := range t.Indexes {
		if i.Name == name {
			idx = i
			found = true
			break
		}
	}
	if !found {
		return nil, errors.New("index not found")
	}
	bound := func(v any) (string, error) {
		if v == nil {
			return "", nil
		}
		if _, err := EncodeRow([]Column{t.Columns[idx.Column]}, []any{v}); err != nil {
			return "", err
		}
		b, err := EncodeKey(v)
		return string(b), err
	}
	low, err := bound(lo)
	if err != nil {
		return nil, err
	}
	high, err := bound(hi)
	if err != nil {
		return nil, err
	}
	items, err := db.store.Scan(indexPrefix(t, idx))
	if err != nil {
		return nil, err
	}
	var rows [][]any
	for _, item := range items {
		suffix := strings.TrimPrefix(item.Key, indexPrefix(t, idx))
		if equal && !strings.HasPrefix(suffix, low) {
			continue
		}
		if (lo != nil && suffix < low) || (hi != nil && suffix >= high) {
			continue
		}
		data, ok, err := db.store.Get(string(item.Value))
		if err != nil {
			return nil, err
		}
		if !ok {
			return nil, errors.New("index points to missing row")
		}
		row, err := DecodeRow(t.Columns, data)
		if err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// VerifyTable checks both directions of every index against the stored rows.
func (db *Database) VerifyTable(name string) error {
	db.mu.Lock()
	defer db.mu.Unlock()
	t, err := db.table(name)
	if err != nil {
		return err
	}
	return db.verifyTable(t)
}

func (db *Database) verifyTable(t Table) error {
	rows, err := db.store.Scan(rowPrefix(t))
	if err != nil {
		return err
	}
	expected := map[string][]byte{}
	for _, item := range rows {
		row, err := DecodeRow(t.Columns, item.Value)
		if err != nil {
			return err
		}
		key, err := rowKey(t, row)
		if err != nil || key != item.Key {
			return errors.New("row key mismatch")
		}
		for _, idx := range t.Indexes {
			op, ok, err := indexEntry(t, idx, row, key)
			if err != nil {
				return err
			}
			if !ok {
				continue
			}
			if _, exists := expected[op.Key]; exists {
				return errors.New("duplicate index entry")
			}
			expected[op.Key] = op.Value
		}
	}
	actual, err := db.store.Scan(idPrefix("i|", t.ID))
	if err != nil {
		return err
	}
	for _, item := range actual {
		want, ok := expected[item.Key]
		if !ok || !bytes.Equal(want, item.Value) {
			return errors.New("unexpected index entry")
		}
		delete(expected, item.Key)
	}
	if len(expected) != 0 {
		return errors.New("missing index entry")
	}
	return nil
}

// SortKeys is useful for Store implementations that keep their data in maps.
func SortKeys(items []KV) {
	sort.Slice(items, func(i, j int) bool { return items[i].Key < items[j].Key })
}
