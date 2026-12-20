package authorization

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
)

const authorizationCacheTTL = 10 * time.Minute

type ScopeCache interface {
	Get(context.Context, string) (ScopeFilter, bool, error)
	Set(context.Context, string, ScopeFilter, time.Duration) error
}

type RedisScopeCache struct{ client *redis.Client }

func NewRedisScopeCache(client *redis.Client) ScopeCache { return &RedisScopeCache{client: client} }

func (c *RedisScopeCache) Get(ctx context.Context, key string) (ScopeFilter, bool, error) {
	raw, err := c.client.Get(ctx, key).Bytes()
	if err == redis.Nil {
		return ScopeFilter{}, false, nil
	}
	if err != nil {
		return ScopeFilter{}, false, err
	}
	var filter ScopeFilter
	if err := json.Unmarshal(raw, &filter); err != nil {
		return ScopeFilter{}, false, fmt.Errorf("decode authorization cache: %w", err)
	}
	return filter, true, nil
}

func (c *RedisScopeCache) Set(ctx context.Context, key string, filter ScopeFilter, ttl time.Duration) error {
	raw, err := json.Marshal(filter)
	if err != nil {
		return fmt.Errorf("encode authorization cache: %w", err)
	}
	return c.client.Set(ctx, key, raw, ttl).Err()
}

type PostgresScopeCache struct {
	pool      *pgxpool.Pool
	writes    atomic.Uint32
	lastPurge atomic.Int64
}

func NewPostgresScopeCache(pool *pgxpool.Pool) *PostgresScopeCache {
	return &PostgresScopeCache{pool: pool}
}

func (c *PostgresScopeCache) Get(ctx context.Context, key string) (ScopeFilter, bool, error) {
	var raw []byte
	err := c.pool.QueryRow(ctx, `SELECT value FROM cache_entries WHERE cache_key=$1 AND expires_at > now()`, key).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return ScopeFilter{}, false, nil
	}
	if err != nil {
		return ScopeFilter{}, false, err
	}
	var filter ScopeFilter
	if err := json.Unmarshal(raw, &filter); err != nil {
		return ScopeFilter{}, false, fmt.Errorf("decode authorization cache: %w", err)
	}
	return filter, true, nil
}

func (c *PostgresScopeCache) GetCurrent(ctx context.Context, userID string, permission Permission) (int64, ScopeFilter, bool, error) {
	var revision int64
	var raw pgtype.Text
	err := c.pool.QueryRow(ctx, `
		SELECT revision.revision, cache.value::text
		  FROM authorization_revision revision
		  LEFT JOIN cache_entries cache
		    ON cache.cache_key = 'opsseek:authorization:' || revision.revision::text || ':' || $1 || ':' || $2
		   AND cache.expires_at > now()
		 WHERE revision.id = true`, userID, string(permission)).Scan(&revision, &raw)
	if err != nil {
		return 0, ScopeFilter{}, false, err
	}
	if !raw.Valid {
		return revision, ScopeFilter{}, false, nil
	}
	var filter ScopeFilter
	if err := json.Unmarshal([]byte(raw.String), &filter); err != nil {
		return revision, ScopeFilter{}, false, fmt.Errorf("decode authorization cache: %w", err)
	}
	return revision, filter, true, nil
}

func (c *PostgresScopeCache) Set(ctx context.Context, key string, filter ScopeFilter, ttl time.Duration) error {
	if ttl <= 0 {
		return fmt.Errorf("authorization cache TTL must be positive")
	}
	raw, err := json.Marshal(filter)
	if err != nil {
		return fmt.Errorf("encode authorization cache: %w", err)
	}
	if _, err := c.pool.Exec(ctx, `INSERT INTO cache_entries(cache_key,value,expires_at) VALUES($1,$2::jsonb,now()+($3 * interval '1 second')) ON CONFLICT(cache_key) DO UPDATE SET value=EXCLUDED.value,expires_at=EXCLUDED.expires_at,updated_at=now()`, key, raw, ttl.Seconds()); err != nil {
		return err
	}
	if c.writes.Add(1)%256 == 0 && time.Now().UnixNano()-c.lastPurge.Load() > int64(time.Minute) {
		if c.lastPurge.CompareAndSwap(c.lastPurge.Load(), time.Now().UnixNano()) {
			_, _ = c.pool.Exec(ctx, `DELETE FROM cache_entries WHERE expires_at <= now()`)
		}
	}
	return nil
}

type MemoryScopeCache struct {
	mu        sync.Mutex
	items     map[string]*list.Element
	order     list.List
	capacity  int
	nextSweep time.Time
}
type memoryCacheItem struct {
	key       string
	filter    ScopeFilter
	expiresAt time.Time
}

func NewMemoryScopeCache() *MemoryScopeCache {
	return &MemoryScopeCache{items: make(map[string]*list.Element), capacity: 4096}
}
func (c *MemoryScopeCache) Get(_ context.Context, key string) (ScopeFilter, bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element, ok := c.items[key]
	if !ok {
		return ScopeFilter{}, false, nil
	}
	item := element.Value.(memoryCacheItem)
	if !time.Now().Before(item.expiresAt) {
		c.remove(element)
		return ScopeFilter{}, false, nil
	}
	c.order.MoveToFront(element)
	return cloneScopeFilter(item.filter), true, nil
}
func (c *MemoryScopeCache) Set(_ context.Context, key string, filter ScopeFilter, ttl time.Duration) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	// Revision changes leave keys that will never be read again. Sweep on
	// writes, without a background goroutine or an unbounded map.
	if !now.Before(c.nextSweep) {
		for _, element := range c.items {
			if !now.Before(element.Value.(memoryCacheItem).expiresAt) {
				c.remove(element)
			}
		}
		c.nextSweep = now.Add(time.Minute)
	}
	item := memoryCacheItem{key: key, filter: cloneScopeFilter(filter), expiresAt: now.Add(ttl)}
	if element, ok := c.items[key]; ok {
		element.Value = item
		c.order.MoveToFront(element)
	} else {
		c.items[key] = c.order.PushFront(item)
	}
	for len(c.items) > c.capacity {
		c.remove(c.order.Back())
	}
	return nil
}

func (c *MemoryScopeCache) remove(element *list.Element) {
	delete(c.items, element.Value.(memoryCacheItem).key)
	c.order.Remove(element)
}

func cloneScopeFilter(filter ScopeFilter) ScopeFilter {
	filter.ResourceIDs = append([]string(nil), filter.ResourceIDs...)
	filter.ScopeIDs = append([]string(nil), filter.ScopeIDs...)
	return filter
}
