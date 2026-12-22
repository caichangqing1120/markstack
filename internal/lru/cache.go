// Package lru provides a fixed-capacity least-recently-used cache. Its owner
// controls synchronization, so frame-local caches need no mutex.
package lru

import "container/list"

type entry[K comparable, V any] struct {
	key   K
	value V
}

// Cache evicts one entry at a time. Do not copy a Cache after first use.
type Cache[K comparable, V any] struct {
	limit int
	items map[K]*list.Element
	order list.List
}

func New[K comparable, V any](limit int) *Cache[K, V] {
	return &Cache[K, V]{limit: max(1, limit), items: make(map[K]*list.Element)}
}

func (c *Cache[K, V]) Len() int {
	if c == nil {
		return 0
	}
	return len(c.items)
}

func (c *Cache[K, V]) Get(key K) (V, bool) {
	if c != nil {
		if e := c.items[key]; e != nil {
			c.order.MoveToFront(e)
			return e.Value.(*entry[K, V]).value, true
		}
	}
	var zero V
	return zero, false
}

// Put reports an eviction. Reuse the oldest entry and its list node on a miss
// once full, avoiding allocations for each newly visible image.
func (c *Cache[K, V]) Put(key K, value V) bool {
	if c == nil {
		return false
	}
	if c.items == nil {
		c.items = make(map[K]*list.Element)
		c.limit = max(1, c.limit)
	}
	if e := c.items[key]; e != nil {
		e.Value.(*entry[K, V]).value = value
		c.order.MoveToFront(e)
		return false
	}
	if len(c.items) < c.limit {
		c.items[key] = c.order.PushFront(&entry[K, V]{key, value})
		return false
	}
	e := c.order.Back()
	old := e.Value.(*entry[K, V])
	delete(c.items, old.key)
	old.key, old.value = key, value
	c.items[key] = e
	c.order.MoveToFront(e)
	return true
}

func (c *Cache[K, V]) Delete(key K) bool {
	if c == nil {
		return false
	}
	e := c.items[key]
	if e == nil {
		return false
	}
	delete(c.items, key)
	c.order.Remove(e)
	return true
}

func (c *Cache[K, V]) DeleteFunc(matches func(K, V) bool) int {
	if c == nil {
		return 0
	}
	removed := 0
	for e := c.order.Front(); e != nil; {
		next := e.Next()
		item := e.Value.(*entry[K, V])
		if matches(item.key, item.value) {
			c.Delete(item.key)
			removed++
		}
		e = next
	}
	return removed
}
