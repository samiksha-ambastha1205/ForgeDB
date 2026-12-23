package wal

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"testing"

	"forgedb/internal/vfs"
)

func TestEncodeDecodeBatch(t *testing.T) {
	want := []Record{
		{Type: RecordPut, Key: []byte("alpha"), Value: []byte("one")},
		{Type: RecordDelete, Key: []byte("beta")},
		{Type: RecordPut, Key: []byte("gamma"), Value: bytes.Repeat([]byte("x"), 300)},
	}
	encoded, err := EncodeBatch(want)
	if err != nil {
		t.Fatal(err)
	}
	got, consumed, err := DecodeBatch(encoded)
	if err != nil {
		t.Fatal(err)
	}
	if consumed != len(encoded) {
		t.Fatalf("consumed %d bytes, want %d", consumed, len(encoded))
	}
	if len(got) != len(want) {
		t.Fatalf("decoded %d operations, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].Type != want[i].Type || !bytes.Equal(got[i].Key, want[i].Key) || !bytes.Equal(got[i].Value, want[i].Value) {
			t.Fatalf("operation %d mismatch: got %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestDecodeBatchIncompleteFrame(t *testing.T) {
	encoded, err := EncodeBatch([]Record{
		{Type: RecordPut, Key: []byte("first"), Value: []byte("one")},
		{Type: RecordPut, Key: []byte("second"), Value: []byte("two")},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Keep the complete first nested record but truncate the enclosing frame.
	truncated := encoded[:len(encoded)-3]
	if _, _, err := DecodeBatch(truncated); err != io.ErrUnexpectedEOF {
		t.Fatalf("expected unexpected EOF, got %v", err)
	}
}

func TestDecodeBatchRejectsCorruption(t *testing.T) {
	encoded, err := EncodeBatch([]Record{{Type: RecordPut, Key: []byte("key"), Value: []byte("value")}})
	if err != nil {
		t.Fatal(err)
	}
	encoded[len(encoded)-5] ^= 0xff
	if _, _, err := DecodeBatch(encoded); err == nil {
		t.Fatal("expected checksum error")
	}
}

func TestDecodeBatchRejectsInvalidHeader(t *testing.T) {
	encoded, err := EncodeBatch([]Record{{Type: RecordPut, Key: []byte("key"), Value: []byte("value")}})
	if err != nil {
		t.Fatal(err)
	}
	binary.BigEndian.PutUint32(encoded[13:17], 2)
	if _, _, err := DecodeBatch(encoded); err == nil {
		t.Fatal("expected invalid operation count error")
	}
}

func TestReadBatchesSupportsLegacyRecordsAndNewFrames(t *testing.T) {
	fs := vfs.NewMemFS()
	legacy, err := EncodeRecord(Record{Type: RecordPut, Key: []byte("legacy"), Value: []byte("ok")})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := EncodeBatch([]Record{
		{Type: RecordPut, Key: []byte("batch-a"), Value: []byte("a")},
		{Type: RecordPut, Key: []byte("batch-b"), Value: []byte("b")},
	})
	if err != nil {
		t.Fatal(err)
	}
	file, err := fs.Create("mixed.wal")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(append(legacy, batch...)); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	batches, err := ReadBatches(fs, "mixed.wal")
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 2 || len(batches[0]) != 1 || len(batches[1]) != 2 {
		t.Fatalf("unexpected batch shape: %#v", batches)
	}
	if string(batches[0][0].Key) != "legacy" || string(batches[1][1].Key) != "batch-b" {
		t.Fatalf("unexpected decoded records: %#v", batches)
	}
}

func TestReadBatchesIgnoresIncompleteBatchAsWhole(t *testing.T) {
	fs := vfs.NewMemFS()
	legacy, err := EncodeRecord(Record{Type: RecordPut, Key: []byte("before"), Value: []byte("kept")})
	if err != nil {
		t.Fatal(err)
	}
	batch, err := EncodeBatch([]Record{
		{Type: RecordPut, Key: []byte("must-not-apply-a"), Value: []byte("one")},
		{Type: RecordPut, Key: []byte("must-not-apply-b"), Value: []byte("two")},
	})
	if err != nil {
		t.Fatal(err)
	}
	// The first nested operation is fully present, but the outer batch frame
	// lacks its checksum. Recovery must discard the entire frame.
	batch = batch[:len(batch)-2]
	file, err := fs.Create("partial.wal")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Write(append(legacy, batch...)); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	batches, err := ReadBatches(fs, "partial.wal")
	if err != nil {
		t.Fatal(err)
	}
	if len(batches) != 1 || len(batches[0]) != 1 || string(batches[0][0].Key) != "before" {
		t.Fatalf("incomplete batch was not discarded as one unit: %#v", batches)
	}
}

func TestReadBatchesTruncationAtEveryByte(t *testing.T) {
	frame, err := EncodeBatch([]Record{
		{Type: RecordPut, Key: []byte("first"), Value: []byte("one")},
		{Type: RecordPut, Key: []byte("second"), Value: []byte("two")},
	})
	if err != nil {
		t.Fatal(err)
	}
	for cut := 0; cut < len(frame); cut++ {
		t.Run(fmt.Sprintf("cut-%d", cut), func(t *testing.T) {
			fs := vfs.NewMemFS()
			file, err := fs.Create("truncated.wal")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := file.Write(frame[:cut]); err != nil {
				t.Fatal(err)
			}
			if err := file.Close(); err != nil {
				t.Fatal(err)
			}
			batches, err := ReadBatches(fs, "truncated.wal")
			if err != nil {
				t.Fatalf("cut=%d: unexpected error: %v", cut, err)
			}
			if len(batches) != 0 {
				t.Fatalf("cut=%d: recovered incomplete batch: %#v", cut, batches)
			}
		})
	}
}
