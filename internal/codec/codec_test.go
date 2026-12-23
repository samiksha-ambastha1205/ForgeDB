package codec

import (
	"bytes"
	"testing"
)

func TestUint32(t *testing.T) {
	buf := make([]byte, 4)

	PutUint32(buf, 0x12345678)

	expected := []byte{0x12, 0x34, 0x56, 0x78}
	if !bytes.Equal(buf, expected) {
		t.Fatalf("encoded bytes = %x, want %x", buf, expected)
	}

	got := Uint32(buf)
	if got != 0x12345678 {
		t.Fatalf("decoded value = %x, want 12345678", got)
	}
}

func TestUint64(t *testing.T) {
	buf := make([]byte, 8)

	PutUint64(buf, 0x123456789ABCDEF0)

	expected := []byte{
		0x12, 0x34, 0x56, 0x78,
		0x9A, 0xBC, 0xDE, 0xF0,
	}

	if !bytes.Equal(buf, expected) {
		t.Fatalf("encoded bytes = %x, want %x", buf, expected)
	}

	got := Uint64(buf)
	if got != 0x123456789ABCDEF0 {
		t.Fatalf("decoded value = %x, want 123456789ABCDEF0", got)
	}
}

func TestVarint(t *testing.T) {
	values := []uint64{
		0, 1, 127, 128, 300, 16384, 1 << 32,
	}

	for _, value := range values {
		buf := make([]byte, 10)

		n := PutVarint(buf, value)
		got, decodedN := Varint(buf[:n])

		if decodedN != n {
			t.Fatalf("decoded length = %d, want %d", decodedN, n)
		}

		if got != value {
			t.Fatalf("decoded value = %d, want %d", got, value)
		}
	}
}

func TestChecksum(t *testing.T) {
	data := []byte("ForgeDB")

	first := Checksum(data)
	second := Checksum(data)

	if first != second {
		t.Fatalf("checksum changed: %x != %x", first, second)
	}

	modified := []byte("ForgedB")
	third := Checksum(modified)

	if first == third {
		t.Fatal("checksum should change when data changes")
	}
}

func TestVarintLengths(t *testing.T) {
	tests := []struct {
		value uint64
		want  int
	}{
		{0, 1},
		{127, 1},
		{128, 2},
		{300, 2},
		{16384, 3},
	}

	for _, tt := range tests {
		buf := make([]byte, 10)
		got := PutVarint(buf, tt.value)

		if got != tt.want {
			t.Errorf("value %d: encoded length = %d, want %d",
				tt.value, got, tt.want)
		}
	}
}
