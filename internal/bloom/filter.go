package bloom

import (
	"encoding/binary"
	"errors"
	"hash/fnv"
	"math"
)

var ErrInvalidFilter = errors.New("invalid bloom filter")

type Filter struct {
	bits []uint64
	m    uint64
	k    uint8
}

func New(expected uint64, fpRate float64) *Filter {
	if expected == 0 {
		expected = 1
	}
	if fpRate <= 0 || fpRate >= 1 {
		fpRate = 0.01
	}
	m := uint64(math.Ceil(-float64(expected) * math.Log(fpRate) / (math.Ln2 * math.Ln2)))
	if m < 64 {
		m = 64
	}
	k := uint8(math.Round(float64(m) / float64(expected) * math.Ln2))
	if k < 1 {
		k = 1
	}
	if k > 16 {
		k = 16
	}
	return &Filter{bits: make([]uint64, (m+63)/64), m: m, k: k}
}
func hashPair(key []byte) (uint64, uint64) {
	h := fnv.New64a()
	_, _ = h.Write(key)
	a := h.Sum64()
	b := (a ^ (a >> 33)) * 0x9e3779b97f4a7c15
	b |= 1
	return a, b
}
func (f *Filter) Add(key []byte) {
	if f == nil || f.m == 0 {
		return
	}
	a, b := hashPair(key)
	for i := uint8(0); i < f.k; i++ {
		bit := (a + uint64(i)*b) % f.m
		f.bits[bit/64] |= uint64(1) << (bit % 64)
	}
}
func (f *Filter) MayContain(key []byte) bool {
	if f == nil || f.m == 0 {
		return true
	}
	a, b := hashPair(key)
	for i := uint8(0); i < f.k; i++ {
		bit := (a + uint64(i)*b) % f.m
		if f.bits[bit/64]&(uint64(1)<<(bit%64)) == 0 {
			return false
		}
	}
	return true
}
func (f *Filter) MarshalBinary() []byte {
	if f == nil {
		return nil
	}
	out := make([]byte, 13+8*len(f.bits))
	copy(out[:4], []byte("FBF1"))
	binary.BigEndian.PutUint64(out[4:12], f.m)
	out[12] = f.k
	for i, w := range f.bits {
		binary.BigEndian.PutUint64(out[13+i*8:], w)
	}
	return out
}
func UnmarshalBinary(data []byte) (*Filter, error) {
	if len(data) < 21 || string(data[:4]) != "FBF1" {
		return nil, ErrInvalidFilter
	}
	m := binary.BigEndian.Uint64(data[4:12])
	k := data[12]
	if m < 64 || k == 0 || k > 16 || uint64(len(data)) != 13+8*((m+63)/64) {
		return nil, ErrInvalidFilter
	}
	words := make([]uint64, (m+63)/64)
	for i := range words {
		words[i] = binary.BigEndian.Uint64(data[13+i*8:])
	}
	return &Filter{bits: words, m: m, k: k}, nil
}
