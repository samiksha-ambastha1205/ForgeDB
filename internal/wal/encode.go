package wal

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
)

// EncodeRecord converts a WAL record into its binary representation.
func EncodeRecord(r Record) ([]byte, error) {
	if r.Type != RecordPut && r.Type != RecordDelete {
		return nil, fmt.Errorf("invalid record type: %d", r.Type)
	}

	// Start with the operation type.
	body := []byte{byte(r.Type)}

	// Store key and value lengths as unsigned varints.
	var buf [binary.MaxVarintLen64]byte

	n := binary.PutUvarint(buf[:], uint64(len(r.Key)))
	body = append(body, buf[:n]...)

	n = binary.PutUvarint(buf[:], uint64(len(r.Value)))
	body = append(body, buf[:n]...)

	// Append the actual key and value.
	body = append(body, r.Key...)
	body = append(body, r.Value...)

	// Calculate CRC32C over the record contents.
	checksum := crc32.Checksum(body, crc32.MakeTable(crc32.Castagnoli))

	// Record length includes the body and 4-byte checksum,
	// but excludes the 4-byte length prefix itself.
	recordLength := len(body) + 4

	if uint64(recordLength) > math.MaxUint32 {
		return nil, fmt.Errorf("WAL record is too large")
	}

	// Build the final record.
	result := make([]byte, 4, 4+recordLength)
	binary.BigEndian.PutUint32(result, uint32(recordLength))

	result = append(result, body...)

	var checksumBytes [4]byte
	binary.BigEndian.PutUint32(checksumBytes[:], checksum)
	result = append(result, checksumBytes[:]...)

	return result, nil
}
