// Package intelligence summarizes bounded workload observations and proposes
// experiments. It never changes database options.
package intelligence

import (
	"fmt"
	"sync"
	"time"
)

// Sample contains deltas for one observation interval. Gauges describe its
// end. RandomPointReads must be supplied only when measured by the caller.
type Sample struct {
	PointReads, RandomPointReads, IndexReads, Scans, Writes                    uint64
	CacheHits, CacheMisses, ReusedBlockMisses                                  uint64
	BloomChecks, BloomRejections                                               uint64
	UserBytes, WALBytes, FlushBytes, CompactionReadBytes, CompactionWriteBytes uint64
	L0Files                                                                    uint64
	// Latency buckets count operations at or below each upper bound in
	// microseconds, with the final bucket covering all larger values.
	Latency [8]uint64
}

func (s *Sample) add(v Sample) {
	s.PointReads += v.PointReads
	s.RandomPointReads += v.RandomPointReads
	s.IndexReads += v.IndexReads
	s.Scans += v.Scans
	s.Writes += v.Writes
	s.CacheHits += v.CacheHits
	s.CacheMisses += v.CacheMisses
	s.ReusedBlockMisses += v.ReusedBlockMisses
	s.BloomChecks += v.BloomChecks
	s.BloomRejections += v.BloomRejections
	s.UserBytes += v.UserBytes
	s.WALBytes += v.WALBytes
	s.FlushBytes += v.FlushBytes
	s.CompactionReadBytes += v.CompactionReadBytes
	s.CompactionWriteBytes += v.CompactionWriteBytes
	s.L0Files = v.L0Files
	for i := range s.Latency {
		s.Latency[i] += v.Latency[i]
	}
}

var LatencyUpperMicros = [8]uint64{10, 50, 100, 500, 1000, 5000, 10000, ^uint64(0)}

func RecordLatency(s *Sample, d time.Duration) {
	micros := uint64(0)
	if d > 0 {
		micros = uint64(d / time.Microsecond)
		if d%time.Microsecond != 0 {
			micros++
		}
	}
	for i, upper := range LatencyUpperMicros {
		if micros <= upper {
			s.Latency[i]++
			return
		}
	}
}

type bucket struct {
	tick   int64
	sample Sample
	valid  bool
}
type Window struct {
	mu          sync.Mutex
	width       time.Duration
	buckets     []bucket
	last        int64
	initialized bool
}

// NewWindow rounds the observation window up to a whole number of buckets.
func NewWindow(window, width time.Duration) (*Window, error) {
	if window <= 0 || width <= 0 {
		return nil, fmt.Errorf("window and bucket width must be positive")
	}
	n := 1 + (window-1)/width
	if n > 4096 {
		return nil, fmt.Errorf("too many observation buckets")
	}
	return &Window{width: width, buckets: make([]bucket, int(n))}, nil
}

func (w *Window) Observe(now time.Time, s Sample) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	tick := now.UnixNano() / int64(w.width)
	if w.initialized && tick < w.last {
		return fmt.Errorf("observation time moved backwards")
	}
	w.last = tick
	w.initialized = true
	i := int((tick%int64(len(w.buckets)) + int64(len(w.buckets))) % int64(len(w.buckets)))
	b := &w.buckets[i]
	if !b.valid || b.tick != tick {
		*b = bucket{tick: tick, valid: true}
	}
	b.sample.add(s)
	return nil
}

type Report struct {
	Workload        string
	Observations    Sample
	Recommendations []Recommendation
}
type Options struct{ CacheBytes, MemtableBytes, L0Trigger, BloomBitsPerKey uint64 }
type Recommendation struct {
	Evidence, Experiment, Reason, Tradeoff, Confidence string
}

// Report uses bucket boundaries, so observations can remain for up to one
// bucket less than the configured window.
func (w *Window) Report(now time.Time, options Options) Report {
	w.mu.Lock()
	defer w.mu.Unlock()
	tick := now.UnixNano() / int64(w.width)
	var sum Sample
	// Aggregate chronologically so the newest gauge wins.
	for age := int64(len(w.buckets)) - 1; age >= 0; age-- {
		t := tick - age
		i := int((t%int64(len(w.buckets)) + int64(len(w.buckets))) % int64(len(w.buckets)))
		b := w.buckets[i]
		if b.valid && b.tick == t {
			sum.add(b.sample)
		}
	}
	return Analyze(sum, options)
}

// Analyze is deliberately rule-based and only proposes experiments supported
// by the supplied measurements.
func Analyze(s Sample, o Options) Report {
	r := Report{Workload: "insufficient data", Observations: s}
	reads := s.PointReads + s.IndexReads + s.Scans
	total := reads + s.Writes
	if total == 0 {
		return r
	}
	switch {
	case s.Scans*2 > total:
		r.Workload = "scan-heavy"
	case s.Writes*4 >= total*3:
		r.Workload = "write-heavy"
	case reads*4 >= total*3 && s.PointReads > 0 && s.RandomPointReads > 0 && s.RandomPointReads*4 >= s.PointReads*3:
		r.Workload = "random point-read-heavy"
	case reads*4 >= total*3:
		r.Workload = "read-heavy"
	default:
		r.Workload = "mixed"
	}
	if s.CacheMisses >= 20 && s.ReusedBlockMisses >= 10 && o.CacheBytes > 0 {
		r.Recommendations = append(r.Recommendations, Recommendation{
			fmt.Sprintf("%d misses, %d observed on reused blocks", s.CacheMisses, s.ReusedBlockMisses),
			fmt.Sprintf("Test a cache larger than %d bytes", o.CacheBytes),
			"Reused blocks may remain cached longer", "Higher memory use", "Medium, reuse does not prove a larger cache will help",
		})
	}
	if o.L0Trigger > 0 && s.L0Files > 2*o.L0Trigger {
		r.Recommendations = append(r.Recommendations, Recommendation{
			fmt.Sprintf("L0 has %d files; trigger is %d", s.L0Files, o.L0Trigger),
			"Measure compaction throughput and test a lower trigger",
			"Earlier compaction may reduce L0 read fanout", "More frequent compactions can increase write work", "Medium, a single gauge may reflect a burst",
		})
	}
	if s.UserBytes > 0 && s.WALBytes+s.FlushBytes+s.CompactionWriteBytes > 5*s.UserBytes {
		r.Recommendations = append(r.Recommendations, Recommendation{
			fmt.Sprintf("%d storage bytes written for %d user bytes", s.WALBytes+s.FlushBytes+s.CompactionWriteBytes, s.UserBytes),
			"Compare level size ratios and flush sizes on the same seeded workload",
			"Different sizes can reduce repeated rewriting", "Larger levels may increase space use", "Low, window boundaries can distort amplification",
		})
	}
	if s.BloomChecks >= 100 && s.BloomRejections*10 >= s.BloomChecks*9 && o.BloomBitsPerKey > 0 {
		r.Recommendations = append(r.Recommendations, Recommendation{
			fmt.Sprintf("%d of %d Bloom checks rejected", s.BloomRejections, s.BloomChecks),
			fmt.Sprintf("Measure false positives at %d and neighboring bits per key", o.BloomBitsPerKey),
			"Rejections avoid data reads", "More bits consume memory and disk", "Low, rejection rate alone does not measure false positives",
		})
	}
	if r.Workload == "write-heavy" && s.Writes >= 100 && o.MemtableBytes > 0 {
		r.Recommendations = append(r.Recommendations, Recommendation{
			fmt.Sprintf("%d writes in the observation window", s.Writes),
			fmt.Sprintf("Compare larger MemTables with the current %d bytes", o.MemtableBytes),
			"More buffering may reduce flush frequency", "More memory and potentially longer recovery", "Low, measure flush and recovery costs",
		})
	}
	return r
}
