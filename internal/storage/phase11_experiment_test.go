package storage

import (
	"fmt"
	"math/rand"
	"os"
	"sort"
	"testing"
	"time"

	"forgedb/internal/vfs"
)

// TestPhase11StorageExperiment measures a fixed read trace before and after
// explicit level compaction at several dataset sizes.
func TestPhase11StorageExperiment(t *testing.T) {
	if os.Getenv("FORGEDB_STORAGE_EXPERIMENT") != "1" {
		t.Skip("set FORGEDB_STORAGE_EXPERIMENT=1 to run storage measurements")
	}
	for _, keys := range []int{64, 256, 1024} {
		t.Run(fmt.Sprintf("keys-%d", keys), func(t *testing.T) {
			m, err := OpenManager(&vfs.OSFS{}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := m.Close(); err != nil {
					t.Error(err)
				}
			}()
			key := func(i int) string { return fmt.Sprintf("key-%06d", i) }
			for round := 0; round < 8; round++ {
				batch := make([]BatchOperation, keys)
				for i := range batch {
					batch[i] = BatchOperation{Key: key(i), Value: []byte(fmt.Sprintf("value-%d", round))}
				}
				if err := m.WriteBatch(batch); err != nil {
					t.Fatal(err)
				}
				if err := m.Rotate(); err != nil {
					t.Fatal(err)
				}
				if _, err := m.FlushOldest(); err != nil {
					t.Fatal(err)
				}
			}
			rng := rand.New(rand.NewSource(7))
			trace := make([]string, 80)
			for i := range trace {
				trace[i] = key(rng.Intn(keys))
			}
			levels := func() map[int]int {
				counts := make(map[int]int)
				for _, level := range m.Levels() {
					counts[level]++
				}
				return counts
			}
			read := func(stage string) {
				t.Helper()
				for _, k := range trace[:16] {
					if v, ok, err := m.Get(k); err != nil || !ok || string(v) != "value-7" {
						t.Fatalf("warmup: %q %v %v", v, ok, err)
					}
				}
				before := m.MetricsSnapshot()
				start := time.Now()
				for _, k := range trace {
					if v, ok, err := m.Get(k); err != nil || !ok || string(v) != "value-7" {
						t.Fatalf("read: %q %v %v", v, ok, err)
					}
				}
				elapsed := time.Since(start)
				after := m.MetricsSnapshot()
				logical := after.LogicalBytesRead - before.LogicalBytesRead
				file := after.FileBytesRead - before.FileBytesRead
				t.Logf("stage=%s levels=%v reads=%d ns/op=%d file_bytes=%d logical_bytes=%d file_read_amp=%.3f files_probed=%d cache_hits=%d cache_misses=%d",
					stage, levels(), len(trace), elapsed.Nanoseconds()/int64(len(trace)), file, logical,
					float64(file)/float64(logical), after.FilesProbedPerGet-before.FilesProbedPerGet,
					after.CacheHits-before.CacheHits, after.CacheMisses-before.CacheMisses)
			}
			read("before")
			before := m.MetricsSnapshot()
			start := time.Now()
			done := make(chan error, 1)
			go func() { done <- m.CompactLevel0(8, 4096) }()
			latency := make([]int64, 32)
			var writeErr error
			for i := range latency {
				tick := time.Now()
				if writeErr = m.Put(fmt.Sprintf("new-%06d", i), []byte("value")); writeErr != nil {
					break
				}
				latency[i] = time.Since(tick).Nanoseconds()
			}
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if writeErr != nil {
				t.Fatal(writeErr)
			}
			if err := m.compactLevel(1, 1000, 8192, true); err != nil {
				t.Fatal(err)
			}
			elapsed := time.Since(start)
			after := m.MetricsSnapshot()
			sort.Slice(latency, func(i, j int) bool { return latency[i] < latency[j] })
			t.Logf("compaction levels=%v elapsed=%s count=%d read_bytes=%d write_bytes=%d compaction_ns=%d foreground_write_p50_ns=%d p95_ns=%d p99_ns=%d",
				levels(), elapsed, after.CompactionCount-before.CompactionCount,
				after.CompactionBytesRead-before.CompactionBytesRead, after.CompactionBytesWritten-before.CompactionBytesWritten,
				after.CompactionNanos-before.CompactionNanos, latency[15], latency[30], latency[31])
			read("after")
		})
	}
}
