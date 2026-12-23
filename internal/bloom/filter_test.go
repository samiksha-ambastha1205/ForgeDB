package bloom

import (
	"fmt"
	"testing"
)

func TestFilterNoFalseNegativesAndRoundTrip(t *testing.T) {
	f := New(1000, 0.01)
	for i := 0; i < 1000; i++ {
		f.Add([]byte(fmt.Sprintf("key-%d", i)))
	}
	for i := 0; i < 1000; i++ {
		if !f.MayContain([]byte(fmt.Sprintf("key-%d", i))) {
			t.Fatalf("false negative key-%d", i)
		}
	}
	g, err := UnmarshalBinary(f.MarshalBinary())
	if err != nil {
		t.Fatal(err)
	}
	if !g.MayContain([]byte("key-42")) {
		t.Fatal("round trip lost key")
	}
}
func TestFilterRejectsInvalidEncoding(t *testing.T) {
	if _, err := UnmarshalBinary([]byte("bad")); err == nil {
		t.Fatal("expected error")
	}
}
