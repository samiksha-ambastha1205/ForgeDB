// Package relational provides typed encodings for the relational layer.
package relational

import (
	"encoding/binary"
	"fmt"
)

// EncodeKey encodes a composite key. Within a type, byte order matches
// logical order. Different types sort by the stable tags below.
func EncodeKey(parts ...any) ([]byte, error) {
	var out []byte
	for _, part := range parts {
		switch v := part.(type) {
		case bool:
			out = append(out, 1, 0)
			if v {
				out[len(out)-1] = 1
			}
		case int64:
			out = append(out, 2)
			out = binary.BigEndian.AppendUint64(out, uint64(v)^(uint64(1)<<63))
		case uint64:
			out = append(out, 3)
			out = binary.BigEndian.AppendUint64(out, v)
		case string:
			out = append(out, 4)
			for i := 0; i < len(v); i++ {
				out = append(out, v[i])
				if v[i] == 0 {
					out = append(out, 0xff)
				}
			}
			out = append(out, 0, 0)
		default:
			return nil, fmt.Errorf("unsupported key component %T", part)
		}
	}
	return out, nil
}
