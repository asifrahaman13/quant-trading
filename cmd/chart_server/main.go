package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/rs/cors"
	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
)

type ChartServer struct {
	api    *exchange.CoinDCXAPI
	redis  *repository.RedisRepository
	logger *logger.Logger
}

type CandleResponse struct {
	Symbol  string        `json:"symbol"`
	Candles []CandleData  `json:"candles"`
	Zones   []ZoneData    `json:"zones,omitempty"`
}

type CandleData struct {
	Timestamp int64   `json:"timestamp"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
}

type ZoneData struct {
	ID         string  `json:"id"`
	Type       string  `json:"type"`        // "support" or "resistance"
	High       float64 `json:"high"`
	Low        float64 `json:"low"`
	Strength   int     `json:"strength"`
	SizePercent float64 `json:"size_percent"`
}

func NewChartServer(cfg *config.Config, creds *config.APICredentials, log *logger.Logger) *ChartServer {
	api := exchange.NewCoinDCXAPI(
		creds.APIKey,
		creds.APISecret,
		cfg.Exchange.BaseURL,
		log,
		true, // useFutures
	)

	// Setup Redis
	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: cfg.Redis.KeyPrefix,
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}

	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		log.Error().Err(err).Msg("Failed to connect to Redis")
		redis = nil
	}

	return &ChartServer{
		api:    api,
		redis:  redis,
		logger: log,
	}
}

func (cs *ChartServer) getCandlesHandler(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	symbol := vars["symbol"]

	if symbol == "" {
		http.Error(w, "Symbol is required", http.StatusBadRequest)
		return
	}

	// Get limit from query param, default to 70
	limitStr := r.URL.Query().Get("limit")
	limit := 70
	if limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err == nil {
			limit = parsedLimit
		}
	}

	// Get timeframe from query param, default to "4h"
	timeframe := r.URL.Query().Get("timeframe")
	if timeframe == "" {
		timeframe = "4h"
	}

	cs.logger.Info().
		Str("symbol", symbol).
		Int("limit", limit).
		Str("timeframe", timeframe).
		Msg("Fetching candles for chart")

	// Fetch candles from exchange
	ctx := context.Background()
	candles, err := cs.api.GetKlines(ctx, symbol, timeframe, limit)
	if err != nil {
		cs.logger.Error().
			Err(err).
			Str("symbol", symbol).
			Msg("Failed to fetch candles")
		http.Error(w, fmt.Sprintf("Failed to fetch candles: %v", err), http.StatusInternalServerError)
		return
	}

	// Convert to response format
	candleData := make([]CandleData, len(candles))
	for i, candle := range candles {
		candleData[i] = CandleData{
			Timestamp: candle.Timestamp.Unix() * 1000, // Convert to milliseconds
			Open:      candle.Open,
			High:      candle.High,
			Low:       candle.Low,
			Close:     candle.Close,
			Volume:    candle.Volume,
		}
	}

	// Fetch liquidation zones from Redis if available
	var zones []ZoneData
	if cs.redis != nil {
		zones = cs.fetchLiquidationZones(symbol)
	}

	response := CandleResponse{
		Symbol:  symbol,
		Candles: candleData,
		Zones:   zones,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (cs *ChartServer) fetchLiquidationZones(symbol string) []ZoneData {
	if cs.redis == nil {
		return nil
	}

	ctx := context.Background()
	
	// First try to get chart-specific zones (user edits)
	chartKey := fmt.Sprintf("chart_zones:%s", symbol)
	data, err := cs.redis.GetRedisClient().Get(ctx, chartKey).Result()
	if err == nil {
		var zones []ZoneData
		if err := json.Unmarshal([]byte(data), &zones); err == nil {
			cs.logger.Debug().Str("symbol", symbol).Int("zones", len(zones)).Msg("Loaded chart zones")
			return zones
		}
	}

	// If no chart zones, try to get liquidation zones from Service B
	liquidationKey := fmt.Sprintf("smc_go:liquidation:%s", symbol) // Service B key pattern
	data, err = cs.redis.GetRedisClient().Get(ctx, liquidationKey).Result()
	if err != nil {
		cs.logger.Debug().Err(err).Str("symbol", symbol).Msg("No liquidation zones found")
		return nil
	}

	// Parse Service B liquidation data
	var liquidationData struct {
		Symbol         string      `json:"symbol"`
		LiquidationZones interface{} `json:"liquidation_zones"`
	}
	
	if err := json.Unmarshal([]byte(data), &liquidationData); err != nil {
		cs.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse liquidation data")
		return nil
	}

	// Convert Service B zones to chart zones
	var zones []ZoneData
	if liquidationData.LiquidationZones != nil {
		zonesSlice, ok := liquidationData.LiquidationZones.([]interface{})
		if !ok {
			cs.logger.Debug().Str("symbol", symbol).Msg("Invalid liquidation zones format")
			return nil
		}

		for i, zoneInterface := range zonesSlice {
			zoneMap, ok := zoneInterface.(map[string]interface{})
			if !ok {
				continue
			}

			// Extract zone data
			zone := ZoneData{
				ID:         fmt.Sprintf("service_b_%d", i),
				SizePercent: 0.1, // Default size
			}

			if high, ok := zoneMap["high"].(float64); ok {
				zone.High = high
			}
			if low, ok := zoneMap["low"].(float64); ok {
				zone.Low = low
			}
			if zoneType, ok := zoneMap["type"].(string); ok {
				if zoneType == "support" || zoneType == "resistance" {
					zone.Type = zoneType
				}
			}
			if strength, ok := zoneMap["strength"].(float64); ok {
				zone.Strength = int(strength)
			}
			if sizePercent, ok := zoneMap["size_percent"].(float64); ok {
				zone.SizePercent = sizePercent
			}

			// Only add valid zones
			if zone.High > 0 && zone.Low > 0 && zone.Type != "" {
				zones = append(zones, zone)
			}
		}
	}

	cs.logger.Debug().Str("symbol", symbol).Int("zones", len(zones)).Msg("Converted Service B zones to chart zones")
	return zones
}

func (cs *ChartServer) updateLiquidationZones(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	symbol := vars["symbol"]

	if symbol == "" {
		http.Error(w, "Symbol is required", http.StatusBadRequest)
		return
	}

	var zones []ZoneData
	if err := json.NewDecoder(r.Body).Decode(&zones); err != nil {
		http.Error(w, "Invalid JSON", http.StatusBadRequest)
		return
	}

	if cs.redis == nil {
		http.Error(w, "Redis not available", http.StatusServiceUnavailable)
		return
	}

	// Store zones in Redis
	key := fmt.Sprintf("chart_zones:%s", symbol)
	zonesJSON, err := json.Marshal(zones)
	if err != nil {
		http.Error(w, "Failed to marshal zones", http.StatusInternalServerError)
		return
	}

	ctx := context.Background()
	// Store with 24 hour TTL using Redis client directly
	if err := cs.redis.GetRedisClient().Set(ctx, key, string(zonesJSON), 24*time.Hour).Err(); err != nil {
		http.Error(w, "Failed to store zones", http.StatusInternalServerError)
		return
	}

	cs.logger.Info().
		Str("symbol", symbol).
		Int("zone_count", len(zones)).
		Msg("Updated liquidation zones")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Updated %d zones for %s", len(zones), symbol),
	})
}

func main() {
	// Load configuration
	configPath := "./configs/shared.yaml"
	if len(os.Args) > 1 {
		configPath = os.Args[1]
	}

	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Load API credentials
	creds, err := config.LoadAPICredentials("")
	if err != nil {
		log.Fatalf("Failed to load API credentials: %v", err)
	}

	// Initialize logger
	loggerCfg := logger.Config{
		Name:    "chart_server",
		Level:   "info",
		Console: true,
	}
	chartLogger := logger.New(loggerCfg)

	// Create chart server
	server := NewChartServer(cfg, creds, chartLogger)

	// Setup routes
	r := mux.NewRouter()
	
	// CORS middleware
	c := cors.New(cors.Options{
		AllowedOrigins:   []string{"http://localhost:3000", "http://localhost:3001"},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"*"},
		AllowCredentials: true,
	})

	// API routes
	api := r.PathPrefix("/api").Subrouter()
	api.HandleFunc("/candles/{symbol}", server.getCandlesHandler).Methods("GET")
	api.HandleFunc("/zones/{symbol}", server.updateLiquidationZones).Methods("PUT")

	// Apply CORS
	handler := c.Handler(r)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8081"
	}
	port = ":" + port
	
	chartLogger.Info().Str("port", port).Msg("Starting Chart Server")
	log.Fatal(http.ListenAndServe(port, handler))
}