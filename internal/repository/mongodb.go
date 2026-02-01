package repository

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/asifr/go-scalping/pkg/logger"
)

type MongoDBConfig struct {
	Enabled  bool
	Host     string
	Port     int
	Database string
	Username *string
	Password *string
}

type MongoDBStorage struct {
	cfg MongoDBConfig
	log *logger.Logger

	client *mongo.Client
	db     *mongo.Database
}

func NewMongoDBStorage(cfg MongoDBConfig, log *logger.Logger) *MongoDBStorage {
	return &MongoDBStorage{cfg: cfg, log: log}
}

func (m *MongoDBStorage) Connect(ctx context.Context) error {
	if !m.cfg.Enabled {
		return nil
	}

	uri := ""
	if m.cfg.Username != nil && m.cfg.Password != nil {
		uri = fmt.Sprintf("mongodb://%s:%s@%s:%d/%s", *m.cfg.Username, *m.cfg.Password, m.cfg.Host, m.cfg.Port, m.cfg.Database)
	} else {
		uri = fmt.Sprintf("mongodb://%s:%d/%s", m.cfg.Host, m.cfg.Port, m.cfg.Database)
	}

	opts := options.Client().ApplyURI(uri).
		SetServerSelectionTimeout(5 * time.Second).
		SetConnectTimeout(5 * time.Second).
		SetSocketTimeout(5 * time.Second)

	client, err := mongo.Connect(ctx, opts)
	if err != nil {
		return err
	}
	if err := client.Database("admin").RunCommand(ctx, bson.D{{Key: "ping", Value: 1}}).Err(); err != nil {
		_ = client.Disconnect(ctx)
		return err
	}

	m.client = client
	m.db = client.Database(m.cfg.Database)
	m.log.Info().
		Str("host", m.cfg.Host).
		Int("port", m.cfg.Port).
		Str("database", m.cfg.Database).
		Msg("✅ Connected to MongoDB")

	return m.createIndexes(ctx)
}

func (m *MongoDBStorage) createIndexes(ctx context.Context) error {
	if m.db == nil {
		return nil
	}

	orders := m.db.Collection("orders")
	_, _ = orders.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "symbol", Value: 1}, {Key: "timestamp", Value: -1}}},
		{Keys: bson.D{{Key: "order_id", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "timestamp", Value: -1}}},
	})

	positions := m.db.Collection("positions")
	_, _ = positions.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "symbol", Value: 1}, {Key: "status", Value: 1}, {Key: "timestamp", Value: -1}},
	})

	analysis := m.db.Collection("market_analysis")
	_, _ = analysis.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "symbol", Value: 1}, {Key: "timestamp", Value: -1}}},
		{Keys: bson.D{{Key: "direction", Value: 1}, {Key: "timestamp", Value: -1}}},
	})

	m.log.Info().Msg("✅ MongoDB indexes created")
	return nil
}

func (m *MongoDBStorage) Close(ctx context.Context) error {
	if m.client == nil {
		return nil
	}
	return m.client.Disconnect(ctx)
}

func (m *MongoDBStorage) SaveOrderExecution(ctx context.Context, orderData map[string]interface{}) error {
	if !m.cfg.Enabled || m.db == nil {
		return nil
	}

	orderData["saved_at"] = time.Now().UTC()
	orderData["version"] = "1.0"

	_, err := m.db.Collection("orders").InsertOne(ctx, orderData)
	return err
}

