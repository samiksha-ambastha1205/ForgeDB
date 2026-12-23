package wal

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math"
)

// A zero length prefix is reserved for batch frames. Valid legacy records
// always have a non-zero length (at least seven bytes), so old WAL files remain
// unambiguous and readable.
const (
	batchVersion         byte = 1
	batchHeaderSize           = 4 + 4 + 1 + 4 + 4 // sentinel, magic, version, payload length, count
	batchChecksumSize         = 4
	maxBatchPayloadBytes      = 64 << 20
)

var batchMagic = [4]byte{'F', 'D', 'B', 'T'}

var (
	ErrInvalidBatch  = errors.New("invalid WAL batch frame")
	ErrBatchTooLarge = errors.New("WAL batch exceeds maximum frame size")
)

// EncodeBatch encodes a group of operations into one independently checksummed
// frame. The frame is either fully recoverable or ignored as an incomplete tail.
func EncodeBatch(records []Record) ([]byte, error) {
	if len(records) == 0 {
		return nil, fmt.Errorf("%w: empty batch", ErrInvalidBatch)
	}
	if uint64(len(records)) > math.MaxUint32 {
		return nil, ErrBatchTooLarge
	}

	var payload []byte
	for i, record := range records {
		encoded, err := EncodeRecord(record)
		if err != nil {
			return nil, fmt.Errorf("encode batch operation %d: %w", i, err)
		}
		if len(payload) > maxBatchPayloadBytes-len(encoded) {
			return nil, ErrBatchTooLarge
		}
		payload = append(payload, encoded...)
	}

	frame := make([]byte, batchHeaderSize, batchHeaderSize+len(payload)+batchChecksumSize)
	// Bytes 0..3 are the reserved zero sentinel.
	copy(frame[4:8], batchMagic[:])
	frame[8] = batchVersion
	binary.BigEndian.PutUint32(frame[9:13], uint32(len(payload)))
	binary.BigEndian.PutUint32(frame[13:17], uint32(len(records)))
	frame = append(frame, payload...)

	checksum := crc32.Checksum(frame[4:], crc32.MakeTable(crc32.Castagnoli))
	var checksumBytes [4]byte
	binary.BigEndian.PutUint32(checksumBytes[:], checksum)
	frame = append(frame, checksumBytes[:]...)
	return frame, nil
}

// DecodeBatch decodes one complete batch frame and returns its byte length.
// No operation is returned unless the header, complete payload, checksum,
// operation count, and every nested legacy record all validate.
func DecodeBatch(data []byte) ([]Record, int, error) {
	if len(data) < 4 {
		return nil, 0, io.ErrUnexpectedEOF
	}
	if binary.BigEndian.Uint32(data[:4]) != 0 {
		return nil, 0, fmt.Errorf("%w: missing reserved sentinel", ErrInvalidBatch)
	}
	if len(data) < batchHeaderSize {
		return nil, 0, io.ErrUnexpectedEOF
	}
	if string(data[4:8]) != string(batchMagic[:]) {
		return nil, 0, fmt.Errorf("%w: bad magic", ErrInvalidBatch)
	}
	if data[8] != batchVersion {
		return nil, 0, fmt.Errorf("%w: unsupported version %d", ErrInvalidBatch, data[8])
	}

	payloadLength := binary.BigEndian.Uint32(data[9:13])
	operationCount := binary.BigEndian.Uint32(data[13:17])
	if payloadLength == 0 || payloadLength > maxBatchPayloadBytes || operationCount == 0 {
		return nil, 0, fmt.Errorf("%w: invalid payload length or operation count", ErrInvalidBatch)
	}
	// Every nested legacy record occupies at least 11 bytes: 4-byte length,
	// one-byte type, two one-byte varints, and four-byte checksum.
	if uint64(operationCount)*11 > uint64(payloadLength) {
		return nil, 0, fmt.Errorf("%w: operation count exceeds payload capacity", ErrInvalidBatch)
	}

	totalLength := uint64(batchHeaderSize) + uint64(payloadLength) + batchChecksumSize
	if uint64(len(data)) < totalLength {
		return nil, 0, io.ErrUnexpectedEOF
	}
	endPayload := batchHeaderSize + int(payloadLength)
	storedChecksum := binary.BigEndian.Uint32(data[endPayload : endPayload+batchChecksumSize])
	calculatedChecksum := crc32.Checksum(data[4:endPayload], crc32.MakeTable(crc32.Castagnoli))
	if storedChecksum != calculatedChecksum {
		return nil, 0, fmt.Errorf("%w: checksum mismatch", ErrInvalidBatch)
	}

	payload := data[batchHeaderSize:endPayload]
	records := make([]Record, 0, int(operationCount))
	for offset := 0; offset < len(payload); {
		record, consumed, err := DecodeRecord(payload[offset:])
		if err != nil {
			return nil, 0, fmt.Errorf("%w: decode operation %d: %v", ErrInvalidBatch, len(records), err)
		}
		if consumed <= 0 {
			return nil, 0, fmt.Errorf("%w: invalid operation size", ErrInvalidBatch)
		}
		records = append(records, record)
		offset += consumed
		if uint32(len(records)) > operationCount {
			return nil, 0, fmt.Errorf("%w: more operations than declared", ErrInvalidBatch)
		}
	}
	if uint32(len(records)) != operationCount {
		return nil, 0, fmt.Errorf("%w: declared %d operations, decoded %d", ErrInvalidBatch, operationCount, len(records))
	}
	return records, int(totalLength), nil
}
