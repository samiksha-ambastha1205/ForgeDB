package intelligence

import (
	"testing"
	"time"
)

func TestWindowAndRecommendations(t *testing.T) {
	w, err := NewWindow(3*time.Second, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	if err = w.Observe(now, Sample{PointReads: 100, RandomPointReads: 90, CacheMisses: 30, ReusedBlockMisses: 15, L0Files: 12}); err != nil {
		t.Fatal(err)
	}
	r := w.Report(now, Options{CacheBytes: 1024, L0Trigger: 4})
	if r.Workload != "random point-read-heavy" || len(r.Recommendations) != 2 {
		t.Fatalf("%+v", r)
	}
	if err = w.Observe(now.Add(-time.Second), Sample{}); err == nil {
		t.Fatal("accepted backwards time")
	}
	r = w.Report(now.Add(3*time.Second), Options{})
	if r.Workload != "insufficient data" || len(r.Recommendations) != 0 {
		t.Fatalf("%+v", r)
	}
}

func TestClassificationAndLatency(t *testing.T) {
	for _, tc := range []struct {
		s    Sample
		want string
	}{
		{Sample{Writes: 100}, "write-heavy"},
		{Sample{Scans: 100}, "scan-heavy"},
		{Sample{PointReads: 100}, "read-heavy"},
		{Sample{PointReads: 50, Writes: 50}, "mixed"},
	} {
		if got := Analyze(tc.s, Options{}).Workload; got != tc.want {
			t.Errorf("%s != %s", got, tc.want)
		}
	}
	var s Sample
	RecordLatency(&s, 11*time.Microsecond)
	if s.Latency[1] != 1 {
		t.Fatal(s.Latency)
	}
}
