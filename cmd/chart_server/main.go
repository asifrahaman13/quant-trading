package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
	"github.com/gorilla/mux"
	"github.com/rs/cors"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo/options"
)

type ChartServer struct {
	api          *exchange.CoinDCXAPI
	redis        *repository.RedisRepository
	mongo        *repository.MongoDBStorage
	logger       *logger.Logger
	executionCmd *exec.Cmd // For managing Service C
}

type CandleResponse struct {
	Symbol         string       `json:"symbol"`
	Candles        []CandleData `json:"candles"`
	Zones          []ZoneData   `json:"zones,omitempty"`
	Locked         bool         `json:"locked,omitempty"`
	ManualOverride bool         `json:"manual_override,omitempty"`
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
	ID          string  `json:"id"`
	Type        string  `json:"type"` // "support" or "resistance"
	High        float64 `json:"high"`
	Low         float64 `json:"low"`
	Strength    int     `json:"strength"`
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

	mongo := repository.NewMongoDBStorage(mongoCfg, log)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := mongo.Connect(ctx); err != nil {
		log.Error().Err(err).Msg("Failed to connect to MongoDB")
		mongo = nil
	}

	return &ChartServer{
		api:    api,
		redis:  redis,
		mongo:  mongo,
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

	// Get timeframe from query param, default to "1h"
	timeframe := r.URL.Query().Get("timeframe")
	if timeframe == "" {
		timeframe = "1h"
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
	var locked bool
	var manualOverride bool
	if cs.redis != nil {
		zones, locked, manualOverride = cs.fetchLiquidationZonesWithState(symbol)
	}

	response := CandleResponse{
		Symbol:         symbol,
		Candles:        candleData,
		Zones:          zones,
		Locked:         locked,
		ManualOverride: manualOverride,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (cs *ChartServer) fetchLiquidationZones(symbol string) []ZoneData {
	zones, _, _ := cs.fetchLiquidationZonesWithState(symbol)
	return zones
}

func (cs *ChartServer) fetchLiquidationZonesWithState(symbol string) ([]ZoneData, bool, bool) {
	if cs.redis == nil {
		return nil, false, false
	}

	ctx := context.Background()

	// ONLY use Service B liquidation data (single source of truth)
	liquidationKey := fmt.Sprintf("smc_go:liquidation:%s", symbol)
	data, err := cs.redis.GetRedisClient().Get(ctx, liquidationKey).Result()
	if err != nil {
		cs.logger.Debug().Err(err).Str("symbol", symbol).Msg("No liquidation zones found")
		return nil, false, false
	}

	// Parse Service B liquidation data
	var liquidationData struct {
		Symbol           string      `json:"symbol"`
		LiquidationZones interface{} `json:"liquidation_zones"`
		Locked           bool        `json:"locked"`
		ManualOverride   bool        `json:"manual_override"`
	}

	if err := json.Unmarshal([]byte(data), &liquidationData); err != nil {
		cs.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse liquidation data")
		return nil, false, false
	}

	// Convert Service B zones to chart zones
	var zones []ZoneData
	if liquidationData.LiquidationZones != nil {
		zonesSlice, ok := liquidationData.LiquidationZones.([]interface{})
		if !ok {
			cs.logger.Debug().Str("symbol", symbol).Msg("Invalid liquidation zones format")
			return nil, liquidationData.Locked, liquidationData.ManualOverride
		}

		for i, zoneInterface := range zonesSlice {
			zoneMap, ok := zoneInterface.(map[string]interface{})
			if !ok {
				continue
			}

			// Extract zone data
			zone := ZoneData{
				ID:          fmt.Sprintf("zone_%d", i),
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

	cs.logger.Debug().Str("symbol", symbol).Int("zones", len(zones)).Bool("locked", liquidationData.Locked).Msg("Loaded Service B zones for chart")
	return zones, liquidationData.Locked, liquidationData.ManualOverride
}

func (cs *ChartServer) updateLiquidationZones(w http.ResponseWriter, r *http.Request) {
	vars := mux.Vars(r)
	symbol := vars["symbol"]

	if symbol == "" {
		http.Error(w, "Symbol is required", http.StatusBadRequest)
		return
	}

	// Read the raw request body first
	bodyBytes, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "Failed to read request body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	var requestData struct {
		Zones          []ZoneData `json:"zones"`
		Locked         bool       `json:"locked"`
		ManualOverride bool       `json:"manual_override"`
		Timestamp      string     `json:"timestamp"`
	}

	// Try to parse new format first
	if err := json.Unmarshal(bodyBytes, &requestData); err != nil {
		// If new format fails, try old format (array of zones directly)
		var zones []ZoneData
		if err := json.Unmarshal(bodyBytes, &zones); err != nil {
			cs.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse JSON request")
			http.Error(w, "Invalid JSON format", http.StatusBadRequest)
			return
		}
		// Set default values for old format
		requestData.Zones = zones
		requestData.ManualOverride = true
		requestData.Locked = false
		cs.logger.Debug().Str("symbol", symbol).Msg("Using legacy zone format")
	} else {
		cs.logger.Debug().Str("symbol", symbol).Bool("locked", requestData.Locked).Msg("Using new zone format with lock state")
	}

	zones := requestData.Zones

	if cs.redis == nil {
		http.Error(w, "Redis not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()

	// DIRECTLY UPDATE Service B liquidation data (single source of truth)
	liquidationKey := fmt.Sprintf("smc_go:liquidation:%s", symbol)

	// Get existing Service B data to preserve metadata
	var serviceBData map[string]interface{}
	existingData, err := cs.redis.GetRedisClient().Get(ctx, liquidationKey).Result()
	if err == nil {
		// Parse existing data to preserve metadata
		if err := json.Unmarshal([]byte(existingData), &serviceBData); err != nil {
			cs.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to parse existing Service B data")
			serviceBData = make(map[string]interface{})
		}
	} else {
		cs.logger.Debug().Err(err).Str("symbol", symbol).Msg("No existing Service B data, creating new")
		serviceBData = make(map[string]interface{})
	}

	// Convert manual zones to Service B format
	serviceBZones := make([]map[string]interface{}, len(zones))
	for i, zone := range zones {
		serviceBZones[i] = map[string]interface{}{
			"high":             zone.High,
			"low":              zone.Low,
			"raw_high":         zone.High,
			"raw_low":          zone.Low,
			"type":             zone.Type,
			"size_percent":     zone.SizePercent,
			"strength":         zone.Strength,
			"confidence":       1.0, // Manual zones have high confidence
			"candles_analyzed": 70,
			"direction": func() string {
				if zone.Type == "support" {
					return "bullish"
				} else {
					return "bearish"
				}
			}(),
		}

		// Preserve origin_candle if it exists
		if originalZones, ok := serviceBData["liquidation_zones"].([]interface{}); ok && i < len(originalZones) {
			if originalZone, ok := originalZones[i].(map[string]interface{}); ok {
				if originCandle, exists := originalZone["origin_candle"]; exists {
					serviceBZones[i]["origin_candle"] = originCandle
				}
				if lastPrice, exists := originalZone["last_price"]; exists {
					serviceBZones[i]["last_price"] = lastPrice
				}
			}
		}
	}

	// Update Service B data with manual zones
	serviceBData["symbol"] = symbol
	serviceBData["liquidation_zones"] = serviceBZones
	serviceBData["timestamp"] = time.Now().Format(time.RFC3339)
	serviceBData["manual_override"] = requestData.ManualOverride
	serviceBData["locked"] = requestData.Locked // Save lock state
	serviceBData["service_version"] = "Manual_Edit"

	// Preserve existing metadata if available
	if _, exists := serviceBData["direction"]; !exists {
		serviceBData["direction"] = "bearish" // Default
	}
	if _, exists := serviceBData["timeframe"]; !exists {
		serviceBData["timeframe"] = "1h"
	}

	// Save updated Service B data (ONLY source of truth)
	serviceBJSON, err := json.Marshal(serviceBData)
	if err != nil {
		cs.logger.Error().Err(err).Msg("Failed to marshal Service B data")
		http.Error(w, "Failed to marshal Service B data", http.StatusInternalServerError)
		return
	}

	// Store Service B data with 24 hour TTL
	if err := cs.redis.GetRedisClient().Set(ctx, liquidationKey, string(serviceBJSON), 24*time.Hour).Err(); err != nil {
		cs.logger.Error().Err(err).Msg("Failed to store Service B data")
		http.Error(w, "Failed to store Service B data", http.StatusInternalServerError)
		return
	}

	cs.logger.Info().
		Str("symbol", symbol).
		Int("zone_count", len(zones)).
		Msg("Updated Service B liquidation data with manual overrides")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Updated %d zones for %s in Service B data (single source of truth)", len(zones), symbol),
	})
}

// Service Control Methods
type ServiceResponse struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
	Output  string `json:"output,omitempty"`
}

type ExecutionStatusResponse struct {
	Status  string `json:"status"`
	Running bool   `json:"running"`
	PID     int    `json:"pid,omitempty"`
}

type ExecutionControlRequest struct {
	Action string `json:"action"` // "start" or "stop"
}

func (cs *ChartServer) runDirectionAnalysis(w http.ResponseWriter, r *http.Request) {
	cs.logger.Info().Msg("🎯 Starting direction analysis...")

	// Get project root from environment
	projectRoot := os.Getenv("PROJECT_ROOT")
	if projectRoot == "" {
		if cwd, err := os.Getwd(); err == nil {
			projectRoot = cwd
		} else {
			projectRoot = "/home/asifr/code/scalping/go-scalping"
		}
	}

	cmd := exec.Command("go", "run", "./cmd/service_a", "-once")
	cmd.Dir = projectRoot

	// Stream output to console while also capturing it
	var output strings.Builder
	var errorOutput strings.Builder

	// Create pipes for real-time output
	cmd.Stdout = io.MultiWriter(os.Stdout, &output)
	cmd.Stderr = io.MultiWriter(os.Stderr, &errorOutput)

	err := cmd.Run()

	response := ServiceResponse{}

	if err != nil {
		cs.logger.Error().Err(err).Msg("❌ Direction analysis failed")
		response.Success = false
		response.Message = fmt.Sprintf("Direction analysis failed: %v", err)
		response.Output = errorOutput.String()
	} else {
		cs.logger.Info().Msg("✅ Direction analysis completed successfully")
		response.Success = true
		response.Message = "Direction analysis completed successfully"
		response.Output = output.String()
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (cs *ChartServer) runLiquidationAnalysis(w http.ResponseWriter, r *http.Request) {
	cs.logger.Info().Msg("💧 Starting liquidation analysis...")

	// Get project root from environment
	projectRoot := os.Getenv("PROJECT_ROOT")
	if projectRoot == "" {
		if cwd, err := os.Getwd(); err == nil {
			projectRoot = cwd
		} else {
			projectRoot = "/home/asifr/code/scalping/go-scalping"
		}
	}

	cmd := exec.Command("go", "run", "./cmd/service_b", "-once")
	cmd.Dir = projectRoot

	// Stream output to console while also capturing it
	var output strings.Builder
	var errorOutput strings.Builder

	// Create pipes for real-time output
	cmd.Stdout = io.MultiWriter(os.Stdout, &output)
	cmd.Stderr = io.MultiWriter(os.Stderr, &errorOutput)

	err := cmd.Run()

	response := ServiceResponse{}

	if err != nil {
		cs.logger.Error().Err(err).Msg("❌ Liquidation analysis failed")
		response.Success = false
		response.Message = fmt.Sprintf("Liquidation analysis failed: %v", err)
		response.Output = errorOutput.String()
	} else {
		cs.logger.Info().Msg("✅ Liquidation analysis completed successfully")
		response.Success = true
		response.Message = "Liquidation analysis completed successfully"
		response.Output = output.String()
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (cs *ChartServer) handleExecutionControl(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")

	if r.Method == "GET" {
		// Get status
		status := ExecutionStatusResponse{}

		if cs.executionCmd != nil && cs.executionCmd.Process != nil {
			// Check if process is still running
			if err := cs.executionCmd.Process.Signal(syscall.Signal(0)); err == nil {
				status.Status = "running"
				status.Running = true
				status.PID = cs.executionCmd.Process.Pid
			} else {
				status.Status = "stopped"
				status.Running = false
				cs.executionCmd = nil
			}
		} else {
			status.Status = "stopped"
			status.Running = false
		}

		json.NewEncoder(w).Encode(status)
		return
	}

	if r.Method == "POST" {
		var req ExecutionControlRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "Invalid request body", http.StatusBadRequest)
			return
		}

		response := ServiceResponse{}

		// Get project root from environment
		projectRoot := os.Getenv("PROJECT_ROOT")
		if projectRoot == "" {
			if cwd, err := os.Getwd(); err == nil {
				projectRoot = cwd
			} else {
				projectRoot = "/home/asifr/code/scalping/go-scalping"
			}
		}

		switch req.Action {
		case "start":
			if cs.executionCmd != nil && cs.executionCmd.Process != nil {
				response.Success = false
				response.Message = "Execution service is already running"
			} else {
				cs.logger.Info().Msg("🚀 Starting execution service...")

				cs.executionCmd = exec.Command("go", "run", "./cmd/service_c")
				cs.executionCmd.Dir = projectRoot

				// Stream output to console for real-time visibility
				cs.executionCmd.Stdout = os.Stdout
				cs.executionCmd.Stderr = os.Stderr

				if err := cs.executionCmd.Start(); err != nil {
					cs.logger.Error().Err(err).Msg("❌ Failed to start execution service")
					response.Success = false
					response.Message = fmt.Sprintf("Failed to start execution service: %v", err)
					cs.executionCmd = nil
				} else {
					cs.logger.Info().Int("pid", cs.executionCmd.Process.Pid).Msg("✅ Execution service started")
					response.Success = true
					response.Message = "Execution service started successfully"
				}
			}

		case "stop":
			if cs.executionCmd == nil || cs.executionCmd.Process == nil {
				response.Success = false
				response.Message = "Execution service is not running"
			} else {
				cs.logger.Info().Msg("⏹️ Stopping execution service...")

				// Graceful shutdown
				if err := cs.executionCmd.Process.Signal(syscall.SIGTERM); err != nil {
					cs.logger.Error().Err(err).Msg("❌ Failed to send SIGTERM")
					response.Success = false
					response.Message = fmt.Sprintf("Failed to stop execution service: %v", err)
				} else {
					// Wait for graceful shutdown
					time.Sleep(2 * time.Second)

					// Force kill if still running
					if err := cs.executionCmd.Process.Signal(syscall.Signal(0)); err == nil {
						cs.logger.Info().Msg("⚡ Force killing execution service...")
						cs.executionCmd.Process.Kill()
					}

					cs.logger.Info().Msg("✅ Execution service stopped")
					response.Success = true
					response.Message = "Execution service stopped successfully"
					cs.executionCmd = nil
				}
			}

		default:
			response.Success = false
			response.Message = "Invalid action. Use 'start' or 'stop'"
		}

		json.NewEncoder(w).Encode(response)
		return
	}
}

func (cs *ChartServer) getSignalsHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	// Parse query parameters
	limitStr := r.URL.Query().Get("limit")
	limit := 50
	if limitStr != "" {
		if parsedLimit, err := strconv.Atoi(limitStr); err == nil && parsedLimit > 0 {
			limit = parsedLimit
		}
	}

	offsetStr := r.URL.Query().Get("offset")
	offset := 0
	if offsetStr != "" {
		if parsedOffset, err := strconv.Atoi(offsetStr); err == nil && parsedOffset >= 0 {
			offset = parsedOffset
		}
	}

	// Build filters
	filters := make(map[string]interface{})
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		filters["symbol"] = symbol
	}
	if pattern := r.URL.Query().Get("pattern"); pattern != "" {
		filters["pattern"] = pattern
	}
	if direction := r.URL.Query().Get("direction"); direction != "" {
		filters["direction"] = direction
	}
	if status := r.URL.Query().Get("status"); status != "" {
		filters["order_status"] = status
	}

	// Fetch signals from MongoDB
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	signals, total, err := cs.mongo.GetSignals(ctx, limit, offset, filters)
	if err != nil {
		cs.logger.Error().Err(err).Msg("Failed to fetch signals")
		http.Error(w, "Failed to fetch signals", http.StatusInternalServerError)
		return
	}

	response := map[string]interface{}{
		"success": true,
		"signals": signals,
		"total":   total,
		"limit":   limit,
		"offset":  offset,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

func (cs *ChartServer) deleteSignalHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	vars := mux.Vars(r)
	signalID := vars["id"]

	if signalID == "" {
		http.Error(w, "Signal ID is required", http.StatusBadRequest)
		return
	}

	// Delete signal from MongoDB
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := cs.mongo.DeleteSignal(ctx, signalID)
	if err != nil {
		cs.logger.Error().Err(err).Str("signal_id", signalID).Msg("Failed to delete signal")
		if err.Error() == "signal not found" {
			http.Error(w, "Signal not found", http.StatusNotFound)
		} else {
			http.Error(w, "Failed to delete signal", http.StatusInternalServerError)
		}
		return
	}

	cs.logger.Info().Str("signal_id", signalID).Msg("✅ Signal deleted")

	response := map[string]interface{}{
		"success": true,
		"message": "Signal deleted successfully",
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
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

	// Service control endpoints (consolidated)
	api.HandleFunc("/services/direction/run", server.runDirectionAnalysis).Methods("POST")
	api.HandleFunc("/services/liquidation/run", server.runLiquidationAnalysis).Methods("POST")
	api.HandleFunc("/services/execution/control", server.handleExecutionControl).Methods("GET", "POST")

	// Signals endpoint
	api.HandleFunc("/signals", server.getSignalsHandler).Methods("GET")
	api.HandleFunc("/signals/{id}", server.deleteSignalHandler).Methods("DELETE")

	// Analytics endpoints
	api.HandleFunc("/analytics/trades", server.getTradesHandler).Methods("GET")
	api.HandleFunc("/analytics/stats", server.getTradeStatsHandler).Methods("GET")
	api.HandleFunc("/analytics/entry-types", server.getEntryTypeStatsHandler).Methods("GET")
	api.HandleFunc("/analytics/performance", server.getPerformanceHandler).Methods("GET")

	// Specific chart data endpoints
	api.HandleFunc("/analytics/trade-sequence", server.getTradeSequenceHandler).Methods("GET")
	api.HandleFunc("/analytics/streaks", server.getStreakDataHandler).Methods("GET")
	api.HandleFunc("/analytics/sessions", server.getSessionDataHandler).Methods("GET")
	api.HandleFunc("/analytics/summary", server.getSummaryDataHandler).Methods("GET")

	// Balance endpoint
	api.HandleFunc("/balance", server.getBalanceHandler).Methods("GET")
	
	// Data endpoints for pages
	api.HandleFunc("/directions", server.getDirectionsHandler).Methods("GET")
	api.HandleFunc("/liquidation", server.getLiquidationHandler).Methods("GET") 
	api.HandleFunc("/trades", server.getTradesPageHandler).Methods("GET")
	api.HandleFunc("/trades/sync", server.getTradesSyncHandler).Methods("POST")

	// Apply CORS
	handler := c.Handler(r)

	port := os.Getenv("CHART_SERVER_PORT")
	if port == "" {
		port = "4000" // Default port
	}
	port = ":" + port

	chartLogger.Info().Str("port", port).Msg("Starting Chart Server")
	log.Fatal(http.ListenAndServe(port, handler))
}

// Analytics handlers

// TradeStats represents aggregated trade statistics
type TradeStats struct {
	TotalTrades   int64   `json:"total_trades"`
	WinningTrades int64   `json:"winning_trades"`
	LosingTrades  int64   `json:"losing_trades"`
	WinRate       float64 `json:"win_rate"`
	TotalPnL      float64 `json:"total_pnl"`
	AverageWin    float64 `json:"average_win"`
	AverageLoss   float64 `json:"average_loss"`
	ProfitFactor  float64 `json:"profit_factor"`
	LargestWin    float64 `json:"largest_win"`
	LargestLoss   float64 `json:"largest_loss"`
}

// EntryTypeStats represents statistics per entry type
type EntryTypeStats struct {
	PatternType   string  `json:"pattern_type"`
	TotalTrades   int64   `json:"total_trades"`
	WinningTrades int64   `json:"winning_trades"`
	LosingTrades  int64   `json:"losing_trades"`
	OpenTrades    int64   `json:"open_trades"`
	WinRate       float64 `json:"win_rate"`
	AvgRR         float64 `json:"average_rr"`
	TotalPnL      float64 `json:"total_pnl"`
}

// getTradesHandler returns paginated trades with server-side filtering
func (cs *ChartServer) getTradesHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Parse query parameters
	limit := 50 // Default limit
	if limitStr := r.URL.Query().Get("limit"); limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 200 {
			limit = parsed
		}
	}

	page := 1
	if pageStr := r.URL.Query().Get("page"); pageStr != "" {
		if parsed, err := strconv.Atoi(pageStr); err == nil && parsed > 0 {
			page = parsed
		}
	}

	skip := (page - 1) * limit

	// Build filter
	filter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		filter["symbol"] = symbol
	}
	if direction := r.URL.Query().Get("direction"); direction != "" {
		filter["direction"] = direction
	}
	if patternType := r.URL.Query().Get("pattern_type"); patternType != "" {
		filter["pattern_type"] = patternType
	}
	if positionStatus := r.URL.Query().Get("position_status"); positionStatus != "" {
		filter["position_status"] = positionStatus
	}

	// Build sort
	sortBy := r.URL.Query().Get("sort_by")
	if sortBy == "" {
		sortBy = "timestamp"
	}
	sortOrder := -1 // desc
	if r.URL.Query().Get("sort_order") == "asc" {
		sortOrder = 1
	}

	// Get total count and trades
	totalCount, err := collection.CountDocuments(ctx, filter)
	if err != nil {
		http.Error(w, "Failed to count trades", http.StatusInternalServerError)
		return
	}

	cursor, err := collection.Find(ctx, filter, &options.FindOptions{
		Sort:  bson.D{{Key: sortBy, Value: sortOrder}},
		Skip:  &[]int64{int64(skip)}[0],
		Limit: &[]int64{int64(limit)}[0],
	})
	if err != nil {
		http.Error(w, "Failed to fetch trades", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var trades []bson.M
	if err := cursor.All(ctx, &trades); err != nil {
		http.Error(w, "Failed to decode trades", http.StatusInternalServerError)
		return
	}

	// Calculate pagination info
	totalPages := (totalCount + int64(limit) - 1) / int64(limit)
	hasNextPage := int64(page) < totalPages
	hasPrevPage := page > 1

	response := map[string]interface{}{
		"trades": trades,
		"pagination": map[string]interface{}{
			"current_page":  page,
			"total_pages":   totalPages,
			"total_count":   totalCount,
			"limit":         limit,
			"has_next_page": hasNextPage,
			"has_prev_page": hasPrevPage,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// getTradeStatsHandler returns aggregated trade statistics using MongoDB aggregation
func (cs *ChartServer) getTradeStatsHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Build filter
	matchFilter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		matchFilter["symbol"] = symbol
	}
	if direction := r.URL.Query().Get("direction"); direction != "" {
		matchFilter["direction"] = direction
	}

	// MongoDB aggregation pipeline
	pipeline := []bson.M{
		{"$match": matchFilter},
		{
			"$addFields": bson.M{
				"pnl": bson.M{
					"$switch": bson.M{
						"branches": []bson.M{
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "win"}},
								"then": bson.M{
									"$multiply": []interface{}{
										bson.M{"$subtract": []interface{}{"$take_profit_price", "$entry_price"}},
										"$quantity",
									},
								},
							},
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "loss"}},
								"then": bson.M{
									"$multiply": []interface{}{
										bson.M{"$subtract": []interface{}{"$stop_loss_price", "$entry_price"}},
										"$quantity",
									},
								},
							},
						},
						"default": 0,
					},
				},
			},
		},
		{
			"$group": bson.M{
				"_id":          nil,
				"total_trades": bson.M{"$sum": 1},
				"winning_trades": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "win"}},
							1,
							0,
						},
					},
				},
				"losing_trades": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "loss"}},
							1,
							0,
						},
					},
				},
				"total_pnl": bson.M{"$sum": "$pnl"},
				"total_wins_pnl": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "win"}},
							"$pnl",
							0,
						},
					},
				},
				"total_losses_pnl": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "loss"}},
							"$pnl",
							0,
						},
					},
				},
				"largest_win":  bson.M{"$max": "$pnl"},
				"largest_loss": bson.M{"$min": "$pnl"},
			},
		},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, "Failed to aggregate stats", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var results []bson.M
	if err := cursor.All(ctx, &results); err != nil {
		http.Error(w, "Failed to decode stats", http.StatusInternalServerError)
		return
	}

	if len(results) == 0 {
		// No trades found
		stats := TradeStats{}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(stats)
		return
	}

	result := results[0]

	// Extract values with type assertions and defaults
	totalTrades := getInt64(result, "total_trades")
	winningTrades := getInt64(result, "winning_trades")
	losingTrades := getInt64(result, "losing_trades")
	totalPnL := getFloat64(result, "total_pnl")
	totalWinsPnL := getFloat64(result, "total_wins_pnl")
	totalLossesPnL := getFloat64(result, "total_losses_pnl")
	largestWin := getFloat64(result, "largest_win")
	largestLoss := getFloat64(result, "largest_loss")

	// Calculate derived stats
	winRate := 0.0
	if totalTrades > 0 {
		winRate = float64(winningTrades) / float64(totalTrades) * 100
	}

	averageWin := 0.0
	if winningTrades > 0 {
		averageWin = totalWinsPnL / float64(winningTrades)
	}

	averageLoss := 0.0
	if losingTrades > 0 {
		averageLoss = totalLossesPnL / float64(losingTrades)
	}

	profitFactor := 0.0
	if totalLossesPnL != 0 {
		profitFactor = math.Abs(totalWinsPnL / totalLossesPnL)
	}

	stats := TradeStats{
		TotalTrades:   totalTrades,
		WinningTrades: winningTrades,
		LosingTrades:  losingTrades,
		WinRate:       winRate,
		TotalPnL:      totalPnL,
		AverageWin:    averageWin,
		AverageLoss:   averageLoss,
		ProfitFactor:  profitFactor,
		LargestWin:    largestWin,
		LargestLoss:   largestLoss,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(stats)
}

// getEntryTypeStatsHandler returns statistics grouped by entry type
func (cs *ChartServer) getEntryTypeStatsHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Build filter
	matchFilter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		matchFilter["symbol"] = symbol
	}

	// MongoDB aggregation pipeline
	pipeline := []bson.M{
		{"$match": matchFilter},
		{
			"$addFields": bson.M{
				"pnl": bson.M{
					"$switch": bson.M{
						"branches": []bson.M{
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "win"}},
								"then": bson.M{
									"$cond": []interface{}{
										bson.M{"$and": []interface{}{
											bson.M{"$ne": []interface{}{"$tp_price", nil}},
											bson.M{"$ne": []interface{}{"$entry_price", nil}},
											bson.M{"$ne": []interface{}{"$quantity", nil}},
										}},
										bson.M{
											"$cond": []interface{}{
												bson.M{"$eq": []interface{}{"$direction", "long"}},
												bson.M{"$multiply": []interface{}{
													bson.M{"$subtract": []interface{}{"$tp_price", "$entry_price"}},
													"$quantity",
												}},
												bson.M{"$multiply": []interface{}{
													bson.M{"$subtract": []interface{}{"$entry_price", "$tp_price"}},
													"$quantity",
												}},
											},
										},
										0,
									},
								},
							},
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "loss"}},
								"then": bson.M{
									"$cond": []interface{}{
										bson.M{"$and": []interface{}{
											bson.M{"$ne": []interface{}{"$sl_price", nil}},
											bson.M{"$ne": []interface{}{"$entry_price", nil}},
											bson.M{"$ne": []interface{}{"$quantity", nil}},
										}},
										bson.M{
											"$cond": []interface{}{
												bson.M{"$eq": []interface{}{"$direction", "long"}},
												bson.M{"$multiply": []interface{}{
													bson.M{"$subtract": []interface{}{"$sl_price", "$entry_price"}},
													"$quantity",
												}},
												bson.M{"$multiply": []interface{}{
													bson.M{"$subtract": []interface{}{"$entry_price", "$sl_price"}},
													"$quantity",
												}},
											},
										},
										0,
									},
								},
							},
						},
						"default": 0,
					},
				},
				"rr_ratio": bson.M{
					"$cond": []interface{}{
						bson.M{"$and": []interface{}{
							bson.M{"$ne": []interface{}{"$entry_price", nil}},
							bson.M{"$ne": []interface{}{"$sl_price", nil}},
							bson.M{"$ne": []interface{}{"$tp_price", nil}},
							bson.M{"$ne": []interface{}{bson.M{"$subtract": []interface{}{"$entry_price", "$sl_price"}}, 0}},
						}},
						bson.M{
							"$abs": bson.M{
								"$divide": []interface{}{
									bson.M{"$subtract": []interface{}{"$tp_price", "$entry_price"}},
									bson.M{"$subtract": []interface{}{"$entry_price", "$sl_price"}},
								},
							},
						},
						nil,
					},
				},
			},
		},
		{
			"$group": bson.M{
				"_id":          "$pattern_type",
				"total_trades": bson.M{"$sum": 1},
				"winning_trades": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "win"}},
							1,
							0,
						},
					},
				},
				"losing_trades": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "loss"}},
							1,
							0,
						},
					},
				},
				"open_trades": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$and": []interface{}{
								bson.M{"$ne": []interface{}{"$position_status", "win"}},
								bson.M{"$ne": []interface{}{"$position_status", "loss"}},
							}},
							1,
							0,
						},
					},
				},
				"total_pnl": bson.M{"$sum": "$pnl"},
				"avg_rr": bson.M{
					"$avg": bson.M{
						"$cond": []interface{}{
							bson.M{"$ne": []interface{}{"$rr_ratio", nil}},
							"$rr_ratio",
							nil,
						},
					},
				},
			},
		},
		{
			"$addFields": bson.M{
				"win_rate": bson.M{
					"$cond": []interface{}{
						bson.M{"$gt": []interface{}{"$total_trades", 0}},
						bson.M{
							"$multiply": []interface{}{
								bson.M{"$divide": []interface{}{"$winning_trades", "$total_trades"}},
								100,
							},
						},
						0,
					},
				},
			},
		},
		{
			"$sort": bson.M{"total_trades": -1},
		},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, "Failed to aggregate entry type stats", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var results []bson.M
	if err := cursor.All(ctx, &results); err != nil {
		http.Error(w, "Failed to decode entry type stats", http.StatusInternalServerError)
		return
	}

	// Convert to structured response
	var entryTypeStats []EntryTypeStats
	for _, result := range results {
		patternType := getString(result, "_id")
		if patternType == "" {
			patternType = "unknown"
		}

		stats := EntryTypeStats{
			PatternType:   patternType,
			TotalTrades:   getInt64(result, "total_trades"),
			WinningTrades: getInt64(result, "winning_trades"),
			LosingTrades:  getInt64(result, "losing_trades"),
			OpenTrades:    getInt64(result, "open_trades"),
			WinRate:       getFloat64(result, "win_rate"),
			AvgRR:         getFloat64(result, "avg_rr"),
			TotalPnL:      getFloat64(result, "total_pnl"),
		}
		entryTypeStats = append(entryTypeStats, stats)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(entryTypeStats)
}

// getPerformanceHandler returns performance metrics over time
func (cs *ChartServer) getPerformanceHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Parse timeframe (daily, weekly, monthly)
	timeframe := r.URL.Query().Get("timeframe")
	if timeframe == "" {
		timeframe = "daily"
	}

	// Build date grouping based on timeframe
	var dateGroup bson.M
	switch timeframe {
	case "weekly":
		dateGroup = bson.M{
			"year": bson.M{"$year": "$timestamp"},
			"week": bson.M{"$week": "$timestamp"},
		}
	case "monthly":
		dateGroup = bson.M{
			"year":  bson.M{"$year": "$timestamp"},
			"month": bson.M{"$month": "$timestamp"},
		}
	default: // daily
		dateGroup = bson.M{
			"year":  bson.M{"$year": "$timestamp"},
			"month": bson.M{"$month": "$timestamp"},
			"day":   bson.M{"$dayOfMonth": "$timestamp"},
		}
	}

	// Build filter
	matchFilter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		matchFilter["symbol"] = symbol
	}

	pipeline := []bson.M{
		{"$match": matchFilter},
		{
			"$addFields": bson.M{
				"timestamp": bson.M{
					"$dateFromString": bson.M{
						"dateString": "$timestamp",
						"onError":    bson.M{"$toDate": "$timestamp"},
					},
				},
				"pnl": bson.M{
					"$switch": bson.M{
						"branches": []bson.M{
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "win"}},
								"then": bson.M{
									"$multiply": []interface{}{
										bson.M{"$subtract": []interface{}{"$take_profit_price", "$entry_price"}},
										"$quantity",
									},
								},
							},
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "loss"}},
								"then": bson.M{
									"$multiply": []interface{}{
										bson.M{"$subtract": []interface{}{"$stop_loss_price", "$entry_price"}},
										"$quantity",
									},
								},
							},
						},
						"default": 0,
					},
				},
			},
		},
		{
			"$group": bson.M{
				"_id":    dateGroup,
				"trades": bson.M{"$sum": 1},
				"wins": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "win"}},
							1,
							0,
						},
					},
				},
				"losses": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "loss"}},
							1,
							0,
						},
					},
				},
				"pnl": bson.M{"$sum": "$pnl"},
			},
		},
		{
			"$addFields": bson.M{
				"win_rate": bson.M{
					"$cond": []interface{}{
						bson.M{"$gt": []interface{}{"$trades", 0}},
						bson.M{
							"$multiply": []interface{}{
								bson.M{"$divide": []interface{}{"$wins", "$trades"}},
								100,
							},
						},
						0,
					},
				},
			},
		},
		{
			"$sort": bson.M{"_id": 1},
		},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, "Failed to aggregate performance data", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var results []bson.M
	if err := cursor.All(ctx, &results); err != nil {
		http.Error(w, "Failed to decode performance data", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

// Helper functions for type assertions
func getInt64(doc bson.M, key string) int64 {
	if val, ok := doc[key]; ok {
		switch v := val.(type) {
		case int32:
			return int64(v)
		case int64:
			return v
		case int:
			return int64(v)
		}
	}
	return 0
}

func getFloat64(doc bson.M, key string) float64 {
	if val, ok := doc[key]; ok {
		switch v := val.(type) {
		case float32:
			return float64(v)
		case float64:
			return v
		case int32:
			return float64(v)
		case int64:
			return float64(v)
		case int:
			return float64(v)
		}
	}
	return 0.0
}

func getString(doc bson.M, key string) string {
	if val, ok := doc[key]; ok {
		if str, ok := val.(string); ok {
			return str
		}
	}
	return ""
}

// getTradeSequenceHandler returns chronological trade data for sequence chart
func (cs *ChartServer) getTradeSequenceHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Build filter
	matchFilter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		matchFilter["symbol"] = symbol
	}

	// Aggregation pipeline for trade sequence data
	pipeline := []bson.M{
		{"$match": matchFilter},
		// Only include closed trades (wins and losses) for sequence chart
		{
			"$match": bson.M{
				"position_status": bson.M{
					"$in": []interface{}{"win", "loss"},
				},
			},
		},
		{
			"$addFields": bson.M{
				"timestamp_date": bson.M{
					"$dateFromString": bson.M{
						"dateString": "$timestamp",
						"onError":    bson.M{"$toDate": "$timestamp"},
					},
				},
				"pnl_normalized": bson.M{
					"$switch": bson.M{
						"branches": []bson.M{
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "win"}},
								"then": 1,
							},
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "loss"}},
								"then": -1,
							},
						},
						"default": 0,
					},
				},
				"pnl_usd": bson.M{
					"$switch": bson.M{
						"branches": []bson.M{
							{
								"case": bson.M{"$and": []interface{}{
									bson.M{"$eq": []interface{}{"$position_status", "win"}},
									bson.M{"$ne": []interface{}{"$tp_price", nil}},
									bson.M{"$ne": []interface{}{"$entry_price", nil}},
									bson.M{"$ne": []interface{}{"$quantity", nil}},
								}},
								"then": bson.M{
									"$cond": []interface{}{
										bson.M{"$eq": []interface{}{"$direction", "long"}},
										bson.M{"$multiply": []interface{}{
											bson.M{"$subtract": []interface{}{"$tp_price", "$entry_price"}},
											"$quantity",
										}},
										bson.M{"$multiply": []interface{}{
											bson.M{"$subtract": []interface{}{"$entry_price", "$tp_price"}},
											"$quantity",
										}},
									},
								},
							},
							{
								"case": bson.M{"$and": []interface{}{
									bson.M{"$eq": []interface{}{"$position_status", "loss"}},
									bson.M{"$ne": []interface{}{"$sl_price", nil}},
									bson.M{"$ne": []interface{}{"$entry_price", nil}},
									bson.M{"$ne": []interface{}{"$quantity", nil}},
								}},
								"then": bson.M{
									"$cond": []interface{}{
										bson.M{"$eq": []interface{}{"$direction", "long"}},
										bson.M{"$multiply": []interface{}{
											bson.M{"$subtract": []interface{}{"$sl_price", "$entry_price"}},
											"$quantity",
										}},
										bson.M{"$multiply": []interface{}{
											bson.M{"$subtract": []interface{}{"$entry_price", "$sl_price"}},
											"$quantity",
										}},
									},
								},
							},
						},
						"default": 0,
					},
				},
			},
		},
		{
			"$sort": bson.M{"timestamp_date": 1},
		},
		// Limit to last 50 trades only
		{
			"$limit": 50,
		},
		{
			"$project": bson.M{
				"timestamp":       1,
				"symbol":          1,
				"direction":       1,
				"pattern_type":    1,
				"position_status": 1,
				"pnl":             "$pnl_normalized",
				"pnl_usd":         "$pnl_usd",
				"entry_price":     1,
			},
		},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, "Failed to aggregate trade sequence", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var results []bson.M
	if err := cursor.All(ctx, &results); err != nil {
		http.Error(w, "Failed to decode trade sequence", http.StatusInternalServerError)
		return
	}

	if len(results) == 0 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}

	// Return the trades directly (no longer grouped)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(bson.M{
		"trades": results,
	})
}

// getStreakDataHandler returns win/loss streak analysis
func (cs *ChartServer) getStreakDataHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Build filter
	matchFilter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		matchFilter["symbol"] = symbol
	}

	// Aggregation for daily win/loss streaks
	pipeline := []bson.M{
		{"$match": matchFilter},
		{
			"$addFields": bson.M{
				"timestamp_date": bson.M{
					"$dateFromString": bson.M{
						"dateString": "$timestamp",
						"onError":    bson.M{"$toDate": "$timestamp"},
					},
				},
			},
		},
		{
			"$group": bson.M{
				"_id": bson.M{
					"year":  bson.M{"$year": "$timestamp_date"},
					"month": bson.M{"$month": "$timestamp_date"},
					"day":   bson.M{"$dayOfMonth": "$timestamp_date"},
				},
				"wins": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "win"}},
							1,
							0,
						},
					},
				},
				"losses": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "loss"}},
							1,
							0,
						},
					},
				},
				"total": bson.M{"$sum": 1},
			},
		},
		{
			"$addFields": bson.M{
				"net_result": bson.M{"$subtract": []interface{}{"$wins", "$losses"}},
				"win_rate": bson.M{
					"$cond": []interface{}{
						bson.M{"$gt": []interface{}{"$total", 0}},
						bson.M{
							"$multiply": []interface{}{
								bson.M{"$divide": []interface{}{"$wins", "$total"}},
								100,
							},
						},
						0,
					},
				},
			},
		},
		{
			"$sort": bson.M{"_id": 1},
		},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, "Failed to aggregate streak data", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var results []bson.M
	if err := cursor.All(ctx, &results); err != nil {
		http.Error(w, "Failed to decode streak data", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

// getSessionDataHandler returns session-based trading performance
func (cs *ChartServer) getSessionDataHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Build filter
	matchFilter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		matchFilter["symbol"] = symbol
	}

	// Aggregation for session analysis (by hour of day)
	pipeline := []bson.M{
		{"$match": matchFilter},
		{
			"$addFields": bson.M{
				"timestamp_date": bson.M{
					"$dateFromString": bson.M{
						"dateString": "$timestamp",
						"onError":    bson.M{"$toDate": "$timestamp"},
					},
				},
			},
		},
		{
			"$group": bson.M{
				"_id": bson.M{
					"hour": bson.M{"$hour": "$timestamp_date"},
				},
				"trades": bson.M{"$sum": 1},
				"wins": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "win"}},
							1,
							0,
						},
					},
				},
				"losses": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "loss"}},
							1,
							0,
						},
					},
				},
			},
		},
		{
			"$addFields": bson.M{
				"win_rate": bson.M{
					"$cond": []interface{}{
						bson.M{"$gt": []interface{}{"$trades", 0}},
						bson.M{
							"$multiply": []interface{}{
								bson.M{"$divide": []interface{}{"$wins", "$trades"}},
								100,
							},
						},
						0,
					},
				},
			},
		},
		{
			"$sort": bson.M{"_id.hour": 1},
		},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, "Failed to aggregate session data", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var results []bson.M
	if err := cursor.All(ctx, &results); err != nil {
		http.Error(w, "Failed to decode session data", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

// getSummaryDataHandler returns aggregated summary metrics
func (cs *ChartServer) getSummaryDataHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Build filter
	matchFilter := bson.M{}
	if symbol := r.URL.Query().Get("symbol"); symbol != "" {
		matchFilter["symbol"] = symbol
	}

	// Aggregation for comprehensive summary
	pipeline := []bson.M{
		{"$match": matchFilter},
		{
			"$group": bson.M{
				"_id":          nil,
				"total_trades": bson.M{"$sum": 1},
				"wins": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "win"}},
							1,
							0,
						},
					},
				},
				"losses": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$eq": []interface{}{"$position_status", "loss"}},
							1,
							0,
						},
					},
				},
				"open_trades": bson.M{
					"$sum": bson.M{
						"$cond": []interface{}{
							bson.M{"$and": []interface{}{
								bson.M{"$ne": []interface{}{"$position_status", "win"}},
								bson.M{"$ne": []interface{}{"$position_status", "loss"}},
							}},
							1,
							0,
						},
					},
				},
				"avg_risk_reward": bson.M{
					"$avg": bson.M{
						"$cond": []interface{}{
							bson.M{"$ne": []interface{}{"$risk_reward_ratio", nil}},
							"$risk_reward_ratio",
							nil,
						},
					},
				},
				"symbols":  bson.M{"$addToSet": "$symbol"},
				"patterns": bson.M{"$addToSet": "$pattern_type"},
			},
		},
		{
			"$addFields": bson.M{
				"win_rate": bson.M{
					"$cond": []interface{}{
						bson.M{"$gt": []interface{}{"$total_trades", 0}},
						bson.M{
							"$multiply": []interface{}{
								bson.M{"$divide": []interface{}{"$wins", "$total_trades"}},
								100,
							},
						},
						0,
					},
				},
				"unique_symbols":  bson.M{"$size": "$symbols"},
				"unique_patterns": bson.M{"$size": "$patterns"},
			},
		},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, "Failed to aggregate summary data", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var results []bson.M
	if err := cursor.All(ctx, &results); err != nil {
		http.Error(w, "Failed to decode summary data", http.StatusInternalServerError)
		return
	}

	if len(results) == 0 {
		// Return empty summary
		summary := map[string]interface{}{
			"total_trades":    0,
			"wins":            0,
			"losses":          0,
			"open_trades":     0,
			"win_rate":        0,
			"avg_risk_reward": 0,
			"unique_symbols":  0,
			"unique_patterns": 0,
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(summary)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results[0])
}

// getBalanceHandler returns account balance from CoinDCX API
func (cs *ChartServer) getBalanceHandler(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()

	wallets, err := cs.api.GetFuturesWallets(ctx)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to fetch balance: %v", err), http.StatusInternalServerError)
		return
	}

	// Process wallet data to calculate correct balances
	var processedWallets []map[string]interface{}

	for _, wallet := range wallets {
		// Parse available and locked balances
		availableStr, ok := wallet["balance"].(string)
		if !ok {
			continue
		}
		lockedStr, ok := wallet["locked_balance"].(string)
		if !ok {
			continue
		}

		available, err := strconv.ParseFloat(availableStr, 64)
		if err != nil {
			continue
		}
		locked, err := strconv.ParseFloat(lockedStr, 64)
		if err != nil {
			continue
		}

		// Calculate total balance = available + locked
		total := available + locked

		// Create processed wallet with correct field names
		processedWallet := make(map[string]interface{})
		for k, v := range wallet {
			processedWallet[k] = v
		}

		// Update balance fields
		processedWallet["available_balance"] = availableStr     // Keep original available
		processedWallet["locked_balance"] = lockedStr           // Keep original locked
		processedWallet["balance"] = fmt.Sprintf("%.8f", total) // New total = available + locked

		processedWallets = append(processedWallets, processedWallet)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(processedWallets)
}

// getDirectionsHandler returns directions data from Redis
func (cs *ChartServer) getDirectionsHandler(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()
	
	// Get all direction keys from Redis
	keys, err := cs.redis.GetRedisClient().Keys(ctx, "smc_go:direction:*").Result()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get direction keys: %v", err), http.StatusInternalServerError)
		return
	}

	var directions []map[string]interface{}
	
	for _, key := range keys {
		// Get direction data from Redis
		data, err := cs.redis.GetRedisClient().Get(ctx, key).Result()
		if err != nil {
			cs.logger.Warn().Str("key", key).Err(err).Msg("Failed to get direction data")
			continue
		}

		var direction map[string]interface{}
		if err := json.Unmarshal([]byte(data), &direction); err != nil {
			cs.logger.Warn().Str("key", key).Err(err).Msg("Failed to parse direction data")
			continue
		}

		directions = append(directions, direction)
	}

	response := map[string]interface{}{
		"success":    true,
		"directions": directions,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// getLiquidationHandler returns liquidation data from Redis  
func (cs *ChartServer) getLiquidationHandler(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()
	
	// Get all liquidation keys from Redis
	keys, err := cs.redis.GetRedisClient().Keys(ctx, "smc_go:liquidation:*").Result()
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get liquidation keys: %v", err), http.StatusInternalServerError)
		return
	}

	var liquidations []map[string]interface{}
	
	for _, key := range keys {
		// Get liquidation data from Redis
		data, err := cs.redis.GetRedisClient().Get(ctx, key).Result()
		if err != nil {
			cs.logger.Warn().Str("key", key).Err(err).Msg("Failed to get liquidation data")
			continue
		}

		var liquidation map[string]interface{}
		if err := json.Unmarshal([]byte(data), &liquidation); err != nil {
			cs.logger.Warn().Str("key", key).Err(err).Msg("Failed to parse liquidation data")
			continue
		}

		liquidations = append(liquidations, liquidation)
	}

	response := map[string]interface{}{
		"success":      true,
		"liquidations": liquidations,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// getTradesPageHandler returns trades data with transformations for the trades page
func (cs *ChartServer) getTradesPageHandler(w http.ResponseWriter, r *http.Request) {
	if cs.mongo == nil {
		http.Error(w, "MongoDB not available", http.StatusServiceUnavailable)
		return
	}

	ctx := context.Background()
	collection := cs.mongo.GetDB().Collection("orders")

	// Parse query parameters
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 200 {
		limit = 50 // Default limit
	}
	
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	if offset < 0 {
		offset = 0
	}

	// Filters
	symbol := r.URL.Query().Get("symbol")
	direction := r.URL.Query().Get("direction")  
	patternType := r.URL.Query().Get("pattern_type")
	positionStatus := r.URL.Query().Get("position_status")

	// Build MongoDB aggregation pipeline
	pipeline := []bson.M{}

	// Match stage for filters
	matchStage := bson.M{}
	if symbol != "" {
		matchStage["symbol"] = bson.M{"$regex": symbol, "$options": "i"}
	}
	if direction != "" {
		matchStage["direction"] = direction
	}
	if patternType != "" {
		matchStage["pattern_type"] = patternType
	}
	if positionStatus != "" {
		matchStage["position_status"] = positionStatus
	}
	
	if len(matchStage) > 0 {
		pipeline = append(pipeline, bson.M{"$match": matchStage})
	}

	// Add computed fields for UI (similar to trades API route)
	pipeline = append(pipeline, bson.M{
		"$addFields": bson.M{
			"order_type": bson.M{
				"$cond": bson.M{
					"if": bson.M{"$ne": []interface{}{"$order_type", nil}},
					"then": "$order_type",
					"else": bson.M{
						"$cond": bson.M{
							"if": bson.M{
								"$regexMatch": bson.M{
									"input": bson.M{"$toString": bson.M{"$arrayElemAt": []interface{}{"$order_result.order_type", 0}}},
									"regex": "limit",
									"options": "i",
								},
							},
							"then": "limit",
							"else": "market",
						},
					},
				},
			},
			"risk_reward_ratio": bson.M{
				"$cond": bson.M{
					"if": bson.M{
						"$and": []interface{}{
							bson.M{"$ne": []interface{}{"$entry_price", nil}},
							bson.M{"$ne": []interface{}{"$sl_price", nil}},
							bson.M{"$ne": []interface{}{"$tp_price", nil}},
							bson.M{"$ne": []interface{}{"$sl_price", "$entry_price"}},
						},
					},
					"then": bson.M{
						"$abs": bson.M{
							"$divide": []interface{}{
								bson.M{"$subtract": []interface{}{"$tp_price", "$entry_price"}},
								bson.M{"$subtract": []interface{}{"$sl_price", "$entry_price"}},
							},
						},
					},
					"else": nil,
				},
			},
		},
	})

	// Sort by timestamp descending
	pipeline = append(pipeline, bson.M{"$sort": bson.M{"timestamp": -1}})
	
	// Skip and limit
	if offset > 0 {
		pipeline = append(pipeline, bson.M{"$skip": offset})
	}
	pipeline = append(pipeline, bson.M{"$limit": limit})

	// Execute aggregation
	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to query trades: %v", err), http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var trades []bson.M
	if err := cursor.All(ctx, &trades); err != nil {
		http.Error(w, fmt.Sprintf("Failed to decode trades: %v", err), http.StatusInternalServerError)
		return
	}

	// Get total count for pagination
	totalPipeline := []bson.M{}
	if len(matchStage) > 0 {
		totalPipeline = append(totalPipeline, bson.M{"$match": matchStage})
	}
	totalPipeline = append(totalPipeline, bson.M{"$count": "total"})

	totalCursor, err := collection.Aggregate(ctx, totalPipeline)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to get total count: %v", err), http.StatusInternalServerError)
		return
	}
	defer totalCursor.Close(ctx)

	var totalResult []bson.M
	if err := totalCursor.All(ctx, &totalResult); err != nil {
		http.Error(w, fmt.Sprintf("Failed to decode total count: %v", err), http.StatusInternalServerError)
		return
	}

	total := int64(0)
	if len(totalResult) > 0 {
		if t, ok := totalResult[0]["total"].(int32); ok {
			total = int64(t)
		}
	}

	response := map[string]interface{}{
		"success": true,
		"trades":  trades,
		"total":   total,
		"limit":   limit,
		"offset":  offset,
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}

// getTradesSyncHandler handles trade sync requests (currently disabled)
func (cs *ChartServer) getTradesSyncHandler(w http.ResponseWriter, r *http.Request) {
	response := map[string]interface{}{
		"success": true,
		"message": "Auto-sync disabled. Use manual Python script (index.py) to update trade outcomes.",
		"result": map[string]int{
			"synced": 0,
			"wins":   0,
			"losses": 0,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(response)
}
