package cache

import (
	"testing"
	"testing/synctest"
	"time"
)

func newLRU(t *testing.T, size int, ttl time.Duration) *LRU {
	t.Helper()
	c, err := NewLRU(size, ttl)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestEvictsLeastRecentlyUsed(t *testing.T) {
	c := newLRU(t, 2, time.Hour)
	c.Set("a", "A")
	c.Set("b", "B")
	c.Get("a")
	c.Set("c", "C")
	if _, ok := c.Get("b"); ok {
		t.Error("b was kept, want it evicted")
	}
	for code, want := range map[string]string{"a": "A", "c": "C"} {
		if got, ok := c.Get(code); !ok || got != want {
			t.Errorf("Get(%q) = %q, %v; want %q", code, got, ok, want)
		}
	}
}

func TestEntriesExpire(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := newLRU(t, 2, time.Hour)
		c.Set("a", "A")
		time.Sleep(time.Hour - 1)
		if _, ok := c.Get("a"); !ok {
			t.Error("entry expired early")
		}
		time.Sleep(1) // reading must not have extended the TTL
		if _, ok := c.Get("a"); ok {
			t.Error("entry outlived its TTL")
		}
		c.Set("a", "A")
		if _, ok := c.Get("a"); !ok {
			t.Error("entry was not renewed")
		}
	})
}

func TestNewLRURejectsBadSettings(t *testing.T) {
	if _, err := NewLRU(0, time.Hour); err == nil {
		t.Error("accepted size 0")
	}
	if _, err := NewLRU(1, 0); err == nil {
		t.Error("accepted TTL 0")
	}
}
