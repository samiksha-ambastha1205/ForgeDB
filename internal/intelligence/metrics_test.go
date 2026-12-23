package intelligence

import (
	"testing"

	"forgedb/internal/metrics"
)

func TestStorageDeltas(t *testing.T) {
	a := metrics.Snapshot{PointReads: 3, CacheMisses: 2}
	b := metrics.Snapshot{PointReads: 8, CacheMisses: 4, BloomChecks: 9}
	s, err := FromStorage(a, b, 7)
	if err != nil || s.PointReads != 5 || s.CacheMisses != 2 || s.BloomChecks != 9 || s.L0Files != 7 {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err = FromStorage(b, a, 0); err == nil {
		t.Fatal("counter reset accepted")
	}
}
