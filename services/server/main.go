package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/redis/go-redis/v9"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/pkg/logger"
	"github.com/asifr/go-scalping/services/server/server"
)

const serviceName = "chart_server"

func main() {
	// Parse command-line arguments
	configPath := flag.String("config", "./configs/shared.yaml", "Path to config file")
	envPath := flag.String("env", "", "Path to .env file")
	exchangeName := flag.String("exchange", "coindcx", "Exchange to use (default: coindcx)")
	flag.Parse()

	// Initialize configuration
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Load credentials for the specified exchange
	creds, err := config.LoadMultiExchangeCredentials(*envPath, []string{*exchangeName})
	if err != nil {
		log.Fatalf("Failed to load API credentials: %v", err)
	}

	// Initialize logger
	appLogger := logger.New(logger.Config{
		Name:        serviceName,
		Level:       cfg.Logging.Level,
		LogFile:     cfg.Logging.File,
		Console:     true,
		MaxBytes:    cfg.Logging.MaxBytes,
		BackupCount: cfg.Logging.BackupCount,
	})

	// Create exchange registry and get the specified exchange
	registry, err := exchange.CreateExchangeRegistry(cfg, creds, appLogger)
	if err != nil {
		appLogger.Fatal().Err(err).Msg("Failed to create exchange registry")
	}

	ex, ok := registry.Get(*exchangeName)
	if !ok {
		appLogger.Fatal().Str("exchange", *exchangeName).Msg("Exchange not found in registry")
	}

	// Initialize Redis client
	redisClient := redis.NewClient(&redis.Options{
		Addr: fmt.Sprintf("%s:%d", cfg.Redis.Host, cfg.Redis.Port),
		Password: func() string {
			if cfg.Redis.Password != nil {
				return *cfg.Redis.Password
			}
			return ""
		}(),
		DB: cfg.Redis.DB,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		appLogger.Fatal().Err(err).Msg("Failed to connect to Redis")
	}
	appLogger.Info().
		Str("host", cfg.Redis.Host).
		Int("port", cfg.Redis.Port).
		Int("db", cfg.Redis.DB).
		Str("service", serviceName).
		Msg("Redis connected")

	// Initialize MongoDB
	mongoURI := fmt.Sprintf("mongodb://%s:%d", cfg.MongoDB.Host, cfg.MongoDB.Port)
	if cfg.MongoDB.Username != nil && *cfg.MongoDB.Username != "" &&
		cfg.MongoDB.Password != nil && *cfg.MongoDB.Password != "" {
		mongoURI = fmt.Sprintf("mongodb://%s:%s@%s:%d",
			*cfg.MongoDB.Username, *cfg.MongoDB.Password, cfg.MongoDB.Host, cfg.MongoDB.Port)
	}

	clientOptions := options.Client().ApplyURI(mongoURI)
	mongoClient, err := mongo.Connect(ctx, clientOptions)
	if err != nil {
		appLogger.Fatal().Err(err).Msg("Failed to connect to MongoDB")
	}

	if err := mongoClient.Ping(ctx, nil); err != nil {
		appLogger.Fatal().Err(err).Msg("Failed to ping MongoDB")
	}

	mongoDB := mongoClient.Database(cfg.MongoDB.Database)
	appLogger.Info().
		Str("host", cfg.MongoDB.Host).
		Int("port", cfg.MongoDB.Port).
		Str("database", cfg.MongoDB.Database).
		Str("service", serviceName).
		Msg("Connected to MongoDB")

	// Create indexes (if needed)
	if err := createIndexes(ctx, mongoDB, *appLogger); err != nil {
		appLogger.Warn().Err(err).Msg("Failed to create some indexes")
	} else {
		appLogger.Info().Str("service", serviceName).Msg("MongoDB indexes created")
	}

	// Build Redis key prefix with exchange name
	redisKeyPrefix := cfg.Redis.KeyPrefix
	if *exchangeName != "" {
		redisKeyPrefix = fmt.Sprintf("%s:%s", cfg.Redis.KeyPrefix, *exchangeName)
	}

	// Determine project root path for serving documentation
	// Default to current working directory, but can be overridden
	rootPath, err := os.Getwd()
	if err != nil {
		rootPath = "."
	}

	// Initialize chart server with the exchange API
	serverConfig := server.Config{
		Port:           ":4000",
		RedisClient:    redisClient,
		MongoDB:        mongoDB,
		CoinDCXAPI:     ex.API,
		Logger:         appLogger.Logger, // Use the underlying zerolog.Logger
		RedisKeyPrefix: redisKeyPrefix,
		RootPath:       rootPath,
	}

	appLogger.Info().
		Str("exchange", *exchangeName).
		Str("redis_prefix", redisKeyPrefix).
		Msg("Chart server configured for exchange")

	chartServer := server.New(serverConfig)

	// Setup graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, syscall.SIGINT, syscall.SIGTERM)

	// Start server in a goroutine
	go func() {
		if err := chartServer.Start(":4000"); err != nil {
			appLogger.Fatal().Err(err).Msg("Failed to start server")
		}
	}()

	appLogger.Info().Str("port", ":4000").Str("service", serviceName).Msg("Starting Chart Server")

	// Wait for shutdown signal
	<-sigChan
	appLogger.Info().Msg("Received shutdown signal")

	// Create a context with timeout for graceful shutdown
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer shutdownCancel()

	// Shutdown server
	if err := chartServer.Shutdown(shutdownCtx); err != nil {
		appLogger.Error().Err(err).Msg("Error during server shutdown")
	}

	appLogger.Info().Msg("Chart Server shutdown complete")
}

func createIndexes(ctx context.Context, db *mongo.Database, log logger.Logger) error {
	// Create indexes for trades collection
	tradesCollection := db.Collection("trades")
	log.Info().Msg("Creating trades indexes")

	// Index on symbol and timestamp for efficient queries
	_, err := tradesCollection.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{
			Keys: bson.D{{Key: "symbol", Value: 1}, {Key: "timestamp", Value: -1}},
		},
		{
			Keys: bson.D{{Key: "trade_id", Value: 1}},
		},
	})
	if err != nil {
		return fmt.Errorf("failed to create trades indexes: %w", err)
	}

	return nil
}
