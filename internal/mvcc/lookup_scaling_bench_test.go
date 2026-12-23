package mvcc

import (
	"fmt"
	"testing"

	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

// BenchmarkLookupScaling measures in-memory version resolution. Setup and
// snapshot creation are excluded. It deliberately does not measure WAL sync.
func BenchmarkLookupScaling(b *testing.B) {
	type workload struct {
		name                    string
		keys, versions, visible int
		position                string
		deleted                 bool
	}
	var cases []workload
	for _, n := range []int{1, 100, 1000, 10000} {
		for _, pos := range []string{"first", "middle", "last", "missing"} {
			cases = append(cases, workload{fmt.Sprintf("keys-%d/%s", n, pos), n, 1, 1, pos, false})
		}
	}
	for _, n := range []int{10, 100, 1000} {
		for _, visible := range []int{1, n / 2, n} {
			cases = append(cases, workload{fmt.Sprintf("history-%d/visible-%d", n, visible), 1, n, visible, "first", false})
		}
	}
	cases = append(cases, workload{"deleted", 100, 2, 2, "last", true})
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			m := storage.NewManager(vfs.NewMemFS(), "bench")
			db, err := Open(m)
			if err != nil {
				b.Fatal(err)
			}
			b.Cleanup(func() {
				if err := m.Close(); err != nil {
					b.Error(err)
				}
			})
			keyFor := func(i int) string { return fmt.Sprintf("key-%08d", i) }
			ops := make([]storage.BatchOperation, tc.keys)
			for i := range ops {
				ops[i] = storage.BatchOperation{Key: keyFor(i), Value: []byte("value")}
			}
			if err := db.WriteBatch(ops); err != nil {
				b.Fatal(err)
			}
			var snap *Snapshot
			if tc.visible == 1 {
				snap = db.NewSnapshot()
			}
			for v := 2; v <= tc.versions; v++ {
				op := storage.BatchOperation{Key: keyFor(tc.keys - 1), Value: []byte("value"), Delete: tc.deleted && v == tc.versions}
				if err := db.WriteBatch([]storage.BatchOperation{op}); err != nil {
					b.Fatal(err)
				}
				if v == tc.visible {
					snap = db.NewSnapshot()
				}
			}
			if snap == nil {
				b.Fatal("missing snapshot")
			}
			b.Cleanup(snap.Release)
			key := keyFor(0)
			switch tc.position {
			case "middle":
				key = keyFor(tc.keys / 2)
			case "last":
				key = keyFor(tc.keys - 1)
			case "missing":
				key = keyFor(tc.keys + 1)
			}
			want := tc.position != "missing" && !tc.deleted
			if tc.visible < tc.versions {
				want = tc.position != "missing"
			}
			if _, ok, err := snap.Get(key); err != nil || ok != want {
				b.Fatalf("setup lookup: %v %v", ok, err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, ok, err := snap.Get(key); err != nil || ok != want {
					b.Fatalf("lookup: %v %v", ok, err)
				}
			}
		})
	}
}
