// Package keyrange defines half-open ranges in bytewise string order.
package keyrange

// Bounds represents [Start, End). An unset endpoint is unbounded.
type Bounds struct {
	Start, End       string
	HasStart, HasEnd bool
}

func (b Bounds) Empty() bool { return b.HasStart && b.HasEnd && b.Start >= b.End }

func (b Bounds) Contains(key string) bool {
	return (!b.HasStart || key >= b.Start) && (!b.HasEnd || key < b.End)
}

// Prefix returns the smallest bytewise range containing all keys with prefix.
func Prefix(prefix string) Bounds {
	b := Bounds{Start: prefix, HasStart: true}
	end := []byte(prefix)
	for i := len(end) - 1; i >= 0; i-- {
		if end[i] != 0xff {
			end[i]++
			b.End, b.HasEnd = string(end[:i+1]), true
			break
		}
	}
	return b
}
