package forgedb

import (
	"fmt"
	"math/rand"
	"reflect"
	"sort"
	"testing"
)

func TestIndexMatchesTableAcrossTransactionsAndRestart(t *testing.T) {
	dir := t.TempDir()
	db := reopenDB(t, dir)
	mustExec(t, db, "CREATE TABLE t (id INT64 PRIMARY KEY, v STRING)")
	mustExec(t, db, "CREATE INDEX by_v ON t (v)")
	rng := rand.New(rand.NewSource(42))
	live := map[int]string{}
	check := func() {
		t.Helper()
		all := mustExec(t, db, "SELECT * FROM t")
		for _, value := range []string{"a", "b", "c"} {
			var want []int64
			for _, row := range all.Rows {
				if row[1] == value {
					want = append(want, row[0].(int64))
				}
			}
			indexed := mustExec(t, db, fmt.Sprintf("SELECT * FROM t WHERE v = '%s'", value))
			if indexed.Stats.Access != "IndexScan" {
				t.Fatalf("expected index, got %s", indexed.Stats.Access)
			}
			var got []int64
			for _, row := range indexed.Rows {
				got = append(got, row[0].(int64))
			}
			sort.Slice(want, func(i, j int) bool { return want[i] < want[j] })
			sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("%s index=%v scan=%v", value, got, want)
			}
		}
	}
	for i := 0; i < 20; i++ {
		id := rng.Intn(6)
		value := []string{"a", "b", "c"}[rng.Intn(3)]
		if _, exists := live[id]; !exists {
			mustExec(t, db, fmt.Sprintf("INSERT INTO t VALUES (%d,'%s')", id, value))
			live[id] = value
		} else if i%3 == 0 {
			mustExec(t, db, fmt.Sprintf("DELETE FROM t WHERE id = %d", id))
			delete(live, id)
		} else {
			s := db.NewSession()
			sessionExec(t, s, "BEGIN")
			sessionExec(t, s, fmt.Sprintf("UPDATE t SET v = '%s' WHERE id = %d", value, id))
			if i%2 == 0 {
				sessionExec(t, s, "COMMIT")
				live[id] = value
			} else {
				sessionExec(t, s, "ROLLBACK")
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}
		}
		if i%5 == 4 {
			check()
		}
	}
	closeDB(t, db)
	db = reopenDB(t, dir)
	defer closeDB(t, db)
	check()
}
