package wal

import (
	"bytes"
	"io"
	"testing"
)

func TestEncodeDecodeRecord(t *testing.T) {
	tests := []Record{
		{
			Type:  RecordPut,
			Key:   []byte("name"),
			Value: []byte("Sam"),
		},
		{
			Type:  RecordDelete,
			Key:   []byte("name"),
			Value: nil,
		},
		{
			Type:  RecordPut,
			Key:   []byte("empty"),
			Value: []byte{},
		},
		{
			Type:  RecordPut,
			Key:   []byte("large"),
			Value: bytes.Repeat([]byte("A"), 300),
		},
	}

	for _, original := range tests {
		encoded, err := EncodeRecord(original)
		if err != nil {
			t.Fatalf("EncodeRecord failed: %v", err)
		}

		decoded, consumed, err := DecodeRecord(encoded)
		if err != nil {
			t.Fatalf("DecodeRecord failed: %v", err)
		}

		if consumed != len(encoded) {
			t.Fatalf("expected %d bytes consumed, got %d", len(encoded), consumed)
		}

		if decoded.Type != original.Type ||
			!bytes.Equal(decoded.Key, original.Key) ||
			!bytes.Equal(decoded.Value, original.Value) {
			t.Fatalf("records don't match: original=%+v decoded=%+v", original, decoded)
		}
	}
}

func TestDecodeIncompleteRecord(t *testing.T) {
	original := Record{
		Type:  RecordPut,
		Key:   []byte("name"),
		Value: []byte("Sam"),
	}

	encoded, err := EncodeRecord(original)
	if err != nil {
		t.Fatal(err)
	}

	// Remove the last two bytes to simulate an incomplete write.
	truncated := encoded[:len(encoded)-2]

	_, _, err = DecodeRecord(truncated)
	if err != io.ErrUnexpectedEOF {
		t.Fatalf("expected unexpected EOF, got %v", err)
	}
}

func TestDecodeCorruptedRecord(t *testing.T) {
	original := Record{
		Type:  RecordPut,
		Key:   []byte("name"),
		Value: []byte("Sam"),
	}

	encoded, err := EncodeRecord(original)
	if err != nil {
		t.Fatal(err)
	}

	// Change a data byte without updating the checksum.
	encoded[len(encoded)-5] ^= 0xFF

	_, _, err = DecodeRecord(encoded)
	if err == nil {
		t.Fatal("expected checksum error, got nil")
	}
}
