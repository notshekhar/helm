package lru

import (
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func TestEvictsLeastRecentlyUsed(t *testing.T) {
	c := New[string, int](2, 0, time.Now)
	c.Put("a", 1)
	c.Put("b", 2)
	c.Get("a") // b is now the oldest
	c.Put("c", 3)
	if _, ok := c.Get("b"); ok {
		t.Error("b should have been evicted")
	}
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Error("a was used, so it stays")
	}
}

func TestIdleTTL(t *testing.T) {
	clk := &clock{t: time.Unix(0, 0)}
	c := New[string, int](10, time.Hour, clk.now)
	c.Put("a", 1)
	clk.t = clk.t.Add(59 * time.Minute)
	if _, ok := c.Get("a"); !ok {
		t.Fatal("used within the hour")
	}
	clk.t = clk.t.Add(61 * time.Minute) // an hour since that last use
	if _, ok := c.Get("a"); ok {
		t.Error("idle for over an hour must be gone")
	}
}
