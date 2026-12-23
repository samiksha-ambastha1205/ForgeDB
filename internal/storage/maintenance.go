package storage

import (
	"errors"
	"fmt"
	"sync"
)

// MaintenanceOptions controls a single background worker. Level targets
// describe logical output sizes and byte limits describe installed file sizes.
type MaintenanceOptions struct {
	MemtableBytes    uint64
	MaxFrozen        int
	L0Trigger        int
	LevelTargetBytes []uint64
	LevelMaxBytes    []uint64
}

type maintenance struct {
	options       MaintenanceOptions
	wake, changed chan struct{}
	stop, done    chan struct{}
	mu            sync.Mutex
	err           error
}

func (b *maintenance) failure() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// StartMaintenance enables bounded background flushing and level compaction.
// A worker failure stops maintenance and is returned by subsequent writes
// and Close. Reopen the database to retry after resolving the failure.
func (m *Manager) StartMaintenance(o MaintenanceOptions) error {
	if o.MemtableBytes == 0 || o.MaxFrozen < 1 || o.L0Trigger < 1 ||
		len(o.LevelTargetBytes) < 2 || len(o.LevelTargetBytes) > 16 ||
		len(o.LevelMaxBytes) != len(o.LevelTargetBytes) {
		return errors.New("invalid maintenance options")
	}
	for i := range o.LevelTargetBytes {
		if o.LevelTargetBytes[i] == 0 || (i < len(o.LevelMaxBytes)-1 && o.LevelMaxBytes[i] == 0) {
			return errors.New("level targets and non-bottom limits must be positive")
		}
	}
	m.maintenanceMu.Lock()
	defer m.maintenanceMu.Unlock()
	if m.closed || m.background != nil {
		return errors.New("maintenance unavailable")
	}
	for _, level := range m.Levels() {
		if level >= len(o.LevelTargetBytes) {
			return errors.New("configured level count is below installed levels")
		}
	}
	o.LevelTargetBytes = append([]uint64(nil), o.LevelTargetBytes...)
	o.LevelMaxBytes = append([]uint64(nil), o.LevelMaxBytes...)
	b := &maintenance{options: o, wake: make(chan struct{}, 1), changed: make(chan struct{}, 1),
		stop: make(chan struct{}), done: make(chan struct{})}
	m.background = b
	go m.runMaintenance(b)
	signal(b.wake)
	return nil
}

func (m *Manager) backgroundBeforeWrite() error {
	b := m.background
	for {
		if err := b.failure(); err != nil {
			return fmt.Errorf("background maintenance: %w", err)
		}
		m.mu.RLock()
		full := m.active.Size() >= b.options.MemtableBytes
		frozen := len(m.frozen)
		l0 := 0
		for _, level := range m.levels {
			if level == 0 {
				l0++
			}
		}
		m.mu.RUnlock()
		// Bound the L0 backlog as well as the frozen MemTable queue.
		if l0 >= 2*b.options.L0Trigger {
			signal(b.wake)
			select {
			case <-b.changed:
			case <-b.done:
				if err := b.failure(); err != nil {
					return fmt.Errorf("background maintenance: %w", err)
				}
				return errors.New("maintenance stopped")
			}
			continue
		}
		if !full {
			return nil
		}
		if frozen < b.options.MaxFrozen {
			if err := m.Rotate(); err != nil {
				return fmt.Errorf("rotate: %w", err)
			}
			signal(b.wake)
			return nil
		}
		signal(b.wake)
		select {
		case <-b.changed:
		case <-b.done:
			if err := b.failure(); err != nil {
				return fmt.Errorf("background maintenance: %w", err)
			}
			return errors.New("maintenance stopped")
		}
	}
}

func (m *Manager) runMaintenance(b *maintenance) {
	defer close(b.done)
	fail := func(err error) {
		b.mu.Lock()
		b.err = err
		b.mu.Unlock()
	}
maintenanceLoop:
	for {
		stopping := false
		select {
		case <-b.wake:
		case <-b.stop:
			stopping = true
		}
		for {
			_, err := m.FlushOldest()
			if errors.Is(err, ErrNoFrozenMemtable) {
				break
			}
			if err != nil {
				fail(fmt.Errorf("flush: %w", err))
				return
			}
			signal(b.changed)
		}
		signal(b.changed)
		if err := m.CleanupObsolete(); err != nil {
			fail(err)
			return
		}
		if stopping {
			return
		}
		for {
			select {
			case <-b.stop:
				continue maintenanceLoop
			default:
			}
			level := m.dueLevel(b.options)
			if level < 0 {
				break
			}
			inputs := 1
			if level == 0 {
				inputs = b.options.L0Trigger
			}
			if err := m.compactLevel(level, inputs, b.options.LevelTargetBytes[level+1], level+1 == len(b.options.LevelTargetBytes)-1); err != nil {
				fail(fmt.Errorf("compact L%d: %w", level, err))
				return
			}
			signal(b.changed)
		}
	}
}

func (m *Manager) dueLevel(o MaintenanceOptions) int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	count := 0
	sizes := make([]uint64, len(o.LevelTargetBytes))
	for _, f := range m.flushedFiles {
		level := m.levels[f]
		if level >= len(sizes) {
			continue
		}
		if level == 0 {
			count++
		}
		sizes[level] += m.fileSize(f)
	}
	if count >= o.L0Trigger || (count > 0 && sizes[0] >= o.LevelMaxBytes[0]) {
		return 0
	}
	for level := 1; level < len(sizes)-1; level++ {
		if sizes[level] > o.LevelMaxBytes[level] {
			return level
		}
	}
	return -1
}
