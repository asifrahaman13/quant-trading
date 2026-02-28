// Package repository provides generic data storage abstractions.
package repository

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/asifr/quant-trading/internal/logger"
)

// MongoDBConfig holds MongoDB connection configuration.
type MongoDBConfig struct {
	Enabled  bool
	URI      string // MongoDB connection URI (for Atlas/cloud)
	Host     string // Legacy: host for local MongoDB
	Port     int    // Legacy: port for local MongoDB
	Database string
	Username *string // Legacy: username for local MongoDB
	Password *string // Legacy: password for local MongoDB
}

// MongoDBRepository provides generic MongoDB operations.
type MongoDBRepository struct {
	cfg    MongoDBConfig
	log    *logger.Logger
	client *mongo.Client
	db     *mongo.Database
}

// NewMongoDBRepository creates a new MongoDB repository.
func NewMongoDBRepository(cfg MongoDBConfig, log *logger.Logger) *MongoDBRepository {
	return &MongoDBRepository{cfg: cfg, log: log}
}

// Connect establishes a connection to MongoDB.
func (m *MongoDBRepository) Connect(ctx context.Context) error {
	if !m.cfg.Enabled {
		return nil
	}

	// Use URI if provided (for cloud/Atlas), otherwise build from host/port
	uri := m.cfg.URI
	if uri == "" {
		if m.cfg.Username != nil && m.cfg.Password != nil {
			uri = fmt.Sprintf("mongodb://%s:%s@%s:%d/%s", *m.cfg.Username, *m.cfg.Password, m.cfg.Host, m.cfg.Port, m.cfg.Database)
		} else {
			uri = fmt.Sprintf("mongodb://%s:%d/%s", m.cfg.Host, m.cfg.Port, m.cfg.Database)
		}
	}

	opts := options.Client().ApplyURI(uri).
		SetServerSelectionTimeout(10 * time.Second).
		SetConnectTimeout(10 * time.Second).
		SetSocketTimeout(30 * time.Second)

	client, err := mongo.Connect(ctx, opts)
	if err != nil {
		return err
	}
	if err := client.Database("admin").RunCommand(ctx, bson.D{bson.E{Key: "ping", Value: 1}}).Err(); err != nil {
		_ = client.Disconnect(ctx)
		return err
	}

	m.client = client
	m.db = client.Database(m.cfg.Database)

	// Log connection info (mask URI for security)
	logMsg := m.log.Info().Str("database", m.cfg.Database)
	if m.cfg.URI != "" {
		logMsg.Str("connection", "cloud/atlas")
	} else {
		logMsg.Str("host", m.cfg.Host).Int("port", m.cfg.Port)
	}
	logMsg.Msg("✅ Connected to MongoDB")

	return nil
}

// Close disconnects from MongoDB.
func (m *MongoDBRepository) Close(ctx context.Context) error {
	if m.client == nil {
		return nil
	}
	return m.client.Disconnect(ctx)
}

// IsEnabled returns whether MongoDB is enabled.
func (m *MongoDBRepository) IsEnabled() bool {
	return m.cfg.Enabled && m.db != nil
}

// GetDB returns the MongoDB database instance.
func (m *MongoDBRepository) GetDB() *mongo.Database {
	return m.db
}

// GetCollection returns a collection by name.
func (m *MongoDBRepository) GetCollection(name string) *mongo.Collection {
	if m.db == nil {
		return nil
	}
	return m.db.Collection(name)
}

// InsertOne inserts a single document into a collection.
func (m *MongoDBRepository) InsertOne(ctx context.Context, collection string, document interface{}) (*mongo.InsertOneResult, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).InsertOne(ctx, document)
}

// InsertMany inserts multiple documents into a collection.
func (m *MongoDBRepository) InsertMany(ctx context.Context, collection string, documents []interface{}) (*mongo.InsertManyResult, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).InsertMany(ctx, documents)
}

// FindOne finds a single document in a collection.
func (m *MongoDBRepository) FindOne(ctx context.Context, collection string, filter interface{}) *mongo.SingleResult {
	if !m.IsEnabled() {
		return nil
	}
	return m.db.Collection(collection).FindOne(ctx, filter)
}

// Find finds multiple documents in a collection.
func (m *MongoDBRepository) Find(ctx context.Context, collection string, filter interface{}, opts ...*options.FindOptions) (*mongo.Cursor, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).Find(ctx, filter, opts...)
}

// UpdateOne updates a single document in a collection.
func (m *MongoDBRepository) UpdateOne(ctx context.Context, collection string, filter interface{}, update interface{}) (*mongo.UpdateResult, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).UpdateOne(ctx, filter, update)
}

// UpdateMany updates multiple documents in a collection.
func (m *MongoDBRepository) UpdateMany(ctx context.Context, collection string, filter interface{}, update interface{}) (*mongo.UpdateResult, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).UpdateMany(ctx, filter, update)
}

// DeleteOne deletes a single document from a collection.
func (m *MongoDBRepository) DeleteOne(ctx context.Context, collection string, filter interface{}) (*mongo.DeleteResult, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).DeleteOne(ctx, filter)
}

// DeleteMany deletes multiple documents from a collection.
func (m *MongoDBRepository) DeleteMany(ctx context.Context, collection string, filter interface{}) (*mongo.DeleteResult, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).DeleteMany(ctx, filter)
}

// Count returns the number of documents matching a filter.
func (m *MongoDBRepository) Count(ctx context.Context, collection string, filter interface{}) (int64, error) {
	if !m.IsEnabled() {
		return 0, nil
	}
	return m.db.Collection(collection).CountDocuments(ctx, filter)
}

// CreateIndex creates an index on a collection.
func (m *MongoDBRepository) CreateIndex(ctx context.Context, collection string, model mongo.IndexModel) (string, error) {
	if !m.IsEnabled() {
		return "", nil
	}
	return m.db.Collection(collection).Indexes().CreateOne(ctx, model)
}

// CreateIndexes creates multiple indexes on a collection.
func (m *MongoDBRepository) CreateIndexes(ctx context.Context, collection string, models []mongo.IndexModel) ([]string, error) {
	if !m.IsEnabled() {
		return nil, nil
	}
	return m.db.Collection(collection).Indexes().CreateMany(ctx, models)
}

// MongoDBStorage is an alias for backward compatibility.
type MongoDBStorage = MongoDBRepository

// NewMongoDBStorage creates a new MongoDB storage (alias).
func NewMongoDBStorage(cfg MongoDBConfig, log *logger.Logger) *MongoDBStorage {
	return NewMongoDBRepository(cfg, log)
}
