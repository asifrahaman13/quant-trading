// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// =============================================================================
// Generic Repository Interfaces
// =============================================================================

// KeyValueRepository defines generic key-value storage operations.
type KeyValueRepository interface {
	// Get retrieves a value by key.
	Get(ctx context.Context, key string) (string, error)

	// Set stores a value with optional TTL.
	Set(ctx context.Context, key string, value string, ttl time.Duration) error

	// Delete removes a key.
	Delete(ctx context.Context, key string) error

	// Exists checks if a key exists.
	Exists(ctx context.Context, key string) (bool, error)

	// Keys returns all keys matching a pattern.
	Keys(ctx context.Context, pattern string) ([]string, error)

	// BuildKey builds a key with the configured prefix.
	BuildKey(parts ...string) string

	// GetKeyPrefix returns the configured key prefix.
	GetKeyPrefix() string

	// Close closes the connection.
	Close() error

	// Ping tests the connection.
	Ping(ctx context.Context) error
}

// =============================================================================
// Service Interfaces
// =============================================================================

// NotificationService defines the interface for trade notifications.
type NotificationService interface {
	NotifyTradeExecution(ctx context.Context, trade models.TradeNotification) error
	IsEnabled() bool
}
