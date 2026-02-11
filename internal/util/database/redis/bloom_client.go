package redis

import (
	"context"
	"fmt"

	redisbloom "github.com/RedisBloom/redisbloom-go"
	"github.com/redis/go-redis/v9"
)

type BloomClient struct {
	client *redisbloom.Client
	ctx    context.Context
}

// NewBloomClient: create Redis Bloom client
func NewBloomClient(host string, port string, password string) (*BloomClient, error) {
	addr := fmt.Sprintf("%s:%s", host, port)

	// Test Redis connectivity using go-redis
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: password,
	})

	ctx := context.Background()

	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("cannot connect to redis: %w", err)
	}

	// Create RedisBloom client
	var bloom *redisbloom.Client
	if password != "" {
		bloom = redisbloom.NewClient(addr, "bloom", &password)
	} else {
		bloom = redisbloom.NewClient(addr, "bloom", nil)
	}

	return &BloomClient{
		client: bloom,
		ctx:    ctx,
	}, nil
}

// Create a new Bloom filter in Redis using RESERVE
func (c *BloomClient) Reserve(key string, errorRate float64, capacity uint64) error {
	// BF.RESERVE {key} {error_rate} {capacity}
	err := c.client.Reserve(key, errorRate, capacity)
	if err != nil {
		// Ignore "item exists" error
		if err.Error() == "ERR item exists" {
			return nil
		}
		return fmt.Errorf("failed to reserve bloom filter: %w", err)
	}
	return nil
}

// Add item to Bloom filter
func (c *BloomClient) Add(key string, item string) (bool, error) {
	// BF.ADD {key} {item}
	// Returns true if item was newly added, false if already exists
	exists, err := c.client.Add(key, item)
	return exists == true, err
}

// Add multiple items using AddMulti
func (c *BloomClient) AddMulti(key string, items []string) ([]int64, error) {
	// BF.MADD {key} {item1} {item2} ...
	return c.client.BfAddMulti(key, items)
}

// Check if an item exists in the Bloom filter
func (c *BloomClient) Exists(key string, item string) (bool, error) {
	// BF.EXISTS {key} {item}
	exists, err := c.client.Exists(key, item)
	return exists == true, err
}

// Check multiple items using ExistsMulti
func (c *BloomClient) ExistsMulti(key string, items []string) ([]int64, error) {
	// BF.MEXISTS {key} {item1} {item2} ...
	return c.client.BfExistsMulti(key, items)
}

// Get Bloom filter information
func (c *BloomClient) Info(key string) (map[string]int64, error) {
	// BF.INFO {key}
	return c.client.Info(key)
}

// Close connection
func (c *BloomClient) Close() error {
	// RedisBloom client doesn't have Close method
	// It uses the underlying connection which closes automatically
	return nil
}
