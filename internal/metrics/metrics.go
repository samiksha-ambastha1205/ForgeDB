package metrics

import (
	"sync/atomic"
	"time"

	"forgedb/internal/vfs"
)

// Metrics stores runtime counters for ForgeDB.
type Metrics struct {
	fileBytesRead          atomic.Uint64
	logicalBytesRead       atomic.Uint64
	pointReads             atomic.Uint64
	scans                  atomic.Uint64
	bloomChecks            atomic.Uint64
	bloomRejections        atomic.Uint64
	userBytesWritten       atomic.Uint64
	walBytesWritten        atomic.Uint64
	flushBytesWritten      atomic.Uint64
	compactionBytesWritten atomic.Uint64
	compactionBytesRead    atomic.Uint64
	compactionFiles        atomic.Uint64
	compactionCount        atomic.Uint64
	compactionNanos        atomic.Uint64
	filesProbedPerGet      atomic.Uint64
	cacheHits              atomic.Uint64
	cacheMisses            atomic.Uint64
	writeBatches           atomic.Uint64
	writeOperations        atomic.Uint64
	walSyncs               atomic.Uint64
	groupCommitBatches     atomic.Uint64
	groupCommitOperations  atomic.Uint64
	groupCommitTotalNanos  atomic.Uint64
	groupCommitMaxBatch    atomic.Uint64
}

// Snapshot is a readable copy of all metrics.
type Snapshot struct {
	FileBytesRead, LogicalBytesRead                   uint64
	CompactionFiles, CompactionCount, CompactionNanos uint64
	PointReads, Scans, BloomChecks, BloomRejections   uint64
	UserBytesWritten                                  uint64
	WALBytesWritten                                   uint64
	FlushBytesWritten                                 uint64
	CompactionBytesWritten                            uint64
	CompactionBytesRead                               uint64
	FilesProbedPerGet                                 uint64
	CacheHits                                         uint64
	CacheMisses                                       uint64
	WriteBatches                                      uint64
	WriteOperations                                   uint64
	WALSyncs                                          uint64
	GroupCommitBatches                                uint64
	GroupCommitOperations                             uint64
	GroupCommitTotalNanos                             uint64
	GroupCommitMaxBatchSize                           uint64
}

func (m *Metrics) AddFileBytesRead(n uint64)    { m.fileBytesRead.Add(n) }
func (m *Metrics) AddLogicalBytesRead(n uint64) { m.logicalBytesRead.Add(n) }

func (m *Metrics) RecordPointRead() { m.pointReads.Add(1) }
func (m *Metrics) RecordScan()      { m.scans.Add(1) }
func (m *Metrics) RecordBloomCheck(rejected bool) {
	m.bloomChecks.Add(1)
	if rejected {
		m.bloomRejections.Add(1)
	}
}

func (m *Metrics) AddUserBytes(n uint64) {
	m.userBytesWritten.Add(n)
}

func (m *Metrics) AddWALBytes(n uint64) {
	m.walBytesWritten.Add(n)
}

func (m *Metrics) AddFlushBytes(n uint64) {
	m.flushBytesWritten.Add(n)
}

func (m *Metrics) AddCompactionBytesWritten(n uint64) {
	m.compactionBytesWritten.Add(n)
}

func (m *Metrics) AddCompactionBytesRead(n uint64) {
	m.compactionBytesRead.Add(n)
}

func (m *Metrics) RecordCompaction(files int, elapsed time.Duration) {
	m.compactionFiles.Add(uint64(files))
	m.compactionCount.Add(1)
	m.compactionNanos.Add(uint64(elapsed))
}

func (m *Metrics) AddFilesProbed(n uint64) {
	m.filesProbedPerGet.Add(n)
}

func (m *Metrics) RecordCacheHit() {
	m.cacheHits.Add(1)
}

func (m *Metrics) RecordCacheMiss() {
	m.cacheMisses.Add(1)
}

// RecordWriteBatch records one successfully applied batch. walBytes is the
// exact number of bytes appended to the WAL; walSynced indicates whether this
// batch performed a durable WAL sync.
func (m *Metrics) RecordWriteBatch(operations int, userBytes, walBytes uint64, walSynced bool) {
	m.writeBatches.Add(1)
	m.writeOperations.Add(uint64(operations))
	m.userBytesWritten.Add(userBytes)
	m.walBytesWritten.Add(walBytes)
	if walSynced {
		m.walSyncs.Add(1)
	}
}

// RecordGroupCommit records one worker-produced group and its processing time.
func (m *Metrics) RecordGroupCommit(operations int, elapsed time.Duration) {
	count := uint64(operations)
	m.groupCommitBatches.Add(1)
	m.groupCommitOperations.Add(count)
	m.groupCommitTotalNanos.Add(uint64(elapsed))
	for current := m.groupCommitMaxBatch.Load(); count > current; current = m.groupCommitMaxBatch.Load() {
		if m.groupCommitMaxBatch.CompareAndSwap(current, count) {
			break
		}
	}
}

// Snapshot returns the current values of all counters.
func (m *Metrics) Snapshot() Snapshot {
	return Snapshot{
		FileBytesRead:           m.fileBytesRead.Load(),
		LogicalBytesRead:        m.logicalBytesRead.Load(),
		CompactionFiles:         m.compactionFiles.Load(),
		CompactionCount:         m.compactionCount.Load(),
		CompactionNanos:         m.compactionNanos.Load(),
		PointReads:              m.pointReads.Load(),
		Scans:                   m.scans.Load(),
		BloomChecks:             m.bloomChecks.Load(),
		BloomRejections:         m.bloomRejections.Load(),
		UserBytesWritten:        m.userBytesWritten.Load(),
		WALBytesWritten:         m.walBytesWritten.Load(),
		FlushBytesWritten:       m.flushBytesWritten.Load(),
		CompactionBytesWritten:  m.compactionBytesWritten.Load(),
		CompactionBytesRead:     m.compactionBytesRead.Load(),
		FilesProbedPerGet:       m.filesProbedPerGet.Load(),
		CacheHits:               m.cacheHits.Load(),
		CacheMisses:             m.cacheMisses.Load(),
		WriteBatches:            m.writeBatches.Load(),
		WriteOperations:         m.writeOperations.Load(),
		WALSyncs:                m.walSyncs.Load(),
		GroupCommitBatches:      m.groupCommitBatches.Load(),
		GroupCommitOperations:   m.groupCommitOperations.Load(),
		GroupCommitTotalNanos:   m.groupCommitTotalNanos.Load(),
		GroupCommitMaxBatchSize: m.groupCommitMaxBatch.Load(),
	}
}

// CountingFile wraps a VFS file and counts successful writes.
type CountingFile struct {
	file    vfs.File
	onWrite func(uint64)
}

var _ vfs.File = (*CountingFile)(nil)

func NewCountingFile(file vfs.File, onWrite func(uint64)) *CountingFile {
	return &CountingFile{
		file:    file,
		onWrite: onWrite,
	}
}

func (f *CountingFile) Write(p []byte) (int, error) {
	n, err := f.file.Write(p)

	if n > 0 && f.onWrite != nil {
		f.onWrite(uint64(n))
	}

	return n, err
}

func (f *CountingFile) Read(p []byte) (int, error) {
	return f.file.Read(p)
}

func (f *CountingFile) ReadAt(p []byte, off int64) (int, error) {
	return f.file.ReadAt(p, off)
}

func (f *CountingFile) Sync() error {
	return f.file.Sync()
}

func (f *CountingFile) Close() error {
	return f.file.Close()
}

func (f *CountingFile) Size() (int64, error) {
	return f.file.Size()
}
