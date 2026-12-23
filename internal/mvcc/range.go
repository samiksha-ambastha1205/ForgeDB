package mvcc

import (
	"errors"
	"strings"

	"forgedb/internal/keyrange"
)

// ScanRange returns visible entries in bytewise [Start, End) order.
func (db *DB) ScanRange(bounds keyrange.Bounds) ([]Entry, error) {
	db.mu.Lock()
	defer db.mu.Unlock()
	return db.scanRangeAt(bounds, db.sequence)
}

func (s *Snapshot) ScanRange(bounds keyrange.Bounds) ([]Entry, error) {
	s.db.mu.Lock()
	defer s.db.mu.Unlock()
	if s.released {
		return nil, ErrReleased
	}
	return s.db.scanRangeAt(bounds, s.sequence)
}

func physicalBoundary(key string) string {
	k := versionKey(key, 0)
	return k[:len(k)-8]
}

func physicalRange(bounds keyrange.Bounds) keyrange.Bounds {
	physical := keyrange.Prefix(dataPrefix)
	if bounds.HasStart {
		physical.Start = physicalBoundary(bounds.Start)
	}
	if bounds.HasEnd {
		physical.End = physicalBoundary(bounds.End)
	}
	return physical
}

func (db *DB) changedRange(bounds keyrange.Bounds, after uint64) (bool, error) {
	if after == db.sequence || bounds.Empty() {
		return false, nil
	}
	it, err := db.manager.NewRangeIterator(physicalRange(bounds))
	if err != nil {
		return false, err
	}
	changed := false
	for it.Next() {
		_, seq, decodeErr := decodeVersion(string(it.Item().Key))
		if decodeErr != nil {
			err = decodeErr
			break
		}
		if seq > after {
			changed = true
			break
		}
	}
	return changed, errors.Join(err, it.Error(), it.Close())
}

type rangeCandidate struct {
	Entry
	deleted bool
}

// scanRangeAt merges logical legacy keys with versioned physical keys. Version
// keys sort by logical key and then newest sequence first.
func (db *DB) scanRangeAt(bounds keyrange.Bounds, seq uint64) ([]Entry, error) {
	if bounds.Empty() {
		return nil, nil
	}
	physical := physicalRange(bounds)
	it, err := db.manager.NewRangeIterator(physical)
	if err != nil {
		return nil, err
	}
	var versions []rangeCandidate
	var previous string
	havePrevious := false
	visible := false
	for it.Next() {
		item := it.Item()
		key, version, decodeErr := decodeVersion(string(item.Key))
		if decodeErr != nil {
			err = decodeErr
			break
		}
		if version > db.sequence {
			err = ErrInvalidVersion
			break
		}
		if !havePrevious || key != previous {
			previous, havePrevious, visible = key, true, false
		}
		if visible || version > seq {
			continue
		}
		value, deleted, decodeErr := decodeValue(item.Value)
		if decodeErr != nil {
			err = decodeErr
			break
		}
		versions = append(versions, rangeCandidate{Entry{key, value}, deleted})
		visible = true
	}
	err = errors.Join(err, it.Error(), it.Close())
	if err != nil {
		return nil, err
	}

	// The reserved v| namespace contains physical versions and metadata.
	// Scan legacy keys on either side of it, without visiting that namespace.
	var legacy []Entry
	for _, part := range []keyrange.Bounds{
		{Start: bounds.Start, HasStart: bounds.HasStart, End: "v|", HasEnd: true},
		{Start: "v}", HasStart: true, End: bounds.End, HasEnd: bounds.HasEnd},
	} {
		if part.End == "v|" && part.HasEnd {
			if bounds.HasEnd && bounds.End < part.End {
				part.End = bounds.End
			}
		} else if bounds.HasStart && bounds.Start > part.Start {
			part.Start = bounds.Start
		}
		if part.Empty() {
			continue
		}
		it, err := db.manager.NewRangeIterator(part)
		if err != nil {
			return nil, err
		}
		for it.Next() {
			item := it.Item()
			key := string(item.Key)
			if !strings.HasPrefix(key, "v|") {
				legacy = append(legacy, Entry{key, item.Value})
			}
		}
		if err := errors.Join(it.Error(), it.Close()); err != nil {
			return nil, err
		}
	}
	out := make([]Entry, 0, len(versions)+len(legacy))
	i, j := 0, 0
	for i < len(versions) || j < len(legacy) {
		if j < len(legacy) && (i == len(versions) || legacy[j].Key < versions[i].Key) {
			out = append(out, legacy[j])
			j++
			continue
		}
		if j < len(legacy) && legacy[j].Key == versions[i].Key {
			j++
		}
		if !versions[i].deleted {
			out = append(out, versions[i].Entry)
		}
		i++
	}
	return out, nil
}
