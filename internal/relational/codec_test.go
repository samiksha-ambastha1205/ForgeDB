package relational

import (
	"bytes"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

func TestKeyOrdering(t *testing.T) {
	r := rand.New(rand.NewSource(42))
	ints := []int64{math.MinInt64, -1, 0, 1, math.MaxInt64}
	for i := 0; i < 10000; i++ {
		ints = append(ints, int64(r.Uint64()))
	}
	for i, a := range ints {
		b := ints[(i+1)%len(ints)]
		x, _ := EncodeKey(a)
		y, _ := EncodeKey(b)
		want := 0
		if a < b {
			want = -1
		} else if a > b {
			want = 1
		}
		if bytes.Compare(x, y) != want {
			t.Fatalf("%d vs %d", a, b)
		}
	}
	stringsToTest := []string{"", "\x00", "\x00\x00", "a", "a\x00", "a\xff", "z"}
	for i := 0; i < 10000; i++ {
		b := make([]byte, r.Intn(12))
		_, _ = r.Read(b)
		stringsToTest = append(stringsToTest, string(b))
	}
	for i, a := range stringsToTest {
		b := stringsToTest[(i+1)%len(stringsToTest)]
		x, _ := EncodeKey(a, int64(-1))
		y, _ := EncodeKey(b, int64(-1))
		if bytes.Compare(x, y) != strings.Compare(a, b) {
			t.Fatalf("%q vs %q", a, b)
		}
	}
	a, _ := EncodeKey("a", int64(-1))
	b, _ := EncodeKey("a", int64(0))
	if bytes.Compare(a, b) >= 0 {
		t.Fatal("composite order")
	}
	a, _ = EncodeKey(uint64(0))
	b, _ = EncodeKey(uint64(math.MaxUint64))
	if bytes.Compare(a, b) >= 0 {
		t.Fatal("unsigned order")
	}
	a, _ = EncodeKey(false)
	b, _ = EncodeKey(true)
	if bytes.Compare(a, b) >= 0 {
		t.Fatal("boolean order")
	}
	if _, err := EncodeKey(nil); err == nil {
		t.Fatal("null key accepted")
	}
}

func TestRowCodec(t *testing.T) {
	cols := []Column{{"b", Boolean, false}, {"i", Int64, false}, {"f", Float64, false}, {"s", String, true}, {"x", Bytes, false}, {"n", Null, true}}
	values := []any{true, int64(-42), 1.25, nil, []byte{0, 255}, nil}
	data, err := EncodeRow(cols, values)
	if err != nil {
		t.Fatal(err)
	}
	got, err := DecodeRow(cols, data)
	if err != nil || !reflect.DeepEqual(got, values) {
		t.Fatalf("%v %v", got, err)
	}
	for i := 0; i < len(data); i++ {
		if _, err := DecodeRow(cols, data[:i]); err == nil {
			t.Fatalf("accepted truncated row at %d", i)
		}
	}
	if _, err := DecodeRow(cols, append(data, 0)); err == nil {
		t.Fatal("accepted trailing bytes")
	}
	values[0] = nil
	if _, err := EncodeRow(cols, values); err == nil {
		t.Fatal("accepted nonnullable null")
	}
	values[0] = "true"
	if _, err := EncodeRow(cols, values); err == nil {
		t.Fatal("accepted wrong type")
	}
}
