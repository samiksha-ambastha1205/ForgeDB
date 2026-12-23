package wal

// RecordType identifies the operation stored in the WAL.
type RecordType uint8

const (
	RecordPut RecordType = iota + 1
	RecordDelete
)

// Record represents one database operation.
type Record struct {
	Type  RecordType
	Key   []byte
	Value []byte
}
