package metrics

import (
	"testing"

	"forgedb/internal/vfs"
)

func TestMetricsCounters(t *testing.T) {
	m := &Metrics{}

	m.AddUserBytes(100)
	m.AddWALBytes(200)
	m.AddFlushBytes(300)
	m.AddCompactionBytesWritten(400)
	m.AddCompactionBytesRead(500)
	m.AddFilesProbed(3)
	m.RecordCacheHit()
	m.RecordCacheMiss()

	got := m.Snapshot()

	if got.UserBytesWritten != 100 {
		t.Errorf("UserBytesWritten = %d, want 100", got.UserBytesWritten)
	}
	if got.WALBytesWritten != 200 {
		t.Errorf("WALBytesWritten = %d, want 200", got.WALBytesWritten)
	}
	if got.FlushBytesWritten != 300 {
		t.Errorf("FlushBytesWritten = %d, want 300", got.FlushBytesWritten)
	}
	if got.CompactionBytesWritten != 400 {
		t.Errorf("CompactionBytesWritten = %d, want 400", got.CompactionBytesWritten)
	}
	if got.CompactionBytesRead != 500 {
		t.Errorf("CompactionBytesRead = %d, want 500", got.CompactionBytesRead)
	}
	if got.FilesProbedPerGet != 3 {
		t.Errorf("FilesProbedPerGet = %d, want 3", got.FilesProbedPerGet)
	}
	if got.CacheHits != 1 || got.CacheMisses != 1 {
		t.Errorf("cache hits/misses = %d/%d, want 1/1", got.CacheHits, got.CacheMisses)
	}
	m.RecordWriteBatch(3, 40, 75, true)
	m.RecordGroupCommit(3, 2)
	got = m.Snapshot()
	if got.WriteBatches != 1 || got.WriteOperations != 3 || got.WALSyncs != 1 {
		t.Errorf("write metrics = batches:%d operations:%d syncs:%d", got.WriteBatches, got.WriteOperations, got.WALSyncs)
	}
	if got.GroupCommitBatches != 1 || got.GroupCommitOperations != 3 || got.GroupCommitMaxBatchSize != 3 {
		t.Errorf("group metrics = batches:%d operations:%d max:%d", got.GroupCommitBatches, got.GroupCommitOperations, got.GroupCommitMaxBatchSize)
	}
}

func TestCountingFile(t *testing.T) {
	fs := vfs.NewMemFS()

	file, err := fs.Create("test.db")
	if err != nil {
		t.Fatal(err)
	}

	m := &Metrics{}
	counted := NewCountingFile(file, m.AddWALBytes)

	// Write 5 bytes.
	n, err := counted.Write([]byte("Forge"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Fatalf("wrote %d bytes, want 5", n)
	}

	// Write another 4 bytes.
	n, err = counted.Write([]byte("DB!!"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("wrote %d bytes, want 4", n)
	}

	got := m.Snapshot()
	if got.WALBytesWritten != 9 {
		t.Errorf("WALBytesWritten = %d, want 9", got.WALBytesWritten)
	}

	counted.Close()
}
