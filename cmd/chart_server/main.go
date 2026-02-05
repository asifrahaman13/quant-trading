package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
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
		serviceBData["timeframe"] = "4h"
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

	// Apply CORS
	handler := c.Handler(r)

	port := os.Getenv("CHART_SERVER_PORT")
	if port == "" {
		port = "8081" // Default port
	}
	port = ":" + port

	chartLogger.Info().Str("port", port).Msg("Starting Chart Server")
	log.Fatal(http.ListenAndServe(port, handler))
}
