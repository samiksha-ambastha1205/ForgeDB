package mvcc

import (
	"encoding/binary"
	"fmt"
)

const dataPrefix = "v|data|"
const sequenceKey = "v|sequence"
const formatKey = "v|format"

// Version keys sort by user key ascending and sequence descending.
func versionKey(key string, seq uint64) string {
	b := []byte(dataPrefix)
	for i := 0; i < len(key); i++ {
		b = append(b, key[i])
		if key[i] == 0 {
			b = append(b, 0xff)
		}
	}
	b = append(b, 0, 0)
	b = binary.BigEndian.AppendUint64(b, ^seq)
	return string(b)
}

func decodeVersion(key string) (string, uint64, error) {
	if len(key) < len(dataPrefix) || key[:len(dataPrefix)] != dataPrefix {
		return "", 0, fmt.Errorf("invalid version key")
	}
	b := []byte(key[len(dataPrefix):])
	var user []byte
	for len(b) > 0 {
		c := b[0]
		b = b[1:]
		if c != 0 {
			user = append(user, c)
			continue
		}
		if len(b) == 0 {
			break
		}
		switch b[0] {
		case 0:
			if len(b) != 9 {
				return "", 0, fmt.Errorf("invalid version suffix")
			}
			return string(user), ^binary.BigEndian.Uint64(b[1:]), nil
		case 0xff:
			user = append(user, 0)
			b = b[1:]
		default:
			return "", 0, fmt.Errorf("invalid key escape")
		}
	}
	return "", 0, fmt.Errorf("unterminated version key")
}

func encodeValue(value []byte, deleted bool) []byte {
	if deleted {
		return []byte{0}
	}
	return append([]byte{1}, value...)
}

func decodeValue(data []byte) ([]byte, bool, error) {
	if len(data) == 0 || data[0] > 1 || data[0] == 0 && len(data) != 1 {
		return nil, false, fmt.Errorf("invalid version value")
	}
	return append([]byte(nil), data[1:]...), data[0] == 0, nil
}
