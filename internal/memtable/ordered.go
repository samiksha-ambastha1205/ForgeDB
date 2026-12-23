package memtable

import "forgedb/internal/keyrange"

// The AVL tree indexes keys only. Values and tombstones remain in entries.
type keyNode struct {
	key         string
	left, right *keyNode
	height      int
}

func height(n *keyNode) int {
	if n == nil {
		return 0
	}
	return n.height
}
func updateHeight(n *keyNode) {
	n.height = 1 + max(height(n.left), height(n.right))
}
func rotateRight(n *keyNode) *keyNode {
	x := n.left
	n.left, x.right = x.right, n
	updateHeight(n)
	updateHeight(x)
	return x
}
func rotateLeft(n *keyNode) *keyNode {
	x := n.right
	n.right, x.left = x.left, n
	updateHeight(n)
	updateHeight(x)
	return x
}
func insertKey(n *keyNode, key string) *keyNode {
	if n == nil {
		return &keyNode{key: key, height: 1}
	}
	if key < n.key {
		n.left = insertKey(n.left, key)
	} else if key > n.key {
		n.right = insertKey(n.right, key)
	} else {
		return n
	}
	updateHeight(n)
	if height(n.left)-height(n.right) > 1 {
		if key > n.left.key {
			n.left = rotateLeft(n.left)
		}
		return rotateRight(n)
	}
	if height(n.right)-height(n.left) > 1 {
		if key < n.right.key {
			n.right = rotateRight(n.right)
		}
		return rotateLeft(n)
	}
	return n
}

// RangeSnapshot copies only entries in the requested range while holding the
// read lock. Returned values do not alias the MemTable.
func (m *Memtable) RangeSnapshot(bounds keyrange.Bounds) []Item {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []Item
	if bounds.Empty() {
		return out
	}
	var visit func(*keyNode)
	visit = func(n *keyNode) {
		if n == nil {
			return
		}
		if bounds.HasStart && n.key < bounds.Start {
			visit(n.right)
			return
		}
		if bounds.HasEnd && n.key >= bounds.End {
			visit(n.left)
			return
		}
		visit(n.left)
		e := m.entries[n.key]
		out = append(out, Item{Key: n.key, Value: append([]byte(nil), e.Value...), Deleted: e.Deleted})
		visit(n.right)
	}
	visit(m.keys)
	return out
}
