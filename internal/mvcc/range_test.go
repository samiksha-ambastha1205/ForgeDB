package mvcc

import (
	"errors"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"testing"

	"forgedb/internal/keyrange"
	"forgedb/internal/storage"
	"forgedb/internal/vfs"
)

func TestRangeMatchesPointReadsAcrossVersions(t *testing.T) {
	fs := vfs.NewMemFS()
	m, err := storage.OpenManager(fs, "range")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	keys := []string{"", "\x00", "a", "a\x00", "aa", "b", "v}", "\xff"}
	for _, key := range keys {
		if err := m.Put(key, []byte("legacy:"+key)); err != nil {
			t.Fatal(err)
		}
	}
	db, err := Open(m)
	if err != nil {
		t.Fatal(err)
	}
	first := db.NewSnapshot()
	defer first.Release()
	put(t, db, "a", "updated")
	second := db.NewSnapshot()
	defer second.Release()
	if err := db.WriteBatch([]storage.BatchOperation{{Key: "a", Delete: true}, {Key: "a\x00", Delete: true}}); err != nil {
		t.Fatal(err)
	}
	deleted := db.NewSnapshot()
	defer deleted.Release()
	put(t, db, "a", "reinserted")
	if err := db.Prune(); err != nil {
		t.Fatal(err)
	}
	for _, s := range []*Snapshot{first, second, deleted, db.NewSnapshot()} {
		for _, bounds := range []keyrange.Bounds{
			{}, {Start: "a", End: "b", HasStart: true, HasEnd: true},
			{Start: "a\x00", End: "aa", HasStart: true, HasEnd: true},
			{Start: "a", End: "a", HasStart: true, HasEnd: true},
			{Start: "z", End: "a", HasStart: true, HasEnd: true},
			{End: "a", HasEnd: true}, {Start: "v}", HasStart: true},
			keyrange.Prefix("\xff"), keyrange.Prefix("missing"),
		} {
			var want []Entry
			for _, key := range keys {
				if !bounds.Contains(key) {
					continue
				}
				v, ok, err := s.Get(key)
				if err != nil {
					t.Fatal(err)
				}
				if ok {
					want = append(want, Entry{key, v})
				}
			}
			sort.Slice(want, func(i, j int) bool { return want[i].Key < want[j].Key })
			got, err := s.ScanRange(bounds)
			if err != nil || len(got) != len(want) || len(got) > 0 && !reflect.DeepEqual(got, want) {
				t.Fatalf("sequence %d bounds %+v got %v want %v err %v", s.Sequence(), bounds, got, want, err)
			}
		}
		s.Release()
	}
	if err := db.Prune(); err != nil {
		t.Fatal(err)
	}
	if _, err := first.ScanRange(keyrange.Bounds{}); !errors.Is(err, ErrReleased) {
		t.Fatal(err)
	}
}

func TestRangeTransactionOverlayAndGuard(t *testing.T) {
	m, db := openTest(t, t.TempDir())
	defer m.Close()
	put(t, db, "b", "old")
	bounds := keyrange.Bounds{Start: "a", End: "d", HasStart: true, HasEnd: true}
	tx := db.Begin()
	if err := tx.GuardRange(bounds); err != nil {
		t.Fatal(err)
	}
	if err := tx.Delete("b"); err != nil {
		t.Fatal(err)
	}
	if err := tx.Put("c", []byte("new")); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.ScanRange(bounds)
	if err != nil || !reflect.DeepEqual(rows, []Entry{{"c", []byte("new")}}) {
		t.Fatal(rows, err)
	}
	put(t, db, "a", "phantom")
	if err := tx.Commit(); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	tx = db.Begin()
	if err := tx.GuardRange(bounds); err != nil {
		t.Fatal(err)
	}
	put(t, db, "z", "outside")
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
}

func TestRangeRecoveryAndCompaction(t *testing.T) {
	dir := t.TempDir()
	m, db := openTest(t, dir)
	bounds := keyrange.Bounds{Start: "a", End: "z", HasStart: true, HasEnd: true}
	check := func(want []Entry) {
		t.Helper()
		got, err := db.ScanRange(bounds)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v want %v: %v", got, want, err)
		}
	}
	put(t, db, "a", "one")
	put(t, db, "b", "two")
	s := db.NewSnapshot()
	for i := 0; i < 2; i++ {
		if err := m.Rotate(); err != nil {
			t.Fatal(err)
		}
		if _, err := m.FlushOldest(); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			if err := db.WriteBatch([]storage.BatchOperation{{Key: "a", Delete: true}, {Key: "c", Value: []byte("three")}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := m.Compact(); err != nil {
		t.Fatal(err)
	}
	old, err := s.ScanRange(bounds)
	if err != nil || !reflect.DeepEqual(old, []Entry{{"a", []byte("one")}, {"b", []byte("two")}}) {
		t.Fatal(old, err)
	}
	s.Release()
	if err := db.Prune(); err != nil {
		t.Fatal(err)
	}
	want := []Entry{{"b", []byte("two")}, {"c", []byte("three")}}
	check(want)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m, db = openTest(t, dir)
	check(want)
	put(t, db, "a", "again") // Remains in the WAL on close.
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	m, db = openTest(t, dir)
	defer m.Close()
	check([]Entry{{"a", []byte("again")}, {"b", []byte("two")}, {"c", []byte("three")}})
}

func TestRangeAcrossFrozenAndActiveTables(t *testing.T) {
	m, db := openTest(t, t.TempDir())
	defer m.Close()
	put(t, db, "a", "sstable")
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.FlushOldest(); err != nil {
		t.Fatal(err)
	}
	put(t, db, "a", "frozen")
	put(t, db, "b", "frozen")
	if err := m.Rotate(); err != nil {
		t.Fatal(err)
	}
	s := db.NewSnapshot()
	defer s.Release()
	if err := db.WriteBatch([]storage.BatchOperation{{Key: "a", Value: []byte("active")}, {Key: "b", Delete: true}}); err != nil {
		t.Fatal(err)
	}
	bounds := keyrange.Bounds{Start: "a", End: "c", HasStart: true, HasEnd: true}
	for _, tc := range []struct {
		snapshot *Snapshot
		want     []Entry
	}{
		{s, []Entry{{"a", []byte("frozen")}, {"b", []byte("frozen")}}},
		{nil, []Entry{{"a", []byte("active")}}},
	} {
		var got []Entry
		var err error
		if tc.snapshot != nil {
			got, err = tc.snapshot.ScanRange(bounds)
		} else {
			got, err = db.ScanRange(bounds)
		}
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Fatal(got, err)
		}
	}
}

// Exercise atomic publication, snapshot visibility, maintenance and replay together.
func TestConcurrentRangeMaintenance(t *testing.T) {
	runRangeMaintenance(t, 3, 40)
}

func TestExtendedRangeMaintenance(t *testing.T) {
	if os.Getenv("FORGEDB_RANGE_STRESS") != "1" {
		t.Skip("set FORGEDB_RANGE_STRESS=1 to run extended maintenance stress")
	}
	rounds := 500
	if value := os.Getenv("FORGEDB_RANGE_STRESS_ROUNDS"); value != "" {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 5000 {
			t.Fatal("stress rounds must be between 1 and 5000")
		}
		rounds = n
	}
	runRangeMaintenance(t, 5, rounds)
}

func runRangeMaintenance(t *testing.T, cycles, rounds int) {
	t.Helper()
	fs := vfs.NewMemFS()
	for cycle := 0; cycle < cycles; cycle++ {
		m, err := storage.OpenManager(fs, "stress")
		if err != nil {
			t.Fatal(err)
		}
		db, err := Open(m)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make(chan error, 16)
		for writer := 0; writer < 2; writer++ {
			wg.Add(1)
			go func(w int) {
				defer wg.Done()
				for i := 0; i < rounds; i++ {
					value := []byte(fmt.Sprintf("%d/%d/%d", cycle, w, i))
					tx := db.Begin()
					for _, key := range []string{"a", "b"} {
						if err := tx.Put(key, value); err != nil {
							errs <- err
							return
						}
					}
					var err error
					if i%2 == 0 {
						err = tx.Put("c", value)
					} else {
						err = tx.Delete("c")
					}
					if err != nil {
						errs <- err
						return
					}
					if err := tx.Commit(); err != nil && !errors.Is(err, ErrConflict) {
						errs <- err
						return
					}
				}
			}(writer)
		}
		for reader := 0; reader < 3; reader++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for i := 0; i < rounds; i++ {
					s := db.NewSnapshot()
					rows, err := s.ScanRange(keyrange.Bounds{Start: "a", End: "d", HasStart: true, HasEnd: true})
					if err == nil && len(rows) != 0 && (len(rows) < 2 || len(rows) > 3 || rows[0].Key != "a" || rows[1].Key != "b" || string(rows[0].Value) != string(rows[1].Value)) {
						err = fmt.Errorf("partial batch: %v", rows)
					}
					if err == nil && len(rows) >= 2 {
						var c, w, round int
						if _, err = fmt.Sscanf(string(rows[0].Value), "%d/%d/%d", &c, &w, &round); err == nil {
							if round%2 == 0 && (len(rows) != 3 || rows[2].Key != "c" || string(rows[2].Value) != string(rows[0].Value)) || round%2 == 1 && len(rows) != 2 {
								err = fmt.Errorf("partial delete or update: %v", rows)
							}
						}
					}
					s.Release()
					if err != nil {
						errs <- err
						return
					}
				}
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 4; i++ {
				if err := m.Rotate(); err != nil {
					errs <- err
					return
				}
				if _, err := m.FlushOldest(); err != nil && !errors.Is(err, storage.ErrNoFrozenMemtable) {
					errs <- err
					return
				}
				if _, err := m.Compact(); err != nil {
					errs <- err
					return
				}
				if err := db.Prune(); err != nil {
					errs <- err
					return
				}
			}
		}()
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Error(err)
		}
		if err := m.Close(); err != nil {
			t.Fatal(err)
		}
	}
	m, err := storage.OpenManager(fs, "stress")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	db, err := Open(m)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := db.ScanRange(keyrange.Bounds{Start: "a", End: "c", HasStart: true, HasEnd: true})
	if err != nil || len(rows) != 2 || string(rows[0].Value) != string(rows[1].Value) {
		t.Fatal(rows, err)
	}
}
