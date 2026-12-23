package memtable

import (
	"fmt"
	"math/rand"
	"reflect"
	"testing"

	"forgedb/internal/keyrange"
)

func TestRangeSnapshotMatchesSortedModel(t *testing.T) {
	m := New()
	rng := rand.New(rand.NewSource(12))
	for i := 0; i < 5000; i++ {
		key := fmt.Sprintf("k%04d", rng.Intn(2000))
		if i%5 == 0 {
			m.Delete(key)
		} else {
			m.Set(key, []byte(key))
		}
	}
	m.Set("", []byte("empty"))
	m.Set("a\x00", []byte("binary"))
	all := m.Snapshot()
	for _, bounds := range []keyrange.Bounds{
		{}, {Start: "k0100", End: "k0110", HasStart: true, HasEnd: true},
		{Start: "k1001", End: "k1001", HasStart: true, HasEnd: true},
		{Start: "z", End: "a", HasStart: true, HasEnd: true},
		{End: "k0000", HasEnd: true}, {Start: "a\x00", HasStart: true},
	} {
		var want []Item
		for _, item := range all {
			if bounds.Contains(item.Key) {
				want = append(want, item)
			}
		}
		if got := m.RangeSnapshot(bounds); !reflect.DeepEqual(got, want) {
			t.Fatalf("bounds %+v mismatch", bounds)
		}
	}
	if height(m.keys) > 20 {
		t.Fatalf("unbalanced tree height %d", height(m.keys))
	}
	rows := m.RangeSnapshot(keyrange.Prefix("a"))
	rows[0].Value[0] = 'X'
	if got, _ := m.Get("a\x00"); string(got) != "binary" {
		t.Fatal("snapshot aliases value")
	}
}
