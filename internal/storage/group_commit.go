package storage

import (
	"errors"
	"sync"
	"time"
)

var ErrGroupCommitClosed = errors.New("automatic group commit is closed")

type groupCommitRequest struct {
	operation BatchOperation
	result    chan error
}

type groupCommitter struct {
	manager *Manager
	options GroupCommitOptions
	queue   chan *groupCommitRequest
	stop    chan struct{}
	done    chan struct{}

	mu     sync.Mutex
	closed bool
}

func newGroupCommitter(manager *Manager, options GroupCommitOptions) *groupCommitter {
	capacity := options.MaxBatchSize * 4
	if capacity < options.MaxBatchSize {
		capacity = options.MaxBatchSize
	}
	g := &groupCommitter{
		manager: manager,
		options: options,
		queue:   make(chan *groupCommitRequest, capacity),
		stop:    make(chan struct{}),
		done:    make(chan struct{}),
	}
	go g.run()
	return g
}

// submit queues one mutation and waits for its entire group to become durable.
// The mutex serializes enqueue with shutdown so no request can arrive after
// the worker has decided to drain and exit.
func (g *groupCommitter) submit(operation BatchOperation) error {
	request := &groupCommitRequest{
		operation: operation,
		result:    make(chan error, 1),
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return ErrGroupCommitClosed
	}
	g.queue <- request
	g.mu.Unlock()
	return <-request.result
}

func (g *groupCommitter) close() {
	g.mu.Lock()
	if !g.closed {
		g.closed = true
		close(g.stop)
	}
	g.mu.Unlock()
	<-g.done
}

func (g *groupCommitter) run() {
	defer close(g.done)
	for {
		var first *groupCommitRequest
		select {
		case first = <-g.queue:
		case <-g.stop:
			g.drainAndExit(nil)
			return
		}
		batch := []*groupCommitRequest{first}
		timer := time.NewTimer(g.options.MaxDelay)
	collect:
		for len(batch) < g.options.MaxBatchSize {
			select {
			case request := <-g.queue:
				batch = append(batch, request)
			case <-timer.C:
				break collect
			case <-g.stop:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				batch = append(batch, g.drain()...)
				g.process(batch)
				return
			}
		}
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		g.process(batch)
	}
}

func (g *groupCommitter) drain() []*groupCommitRequest {
	var requests []*groupCommitRequest
	for {
		select {
		case request := <-g.queue:
			requests = append(requests, request)
		default:
			return requests
		}
	}
}

func (g *groupCommitter) drainAndExit(batch []*groupCommitRequest) {
	batch = append(batch, g.drain()...)
	if len(batch) > 0 {
		g.process(batch)
	}
}

func (g *groupCommitter) process(requests []*groupCommitRequest) {
	if len(requests) == 0 {
		return
	}
	operations := make([]BatchOperation, len(requests))
	for i, request := range requests {
		operations[i] = request.operation
	}
	started := time.Now()
	err := g.manager.WriteBatch(operations)
	g.manager.runtimeMetrics.RecordGroupCommit(len(requests), time.Since(started))
	for _, request := range requests {
		request.result <- err
	}
}
