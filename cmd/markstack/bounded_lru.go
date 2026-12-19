package main

type boundedLRUNode[K comparable, V any] struct {
	key   K
	value V
	prev  *boundedLRUNode[K, V]
	next  *boundedLRUNode[K, V]
}

// boundedLRU is a fixed-capacity least-recently-used cache with O(1) lookup,
// insertion, and single-entry eviction (no full-table clear cliffs).
type boundedLRU[K comparable, V any] struct {
	limit int
	items map[K]*boundedLRUNode[K, V]
	head  *boundedLRUNode[K, V] // most recently used
	tail  *boundedLRUNode[K, V] // least recently used
}

func newBoundedLRU[K comparable, V any](limit int) *boundedLRU[K, V] {
	if limit < 1 {
		limit = 1
	}
	return &boundedLRU[K, V]{
		limit: limit,
		items: make(map[K]*boundedLRUNode[K, V]),
	}
}

func (c *boundedLRU[K, V]) Len() int {
	if c == nil {
		return 0
	}
	return len(c.items)
}

func (c *boundedLRU[K, V]) Get(key K) (V, bool) {
	var zero V
	if c == nil {
		return zero, false
	}
	node, ok := c.items[key]
	if !ok {
		return zero, false
	}
	c.moveToFront(node)
	return node.value, true
}

func (c *boundedLRU[K, V]) Put(key K, value V) (evicted bool) {
	if c == nil {
		return false
	}
	if node, ok := c.items[key]; ok {
		node.value = value
		c.moveToFront(node)
		return false
	}
	for len(c.items) >= c.limit && c.tail != nil {
		c.removeNode(c.tail)
		evicted = true
	}
	node := &boundedLRUNode[K, V]{key: key, value: value}
	c.items[key] = node
	c.pushFront(node)
	return evicted
}

func (c *boundedLRU[K, V]) Delete(key K) bool {
	if c == nil {
		return false
	}
	node, ok := c.items[key]
	if !ok {
		return false
	}
	c.removeNode(node)
	return true
}

func (c *boundedLRU[K, V]) DeleteFunc(pred func(K, V) bool) int {
	if c == nil || len(c.items) == 0 {
		return 0
	}
	removed := 0
	for node := c.head; node != nil; {
		next := node.next
		if pred(node.key, node.value) {
			c.removeNode(node)
			removed++
		}
		node = next
	}
	return removed
}

func (c *boundedLRU[K, V]) pushFront(node *boundedLRUNode[K, V]) {
	node.prev = nil
	node.next = c.head
	if c.head != nil {
		c.head.prev = node
	} else {
		c.tail = node
	}
	c.head = node
}

func (c *boundedLRU[K, V]) moveToFront(node *boundedLRUNode[K, V]) {
	if c.head == node {
		return
	}
	if node.prev != nil {
		node.prev.next = node.next
	}
	if node.next != nil {
		node.next.prev = node.prev
	} else {
		c.tail = node.prev
	}
	c.pushFront(node)
}

func (c *boundedLRU[K, V]) removeNode(node *boundedLRUNode[K, V]) {
	delete(c.items, node.key)
	if node.prev != nil {
		node.prev.next = node.next
	} else {
		c.head = node.next
	}
	if node.next != nil {
		node.next.prev = node.prev
	} else {
		c.tail = node.prev
	}
	var zeroK K
	var zeroV V
	node.key = zeroK
	node.value = zeroV
	node.prev = nil
	node.next = nil
}
