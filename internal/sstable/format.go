package sstable

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"

	"forgedb/internal/codec"
)

var (
	ErrInvalidMagic       = errors.New("invalid SSTable magic number")
	ErrUnsupportedVersion = errors.New("unsupported SSTable version")
	ErrCorruptedRecord    = errors.New("corrupted SSTable record")
	ErrCorruptedBlock     = errors.New("corrupted SSTable block")
	ErrCorruptedIndex     = errors.New("corrupted SSTable index")
)

const (
	magicNumber   uint32 = 0x46534744
	formatVersion uint32 = 2

	headerSize = 8
	footerSize = 32

	targetBlockSize = 4 * 1024

	flagDeleted byte = 1

	indexMagic  uint32 = 0x46534958
	footerMagic uint32 = 0x46534654
)

var castagnoliTable = crc32.MakeTable(crc32.Castagnoli)

type diskRecord struct {
	Key     []byte
	Value   []byte
	Deleted bool
}

type blockIndex struct {
	FirstKey []byte
	LastKey  []byte
	Offset   uint64
	Length   uint32
	Records  uint32
}

type tableFooter struct {
	IndexOffset uint64
	IndexLength uint32
	RecordCount uint64
}

func encodeHeader() []byte {
	header := make([]byte, headerSize)
	codec.PutUint32(header[0:4], magicNumber)
	codec.PutUint32(header[4:8], formatVersion)
	return header
}

func decodeHeader(data []byte) error {
	if len(data) < headerSize {
		return fmt.Errorf("incomplete SSTable header")
	}
	if codec.Uint32(data[0:4]) != magicNumber {
		return ErrInvalidMagic
	}
	if codec.Uint32(data[4:8]) != formatVersion {
		return ErrUnsupportedVersion
	}
	return nil
}

func encodeRecord(record diskRecord) ([]byte, error) {
	if uint64(len(record.Key)) > uint64(^uint32(0)) ||
		uint64(len(record.Value)) > uint64(^uint32(0)) {
		return nil, fmt.Errorf("SSTable record too large")
	}
	if record.Deleted && len(record.Value) != 0 {
		return nil, ErrCorruptedRecord
	}

	flags := byte(0)
	if record.Deleted {
		flags = flagDeleted
	}

	size := 1 + 4 + 4 + len(record.Key) + len(record.Value) + 4
	data := make([]byte, size)

	offset := 0
	data[offset] = flags
	offset++

	binary.BigEndian.PutUint32(data[offset:offset+4], uint32(len(record.Key)))
	offset += 4

	binary.BigEndian.PutUint32(data[offset:offset+4], uint32(len(record.Value)))
	offset += 4

	copy(data[offset:], record.Key)
	offset += len(record.Key)

	copy(data[offset:], record.Value)
	offset += len(record.Value)

	checksum := crc32.Checksum(data[:offset], castagnoliTable)
	codec.PutUint32(data[offset:offset+4], checksum)

	return data, nil
}

func decodeRecord(data []byte) (diskRecord, int, error) {
	var record diskRecord
	const fixedSize = 1 + 4 + 4 + 4

	if len(data) < fixedSize {
		return record, 0, ErrCorruptedRecord
	}

	offset := 0
	flags := data[offset]
	if flags & ^byte(flagDeleted) != 0 {
		return record, 0, ErrCorruptedRecord
	}
	record.Deleted = flags&flagDeleted != 0
	offset++

	keyLength := binary.BigEndian.Uint32(data[offset : offset+4])
	offset += 4
	valueLength := binary.BigEndian.Uint32(data[offset : offset+4])
	offset += 4

	total := uint64(fixedSize) + uint64(keyLength) + uint64(valueLength)
	if total > uint64(len(data)) {
		return record, 0, ErrCorruptedRecord
	}

	keyEnd := offset + int(keyLength)
	valueEnd := keyEnd + int(valueLength)

	record.Key = append([]byte(nil), data[offset:keyEnd]...)
	record.Value = append([]byte(nil), data[keyEnd:valueEnd]...)

	expected := codec.Uint32(data[valueEnd : valueEnd+4])
	actual := crc32.Checksum(data[:valueEnd], castagnoliTable)
	if expected != actual {
		return diskRecord{}, 0, ErrCorruptedRecord
	}
	if record.Deleted && len(record.Value) != 0 {
		return diskRecord{}, 0, ErrCorruptedRecord
	}

	return record, int(total), nil
}

// A data block is: payload length | records payload | payload checksum.
func encodeBlock(payload []byte) ([]byte, error) {
	if uint64(len(payload)) > uint64(^uint32(0)) {
		return nil, fmt.Errorf("SSTable block too large")
	}

	out := make([]byte, 4+len(payload)+4)
	binary.BigEndian.PutUint32(out[:4], uint32(len(payload)))
	copy(out[4:], payload)

	checksum := crc32.Checksum(payload, castagnoliTable)
	codec.PutUint32(out[4+len(payload):], checksum)
	return out, nil
}

func decodeBlock(data []byte) ([]byte, error) {
	if len(data) < 8 {
		return nil, ErrCorruptedBlock
	}

	payloadLength := binary.BigEndian.Uint32(data[:4])
	if uint64(payloadLength)+8 != uint64(len(data)) {
		return nil, ErrCorruptedBlock
	}

	payload := data[4 : 4+int(payloadLength)]
	expected := codec.Uint32(data[4+int(payloadLength):])
	actual := crc32.Checksum(payload, castagnoliTable)
	if expected != actual {
		return nil, ErrCorruptedBlock
	}
	return payload, nil
}

func encodeIndex(entries []blockIndex) ([]byte, error) {
	if uint64(len(entries)) > uint64(^uint32(0)) {
		return nil, fmt.Errorf("too many SSTable blocks")
	}

	out := make([]byte, 8)
	codec.PutUint32(out[:4], indexMagic)
	codec.PutUint32(out[4:8], uint32(len(entries)))

	for _, entry := range entries {
		if uint64(len(entry.FirstKey)) > uint64(^uint32(0)) ||
			uint64(len(entry.LastKey)) > uint64(^uint32(0)) {
			return nil, fmt.Errorf("SSTable index key too large")
		}

		var fixed [24]byte
		binary.BigEndian.PutUint64(fixed[0:8], entry.Offset)
		binary.BigEndian.PutUint32(fixed[8:12], entry.Length)
		binary.BigEndian.PutUint32(fixed[12:16], entry.Records)
		binary.BigEndian.PutUint32(fixed[16:20], uint32(len(entry.FirstKey)))
		binary.BigEndian.PutUint32(fixed[20:24], uint32(len(entry.LastKey)))

		out = append(out, fixed[:]...)
		out = append(out, entry.FirstKey...)
		out = append(out, entry.LastKey...)
	}

	checksum := crc32.Checksum(out, castagnoliTable)
	var sum [4]byte
	codec.PutUint32(sum[:], checksum)
	out = append(out, sum[:]...)

	return out, nil
}

func decodeIndex(data []byte) ([]blockIndex, error) {
	if len(data) < 12 {
		return nil, ErrCorruptedIndex
	}
	if codec.Uint32(data[:4]) != indexMagic {
		return nil, ErrCorruptedIndex
	}

	expected := codec.Uint32(data[len(data)-4:])
	actual := crc32.Checksum(data[:len(data)-4], castagnoliTable)
	if expected != actual {
		return nil, ErrCorruptedIndex
	}

	count := codec.Uint32(data[4:8])
	offset := 8
	end := len(data) - 4

	entries := make([]blockIndex, 0, count)
	for i := uint32(0); i < count; i++ {
		if end-offset < 24 {
			return nil, ErrCorruptedIndex
		}

		entry := blockIndex{
			Offset:  binary.BigEndian.Uint64(data[offset : offset+8]),
			Length:  binary.BigEndian.Uint32(data[offset+8 : offset+12]),
			Records: binary.BigEndian.Uint32(data[offset+12 : offset+16]),
		}
		firstLength := binary.BigEndian.Uint32(data[offset+16 : offset+20])
		lastLength := binary.BigEndian.Uint32(data[offset+20 : offset+24])
		offset += 24

		keyBytes := uint64(firstLength) + uint64(lastLength)
		if keyBytes > uint64(end-offset) {
			return nil, ErrCorruptedIndex
		}

		firstEnd := offset + int(firstLength)
		lastEnd := firstEnd + int(lastLength)

		entry.FirstKey = append([]byte(nil), data[offset:firstEnd]...)
		entry.LastKey = append([]byte(nil), data[firstEnd:lastEnd]...)
		offset = lastEnd

		if entry.Length < 8 || entry.Records == 0 ||
			string(entry.FirstKey) > string(entry.LastKey) {
			return nil, ErrCorruptedIndex
		}
		if len(entries) > 0 &&
			string(entries[len(entries)-1].LastKey) >= string(entry.FirstKey) {
			return nil, ErrCorruptedIndex
		}

		entries = append(entries, entry)
	}

	if offset != end {
		return nil, ErrCorruptedIndex
	}
	return entries, nil
}

func encodeFooter(footer tableFooter) []byte {
	data := make([]byte, footerSize)
	codec.PutUint32(data[0:4], footerMagic)
	binary.BigEndian.PutUint64(data[4:12], footer.IndexOffset)
	codec.PutUint32(data[12:16], footer.IndexLength)
	binary.BigEndian.PutUint64(data[16:24], footer.RecordCount)
	codec.PutUint32(data[24:28], formatVersion)

	checksum := crc32.Checksum(data[:28], castagnoliTable)
	codec.PutUint32(data[28:32], checksum)
	return data
}

func decodeFooter(data []byte) (tableFooter, error) {
	var footer tableFooter
	if len(data) != footerSize {
		return footer, ErrCorruptedIndex
	}
	if codec.Uint32(data[:4]) != footerMagic {
		return footer, ErrCorruptedIndex
	}
	if codec.Uint32(data[24:28]) != formatVersion {
		return footer, ErrUnsupportedVersion
	}

	expected := codec.Uint32(data[28:32])
	actual := crc32.Checksum(data[:28], castagnoliTable)
	if expected != actual {
		return footer, ErrCorruptedIndex
	}

	footer.IndexOffset = binary.BigEndian.Uint64(data[4:12])
	footer.IndexLength = codec.Uint32(data[12:16])
	footer.RecordCount = binary.BigEndian.Uint64(data[16:24])
	return footer, nil
}
