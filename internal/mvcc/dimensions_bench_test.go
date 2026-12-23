package mvcc

import (
	"fmt"
	"testing"

	"forgedb/internal/keyrange"
	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

// Run with -benchtime=1x. The filesystem is in memory, so these measurements
// describe storage-layer work and cache behavior, not device latency.
func BenchmarkPhase12Dimensions(b *testing.B) {
	for _, tables := range []int{1, 4, 8} {
		for _, depth := range []int{1, 8} {
			for _, deleted := range []int{0, 50} {
				for _, warm := range []bool{false, true} {
					cache := "cold"
					if warm {
						cache = "warm"
					}
					b.Run(fmt.Sprintf("tables-%d/versions-%d/deleted-%d/%s", tables, depth, deleted, cache), func(b *testing.B) {
						m := storage.NewManager(vfs.NewMemFS(), "dimensions")
						defer m.Close()
						db, err := Open(m)
						if err != nil {
							b.Fatal(err)
						}
						const size = 2000
						for table := 0; table < tables; table++ {
							for version := 0; version < depth; version++ {
								var ops []storage.BatchOperation
								for i := table; i < size; i += tables {
									ops = append(ops, storage.BatchOperation{Key: fmt.Sprintf("k%06d", i), Value: []byte("value"), Delete: version == depth-1 && i%100 < deleted})
								}
								if err := db.WriteBatch(ops); err != nil {
									b.Fatal(err)
								}
							}
							if err := m.Rotate(); err != nil {
								b.Fatal(err)
							}
							if _, err := m.FlushOldest(); err != nil {
								b.Fatal(err)
							}
						}
						bounds := keyrange.Bounds{Start: "k001000", End: "k001010", HasStart: true, HasEnd: true}
						if warm {
							if _, err := db.ScanRange(bounds); err != nil {
								b.Fatal(err)
							}
						}
						before := m.MetricsSnapshot()
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							if _, err := db.ScanRange(bounds); err != nil {
								b.Fatal(err)
							}
						}
						b.StopTimer()
						after := m.MetricsSnapshot()
						b.ReportMetric(float64(after.CacheMisses-before.CacheMisses)/float64(b.N), "cache-misses/op")
						b.ReportMetric(float64(after.CacheHits-before.CacheHits)/float64(b.N), "cache-hits/op")
					})
				}
			}
		}
	}
}
