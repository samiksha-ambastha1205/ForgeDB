package mvcc

import (
	"fmt"
	"testing"

	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

// Use -benchtime=1x for these bounded lifecycle measurements.
func BenchmarkPhase12Lifecycle(b *testing.B) {
	for _, operation := range []string{"replay-memory", "flush-os"} {
		b.Run(operation, func(b *testing.B) {
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				b.StopTimer()
				var m *storage.Manager
				var err error
				fs := vfs.NewMemFS()
				dir := "bench"
				if operation == "flush-os" {
					dir = b.TempDir()
					m, err = storage.OpenManager(&vfs.OSFS{}, dir)
				} else {
					m, err = storage.OpenManager(fs, dir)
				}
				if err != nil {
					b.Fatal(err)
				}
				db, err := Open(m)
				if err != nil {
					b.Fatal(err)
				}
				ops := make([]storage.BatchOperation, 10000)
				for i := range ops {
					ops[i] = storage.BatchOperation{Key: fmt.Sprintf("k%09d", i), Value: []byte("value")}
				}
				if err := db.WriteBatch(ops); err != nil {
					b.Fatal(err)
				}
				if operation == "replay-memory" {
					if err := m.Close(); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
					m, err = storage.OpenManager(fs, dir)
					if err == nil {
						_, err = Open(m)
					}
				} else {
					if err := m.Rotate(); err != nil {
						b.Fatal(err)
					}
					b.StartTimer()
					_, err = m.FlushOldest()
				}
				b.StopTimer()
				if err != nil {
					b.Fatal(err)
				}
				if err := m.Close(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
