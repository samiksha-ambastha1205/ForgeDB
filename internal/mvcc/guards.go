package mvcc

import "strings"

// changedPrefixes checks committed versions, including tombstones. The
// caller holds db.mu so validation and commit form one critical section.
func (db *DB) changedPrefixes(prefixes map[string]bool, after uint64) (bool, error) {
	if after == db.sequence {
		return false, nil
	}
	it, err := db.manager.NewIterator()
	if err != nil {
		return false, err
	}
	defer it.Close()
	for it.Next() {
		key := string(it.Item().Key)
		if !strings.HasPrefix(key, dataPrefix) {
			continue
		}
		user, seq, err := decodeVersion(key)
		if err != nil {
			return false, err
		}
		if seq <= after {
			continue
		}
		for prefix := range prefixes {
			if strings.HasPrefix(user, prefix) {
				return true, nil
			}
		}
	}
	return false, it.Error()
}
