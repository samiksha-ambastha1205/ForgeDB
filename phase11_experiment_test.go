package forgedb

import (
	"fmt"
	"os"
	"sort"
	"testing"
	"time"
)

// TestPhase11AdvisorExperiment compares the default MemTable target with
// twice that target. Each run uses a fresh durable database and the same SQL.
func TestPhase11AdvisorExperiment(t *testing.T) {
	if os.Getenv("FORGEDB_EXPERIMENT") != "1" {
		t.Skip("set FORGEDB_EXPERIMENT=1 to run the tuning experiment")
	}
	for repetition := 0; repetition < 3; repetition++ {
		for _, target := range []uint64{4 << 20, 8 << 20} {
			options := MaintenanceOptions{
				MemtableBytes: target, MaxFrozen: 2, L0Trigger: 4,
				LevelTargetBytes: []uint64{4 << 20, 4 << 20, 8 << 20, 16 << 20},
				LevelMaxBytes:    []uint64{16 << 20, 64 << 20, 256 << 20, 0},
			}
			db, err := OpenWithMaintenance(t.TempDir(), options)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("CREATE TABLE t (id INT64 PRIMARY KEY, v INT64)"); err != nil {
				t.Fatal(err)
			}
			for i := 0; i < 10; i++ {
				if _, err := db.Exec(fmt.Sprintf("INSERT INTO t VALUES (%d,%d)", i, i)); err != nil {
					t.Fatal(err)
				}
			}
			before, err := db.Metrics()
			if err != nil {
				t.Fatal(err)
			}
			latencies := make([]int64, 120)
			start := time.Now()
			for i := range latencies {
				tick := time.Now()
				_, err := db.Exec(fmt.Sprintf("INSERT INTO t VALUES (%d,%d)", i+10, i+10))
				latencies[i] = time.Since(tick).Nanoseconds()
				if err != nil {
					t.Fatal(err)
				}
			}
			elapsed := time.Since(start)
			after, err := db.Metrics()
			if err != nil {
				t.Fatal(err)
			}
			advice, err := db.Advise()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, r := range advice.Recommendations {
				if r.Experiment == fmt.Sprintf("Compare larger MemTables with the current %d bytes", target) {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected write-heavy MemTable advice, got %+v", advice)
			}
			sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
			t.Logf("run=%d target=%d ops/s=%.1f p50_ns=%d p95_ns=%d p99_ns=%d flush_bytes=%d compaction_bytes=%d wal_syncs=%d advice=%q",
				repetition, target, 120/elapsed.Seconds(), latencies[59], latencies[113], latencies[118],
				after.FlushBytesWritten-before.FlushBytesWritten, after.CompactionBytesWritten-before.CompactionBytesWritten,
				after.WALSyncs-before.WALSyncs, advice.Workload)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
