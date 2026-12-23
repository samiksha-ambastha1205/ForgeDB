package relational

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

type memoryStore map[string][]byte

func (m memoryStore) Get(k string) ([]byte, bool, error) {
	v, ok := m[k]
	return append([]byte(nil), v...), ok, nil
}
func (m memoryStore) Scan(prefix string) ([]KV, error) {
	var out []KV
	for k, v := range m {
		if strings.HasPrefix(k, prefix) {
			out = append(out, KV{k, append([]byte(nil), v...)})
		}
	}
	SortKeys(out)
	return out, nil
}
func (m memoryStore) Apply(ops []Mutation) error {
	for _, op := range ops {
		if op.Delete {
			delete(m, op.Key)
		} else {
			m[op.Key] = append([]byte(nil), op.Value...)
		}
	}
	return nil
}

func TestCatalogIndexesAndReopen(t *testing.T) {
	store := memoryStore{}
	db := Open(store)
	cols := []Column{{"id", Int64, false}, {"name", String, true}}
	if err := db.CreateTable("users", cols, []int{0}); err != nil {
		t.Fatal(err)
	}
	for _, row := range [][]any{{int64(1), "a"}, {int64(2), "b"}, {int64(3), nil}} {
		if err := db.Insert("users", row); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.CreateIndex("users", "names", "name", true); err != nil {
		t.Fatal(err)
	}
	if err := db.Insert("users", []any{int64(4), "a"}); err == nil {
		t.Fatal("duplicate unique value")
	}
	if err := db.Insert("users", []any{int64(1), "c"}); err == nil {
		t.Fatal("duplicate primary key")
	}
	if err := db.Update("users", []any{int64(2)}, []any{int64(2), "a"}); err == nil {
		t.Fatal("unique update conflict")
	}
	if err := db.Update("users", []any{int64(2)}, []any{int64(2), "c"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete("users", []any{int64(1)}); err != nil {
		t.Fatal(err)
	}
	db = Open(store)
	if err := db.VerifyTable("users"); err != nil {
		t.Fatal(err)
	}
	rows, err := db.IndexScan("users", "names", "b", "d")
	if err != nil || !reflect.DeepEqual(rows, [][]any{{int64(2), "c"}}) {
		t.Fatalf("%v %v", rows, err)
	}
	if err := db.DropTable("users"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DescribeTable("users"); err == nil {
		t.Fatal("table still exists")
	}
}

func TestRandomTableModel(t *testing.T) {
	for seed := int64(0); seed < 10; seed++ {
		r := rand.New(rand.NewSource(seed))
		store := memoryStore{}
		db := Open(store)
		if err := db.CreateTable("t", []Column{{"id", Int64, false}, {"v", String, false}}, []int{0}); err != nil {
			t.Fatal(err)
		}
		if err := db.CreateIndex("t", "by_v", "v", false); err != nil {
			t.Fatal(err)
		}
		model := map[int64]string{}
		for n := 0; n < 300; n++ {
			id := int64(r.Intn(40))
			value := fmt.Sprintf("v%d", r.Intn(8))
			_, exists := model[id]
			var err error
			switch r.Intn(3) {
			case 0:
				err = db.Insert("t", []any{id, value})
				if exists {
					if err == nil {
						t.Fatal("duplicate accepted")
					}
					err = nil
				} else if err == nil {
					model[id] = value
				}
			case 1:
				if exists {
					err = db.Update("t", []any{id}, []any{id, value})
					if err == nil {
						model[id] = value
					}
				}
			case 2:
				err = db.Delete("t", []any{id})
				if err == nil {
					delete(model, id)
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if n%20 == 0 {
				db = Open(store)
			}
			if err = db.VerifyTable("t"); err != nil {
				t.Fatalf("seed %d step %d: %v", seed, n, err)
			}
			rows, err := db.ScanAll("t")
			if err != nil || len(rows) != len(model) {
				t.Fatalf("model size: %v", err)
			}
			for _, row := range rows {
				if model[row[0].(int64)] != row[1].(string) {
					t.Fatal("model mismatch")
				}
			}
		}
	}
}
