package storage

import (
	"fmt"
	"forgedb/internal/vfs"
	"testing"
)

func BenchmarkManagerGet(b *testing.B) {
	m := NewManager(vfs.NewMemFS(), "bench")
	for i := 0; i < 2000; i++ {
		m.Put(fmt.Sprintf("key-%06d", i), []byte("benchmark-value"))
	}
	m.Rotate()
	if _, err := m.FlushOldest(); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, _, err := m.Get(fmt.Sprintf("key-%06d", i%2000)); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkManagerScan(b *testing.B) {
	m := NewManager(vfs.NewMemFS(), "bench")
	for i := 0; i < 2000; i++ {
		m.Put(fmt.Sprintf("key-%06d", i), []byte("benchmark-value"))
	}
	m.Rotate()
	if _, err := m.FlushOldest(); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		it, err := m.NewIterator()
		if err != nil {
			b.Fatal(err)
		}
		for it.Next() {
			_ = it.Item()
		}
		if err := it.Error(); err != nil {
			b.Fatal(err)
		}
		_ = it.Close()
	}
}

func BenchmarkPersistentManagerIndividualWrites(b *testing.B) {
	fs := vfs.NewMemFS()
	m, err := OpenManager(fs, "bench-individual")
	if err != nil {
		b.Fatal(err)
	}
	defer m.Close()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := m.Put(fmt.Sprintf("key-%08d", i), []byte("benchmark-value")); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkPersistentManagerWriteBatch100(b *testing.B) {
	fs := vfs.NewMemFS()
	m, err := OpenManager(fs, "bench-batch")
	if err != nil {
		b.Fatal(err)
	}
	defer m.Close()
	batch := make([]BatchOperation, 100)
	for i := range batch {
		batch[i] = BatchOperation{Key: fmt.Sprintf("key-%08d", i), Value: []byte("benchmark-value")}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := range batch {
			batch[j].Key = fmt.Sprintf("key-%08d", i*len(batch)+j)
		}
		if err := m.WriteBatch(batch); err != nil {
			b.Fatal(err)
		}
	}
}
