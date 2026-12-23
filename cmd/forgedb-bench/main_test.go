package main

import "testing"

func TestSeededWorkloads(t *testing.T) {
	for _, workload := range []string{"point", "scan", "write", "mixed"} {
		t.Run(workload, func(t *testing.T) {
			r, err := run(config{Rows: 3, Operations: 4, Warmup: 1, Seed: 7, Workload: workload}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if r.Config.Seed != 7 || r.ElapsedNS <= 0 || r.OpsPerSecond <= 0 || r.Durability == "" {
				t.Fatalf("invalid report: %+v", r)
			}
		})
	}
}

func TestInvalidConfig(t *testing.T) {
	if _, err := run(config{}, t.TempDir()); err == nil {
		t.Fatal("expected error")
	}
	if _, err := run(config{Rows: 1, Operations: 1, Workload: "unknown"}, t.TempDir()); err == nil {
		t.Fatal("expected workload error")
	}
}
