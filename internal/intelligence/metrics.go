package intelligence

import (
	"fmt"

	"forgedb/internal/metrics"
)

// FromStorage converts consecutive snapshots from the same manager into
// interval deltas. A restart or counter reset requires a new baseline.
func FromStorage(before, after metrics.Snapshot, l0Files uint64) (Sample, error) {
	delta := func(a, b uint64) (uint64, error) {
		if b < a {
			return 0, fmt.Errorf("storage counters reset")
		}
		return b - a, nil
	}
	var s Sample
	pairs := []struct {
		a, b uint64
		dest *uint64
	}{
		{before.PointReads, after.PointReads, &s.PointReads},
		{before.Scans, after.Scans, &s.Scans},
		{before.WriteOperations, after.WriteOperations, &s.Writes},
		{before.CacheHits, after.CacheHits, &s.CacheHits},
		{before.CacheMisses, after.CacheMisses, &s.CacheMisses},
		{before.BloomChecks, after.BloomChecks, &s.BloomChecks},
		{before.BloomRejections, after.BloomRejections, &s.BloomRejections},
		{before.UserBytesWritten, after.UserBytesWritten, &s.UserBytes},
		{before.WALBytesWritten, after.WALBytesWritten, &s.WALBytes},
		{before.FlushBytesWritten, after.FlushBytesWritten, &s.FlushBytes},
		{before.CompactionBytesRead, after.CompactionBytesRead, &s.CompactionReadBytes},
		{before.CompactionBytesWritten, after.CompactionBytesWritten, &s.CompactionWriteBytes},
	}
	for _, p := range pairs {
		n, err := delta(p.a, p.b)
		if err != nil {
			return Sample{}, err
		}
		*p.dest = n
	}
	s.L0Files = l0Files
	return s, nil
}
