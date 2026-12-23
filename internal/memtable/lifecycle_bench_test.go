package memtable

import (
	"fmt"
	"testing"
	"unsafe"
)

func BenchmarkPhase12Memtable(b *testing.B) {
	const size = 10000
	keys := make([]string, size)
	for i := range keys {
		keys[i] = fmt.Sprintf("k%09d", i)
	}
	value := []byte("value")
	for _, update := range []bool{false, true} {
		name := "insert"
		if update {
			name = "update"
		}
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for n := 0; n < b.N; n++ {
				b.StopTimer()
				m := New()
				if update {
					for _, key := range keys {
						m.Set(key, value)
					}
				}
				b.StartTimer()
				for _, key := range keys {
					m.Set(key, value)
				}
			}
			b.ReportMetric(float64(unsafe.Sizeof(keyNode{})), "index-node-B/key")
		})
	}
}
