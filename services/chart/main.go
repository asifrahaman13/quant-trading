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
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/pkg/logger"
	"github.com/asifr/go-scalping/services/chart/server"
)

const serviceName = "chart_server"

func main() {
	// Parse command-line arguments  
	envPath := flag.String("env", "", "Path to .env file")
	flag.Parse()

	// Initialize configuration - using shared.yaml like other services
	cfg, err := config.Load("./configs/shared.yaml")
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Load API credentials for CoinDCX
	creds, err := config.LoadAPICredentials(*envPath)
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

	// Initialize Redis client
	redisClient := redis.NewClient(&redis.Options{
		Addr:     fmt.Sprintf("%s:%d", cfg.Redis.Host, cfg.Redis.Port),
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
		Msg("✅ Redis connected")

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
		Msg("✅ Connected to MongoDB")

	// Create indexes (if needed)
	if err := createIndexes(ctx, mongoDB, *appLogger); err != nil {
		appLogger.Warn().Err(err).Msg("Failed to create some indexes")
	} else {
		appLogger.Info().Str("service", serviceName).Msg("✅ MongoDB indexes created")
	}

	// Initialize CoinDCX API  
	coinDCXAPI := exchange.NewCoinDCXAPI(creds.APIKey, creds.APISecret, cfg.Exchange.BaseURL, appLogger, true)

	// Initialize chart server
	serverConfig := server.Config{
		Port:        ":4000",
		RedisClient: redisClient,
		MongoDB:     mongoDB,
		CoinDCXAPI:  coinDCXAPI,
		Logger:      appLogger.Logger, // Use the underlying zerolog.Logger
	}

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

func createIndexes(ctx context.Context, db *mongo.Database, logger logger.Logger) error {
	// Create indexes for orders collection (this is where trades are stored)
	ordersCollection := db.Collection("orders")
	
	indexes := []mongo.IndexModel{
		{
			Keys: map[string]interface{}{"symbol": 1},
		},
		{
			Keys: map[string]interface{}{"timestamp": -1},
		},
		{
			Keys: map[string]interface{}{"position_status": 1},
		},
		{
			Keys: map[string]interface{}{"pattern_type": 1},
		},
		{
			Keys: map[string]interface{}{"direction": 1},
		},
	}

	_, err := ordersCollection.Indexes().CreateMany(ctx, indexes)
	if err != nil {
		return fmt.Errorf("failed to create orders indexes: %w", err)
	}

	// Create indexes for signals collection
	signalsCollection := db.Collection("signals")
	signalIndexes := []mongo.IndexModel{
		{
			Keys: map[string]interface{}{"timestamp": -1},
		},
		{
			Keys: map[string]interface{}{"symbol": 1},
		},
		{
			Keys: map[string]interface{}{"status": 1},
		},
	}

	_, err = signalsCollection.Indexes().CreateMany(ctx, signalIndexes)
	if err != nil {
		return fmt.Errorf("failed to create signals indexes: %w", err)
	}

	return nil
}