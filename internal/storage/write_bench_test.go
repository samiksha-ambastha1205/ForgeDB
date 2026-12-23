package storage

import (
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"forgedb/internal/vfs"
)

// These benchmarks use the operating-system filesystem, so each successful
// persistent write includes the real file Sync performed by the WAL writer.
// Run them on the target machine; results are hardware/filesystem dependent.
func BenchmarkPersistentOSIndividualWrites(b *testing.B) {
	manager, err := OpenManager(&vfs.OSFS{}, b.TempDir())
	if err != nil {
		b.Fatal(err)
	}
	var sequence atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			i := sequence.Add(1)
			if err := manager.Put(fmt.Sprintf("key-%012d", i), []byte("benchmark-value")); err != nil {
				b.Error(err)
				return
			}
		}
	})
	b.StopTimer()
	if err := manager.Close(); err != nil {
		b.Fatal(err)
	}
}

func BenchmarkPersistentOSAutomaticGroupCommit(b *testing.B) {
	manager, err := OpenManagerWithOptions(&vfs.OSFS{}, b.TempDir(), GroupCommitOptions{
		MaxBatchSize: 32,
		MaxDelay:     time.Millisecond,
	})
	if err != nil {
		b.Fatal(err)
	}
	var sequence atomic.Uint64
	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			i := sequence.Add(1)
			if err := manager.Put(fmt.Sprintf("key-%012d", i), []byte("benchmark-value")); err != nil {
				b.Error(err)
				return
			}
		}
	})
	b.StopTimer()
	if err := manager.Close(); err != nil {
		b.Fatal(err)
	}
	snapshot := manager.MetricsSnapshot()
	if snapshot.GroupCommitBatches > 0 {
		average := float64(snapshot.GroupCommitOperations) / float64(snapshot.GroupCommitBatches)
		b.ReportMetric(average, "ops/group")
	}
}
