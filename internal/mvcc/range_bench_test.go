package mvcc

import (
	"fmt"
	"testing"

	"forgedb/internal/keyrange"
	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

// rangeBenchmarkScan uses the same half-open bounds as the baseline adapter.
func rangeBenchmarkScan(db *DB, snap *Snapshot, lo, hi string) ([]Entry, error) {
	bounds := keyrange.Bounds{Start: lo, End: hi, HasStart: true, HasEnd: hi != ""}
	if snap != nil {
		return snap.ScanRange(bounds)
	}
	return db.ScanRange(bounds)
}

func BenchmarkRangeScan(b *testing.B) {
	for _, size := range []int{1000, 10000, 100000} {
		for _, layout := range []string{"memory", "sstables", "mixed", "history"} {
			b.Run(fmt.Sprintf("keys-%d/%s", size, layout), func(b *testing.B) {
				var m *storage.Manager
				var err error
				if layout == "sstables" || layout == "mixed" {
					m, err = storage.OpenManager(&vfs.OSFS{}, b.TempDir())
				} else {
					m = storage.NewManager(vfs.NewMemFS(), "bench")
				}
				if err != nil {
					b.Fatal(err)
				}
				b.Cleanup(func() {
					if err := m.Close(); err != nil {
						b.Error(err)
					}
				})
				db, err := Open(m)
				if err != nil {
					b.Fatal(err)
				}
				key := func(i int) string { return fmt.Sprintf("k|%09d", i) }
				rounds := 1
				if layout != "memory" {
					rounds = 3
				}
				var snap *Snapshot
				for round := 0; round < rounds; round++ {
					ops := make([]storage.BatchOperation, size)
					for i := range ops {
						ops[i] = storage.BatchOperation{Key: key(i), Value: []byte("value"), Delete: round == 2 && i%10 == 0}
					}
					if err := db.WriteBatch(ops); err != nil {
						b.Fatal(err)
					}
					if round == 0 {
						snap = db.NewSnapshot()
					}
					flush := layout == "sstables" || layout == "mixed" && round < 2
					if flush {
						if err := m.Rotate(); err != nil {
							b.Fatal(err)
						}
						if _, err := m.FlushOldest(); err != nil {
							b.Fatal(err)
						}
					}
				}
				b.Cleanup(snap.Release)
				for _, tc := range []struct {
					name       string
					lo, hi     int
					historical bool
				}{
					{"fixed-10", size / 2, size/2 + 10, false},
					{"fixed-100", size / 2, size/2 + 100, false},
					{"empty", size + 1, size + 2, false},
					{"first", 0, 10, false},
					{"last", size - 10, size, false},
					{"historical", size / 2, size/2 + 10, true},
					{"full", 0, size, false},
				} {
					b.Run(tc.name, func(b *testing.B) {
						var s *Snapshot
						if tc.historical {
							s = snap
						}
						lo, hi := key(tc.lo), key(tc.hi)
						b.ReportAllocs()
						b.ResetTimer()
						for i := 0; i < b.N; i++ {
							if _, err := rangeBenchmarkScan(db, s, lo, hi); err != nil {
								b.Fatal(err)
							}
						}
					})
				}
			})
		}
	}
}
