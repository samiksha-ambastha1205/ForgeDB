package storage

import (
	"errors"
	"fmt"
	"path"
	"sort"
	"time"

	"forgedb/internal/bloom"
	"forgedb/internal/manifest"
	"forgedb/internal/memtable"
	"forgedb/internal/sstable"
)

type tableBounds struct {
	first, last string
	nonempty    bool
}

func (b *tableBounds) include(other tableBounds) {
	if !other.nonempty {
		return
	}
	if !b.nonempty || other.first < b.first {
		b.first = other.first
	}
	if !b.nonempty || other.last > b.last {
		b.last = other.last
	}
	b.nonempty = true
}

func (b tableBounds) overlaps(other tableBounds) bool {
	return b.nonempty && other.nonempty && b.first <= other.last && other.first <= b.last
}

// CompactLevel0 merges up to maxInputs oldest L0 tables and their overlapping
// L1 tables. Outputs target targetBytes of logical entries. Tombstones are
// retained because older data may exist outside the selected inputs.
func (m *Manager) CompactLevel0(maxInputs int, targetBytes uint64) error {
	return m.compactLevel(0, maxInputs, targetBytes, false)
}

// compactLevel moves selected source tables into the next level. Tombstones
// can be dropped only at the configured bottom level with no deeper files.
func (m *Manager) compactLevel(level, maxInputs int, targetBytes uint64, bottom bool) error {
	if maxInputs <= 0 || targetBytes == 0 {
		return errors.New("positive compaction input and output targets required")
	}
	m.flushMu.Lock()
	defer m.flushMu.Unlock()
	m.mu.RLock()
	if m.closed {
		m.mu.RUnlock()
		return errors.New("database is closed")
	}
	if m.manifestErr != nil {
		err := m.manifestErr
		m.mu.RUnlock()
		return fmt.Errorf("manifest state uncertain; reopen database: %w", err)
	}
	files := append([]string(nil), m.flushedFiles...)
	levels := make(map[string]int, len(m.levels))
	for f, l := range m.levels {
		levels[f] = l
	}
	nextID := m.nextFileID
	m.mu.RUnlock()

	readers := make(map[string]*sstable.Reader, len(files))
	bounds := make(map[string]tableBounds, len(files))
	var source, destination []string
	for _, f := range files {
		switch levels[f] {
		case level:
			source = append(source, f)
		case level + 1:
			destination = append(destination, f)
		default:
			if levels[f] > level+1 {
				bottom = false
			}
		}
	}
	if len(source) == 0 {
		return nil
	}
	allSource := source
	if len(source) > maxInputs {
		source = source[:maxInputs]
	}
	for _, f := range append(append([]string(nil), allSource...), destination...) {
		r, err := sstable.OpenWithCache(m.fs, f, m.blockCache)
		if err != nil {
			return err
		}
		readers[f] = r
		first, last, ok := r.KeyRange()
		bounds[f] = tableBounds{first, last, ok}
	}
	disjoint := func(group []string) error {
		for i, f := range group {
			for _, other := range group[:i] {
				if bounds[f].overlaps(bounds[other]) {
					return errors.New("overlapping tables in a sorted level")
				}
			}
		}
		return nil
	}
	if err := disjoint(destination); err != nil {
		return err
	}
	if level > 0 {
		if err := disjoint(allSource); err != nil {
			return err
		}
	}
	var span tableBounds
	selected := make(map[string]bool)
	for _, f := range source {
		span.include(bounds[f])
		selected[f] = true
	}
	var inputs []string
	// Source tables precede destination tables in read priority.
	for i := len(source) - 1; i >= 0; i-- {
		inputs = append(inputs, source[i])
	}
	for _, f := range destination {
		if span.overlaps(bounds[f]) {
			selected[f] = true
			inputs = append(inputs, f)
		}
	}
	var sources []sstable.Iterator
	started := time.Now()
	defer func() { m.runtimeMetrics.RecordCompaction(len(inputs), time.Since(started)) }()
	for _, f := range inputs {
		m.runtimeMetrics.AddCompactionBytesRead(m.fileSize(f))
		sources = append(sources, readers[f].NewIterator())
	}
	var it *sstable.MergeIterator
	if bottom {
		it = sstable.NewMergeIterator(sources...)
	} else {
		it = sstable.NewCompactionIterator(sources...)
	}
	defer it.Close()
	type output struct {
		name, full string
		filter     *bloom.Filter
	}
	var outputs []output
	manifestAttempted := false
	defer func() {
		// After a manifest attempt, a sync error can leave a valid manifest.
		// Preserve outputs until recovery determines the authoritative state.
		if !manifestAttempted {
			for _, out := range outputs {
				_ = m.fs.Remove(out.full)
			}
		}
	}()
	var items []memtable.Item
	var size uint64
	writeOutput := func() error {
		if len(items) == 0 {
			return nil
		}
		name := fmt.Sprintf("sstable-%06d.sst", nextID)
		full := path.Join(m.dir, name)
		if err := sstable.Create(m.fs, full, items); err != nil {
			return err
		}
		filter := bloom.New(uint64(len(items)), 0.01)
		for _, item := range items {
			filter.Add([]byte(item.Key))
		}
		outputs = append(outputs, output{name, full, filter})
		m.runtimeMetrics.AddCompactionBytesWritten(m.fileSize(full))
		nextID++
		items, size = nil, 0
		return nil
	}
	for it.Next() {
		item := it.Item()
		n := uint64(len(item.Key) + len(item.Value) + 1)
		if len(items) > 0 && size+n > targetBytes {
			if err := writeOutput(); err != nil {
				return err
			}
		}
		items = append(items, memtable.Item{Key: string(item.Key), Value: item.Value, Deleted: item.Deleted})
		size += n
	}
	if err := it.Error(); err != nil {
		return err
	}
	if err := it.Close(); err != nil {
		return err
	}
	if err := writeOutput(); err != nil {
		return err
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	// flushMu excludes other inventory changes. Keep deeper levels before L0 in the
	// inventory so existing newest-first reads retain their precedence.
	var metas []manifest.File
	for _, f := range files {
		if selected[f] {
			continue
		}
		id, ok := manifest.ParseFileID(path.Base(f))
		if !ok {
			return fmt.Errorf("invalid table name %q", f)
		}
		metas = append(metas, manifest.File{Name: path.Base(f), Level: levels[f], Sequence: id})
	}
	for _, out := range outputs {
		id, _ := manifest.ParseFileID(out.name)
		metas = append(metas, manifest.File{Name: out.name, Level: level + 1, Sequence: id})
	}
	sort.SliceStable(metas, func(i, j int) bool {
		if metas[i].Level != metas[j].Level {
			return metas[i].Level > metas[j].Level
		}
		return metas[i].Sequence < metas[j].Sequence
	})
	if m.durable {
		next := m.manifestState
		next.Files, next.NextFileID = metas, nextID
		manifestAttempted = true
		saved, err := manifest.Save(m.fs, m.dir, next)
		if err != nil {
			m.manifestErr = err
			return fmt.Errorf("commit leveled compaction: %w", err)
		}
		m.manifestState = saved
	}
	manifestAttempted = true
	oldFilters := m.filters
	m.flushedFiles = nil
	m.levels = make(map[string]int)
	m.filters = make(map[string]*bloom.Filter)
	newFilters := make(map[string]*bloom.Filter)
	// Existing filters must survive installation alongside the new outputs.
	for _, out := range outputs {
		newFilters[out.full] = out.filter
	}
	for _, meta := range metas {
		f := path.Join(m.dir, meta.Name)
		m.flushedFiles = append(m.flushedFiles, f)
		m.levels[f] = meta.Level
		if filter, ok := newFilters[f]; ok {
			m.filters[f] = filter
		} else if filter, ok := oldFilters[f]; ok {
			m.filters[f] = filter
		}
	}
	m.nextFileID = nextID
	for f := range selected {
		m.obsoleteFiles[f] = true
		m.removeObsoleteLocked(f)
	}
	return nil
}
