package main

import (
	"context"
	"log"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	// Load configuration
	cfg, err := config.Load("./configs/shared.yaml")
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Initialize logger
	loggerCfg := logger.Config{
		Name:    "data_inserter",
		Level:   "info",
		Console: true,
	}
	dataLogger := logger.New(loggerCfg)

	// Setup MongoDB
	mongoCfg := repository.MongoDBConfig{
		Enabled:  cfg.MongoDB.Enabled,
		Host:     cfg.MongoDB.Host,
		Port:     cfg.MongoDB.Port,
		Database: cfg.MongoDB.Database,
	}
	if cfg.MongoDB.Username != nil {
		mongoCfg.Username = cfg.MongoDB.Username
	}
	if cfg.MongoDB.Password != nil {
		mongoCfg.Password = cfg.MongoDB.Password
	}

	mongo := repository.NewMongoDBStorage(mongoCfg, dataLogger)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := mongo.Connect(ctx); err != nil {
		log.Fatalf("Failed to connect to MongoDB: %v", err)
	}

	dataLogger.Info().Msg("🔌 Connected to MongoDB, inserting sample signals...")

	// Sample signals data
	signals := []repository.Signal{
		{
			Symbol:          "BTCUSDT",
			Direction:       "long",
			Pattern:         "touch_and_go",
			EntryPrice:      98450.50,
			StopLoss:        96200.00,
			TakeProfit:      102100.75,
			ZoneType:        "support",
			ZoneLow:         96000.00,
			ZoneHigh:        97500.00,
			MarketStructure: "bullish",
			OrderStatus:     "placed",
			OrderID:         "BTC_001_20260205",
			Timestamp:       time.Now().Add(-2 * time.Hour),
		},
		{
			Symbol:          "ETHUSDT", 
			Direction:       "short",
			Pattern:         "swing_point",
			EntryPrice:      3420.25,
			StopLoss:        3510.80,
			TakeProfit:      3180.00,
			ZoneType:        "resistance",
			ZoneLow:         3450.00,
			ZoneHigh:        3520.00,
			MarketStructure: "bearish",
			OrderStatus:     "failed",
			OrderError:      "Insufficient funds",
			Timestamp:       time.Now().Add(-1 * time.Hour),
		},
		{
			Symbol:          "ADAUSDT",
			Direction:       "long",
			Pattern:         "breakout",
			EntryPrice:      1.2350,
			StopLoss:        1.1980,
			TakeProfit:      1.3200,
			ZoneType:        "support",
			ZoneLow:         1.2100,
			ZoneHigh:        1.2400,
			MarketStructure: "bullish",
			OrderStatus:     "placed",
			OrderID:         "ADA_002_20260205",
			Timestamp:       time.Now().Add(-45 * time.Minute),
		},
		{
			Symbol:          "SOLUSDT",
			Direction:       "short",
			Pattern:         "touch_and_go",
			EntryPrice:      185.75,
			StopLoss:        192.40,
			TakeProfit:      172.30,
			ZoneType:        "resistance",
			ZoneLow:         188.00,
			ZoneHigh:        195.50,
			MarketStructure: "bearish",
			OrderStatus:     "failed",
			OrderError:      "Order validation failed: price outside zone",
			Timestamp:       time.Now().Add(-30 * time.Minute),
		},
		{
			Symbol:          "DOTUSDT",
			Direction:       "long",
			Pattern:         "swing_point",
			EntryPrice:      8.450,
			StopLoss:        8.120,
			TakeProfit:      9.200,
			ZoneType:        "support",
			ZoneLow:         8.200,
			ZoneHigh:        8.500,
			MarketStructure: "bullish",
			OrderStatus:     "placed",
			OrderID:         "DOT_003_20260205",
			Timestamp:       time.Now().Add(-20 * time.Minute),
		},
		{
			Symbol:          "AVAXUSDT",
			Direction:       "short",
			Pattern:         "breakout",
			EntryPrice:      42.80,
			StopLoss:        45.20,
			TakeProfit:      38.50,
			ZoneType:        "resistance",
			ZoneLow:         43.50,
			ZoneHigh:        46.00,
			MarketStructure: "bearish",
			OrderStatus:     "failed",
			OrderError:      "Market volatility too high",
			Timestamp:       time.Now().Add(-15 * time.Minute),
		},
		{
			Symbol:          "LINKUSDT",
			Direction:       "long",
			Pattern:         "touch_and_go",
			EntryPrice:      23.15,
			StopLoss:        22.40,
			TakeProfit:      25.00,
			ZoneType:        "support",
			ZoneLow:         22.80,
			ZoneHigh:        23.20,
			MarketStructure: "bullish",
			OrderStatus:     "placed",
			OrderID:         "LINK_004_20260205",
			Timestamp:       time.Now().Add(-10 * time.Minute),
		},
		{
			Symbol:          "MATICUSDT",
			Direction:       "short",
			Pattern:         "swing_point",
			EntryPrice:      0.8950,
			StopLoss:        0.9320,
			TakeProfit:      0.8200,
			ZoneType:        "resistance",
			ZoneLow:         0.9100,
			ZoneHigh:        0.9400,
			MarketStructure: "bearish",
			OrderStatus:     "failed",
			OrderError:      "Insufficient account balance",
			Timestamp:       time.Now().Add(-5 * time.Minute),
		},
		{
			Symbol:          "OPUSDT",
			Direction:       "long",
			Pattern:         "breakout",
			EntryPrice:      3.25,
			StopLoss:        3.10,
			TakeProfit:      3.65,
			ZoneType:        "support",
			ZoneLow:         3.15,
			ZoneHigh:        3.30,
			MarketStructure: "bullish",
			OrderStatus:     "placed",
			OrderID:         "OP_005_20260205",
			Timestamp:       time.Now().Add(-2 * time.Minute),
		},
		{
			Symbol:          "ARBUSDT",
			Direction:       "short",
			Pattern:         "touch_and_go",
			EntryPrice:      1.875,
			StopLoss:        1.950,
			TakeProfit:      1.720,
			ZoneType:        "resistance",
			ZoneLow:         1.890,
			ZoneHigh:        1.960,
			MarketStructure: "bearish",
			OrderStatus:     "placed",
			OrderID:         "ARB_006_20260205",
			Timestamp:       time.Now().Add(-1 * time.Minute),
		},
	}

	// Insert signals
	successCount := 0
	for i, signal := range signals {
		if err := mongo.SaveSignal(ctx, signal); err != nil {
			dataLogger.Error().Err(err).Int("index", i).Str("symbol", signal.Symbol).Msg("Failed to insert signal")
		} else {
			successCount++
			dataLogger.Info().Str("symbol", signal.Symbol).Str("pattern", signal.Pattern).Str("status", signal.OrderStatus).Msg("✅ Signal inserted")
		}
	}

	dataLogger.Info().Int("total", len(signals)).Int("success", successCount).Msg("🎯 Sample data insertion completed")
}