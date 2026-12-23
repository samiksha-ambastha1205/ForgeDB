package relational

import (
	"encoding/binary"
	"fmt"
	"math"
)

type Type uint8

const (
	Null Type = iota
	Boolean
	Int64
	Float64
	String
	Bytes
)

type Column struct {
	Name     string
	Type     Type
	Nullable bool
}

// EncodeRow writes version 1, a column count, a null bitmap, then values in
// schema order. Variable-length values have a big-endian uint32 length.
func EncodeRow(columns []Column, values []any) ([]byte, error) {
	if len(columns) != len(values) || uint64(len(columns)) > math.MaxUint32 {
		return nil, fmt.Errorf("row column count mismatch")
	}
	out := binary.BigEndian.AppendUint32([]byte{1}, uint32(len(columns)))
	bitmap := len(out)
	out = append(out, make([]byte, (len(columns)+7)/8)...)
	for i, col := range columns {
		if col.Type > Bytes {
			return nil, fmt.Errorf("column %s: invalid type", col.Name)
		}
		value := values[i]
		if value == nil {
			if !col.Nullable && col.Type != Null {
				return nil, fmt.Errorf("column %s cannot be null", col.Name)
			}
			out[bitmap+i/8] |= 1 << (i % 8)
			continue
		}
		switch v := value.(type) {
		case bool:
			if col.Type != Boolean {
				return nil, typeError(col)
			}
			if v {
				out = append(out, 1)
			} else {
				out = append(out, 0)
			}
		case int64:
			if col.Type != Int64 {
				return nil, typeError(col)
			}
			out = binary.BigEndian.AppendUint64(out, uint64(v))
		case float64:
			if col.Type != Float64 {
				return nil, typeError(col)
			}
			out = binary.BigEndian.AppendUint64(out, math.Float64bits(v))
		case string:
			if col.Type != String {
				return nil, typeError(col)
			}
			if uint64(len(v)) > math.MaxUint32 {
				return nil, fmt.Errorf("column %s too large", col.Name)
			}
			out = binary.BigEndian.AppendUint32(out, uint32(len(v)))
			out = append(out, v...)
		case []byte:
			if col.Type != Bytes {
				return nil, typeError(col)
			}
			if uint64(len(v)) > math.MaxUint32 {
				return nil, fmt.Errorf("column %s too large", col.Name)
			}
			out = binary.BigEndian.AppendUint32(out, uint32(len(v)))
			out = append(out, v...)
		default:
			return nil, typeError(col)
		}
	}
	return out, nil
}

func typeError(col Column) error {
	return fmt.Errorf("column %s: value does not match type %d", col.Name, col.Type)
}

// DecodeRow requires the same schema used to encode the row.
func DecodeRow(columns []Column, data []byte) ([]any, error) {
	if len(data) < 5 || data[0] != 1 || uint64(binary.BigEndian.Uint32(data[1:5])) != uint64(len(columns)) {
		return nil, fmt.Errorf("invalid row header")
	}
	n := (len(columns) + 7) / 8
	if len(data)-5 < n {
		return nil, fmt.Errorf("truncated null bitmap")
	}
	bits := data[5 : 5+n]
	data = data[5+n:]
	values := make([]any, len(columns))
	for i, col := range columns {
		if col.Type > Bytes {
			return nil, typeError(col)
		}
		if bits[i/8]&(1<<(i%8)) != 0 {
			if !col.Nullable && col.Type != Null {
				return nil, fmt.Errorf("column %s cannot be null", col.Name)
			}
			continue
		}
		switch col.Type {
		case Boolean:
			if len(data) < 1 || data[0] > 1 {
				return nil, fmt.Errorf("invalid boolean")
			}
			values[i], data = data[0] == 1, data[1:]
		case Int64, Float64:
			if len(data) < 8 {
				return nil, fmt.Errorf("truncated numeric value")
			}
			v := binary.BigEndian.Uint64(data[:8])
			data = data[8:]
			if col.Type == Int64 {
				values[i] = int64(v)
			} else {
				values[i] = math.Float64frombits(v)
			}
		case String, Bytes:
			if len(data) < 4 {
				return nil, fmt.Errorf("truncated length")
			}
			length := uint64(binary.BigEndian.Uint32(data[:4]))
			data = data[4:]
			if length > uint64(len(data)) {
				return nil, fmt.Errorf("truncated value")
			}
			if col.Type == String {
				values[i] = string(data[:length])
			} else {
				values[i] = append([]byte{}, data[:length]...)
			}
			data = data[length:]
		default:
			return nil, fmt.Errorf("null type has non-null value")
		}
	}
	if len(data) != 0 {
		return nil, fmt.Errorf("trailing row bytes")
	}
	return values, nil
}
