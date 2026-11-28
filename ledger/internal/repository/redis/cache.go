package redis

import (
	"context"
	"errors"
	"time"

	"github.com/Glide28/go_hw_09/ledger/internal/domain"
	redisclient "github.com/redis/go-redis/v9"
)

type Cache struct{ client *redisclient.Client }

func New(address, password string, database int) *Cache {
	return &Cache{client: redisclient.NewClient(&redisclient.Options{
		Addr: address, Password: password, DB: database, MaxRetries: -1,
		DialTimeout: 400 * time.Millisecond, ReadTimeout: 400 * time.Millisecond,
		WriteTimeout: 400 * time.Millisecond, ContextTimeoutEnabled: true,
	})}
}

func (c *Cache) Ping(ctx context.Context) error {
	return c.client.Ping(ctx).Err()
}

func (c *Cache) Get(ctx context.Context, key string) ([]byte, error) {
	data, err := c.client.Get(ctx, key).Bytes()
	if errors.Is(err, redisclient.Nil) {
		return nil, domain.ErrCacheMiss
	}
	return data, err
}

func (c *Cache) Set(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	return c.client.Set(ctx, key, value, ttl).Err()
}

func (c *Cache) Close() error { return c.client.Close() }
