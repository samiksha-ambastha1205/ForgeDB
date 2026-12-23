package sstable

import (
	"container/heap"
	"fmt"
)

type mergeNode struct {
	iterator Iterator
	item     Item
	source   int
}

type mergeHeap []*mergeNode

func (h mergeHeap) Len() int { return len(h) }

func (h mergeHeap) Less(i, j int) bool {
	if string(h[i].item.Key) != string(h[j].item.Key) {
		return string(h[i].item.Key) < string(h[j].item.Key)
	}
	return h[i].source < h[j].source
}

func (h mergeHeap) Swap(i, j int) {
	h[i], h[j] = h[j], h[i]
}

func (h *mergeHeap) Push(value any) {
	*h = append(*h, value.(*mergeNode))
}

func (h *mergeHeap) Pop() any {
	old := *h
	n := len(old)
	node := old[n-1]
	*h = old[:n-1]
	return node
}

// MergeIterator merges sorted iterators ordered newest to oldest.
// The newest occurrence of a duplicate key wins.
// A winning tombstone suppresses that key entirely.
type MergeIterator struct {
	heap           mergeHeap
	sources        []Iterator
	current        Item
	err            error
	closed         bool
	keepTombstones bool
}

func NewMergeIterator(iterators ...Iterator) *MergeIterator {
	it := &MergeIterator{
		sources: append([]Iterator(nil), iterators...),
	}

	for source, iterator := range it.sources {
		if iterator == nil {
			it.err = fmt.Errorf("nil iterator at source %d", source)
			_ = it.Close()
			return it
		}

		if iterator.Next() {
			heap.Push(&it.heap, &mergeNode{
				iterator: iterator,
				item:     iterator.Item(),
				source:   source,
			})
		} else if err := iterator.Error(); err != nil {
			it.err = err
			_ = it.Close()
			return it
		}
	}

	return it
}

// NewCompactionIterator retains winning tombstones for partial compactions,
// where older values may still exist outside the selected files.
func NewCompactionIterator(iterators ...Iterator) *MergeIterator {
	it := NewMergeIterator(iterators...)
	it.keepTombstones = true
	return it
}

func (it *MergeIterator) Next() bool {
	if it == nil || it.closed || it.err != nil {
		return false
	}

	for it.heap.Len() > 0 {
		first := heap.Pop(&it.heap).(*mergeNode)
		key := string(first.item.Key)

		// Copy the winner before advancing its iterator.
		winner := Item{
			Key:     append([]byte(nil), first.item.Key...),
			Value:   append([]byte(nil), first.item.Value...),
			Deleted: first.item.Deleted,
		}
		winnerSource := first.source

		it.advance(first)

		// Consume every other iterator currently positioned at this key.
		for it.heap.Len() > 0 &&
			string(it.heap[0].item.Key) == key {
			node := heap.Pop(&it.heap).(*mergeNode)

			if node.source < winnerSource {
				winner = Item{
					Key:     append([]byte(nil), node.item.Key...),
					Value:   append([]byte(nil), node.item.Value...),
					Deleted: node.item.Deleted,
				}
				winnerSource = node.source
			}

			it.advance(node)
		}

		if it.err != nil {
			return false
		}

		if winner.Deleted && !it.keepTombstones {
			continue
		}

		it.current = winner
		return true
	}

	return false
}

func (it *MergeIterator) advance(node *mergeNode) {
	if node.iterator.Next() {
		node.item = node.iterator.Item()
		heap.Push(&it.heap, node)
		return
	}

	if err := node.iterator.Error(); err != nil && it.err == nil {
		it.err = err
	}
}

func (it *MergeIterator) Item() Item {
	if it == nil {
		return Item{}
	}

	return Item{
		Key:     append([]byte(nil), it.current.Key...),
		Value:   append([]byte(nil), it.current.Value...),
		Deleted: it.current.Deleted,
	}
}

func (it *MergeIterator) Error() error {
	if it == nil {
		return nil
	}
	return it.err
}

func (it *MergeIterator) Close() error {
	if it == nil || it.closed {
		return nil
	}

	it.closed = true
	var firstErr error

	for _, source := range it.sources {
		if source == nil {
			continue
		}
		if err := source.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}

	it.heap = nil
	return firstErr
}
