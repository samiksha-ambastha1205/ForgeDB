package mvcc

import (
	"fmt"
	"sync/atomic"
	"testing"

	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

// benchmarkDB uses the in-memory VFS to isolate version resolution costs.
func benchmarkDB(b *testing.B, keys, versions int) (*DB, *Snapshot) {
	b.Helper()
	m := storage.NewManager(vfs.NewMemFS(), "bench")
	db, err := Open(m)
	if err != nil {
		b.Fatal(err)
	}
	batch := make([]storage.BatchOperation, keys)
	for i := range batch {
		batch[i] = storage.BatchOperation{Key: fmt.Sprintf("key-%08d", i), Value: []byte("value")}
	}
	if err = db.WriteBatch(batch); err != nil {
		b.Fatal(err)
	}
	snapshot := db.NewSnapshot()
	for i := 1; i < versions; i++ {
		if err = db.WriteBatch([]storage.BatchOperation{batch[keys-1]}); err != nil {
			b.Fatal(err)
		}
	}
	b.Cleanup(func() { snapshot.Release(); _ = m.Close() })
	return db, snapshot
}

func BenchmarkVersionLookup(b *testing.B) {
	for _, tc := range []struct {
		name           string
		keys, versions int
		snapshot       bool
	}{
		{"one-key", 1, 1, false}, {"unrelated-1000", 1000, 1, false},
		{"history-100", 1, 100, true}, {"snapshot-1000", 1000, 10, true},
	} {
		b.Run(tc.name, func(b *testing.B) {
			db, snapshot := benchmarkDB(b, tc.keys, tc.versions)
			key := fmt.Sprintf("key-%08d", tc.keys-1)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var ok bool
				var err error
				if tc.snapshot {
					_, ok, err = snapshot.Get(key)
				} else {
					_, ok, err = db.Get(key)
				}
				if err != nil || !ok {
					b.Fatalf("lookup: %v %v", ok, err)
				}
			}
		})
	}
}

func BenchmarkConcurrentTransactions(b *testing.B) {
	db, _ := benchmarkDB(b, 64, 1)
	var worker atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		key := fmt.Sprintf("worker-%d", worker.Add(1))
		for pb.Next() {
			tx := db.Begin()
			if err := tx.Put(key, []byte("value")); err != nil {
				b.Error(err)
				return
			}
			if err := tx.Commit(); err != nil {
				b.Error(err)
				return
			}
		}
	})
}
