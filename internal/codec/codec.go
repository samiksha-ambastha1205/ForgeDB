package codec

import (
	"encoding/binary"
	"hash/crc32"
)

var castagnoliTable = crc32.MakeTable(crc32.Castagnoli)

// Fixed-width big-endian encoding.

func PutUint32(dst []byte, value uint32) {
	binary.BigEndian.PutUint32(dst, value)
}

func Uint32(src []byte) uint32 {
	return binary.BigEndian.Uint32(src)
}

func PutUint64(dst []byte, value uint64) {
	binary.BigEndian.PutUint64(dst, value)
}

func Uint64(src []byte) uint64 {
	return binary.BigEndian.Uint64(src)
}

// Varint encoding.

func PutVarint(dst []byte, value uint64) int {
	return binary.PutUvarint(dst, value)
}

func Varint(src []byte) (uint64, int) {
	return binary.Uvarint(src)
}

// CRC32 Castagnoli checksum.

func Checksum(data []byte) uint32 {
	return crc32.Checksum(data, castagnoliTable)
}
