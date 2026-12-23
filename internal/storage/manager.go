package storage

import (
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"forgedb/internal/bloom"
	"forgedb/internal/cache"

	"forgedb/internal/manifest"
	"forgedb/internal/memtable"
	"forgedb/internal/metrics"
	"forgedb/internal/sstable"
	"forgedb/internal/vfs"
	"forgedb/internal/wal"
)

var ErrNoFrozenMemtable = errors.New("no frozen memtable available to flush")

type Manager struct {
	mu                sync.RWMutex
	flushMu           sync.Mutex
	maintenanceMu     sync.Mutex
	autoFlushBytes    uint64
	autoFlushPending  bool
	autoCompactInputs int
	autoCompactBytes  uint64
	background        *maintenance
	closed            bool

	fs     vfs.FS
	dir    string
	active *memtable.Memtable
	frozen []*memtable.Memtable

	nextFileID      uint64
	flushedFiles    []string
	filters         map[string]*bloom.Filter
	blockCache      *cache.Cache
	levels          map[string]int
	fileRefs        map[string]int
	obsoleteFiles   map[string]bool
	manifestState   manifest.State
	manifestErr     error
	durable         bool
	walWriter       *wal.Writer
	walPath         string
	frozenWALGroups [][]string
	activeWALs      []string
	nextWALID       uint64
	walErr          error
	groupCommit     *groupCommitter
	runtimeMetrics  *metrics.Metrics
}

// SetAutoFlushThreshold enables synchronous rotation and flushing before the
// next write after the active MemTable reaches the threshold. Zero disables it.
// A batch is never split, so the threshold is a target rather than a hard cap.
func (m *Manager) SetAutoFlushThreshold(bytes uint64) {
	m.maintenanceMu.Lock()
	defer m.maintenanceMu.Unlock()
	m.autoFlushBytes = bytes
}

// SetAutoCompaction enables synchronous L0-to-L1 compaction after an
// automatic flush when at least inputs L0 tables exist. Zero disables it.
func (m *Manager) SetAutoCompaction(inputs int, outputBytes uint64) {
	m.maintenanceMu.Lock()
	defer m.maintenanceMu.Unlock()
	m.autoCompactInputs, m.autoCompactBytes = inputs, outputBytes
}

// maintainBeforeWrite performs maintenance before acknowledging a new batch.
// A failed flush remains pending for retry and the new batch is not written.
func (m *Manager) maintainBeforeWrite() error {
	if m.autoFlushBytes == 0 {
		return nil
	}
	if !m.autoFlushPending {
		m.mu.RLock()
		full := m.active.Size() >= m.autoFlushBytes
		m.mu.RUnlock()
		if !full {
			return nil
		}
		if err := m.Rotate(); err != nil {
			return fmt.Errorf("automatic rotation: %w", err)
		}
		m.autoFlushPending = true
	}
	for {
		_, err := m.FlushOldest()
		if errors.Is(err, ErrNoFrozenMemtable) {
			if m.autoCompactInputs > 0 && m.autoCompactBytes > 0 {
				count := 0
				for _, level := range m.Levels() {
					if level == 0 {
						count++
					}
				}
				if count >= m.autoCompactInputs {
					if err := m.CompactLevel0(m.autoCompactInputs, m.autoCompactBytes); err != nil {
						return fmt.Errorf("automatic compaction: %w", err)
					}
				}
			}
			m.autoFlushPending = false
			return nil
		}
		if err != nil {
			return fmt.Errorf("automatic flush: %w", err)
		}
	}
}

func NewManager(fs vfs.FS, dir string) *Manager {
	metrics := &metrics.Metrics{}
	return &Manager{
		fs:             &countingFS{FS: fs, metrics: metrics},
		dir:            dir,
		active:         memtable.New(),
		filters:        make(map[string]*bloom.Filter),
		blockCache:     cache.New(256),
		levels:         make(map[string]int),
		fileRefs:       make(map[string]int),
		obsoleteFiles:  make(map[string]bool),
		runtimeMetrics: metrics,
	}
}

// BatchOperation describes one ordered mutation in WriteBatch. When Delete is
// true, Value is ignored.
type BatchOperation struct {
	Key    string
	Value  []byte
	Delete bool
}

// WriteBatch appends one checksummed WAL batch frame and performs one Sync
// before applying any operation to the active Memtable. A successful return
// means every operation in the batch is durable.
func (m *Manager) WriteBatch(operations []BatchOperation) error {
	m.maintenanceMu.Lock()
	defer m.maintenanceMu.Unlock()
	if m.closed {
		return errors.New("database is closed")
	}
	if len(operations) == 0 {
		return nil
	}
	var maintenanceErr error
	if m.background != nil {
		maintenanceErr = m.backgroundBeforeWrite()
	} else {
		maintenanceErr = m.maintainBeforeWrite()
	}
	if maintenanceErr != nil {
		return maintenanceErr
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	var walBytes uint64
	if m.durable {
		if m.walErr != nil {
			return fmt.Errorf("database WAL is in failed state: %w", m.walErr)
		}
		if m.walWriter == nil {
			return errors.New("WAL writer is unavailable")
		}
		records := make([]wal.Record, len(operations))
		for i, operation := range operations {
			typ := wal.RecordPut
			if operation.Delete {
				typ = wal.RecordDelete
			}
			value := operation.Value
			if operation.Delete {
				// A tombstone carries only the key. Do not persist an ignored
				// caller-supplied value in the WAL.
				value = nil
			}
			records[i] = wal.Record{Type: typ, Key: []byte(operation.Key), Value: value}
		}
		var err error
		walBytes, err = m.walWriter.AppendBatchWithStats(records)
		if err != nil {
			m.walErr = err
			return err
		}
	}

	var userBytes uint64
	for _, operation := range operations {
		userBytes += uint64(len(operation.Key))
		if !operation.Delete {
			userBytes += uint64(len(operation.Value))
		}
	}
	m.runtimeMetrics.RecordWriteBatch(len(operations), userBytes, walBytes, m.durable)

	for _, operation := range operations {
		if operation.Delete {
			m.active.Delete(operation.Key)
		} else {
			m.active.Set(operation.Key, operation.Value)
		}
	}
	return nil
}

// MetricsSnapshot returns a concurrency-safe snapshot of runtime counters.
func (m *Manager) MetricsSnapshot() metrics.Snapshot {
	s := m.runtimeMetrics.Snapshot()
	s.CacheHits, s.CacheMisses = m.blockCache.Stats()
	return s
}

// Put writes one key-value pair durably when using OpenManager.
func (m *Manager) Put(key string, value []byte) error {
	operation := BatchOperation{Key: key, Value: value}
	if m.groupCommit != nil {
		return m.groupCommit.submit(operation)
	}
	return m.WriteBatch([]BatchOperation{operation})
}

// Delete durably records a tombstone when using OpenManager.
func (m *Manager) Delete(key string) error {
	operation := BatchOperation{Key: key, Delete: true}
	if m.groupCommit != nil {
		return m.groupCommit.submit(operation)
	}
	return m.WriteBatch([]BatchOperation{operation})
}

// Get searches storage from newest to oldest.
// Search order:
// Active Memtable -> Newest Frozen -> Older Frozen
// -> Newest SSTable -> Older SSTables.
func (m *Manager) Get(key string) ([]byte, bool, error) {
	m.runtimeMetrics.RecordPointRead()
	// Take a consistent snapshot of the storage-layer references.
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil, false, errors.New("database is closed")
	}

	active := m.active
	frozen := append([]*memtable.Memtable(nil), m.frozen...)
	files := append([]string(nil), m.flushedFiles...)
	m.pinFilesLocked(files)
	filters := make(map[string]*bloom.Filter, len(m.filters))
	for name, filter := range m.filters {
		filters[name] = filter
	}

	m.mu.Unlock()
	defer m.releaseFiles(files)

	// 1. Search the active Memtable.
	if value, found, deleted := lookupMemtable(active, key); found {
		if deleted {
			return nil, false, nil
		}
		m.runtimeMetrics.AddLogicalBytesRead(uint64(len(key) + len(value)))
		return value, true, nil
	}

	// 2. Search frozen Memtables, newest first.
	for i := len(frozen) - 1; i >= 0; i-- {
		if value, found, deleted := lookupMemtable(frozen[i], key); found {
			if deleted {
				return nil, false, nil
			}
			m.runtimeMetrics.AddLogicalBytesRead(uint64(len(key) + len(value)))
			return value, true, nil
		}
	}

	// 3. Search SSTables, newest first. Bloom filters can prove absence.
	for i := len(files) - 1; i >= 0; i-- {
		if filter := filters[files[i]]; filter != nil {
			rejected := !filter.MayContain([]byte(key))
			m.runtimeMetrics.RecordBloomCheck(rejected)
			if rejected {
				continue
			}
		}
		m.runtimeMetrics.AddFilesProbed(1)
		reader, err := sstable.OpenWithCache(m.fs, files[i], m.blockCache)
		if err != nil {
			return nil, false, fmt.Errorf(
				"open SSTable %s: %w", files[i], err,
			)
		}

		value, found, deleted, err := reader.Get(key)
		if err != nil {
			return nil, false, fmt.Errorf(
				"read SSTable %s: %w", files[i], err,
			)
		}

		if found {
			if deleted {
				return nil, false, nil
			}
			m.runtimeMetrics.AddLogicalBytesRead(uint64(len(key) + len(value)))
			return value, true, nil
		}
	}

	return nil, false, nil
}

// lookupMemtable performs a tombstone-aware Memtable lookup.
func lookupMemtable(
	m *memtable.Memtable,
	key string,
) ([]byte, bool, bool) {
	entry, found := m.Lookup(key)

	if !found {
		return nil, false, false
	}

	if entry.Deleted {
		return nil, true, true
	}

	return entry.Value, true, false
}

// Rotate freezes the current Memtable and installs a new active one.
func (m *Manager) Rotate() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errors.New("database is closed")
	}
	if m.durable {
		if m.walErr != nil {
			return fmt.Errorf("database WAL is in failed state: %w", m.walErr)
		}
		if m.walWriter == nil {
			return errors.New("WAL writer is unavailable")
		}
		newPath := path.Join(m.dir, fmt.Sprintf("WAL-%06d.log", m.nextWALID))
		writer, err := wal.NewWriter(m.fs, newPath)
		if err != nil {
			return fmt.Errorf("create next WAL: %w", err)
		}
		if err := m.walWriter.Close(); err != nil {
			_ = writer.Close()
			return fmt.Errorf("close active WAL: %w", err)
		}
		m.frozenWALGroups = append(m.frozenWALGroups, append([]string(nil), m.activeWALs...))
		m.activeWALs = []string{newPath}
		m.walWriter, m.walPath = writer, newPath
		m.nextWALID++
	}
	m.frozen = append(m.frozen, m.active)
	m.active = memtable.New()
	return nil
}

// FlushOldest writes the oldest frozen Memtable to an SSTable.
// A failed flush leaves the frozen Memtable available for retry.
func (m *Manager) FlushOldest() (string, error) {
	m.flushMu.Lock()
	defer m.flushMu.Unlock()

	m.mu.RLock()
	if m.closed {
		m.mu.RUnlock()
		return "", errors.New("database is closed")
	}
	if m.manifestErr != nil {
		err := m.manifestErr
		m.mu.RUnlock()
		return "", fmt.Errorf("manifest state uncertain; reopen database: %w", err)
	}
	if len(m.frozen) == 0 {
		m.mu.RUnlock()
		return "", ErrNoFrozenMemtable
	}

	frozen := m.frozen[0]
	fileID := m.nextFileID
	var frozenWALs []string
	if len(m.frozenWALGroups) > 0 {
		frozenWALs = append([]string(nil), m.frozenWALGroups[0]...)
	}
	m.mu.RUnlock()

	filename := fmt.Sprintf("sstable-%06d.sst", fileID)
	filePath := path.Join(m.dir, filename)

	items := frozen.Snapshot()

	if err := sstable.Create(m.fs, filePath, items); err != nil {
		return "", err
	}
	m.runtimeMetrics.AddFlushBytes(m.fileSize(filePath))

	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.frozen) == 0 || m.frozen[0] != frozen {
		return "", errors.New("frozen memtable changed during flush")
	}

	if m.durable {
		next := m.manifestState
		next.NextFileID = fileID + 1
		for _, walPath := range frozenWALs {
			if id, ok := parseWALID(path.Base(walPath)); ok &&
				(next.FlushedWALThrough == nil || id > *next.FlushedWALThrough) {
				through := id
				next.FlushedWALThrough = &through
			}
		}
		next.Files = append(append([]manifest.File(nil), next.Files...), manifest.File{
			Name: filename, Level: 0, Sequence: fileID,
		})
		saved, err := manifest.Save(m.fs, m.dir, next)
		if err != nil {
			m.manifestErr = err
			return "", fmt.Errorf("install flushed SSTable in manifest: %w", err)
		}
		m.manifestState = saved
	}

	m.frozen = m.frozen[1:]
	if len(frozenWALs) > 0 {
		if len(m.frozenWALGroups) > 0 {
			m.frozenWALGroups = m.frozenWALGroups[1:]
		}
		for _, walPath := range frozenWALs {
			m.obsoleteFiles[walPath] = true
			_ = m.removeObsoleteLocked(walPath)
		} // Manifest commit makes the SSTable authoritative.
	}
	m.nextFileID = fileID + 1
	m.flushedFiles = append(m.flushedFiles, filePath)
	m.levels[filePath] = 0
	filter := bloom.New(uint64(len(items)), 0.01)
	for _, item := range items {
		filter.Add([]byte(item.Key))
	}
	m.filters[filePath] = filter

	return filePath, nil
}

func (m *Manager) FrozenCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return len(m.frozen)
}

func (m *Manager) FlushedFiles() []string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	return append([]string(nil), m.flushedFiles...)
}

// OpenManager opens a persistent database directory and restores its SSTable
// inventory from CURRENT and the immutable manifest it references.
func OpenManager(fs vfs.FS, dir string) (*Manager, error) {
	state, err := manifest.Load(fs, dir)
	if err != nil {
		if !errors.Is(err, vfs.ErrFileNotFound) {
			return nil, fmt.Errorf("load manifest: %w", err)
		}
		state = manifest.State{Files: []manifest.File{}}
		state, err = manifest.Save(fs, dir, state)
		if err != nil {
			return nil, fmt.Errorf("initialize manifest: %w", err)
		}
	}

	m := NewManager(fs, dir)
	m.durable = true
	m.manifestState = state
	m.nextFileID = state.NextFileID

	for _, meta := range state.Files {
		filePath := path.Join(dir, meta.Name)
		reader, err := sstable.OpenWithCache(fs, filePath, m.blockCache)
		if err != nil {
			return nil, fmt.Errorf("open manifest SSTable %s: %w", meta.Name, err)
		}
		m.flushedFiles = append(m.flushedFiles, filePath)
		m.levels[filePath] = meta.Level
		filter := bloom.New(max(uint64(reader.RecordCount()), 1), 0.01)
		iter := reader.NewIterator()
		for iter.Next() {
			item := iter.Item()
			filter.Add(item.Key)
		}
		iterErr := iter.Error()
		closeErr := iter.Close()
		if iterErr != nil {
			return nil, iterErr
		}
		if closeErr != nil {
			return nil, closeErr
		}
		m.filters[filePath] = filter
	}
	// Avoid reusing an ID if an unreferenced SSTable was left by a crash
	// between writing the table and committing its manifest entry.
	names, err := fs.List(dir)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if id, ok := manifest.ParseFileID(name); ok && id >= m.nextFileID {
			m.nextFileID = id + 1
		}
	}
	// Replay every surviving WAL in generation order. A WAL is removed only
	// after its corresponding SSTable is committed to the manifest, so replay
	// is safe even if a crash happened just before WAL cleanup.
	type walFile struct {
		name string
		id   uint64
	}
	var walFiles []walFile
	for _, name := range names {
		if id, ok := parseWALID(name); ok {
			walFiles = append(walFiles, walFile{name, id})
		}
	}
	sort.Slice(walFiles, func(i, j int) bool { return walFiles[i].id < walFiles[j].id })
	if state.FlushedWALThrough != nil && *state.FlushedWALThrough >= m.nextWALID {
		m.nextWALID = *state.FlushedWALThrough + 1
	}
	for _, wf := range walFiles {
		if wf.id >= m.nextWALID {
			m.nextWALID = wf.id + 1
		}
		// A failed removal may leave an older WAL beside newer tables.
		// Replaying it would overwrite their values or resurrect deletes.
		if state.FlushedWALThrough != nil && wf.id <= *state.FlushedWALThrough {
			continue
		}
		walPath := path.Join(dir, wf.name)
		if err := memtable.ReplayWAL(fs, walPath, m.active); err != nil {
			return nil, fmt.Errorf("replay %s: %w", wf.name, err)
		}
		m.activeWALs = append(m.activeWALs, walPath)
	}
	// Never append to a recovered WAL: its tail may be incomplete. A fresh
	// generation ensures later records remain readable after an interrupted write.
	m.walPath = path.Join(dir, fmt.Sprintf("WAL-%06d.log", m.nextWALID))
	m.nextWALID++
	var errOpen error
	m.walWriter, errOpen = wal.NewWriter(fs, m.walPath)
	if errOpen != nil {
		return nil, fmt.Errorf("create active WAL: %w", errOpen)
	}
	m.activeWALs = append(m.activeWALs, m.walPath)
	return m, nil
}

// GroupCommitOptions controls automatic batching of concurrent Put and Delete calls.
type GroupCommitOptions struct {
	MaxBatchSize int
	MaxDelay     time.Duration
}

// OpenManagerWithOptions opens a persistent database and enables automatic
// group commit. Put and Delete calls wait until their grouped WAL batch has
// been synced and applied to the Memtable.
func OpenManagerWithOptions(fs vfs.FS, dir string, options GroupCommitOptions) (*Manager, error) {
	if options.MaxBatchSize <= 0 {
		return nil, errors.New("group commit MaxBatchSize must be greater than zero")
	}
	if options.MaxDelay <= 0 {
		return nil, errors.New("group commit MaxDelay must be greater than zero")
	}
	m, err := OpenManager(fs, dir)
	if err != nil {
		return nil, err
	}
	m.groupCommit = newGroupCommitter(m, options)
	return m, nil
}

// Levels returns a copy of the current on-disk file-to-level assignment.
func (m *Manager) Levels() map[string]int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]int, len(m.levels))
	for name, level := range m.levels {
		out[name] = level
	}
	return out
}

// Compact merges every installed SSTable into one L1 table. It is deliberately
// a full-disk compaction for this first implementation. Since every older disk
// version participates, winning tombstones can safely be discarded.
func (m *Manager) Compact() (string, error) {
	started := time.Now()
	m.flushMu.Lock()
	defer m.flushMu.Unlock()

	m.mu.RLock()
	if m.closed {
		m.mu.RUnlock()
		return "", errors.New("database is closed")
	}
	if m.manifestErr != nil {
		err := m.manifestErr
		m.mu.RUnlock()
		return "", fmt.Errorf("manifest state uncertain; reopen database: %w", err)
	}
	files := append([]string(nil), m.flushedFiles...)
	fileID := m.nextFileID
	durable := m.durable
	m.mu.RUnlock()
	if len(files) == 0 {
		return "", nil
	}
	defer func() { m.runtimeMetrics.RecordCompaction(len(files), time.Since(started)) }()

	latest := make(map[string]memtable.Item)
	// Files are ordered oldest to newest, so later versions overwrite earlier.
	for _, filePath := range files {
		m.runtimeMetrics.AddCompactionBytesRead(m.fileSize(filePath))
		reader, err := sstable.OpenWithCache(m.fs, filePath, m.blockCache)
		if err != nil {
			return "", err
		}
		iter := reader.NewIterator()
		for iter.Next() {
			item := iter.Item()
			latest[string(item.Key)] = memtable.Item{
				Key: string(item.Key), Value: item.Value, Deleted: item.Deleted,
			}
		}
		iterErr := iter.Error()
		closeErr := iter.Close()
		if iterErr != nil {
			return "", iterErr
		}
		if closeErr != nil {
			return "", closeErr
		}
	}

	keys := make([]string, 0, len(latest))
	for key := range latest {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	items := make([]memtable.Item, 0, len(keys))
	for _, key := range keys {
		item := latest[key]
		if !item.Deleted {
			items = append(items, item)
		}
	}

	var outputPath, outputName string
	if len(items) > 0 {
		outputName = fmt.Sprintf("sstable-%06d.sst", fileID)
		outputPath = path.Join(m.dir, outputName)
		if err := sstable.Create(m.fs, outputPath, items); err != nil {
			return "", err
		}
		m.runtimeMetrics.AddCompactionBytesWritten(m.fileSize(outputPath))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if durable {
		next := m.manifestState
		next.NextFileID = fileID
		if len(items) > 0 {
			next.NextFileID = fileID + 1
		}
		next.Files = []manifest.File{}
		if len(items) > 0 {
			next.Files = append(next.Files, manifest.File{Name: outputName, Level: 1, Sequence: fileID})
		}
		saved, err := manifest.Save(m.fs, m.dir, next)
		if err != nil {
			m.manifestErr = err
			return "", fmt.Errorf("commit compaction manifest: %w", err)
		}
		m.manifestState = saved
	}
	m.flushedFiles = nil
	m.filters = make(map[string]*bloom.Filter)
	m.levels = make(map[string]int)
	if len(items) > 0 {
		filter := bloom.New(uint64(len(items)), 0.01)
		for _, item := range items {
			filter.Add([]byte(item.Key))
		}
		m.flushedFiles = append(m.flushedFiles, outputPath)
		m.filters[outputPath] = filter
		m.levels[outputPath] = 1
		m.nextFileID = fileID + 1
	}
	// The new manifest is committed before old files are removed. A crash here
	// can leave harmless orphan files, never a manifest pointing at deleted data.
	for _, old := range files {
		m.obsoleteFiles[old] = true
		m.removeObsoleteLocked(old)
	}
	return outputPath, nil
}

// fileSize reports the logical file size for byte accounting. A failed
// metadata read leaves the corresponding metric unavailable for that file.
func (m *Manager) fileSize(name string) uint64 {
	f, err := m.fs.Open(name)
	if err != nil {
		return 0
	}
	defer f.Close()
	size, err := f.Size()
	if err != nil || size < 0 {
		return 0
	}
	return uint64(size)
}

// Readers pin file names while they can still open blocks from those files.
// A failed removal is safe to leave on disk until a later cleanup pass.
func (m *Manager) pinFilesLocked(files []string) {
	for _, file := range files {
		m.fileRefs[file]++
	}
}

func (m *Manager) removeObsoleteLocked(file string) error {
	if !m.obsoleteFiles[file] || m.fileRefs[file] != 0 {
		return nil
	}
	if err := m.fs.Remove(file); err == nil || errors.Is(err, vfs.ErrFileNotFound) || errors.Is(err, os.ErrNotExist) {
		delete(m.obsoleteFiles, file)
		return nil
	} else {
		return fmt.Errorf("remove obsolete %s: %w", file, err)
	}
}

// CleanupObsolete retries removals that failed or were deferred for readers.
func (m *Manager) CleanupObsolete() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	var errs []error
	for file := range m.obsoleteFiles {
		if err := m.removeObsoleteLocked(file); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (m *Manager) releaseFiles(files []string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, file := range files {
		m.fileRefs[file]--
		if m.fileRefs[file] == 0 {
			delete(m.fileRefs, file)
			m.removeObsoleteLocked(file)
		}
	}
}

// parseWALID extracts the generation from WAL-N.log.
func parseWALID(name string) (uint64, bool) {
	if !strings.HasPrefix(name, "WAL-") || !strings.HasSuffix(name, ".log") {
		return 0, false
	}
	id, err := strconv.ParseUint(strings.TrimSuffix(strings.TrimPrefix(name, "WAL-"), ".log"), 10, 64)
	return id, err == nil
}

// Close closes the active WAL writer. It does not delete durable data.
func (m *Manager) Close() error {
	if m.groupCommit != nil {
		m.groupCommit.close()
	}
	m.maintenanceMu.Lock()
	defer m.maintenanceMu.Unlock()
	if m.closed {
		return nil
	}
	var maintenanceErr error
	if m.background != nil {
		close(m.background.stop)
		<-m.background.done
		maintenanceErr = m.background.err
	}
	m.flushMu.Lock()
	defer m.flushMu.Unlock()
	maintenanceErr = errors.Join(maintenanceErr, m.CleanupObsolete())
	m.mu.Lock()
	defer m.mu.Unlock()
	m.closed = true
	if m.walWriter == nil {
		return maintenanceErr
	}
	err := m.walWriter.Close()
	m.walWriter = nil
	return errors.Join(maintenanceErr, err)
}
