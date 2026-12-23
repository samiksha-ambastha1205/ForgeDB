package cache

import (
	"container/list"
	"sync"
)

type entry struct {
	key   string
	value []byte
}

// Cache is a thread-safe LRU cache. Values are copied on input and output.
type Cache struct {
	mu           sync.Mutex
	capacity     int
	items        map[string]*list.Element
	order        *list.List
	hits, misses uint64
}

func New(capacity int) *Cache {
	if capacity < 1 {
		capacity = 1
	}
	return &Cache{capacity: capacity, items: make(map[string]*list.Element), order: list.New()}
}
func (c *Cache) Get(key string) ([]byte, bool) {
	if c == nil {
		return nil, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	el, ok := c.items[key]
	if !ok {
		c.misses++
		return nil, false
	}
	c.hits++
	c.order.MoveToFront(el)
	return append([]byte(nil), el.Value.(*entry).value...), true
}

// Stats returns cumulative cache lookups since creation.
func (c *Cache) Stats() (hits, misses uint64) {
	if c == nil {
		return 0, 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.hits, c.misses
}
func (c *Cache) Add(key string, value []byte) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	v := append([]byte(nil), value...)
	if el, ok := c.items[key]; ok {
		el.Value.(*entry).value = v
		c.order.MoveToFront(el)
		return
	}
	el := c.order.PushFront(&entry{key: key, value: v})
	c.items[key] = el
	for c.order.Len() > c.capacity {
		old := c.order.Back()
		delete(c.items, old.Value.(*entry).key)
		c.order.Remove(old)
	}
}
func (c *Cache) Len() int {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}
