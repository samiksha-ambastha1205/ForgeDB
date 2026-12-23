package wal

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
)

// DecodeRecord reconstructs one WAL record from its binary representation.
// It also returns the number of bytes consumed.
func DecodeRecord(data []byte) (Record, int, error) {
	var record Record

	// A record must at least contain its 4-byte length prefix.
	if len(data) < 4 {
		return record, 0, io.ErrUnexpectedEOF
	}

	// Read the length of everything after the prefix.
	recordLength := binary.BigEndian.Uint32(data[:4])

	// Minimum: type (1) + two varints (1 each) + checksum (4).
	if recordLength < 7 {
		return record, 0, fmt.Errorf("invalid WAL record length: %d", recordLength)
	}

	totalLength := uint64(4) + uint64(recordLength)

	// Check whether the complete record is available.
	if uint64(len(data)) < totalLength {
		return record, 0, io.ErrUnexpectedEOF
	}

	recordBytes := data[4:totalLength]
	body := recordBytes[:len(recordBytes)-4]

	// Read and validate the operation type.
	record.Type = RecordType(body[0])
	if record.Type != RecordPut && record.Type != RecordDelete {
		return Record{}, 0, fmt.Errorf("invalid WAL record type: %d", record.Type)
	}

	// Decode the key length.
	keyLength, n := binary.Uvarint(body[1:])
	if n <= 0 {
		return Record{}, 0, fmt.Errorf("invalid WAL key length")
	}

	// Decode the value length.
	valueLength, m := binary.Uvarint(body[1+n:])
	if m <= 0 {
		return Record{}, 0, fmt.Errorf("invalid WAL value length")
	}

	// Find where the actual key and value bytes begin.
	offset := 1 + n + m

	remaining := uint64(len(body) - offset)

	if keyLength > remaining || valueLength != remaining-keyLength {
		return Record{}, 0, fmt.Errorf("invalid WAL key/value lengths")
	}

	// Extract the key and value.
	keyEnd := offset + int(keyLength)
	valueEnd := keyEnd + int(valueLength)

	record.Key = append([]byte(nil), body[offset:keyEnd]...)
	record.Value = append([]byte(nil), body[keyEnd:valueEnd]...)

	// Read the stored checksum.
	storedChecksum := binary.BigEndian.Uint32(recordBytes[len(recordBytes)-4:])

	// Recalculate CRC32C and compare.
	calculatedChecksum := crc32.Checksum(body, crc32.MakeTable(crc32.Castagnoli))

	if storedChecksum != calculatedChecksum {
		return Record{}, 0, fmt.Errorf("WAL checksum mismatch")
	}

	return record, int(totalLength), nil
}
