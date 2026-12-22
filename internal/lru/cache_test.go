package lru

import "testing"

func TestLeastRecentlyUsedSurvivesReplacementAndFiltering(t *testing.T) {
	var empty *Cache[int, string]
	if empty.Put(0, "x") || empty.Delete(0) || empty.Len() != 0 || empty.DeleteFunc(nil) != 0 {
		t.Fatal("nil receiver")
	}
	if _, ok := empty.Get(1); ok {
		t.Fatal("nil hit")
	}
	one := New[int, string](0)
	if one.Put(1, "a") || !one.Put(2, "b") || one.Len() != 1 {
		t.Fatal("minimum capacity")
	}
	c := New[int, string](3)
	for _, key := range []int{1, 2, 3} {
		if c.Put(key, "a") {
			t.Fatal("early eviction")
		}
	}
	if c.Put(1, "hot") || !c.Put(4, "x") {
		t.Fatal("incorrect replacement")
	}
	if _, ok := c.Get(2); ok {
		t.Fatal("oldest entry survived")
	}
	if n := c.DeleteFunc(func(k int, v string) bool { return v != "hot" }); n != 2 || c.Len() != 1 {
		t.Fatal(n, c.Len())
	}
	if v, ok := c.Get(1); !ok || v != "hot" {
		t.Fatal(v)
	}
	if !c.Delete(1) || c.Delete(1) || c.Len() != 0 {
		t.Fatal("deletion")
	}
}

func TestCacheRetainsHotEntryAcrossMultipleCapacityCycles(t *testing.T) {
	c := New[int, int](4)
	for i := 0; i < 10000; i++ {
		if i > 0 {
			if v, ok := c.Get(0); !ok || v != 0 {
				t.Fatal("hot entry lost", i)
			}
		}
		if evicted := c.Put(i, i*i); evicted != (i >= 4) {
			t.Fatal(i)
		}
		if c.Len() != min(4, i+1) {
			t.Fatal(c.Len())
		}
	}
}

func BenchmarkSteadyEviction(b *testing.B) {
	c := New[int, int](64)
	for i := 0; i < 64; i++ {
		c.Put(i, i)
	}
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		c.Put(i+64, i)
	}
}
