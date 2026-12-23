package memtable

import (
	"fmt"

	"forgedb/internal/vfs"
	"forgedb/internal/wal"
)

// ReplayWAL validates each complete WAL unit before applying its operations.
// Legacy records are one-operation units; new batch frames are all-or-nothing
// during decoding and are applied only after the entire frame validates.
func ReplayWAL(fs vfs.FS, path string, m *Memtable) error {
	batches, err := wal.ReadBatches(fs, path)
	if err != nil {
		return err
	}
	for batchIndex, batch := range batches {
		// Validate the whole unit before mutating the Memtable. DecodeBatch has
		// already validated record types, but keep this guard at the replay edge.
		for operationIndex, record := range batch {
			if record.Type != wal.RecordPut && record.Type != wal.RecordDelete {
				return fmt.Errorf("WAL batch %d operation %d has unknown type %d", batchIndex, operationIndex, record.Type)
			}
		}
		for _, record := range batch {
			if err := m.Apply(record); err != nil {
				return fmt.Errorf("replay WAL batch %d: %w", batchIndex, err)
			}
		}
	}
	return nil
}
