package mvcc

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// loadVersions reconstructs the in-memory sequence index from recovered
// storage. The iterator emits version keys newest first for each logical key.
func (db *DB) loadVersions() error {
	it, err := db.manager.NewIterator()
	if err != nil {
		return err
	}
	for it.Next() {
		key := string(it.Item().Key)
		if !strings.HasPrefix(key, dataPrefix) {
			continue
		}
		user, seq, err := decodeVersion(key)
		if err != nil {
			return errors.Join(err, it.Close())
		}
		if seq > db.sequence {
			return errors.Join(fmt.Errorf("%w: sequence exceeds committed sequence", ErrInvalidVersion), it.Close())
		}
		versions := db.versions[user]
		if len(versions) > 0 && versions[len(versions)-1] <= seq {
			return errors.Join(fmt.Errorf("%w: unordered versions", ErrInvalidVersion), it.Close())
		}
		db.versions[user] = append(versions, seq)
	}
	err = it.Error()
	closeErr := it.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	for _, versions := range db.versions {
		slices.Reverse(versions)
	}
	return nil
}
