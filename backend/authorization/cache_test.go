package authorization

import (
	"context"
	"testing"
	"time"
)

func TestMemoryScopeCacheRoundTripCopiesFilter(t *testing.T) {
	cache := NewMemoryScopeCache()
	want := ScopeFilter{SubjectID: "user-1", Permission: Permission("resource:read"), ScopeIDs: []string{"scope-1"}}
	if err := cache.Set(context.Background(), "key", want, time.Minute); err != nil {
		t.Fatal(err)
	}
	want.ScopeIDs[0] = "caller-mutated"
	got, ok, err := cache.Get(context.Background(), "key")
	if err != nil {
		t.Fatal(err)
	}
	if !ok || got.SubjectID != "user-1" || got.Permission != Permission("resource:read") || len(got.ScopeIDs) != 1 || got.ScopeIDs[0] != "scope-1" {
		t.Fatalf("Get() = %#v, %v", got, ok)
	}
}

func TestMemoryScopeCacheExpires(t *testing.T) {
	cache := NewMemoryScopeCache()
	cache.mu.Lock()
	cache.items["key"] = cache.order.PushFront(memoryCacheItem{key: "key", expiresAt: time.Now().Add(-time.Second)})
	cache.mu.Unlock()
	if _, ok, err := cache.Get(context.Background(), "key"); err != nil || ok {
		t.Fatal("expired entry was returned")
	}
}

func TestMemoryScopeCacheBoundsEntriesWithLRU(t *testing.T) {
	cache := NewMemoryScopeCache()
	cache.capacity = 2
	if err := cache.Set(context.Background(), "one", ScopeFilter{}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := cache.Set(context.Background(), "two", ScopeFilter{}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := cache.Get(context.Background(), "one"); err != nil || !ok {
		t.Fatal("first entry unexpectedly missing")
	}
	if err := cache.Set(context.Background(), "three", ScopeFilter{}, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := cache.Get(context.Background(), "two"); err != nil || ok {
		t.Fatal("least recently used entry was not evicted")
	}
	if len(cache.items) != 2 {
		t.Fatalf("cache contains %d entries, want capacity 2", len(cache.items))
	}
}
