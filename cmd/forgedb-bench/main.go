// Command forgedb-bench runs a seeded persistent SQL workload and emits JSON.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"time"

	"forgedb"
)

type trace struct {
	Setup, Warmup, Operations []string
	SmallLevels               bool
}

// Some Windows clocks can return the same tick for very short runs.
func elapsedSince(start time.Time) time.Duration {
	for elapsed := time.Since(start); ; elapsed = time.Since(start) {
		if elapsed > 0 {
			return elapsed
		}
		runtime.Gosched()
	}
}

// runTrace executes the same SQL sequence used by the SQLite comparison.
func runTrace(filename, dir string) (map[string]any, error) {
	data, err := os.ReadFile(filename)
	if err != nil {
		return nil, err
	}
	var workload trace
	if err = json.Unmarshal(data, &workload); err != nil {
		return nil, err
	}
	if len(workload.Operations) == 0 {
		return nil, fmt.Errorf("empty trace")
	}
	var db *forgedb.DB
	if workload.SmallLevels {
		db, err = forgedb.OpenWithMaintenance(dir, forgedb.MaintenanceOptions{
			MemtableBytes: 4096, MaxFrozen: 2, L0Trigger: 2,
			LevelTargetBytes: []uint64{4096, 4096, 8192}, LevelMaxBytes: []uint64{8192, 16384, 0},
		})
	} else {
		db, err = forgedb.Open(dir)
	}
	if err != nil {
		return nil, err
	}
	session := db.NewSession()
	for _, group := range [][]string{workload.Setup, workload.Warmup} {
		for _, sql := range group {
			if _, err = session.Exec(sql); err != nil {
				session.Close()
				db.Close()
				return nil, err
			}
		}
	}
	before, err := db.Metrics()
	if err != nil {
		session.Close()
		db.Close()
		return nil, err
	}
	times := make([]int64, len(workload.Operations))
	start := time.Now()
	for i, sql := range workload.Operations {
		t := time.Now()
		if _, err = session.Exec(sql); err != nil {
			session.Close()
			db.Close()
			return nil, err
		}
		times[i] = time.Since(t).Nanoseconds()
	}
	elapsed := elapsedSince(start).Nanoseconds()
	stats, err := db.Metrics()
	if err != nil {
		session.Close()
		db.Close()
		return nil, err
	}
	if err = session.Close(); err != nil {
		db.Close()
		return nil, err
	}
	if err = db.Close(); err != nil {
		return nil, err
	}
	var size int64
	err = filepath.WalkDir(dir, func(_ string, entry os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if !entry.IsDir() {
			info, e := entry.Info()
			if e != nil {
				return e
			}
			size += info.Size()
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	start = time.Now()
	db, err = forgedb.Open(dir)
	recovery := time.Since(start).Nanoseconds()
	if err != nil {
		return nil, err
	}
	if err = db.Close(); err != nil {
		return nil, err
	}
	sort.Slice(times, func(i, j int) bool { return times[i] < times[j] })
	p := func(n int) int64 { return times[(len(times)*n+99)/100-1] }
	return map[string]any{"engine": "ForgeDB", "go": runtime.Version(), "os": runtime.GOOS,
		"arch": runtime.GOARCH, "durability": "WAL sync per commit", "elapsed_ns": elapsed,
		"ops_per_second": float64(len(times)) * 1e9 / float64(elapsed), "p50_ns": p(50),
		"p95_ns": p(95), "p99_ns": p(99), "database_bytes": size, "reopen_ns": recovery,
		"storage_cumulative": stats, "storage_before": before}, nil
}

type config struct {
	Rows       int    `json:"rows"`
	Operations int    `json:"operations"`
	Warmup     int    `json:"warmup"`
	Seed       int64  `json:"seed"`
	Workload   string `json:"workload"`
}

type report struct {
	Config         config          `json:"config"`
	Go             string          `json:"go"`
	OS             string          `json:"os"`
	Arch           string          `json:"arch"`
	Durability     string          `json:"durability"`
	ElapsedNS      int64           `json:"elapsed_ns"`
	OpsPerSecond   float64         `json:"ops_per_second"`
	P50NS          int64           `json:"p50_ns"`
	P95NS          int64           `json:"p95_ns"`
	P99NS          int64           `json:"p99_ns"`
	AllocatedBytes uint64          `json:"allocated_bytes"`
	Storage        forgedb.Metrics `json:"storage_cumulative"`
}

func run(c config, dir string) (report, error) {
	var result report
	if c.Rows <= 0 || c.Operations <= 0 || c.Warmup < 0 {
		return result, fmt.Errorf("rows and operations must be positive and warmup nonnegative")
	}
	switch c.Workload {
	case "point", "scan", "write", "mixed":
	default:
		return result, fmt.Errorf("unknown workload %q", c.Workload)
	}
	db, err := forgedb.Open(dir)
	if err != nil {
		return result, err
	}
	defer db.Close()
	if _, err = db.Exec("CREATE TABLE bench (id INT64 PRIMARY KEY, value INT64)"); err != nil {
		return result, err
	}
	for i := 0; i < c.Rows; i++ {
		if _, err = db.Exec(fmt.Sprintf("INSERT INTO bench VALUES (%d,%d)", i, i)); err != nil {
			return result, err
		}
	}
	rng := rand.New(rand.NewSource(c.Seed))
	operation := func() error {
		id := rng.Intn(c.Rows)
		kind := c.Workload
		if kind == "mixed" {
			switch rng.Intn(4) {
			case 0:
				kind = "write"
			case 1:
				kind = "scan"
			default:
				kind = "point"
			}
		}
		var sql string
		switch kind {
		case "point":
			sql = fmt.Sprintf("SELECT * FROM bench WHERE id = %d", id)
		case "scan":
			sql = "SELECT * FROM bench"
		case "write":
			sql = fmt.Sprintf("UPDATE bench SET value = %d WHERE id = %d", rng.Int63(), id)
		}
		_, err := db.Exec(sql)
		return err
	}
	for i := 0; i < c.Warmup; i++ {
		if err = operation(); err != nil {
			return result, err
		}
	}
	latencies := make([]int64, c.Operations)
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	for i := range latencies {
		t := time.Now()
		if err = operation(); err != nil {
			return result, err
		}
		latencies[i] = time.Since(t).Nanoseconds()
	}
	elapsed := elapsedSince(start)
	runtime.ReadMemStats(&after)
	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	percentile := func(p int) int64 { return latencies[(len(latencies)*p+99)/100-1] }
	stats, err := db.Metrics()
	if err != nil {
		return result, err
	}
	return report{c, runtime.Version(), runtime.GOOS, runtime.GOARCH, "WAL sync per commit",
		elapsed.Nanoseconds(), float64(c.Operations) / elapsed.Seconds(), percentile(50),
		percentile(95), percentile(99), after.TotalAlloc - before.TotalAlloc, stats}, nil
}

func main() {
	var c config
	traceFile := flag.String("trace", "", "execute a shared JSON SQL trace")
	flag.IntVar(&c.Rows, "rows", 100, "initial row count")
	flag.IntVar(&c.Operations, "n", 200, "measured operations")
	flag.IntVar(&c.Warmup, "warmup", 20, "warmup operations")
	flag.Int64Var(&c.Seed, "seed", 1, "random seed")
	flag.StringVar(&c.Workload, "workload", "mixed", "point, scan, write or mixed")
	flag.Parse()
	dir, err := os.MkdirTemp("", "forgedb-bench-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var result any
	if *traceFile != "" {
		result, err = runTrace(*traceFile, dir)
	} else {
		result, err = run(c, dir)
	}
	removeErr := os.RemoveAll(dir)
	if err == nil {
		err = removeErr
	}
	if err == nil {
		err = json.NewEncoder(os.Stdout).Encode(result)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
