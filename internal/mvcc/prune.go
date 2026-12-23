package mvcc

import (
	"sort"

	"forgedb/internal/storage"
)

// Prune removes versions no live snapshot can observe. The newest version
// at or below the oldest snapshot is retained, including tombstones.
// Physical space is recovered by later LSM compaction.
func (db *DB) Prune() error {
	db.mu.Lock()
	defer db.mu.Unlock()
	oldest := db.sequence
	for seq := range db.snapshots {
		if seq < oldest {
			oldest = seq
		}
	}
	// Delete oldest versions in bounded batches. Update the index only after
	// each successful storage batch, including when a later batch fails.
	for key, versions := range db.versions {
		originalLen := len(versions)
		boundary := sort.Search(len(versions), func(i int) bool { return versions[i] > oldest })
		obsolete := boundary - 1
		for obsolete > 0 {
			n := min(256, obsolete)
			batch := make([]storage.BatchOperation, n)
			for i := range batch {
				batch[i] = storage.BatchOperation{Key: versionKey(key, versions[i]), Delete: true}
			}
			if err := db.manager.WriteBatch(batch); err != nil {
				if len(versions) < originalLen/2 {
					db.versions[key] = append([]uint64(nil), versions...)
				}
				return err
			}
			versions = versions[n:]
			db.versions[key] = versions
			obsolete -= n
		}
		// Release the old backing array when most history was reclaimed.
		if len(versions) < originalLen/2 {
			db.versions[key] = append([]uint64(nil), versions...)
		}
	}
	return nil
}
