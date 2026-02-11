package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

type RedisClient struct {
	client *redis.Client
	ctx    context.Context
}

// Create a new Redis client
func NewRedisClient(host string, port string, password string) (*RedisClient, error) {
	addr := fmt.Sprintf("%s:%s", host, port)

	rdb := redis.NewClient(&redis.Options{
		Addr:         addr,
		Password:     password,
		DB:           0,
		PoolSize:     50,
		MinIdleConns: 10,
		DialTimeout:  10 * time.Second,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,

		// Retry
		MaxRetries:      3,
		MinRetryBackoff: 8 * time.Millisecond,
		MaxRetryBackoff: 512 * time.Millisecond,
	})

	ctx := context.Background()

	// Test connection
	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("failed to connect to Redis: %w", err)
	}

	return &RedisClient{
		client: rdb,
		ctx:    ctx,
	}, nil
}

// Close connection
func (c *RedisClient) Close() error {
	return c.client.Close()
}

// Get retrieves a value by key
func (c *RedisClient) Get(key string) (string, error) {
	return c.client.Get(c.ctx, key).Result()
}

// Set stores a value by key
func (c *RedisClient) Set(key string, value interface{}, expiration time.Duration) error {
	return c.client.Set(c.ctx, key, value, expiration).Err()
}

func (c *RedisClient) SAdd(key string, members ...interface{}) error {
	return c.client.SAdd(c.ctx, key, members...).Err()
}

func (c *RedisClient) SMembers(key string) ([]string, error) {
	return c.client.SMembers(c.ctx, key).Result()
}

func (c *RedisClient) SCard(key string) (int64, error) {
	return c.client.SCard(c.ctx, key).Result()
}

func (c *RedisClient) Exists(key string) (bool, error) {
	result, err := c.client.Exists(c.ctx, key).Result()
	return result > 0, err
}

func (c *RedisClient) Pipeline() redis.Pipeliner {
	return c.client.Pipeline()
}

func (c *RedisClient) ExecPipeline(pipe redis.Pipeliner) error {
	_, err := pipe.Exec(c.ctx)
	return err
}

func (c *RedisClient) GetContext() context.Context {
	return c.ctx
}
