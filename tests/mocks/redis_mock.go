package mocks

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// EnhancedMockRedis provides a more realistic Redis mock with TTL support and JSON helpers.
type EnhancedMockRedis struct {
	mu        sync.RWMutex
	data      map[string]redisEntry
	keyPrefix string
}

type redisEntry struct {
	value     string
	expiresAt time.Time
}

func NewEnhancedMockRedis(keyPrefix string) *EnhancedMockRedis {
	return &EnhancedMockRedis{
		data:      make(map[string]redisEntry),
		keyPrefix: keyPrefix,
	}
}

func (m *EnhancedMockRedis) Get(ctx context.Context, key string) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, exists := m.data[key]
	if !exists {
		return "", nil
	}

	if !entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt) {
		return "", nil
	}

	return entry.value, nil
}

func (m *EnhancedMockRedis) Set(ctx context.Context, key string, value string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	entry := redisEntry{value: value}
	if ttl > 0 {
		entry.expiresAt = time.Now().Add(ttl)
	}
	m.data[key] = entry
	return nil
}

func (m *EnhancedMockRedis) Delete(ctx context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *EnhancedMockRedis) Exists(ctx context.Context, key string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	entry, exists := m.data[key]
	if !exists {
		return false, nil
	}

	if !entry.expiresAt.IsZero() && time.Now().After(entry.expiresAt) {
		return false, nil
	}

	return true, nil
}

func (m *EnhancedMockRedis) Keys(ctx context.Context, pattern string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var keys []string
	now := time.Now()
	for k, entry := range m.data {
		if !entry.expiresAt.IsZero() && now.After(entry.expiresAt) {
			continue
		}
		keys = append(keys, k)
	}
	return keys, nil
}

func (m *EnhancedMockRedis) BuildKey(parts ...string) string {
	key := m.keyPrefix
	for _, part := range parts {
		key = key + ":" + part
	}
	return key
}

func (m *EnhancedMockRedis) GetKeyPrefix() string {
	return m.keyPrefix
}

func (m *EnhancedMockRedis) Close() error {
	return nil
}

func (m *EnhancedMockRedis) Ping(ctx context.Context) error {
	return nil
}

func (m *EnhancedMockRedis) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data = make(map[string]redisEntry)
}

// SetDirection stores direction data in the mock Redis.
func (m *EnhancedMockRedis) SetDirection(ctx context.Context, symbol string, data *models.DirectionCacheData, ttl time.Duration) error {
	key := m.BuildKey(models.RedisNSDirection, symbol)
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return m.Set(ctx, key, string(jsonData), ttl)
}

// GetDirection retrieves direction data from the mock Redis.
func (m *EnhancedMockRedis) GetDirection(ctx context.Context, symbol string) (*models.DirectionCacheData, error) {
	key := m.BuildKey(models.RedisNSDirection, symbol)
	value, err := m.Get(ctx, key)
	if err != nil || value == "" {
		return nil, err
	}

	var data models.DirectionCacheData
	if err := json.Unmarshal([]byte(value), &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// SetLiquidation stores liquidation data in the mock Redis.
func (m *EnhancedMockRedis) SetLiquidation(ctx context.Context, symbol string, data *models.LiquidationCacheData, ttl time.Duration) error {
	key := m.BuildKey(models.RedisNSLiquidation, symbol)
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return m.Set(ctx, key, string(jsonData), ttl)
}

// SetWatchlist stores watchlist data in the mock Redis.
func (m *EnhancedMockRedis) SetWatchlist(ctx context.Context, symbol string, data *models.WatchlistCacheData, ttl time.Duration) error {
	key := m.BuildKey(models.RedisNSWatchlist, symbol)
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return m.Set(ctx, key, string(jsonData), ttl)
}

// GetWatchlist retrieves watchlist data from the mock Redis.
func (m *EnhancedMockRedis) GetWatchlist(ctx context.Context, symbol string) (*models.WatchlistCacheData, error) {
	key := m.BuildKey(models.RedisNSWatchlist, symbol)
	value, err := m.Get(ctx, key)
	if err != nil || value == "" {
		return nil, err
	}

	var data models.WatchlistCacheData
	if err := json.Unmarshal([]byte(value), &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// SetTrade stores trade data in the mock Redis.
func (m *EnhancedMockRedis) SetTrade(ctx context.Context, pair string, data *models.Trade, ttl time.Duration) error {
	key := m.BuildKey(models.RedisNSTrade, pair)
	jsonData, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return m.Set(ctx, key, string(jsonData), ttl)
}

// GetTrade retrieves trade data from the mock Redis.
func (m *EnhancedMockRedis) GetTrade(ctx context.Context, pair string) (*models.Trade, error) {
	key := m.BuildKey(models.RedisNSTrade, pair)
	value, err := m.Get(ctx, key)
	if err != nil || value == "" {
		return nil, err
	}

	var data models.Trade
	if err := json.Unmarshal([]byte(value), &data); err != nil {
		return nil, err
	}
	return &data, nil
}

// GetAllData returns all stored data for debugging.
func (m *EnhancedMockRedis) GetAllData() map[string]string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	result := make(map[string]string)
	now := time.Now()
	for k, entry := range m.data {
		if !entry.expiresAt.IsZero() && now.After(entry.expiresAt) {
			continue
		}
		result[k] = entry.value
	}
	return result
}
