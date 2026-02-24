// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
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

// DocumentRepository defines generic document storage operations.
type DocumentRepository interface {
	// InsertOne inserts a single document.
	InsertOne(ctx context.Context, collection string, document interface{}) (*mongo.InsertOneResult, error)

	// InsertMany inserts multiple documents.
	InsertMany(ctx context.Context, collection string, documents []interface{}) (*mongo.InsertManyResult, error)

	// FindOne finds a single document.
	FindOne(ctx context.Context, collection string, filter interface{}) *mongo.SingleResult

	// Find finds multiple documents.
	Find(ctx context.Context, collection string, filter interface{}, opts ...*options.FindOptions) (*mongo.Cursor, error)

	// UpdateOne updates a single document.
	UpdateOne(ctx context.Context, collection string, filter interface{}, update interface{}) (*mongo.UpdateResult, error)

	// UpdateMany updates multiple documents.
	UpdateMany(ctx context.Context, collection string, filter interface{}, update interface{}) (*mongo.UpdateResult, error)

	// DeleteOne deletes a single document.
	DeleteOne(ctx context.Context, collection string, filter interface{}) (*mongo.DeleteResult, error)

	// DeleteMany deletes multiple documents.
	DeleteMany(ctx context.Context, collection string, filter interface{}) (*mongo.DeleteResult, error)

	// Count returns the number of documents matching a filter.
	Count(ctx context.Context, collection string, filter interface{}) (int64, error)

	// IsEnabled returns whether the repository is enabled.
	IsEnabled() bool

	// GetDB returns the underlying database.
	GetDB() *mongo.Database

	// GetCollection returns a collection by name.
	GetCollection(name string) *mongo.Collection

	// Close closes the connection.
	Close(ctx context.Context) error
}
