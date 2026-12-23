package forgedb

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"sync"
	"testing"

	"forgedb/internal/mvcc"
)

// Opt in with FORGEDB_STRESS=1. Small maintenance targets force flushes and
// compaction while SQL sessions and explicit pruning share the database.
func TestPhase11SustainedMaintenance(t *testing.T) {
	if os.Getenv("FORGEDB_STRESS") != "1" {
		t.Skip("set FORGEDB_STRESS=1 to run sustained maintenance")
	}
	dir := t.TempDir()
	options := MaintenanceOptions{
		MemtableBytes: 2048, MaxFrozen: 2, L0Trigger: 2,
		LevelTargetBytes: []uint64{2048, 4096, 8192},
		LevelMaxBytes:    []uint64{4096, 8192, 0},
	}
	const workers, cycles = 3, 3
	perWorker := 30
	if value := os.Getenv("FORGEDB_STRESS_ROWS"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 10000 {
			t.Fatal("FORGEDB_STRESS_ROWS must be between 1 and 10000")
		}
		perWorker = n
	}
	for cycle := 0; cycle < cycles; cycle++ {
		db, err := OpenWithMaintenance(dir, options)
		if err != nil {
			t.Fatal(err)
		}
		if cycle == 0 {
			if _, err := db.Exec("CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)"); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec("CREATE INDEX by_v ON t (v)"); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		errs := make(chan error, workers+2)
		start := make(chan struct{})
		for worker := 0; worker < workers; worker++ {
			wg.Add(1)
			go func(worker int) {
				defer wg.Done()
				s := db.NewSession()
				defer func() {
					if err := s.Close(); err != nil {
						errs <- err
					}
				}()
				<-start
				for i := 0; i < perWorker; i++ {
					id := cycle*workers*perWorker + worker*perWorker + i
					for attempt := 0; ; attempt++ {
						if _, err := s.Exec("BEGIN"); err != nil {
							errs <- err
							return
						}
						if _, err := s.Exec(fmt.Sprintf("INSERT INTO t VALUES (%d,'group%d')", id, id%5)); err != nil {
							errs <- err
							return
						}
						_, err := s.Exec("COMMIT")
						if errors.Is(err, mvcc.ErrConflict) && attempt < 50 {
							continue
						}
						if err != nil {
							errs <- err
							return
						}
						break
					}
					if i%5 == 0 {
						if _, err := s.Exec("SELECT * FROM t WHERE v = 'group1'"); err != nil {
							errs <- err
							return
						}
					}
				}
			}(worker)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for i := 0; i < 12; i++ {
				if err := db.PruneVersions(); err != nil {
					errs <- err
					return
				}
				runtime.Gosched()
			}
		}()
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		if t.Failed() {
			_ = db.Close()
			return
		}
		if err := db.rel.VerifyTable("t"); err != nil {
			t.Fatal(err)
		}
		metrics, err := db.Metrics()
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("cycle=%d flushBytes=%d compactions=%d compactionRead=%d compactionWrite=%d WALSyncs=%d",
			cycle, metrics.FlushBytesWritten, metrics.CompactionCount, metrics.CompactionBytesRead, metrics.CompactionBytesWritten, metrics.WALSyncs)
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		check, err := OpenWithMaintenance(dir, options)
		if err != nil {
			t.Fatal(err)
		}
		rows, err := check.Exec("SELECT * FROM t")
		if err != nil || len(rows.Rows) != (cycle+1)*workers*perWorker {
			t.Fatalf("reopen rows=%d err=%v", len(rows.Rows), err)
		}
		if err := check.rel.VerifyTable("t"); err != nil {
			t.Fatal(err)
		}
		if err := check.Close(); err != nil {
			t.Fatal(err)
		}
	}
}
