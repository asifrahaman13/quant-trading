package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/bson/primitive"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"

	"github.com/asifr/go-scalping/internal/interfaces"
	"github.com/asifr/go-scalping/services/server/models"
)

type DataHandler struct {
	redisClient    *redis.Client
	mongoDB        *mongo.Database
	exchangeAPI    interfaces.ExchangeAPI
	logger         zerolog.Logger
	redisKeyPrefix string // Redis key prefix (e.g., "scalping:coindcx")
}

func NewDataHandler(redisClient *redis.Client, mongoDB *mongo.Database, exchangeAPI interfaces.ExchangeAPI, logger zerolog.Logger, redisKeyPrefix string) *DataHandler {
	return &DataHandler{
		redisClient:    redisClient,
		mongoDB:        mongoDB,
		exchangeAPI:    exchangeAPI,
		logger:         logger.With().Str("handler", "data").Logger(),
		redisKeyPrefix: redisKeyPrefix,
	}
}

func (h *DataHandler) GetDirections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Get all direction keys from Redis
	keys, err := h.redisClient.Keys(ctx, fmt.Sprintf("%s:direction:*", h.redisKeyPrefix)).Result()
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to get direction keys from Redis")
		http.Error(w, "Failed to fetch directions", http.StatusInternalServerError)
		return
	}

	var directions []models.DirectionData
	for _, key := range keys {
		val, err := h.redisClient.Get(ctx, key).Result()
		if err != nil {
			h.logger.Warn().Str("key", key).Err(err).Msg("Failed to get direction data")
			continue
		}

		var direction models.DirectionData
		if err := json.Unmarshal([]byte(val), &direction); err != nil {
			h.logger.Warn().Str("key", key).Err(err).Msg("Failed to unmarshal direction data")
			continue
		}

		directions = append(directions, direction)
	}

	// Wrap in the format the frontend expects
	response := map[string]interface{}{
		"directions": directions,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

func (h *DataHandler) GetLiquidation(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	h.logger.Info().Msg("GetLiquidation endpoint called")

	// Get all liquidation keys from Redis
	keys, err := h.redisClient.Keys(ctx, fmt.Sprintf("%s:liquidation:*", h.redisKeyPrefix)).Result()
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to get liquidation keys from Redis")
		http.Error(w, "Failed to fetch liquidation data", http.StatusInternalServerError)
		return
	}

	var liquidations []models.LiquidationData
	for _, key := range keys {
		val, err := h.redisClient.Get(ctx, key).Result()
		if err != nil {
			h.logger.Warn().Str("key", key).Err(err).Msg("Failed to get liquidation data")
			continue
		}

		// Parse the complete Redis liquidation data structure
		var redisData struct {
			Symbol           string      `json:"symbol"`
			Direction        interface{} `json:"direction"`
			LiquidationZones []struct {
				Type            string  `json:"type"`
				High            float64 `json:"high"`
				Low             float64 `json:"low"`
				Confidence      float64 `json:"confidence"`
				SizePercent     float64 `json:"size_percent"`
				CandlesAnalyzed int     `json:"candles_analyzed"`
				LastPrice       float64 `json:"last_price"`
			} `json:"liquidation_zones"`
			Timestamp      string  `json:"timestamp"`
			Timeframe      string  `json:"timeframe"`
			ServiceVersion string  `json:"service_version"`
			CurrentPrice   float64 `json:"current_price"`
			NearestSupport *struct {
				Type        string  `json:"type"`
				Distance    float64 `json:"distance"`
				DistancePct float64 `json:"distance_pct"`
				ZoneLow     float64 `json:"zone_low"`
				ZoneHigh    float64 `json:"zone_high"`
			} `json:"nearest_support"`
			NearestResistance *struct {
				Type        string  `json:"type"`
				Distance    float64 `json:"distance"`
				DistancePct float64 `json:"distance_pct"`
				ZoneLow     float64 `json:"zone_low"`
				ZoneHigh    float64 `json:"zone_high"`
			} `json:"nearest_resistance"`
		}

		if err := json.Unmarshal([]byte(val), &redisData); err != nil {
			h.logger.Warn().Str("key", key).Err(err).Msg("Failed to unmarshal liquidation data")
			continue
		}

		// Convert zones to the expected format
		zones := make([]models.Zone, len(redisData.LiquidationZones))
		for i, zone := range redisData.LiquidationZones {
			zones[i] = models.Zone{
				Type: zone.Type,
				High: zone.High,
				Low:  zone.Low,
				// Map additional fields that frontend expects in LiquidationZone interface
				// Note: models.Zone might need to be extended to include these fields
			}
		}

		// Map to the expected format for liquidation page
		liquidation := models.LiquidationData{
			Symbol:    redisData.Symbol,
			Direction: redisData.Direction,
			Zones:     zones, // This will be serialized as "zones" but frontend expects "liquidation_zones"
		}

		// Parse timestamp if available
		if redisData.Timestamp != "" {
			if ts, err := time.Parse("2006-01-02T15:04:05.999999999", redisData.Timestamp); err == nil {
				liquidation.LastUpdated = ts
			}
		}

		liquidations = append(liquidations, liquidation)
	}

	// Build response with exact structure the frontend liquidation page expects
	response := map[string]interface{}{
		"liquidations": make([]map[string]interface{}, len(liquidations)),
	}

	for i, liquidation := range liquidations {
		// Create response matching frontend LiquidationData interface
		responseItem := map[string]interface{}{
			"symbol":            liquidation.Symbol,
			"direction":         liquidation.Direction,
			"liquidation_zones": liquidation.Zones, // Frontend expects "liquidation_zones", not "zones"
			"timestamp":         liquidation.LastUpdated.Format(time.RFC3339),
		}

		// Add fields from Redis if they exist
		val, err := h.redisClient.Get(ctx, fmt.Sprintf("%s:liquidation:%s", h.redisKeyPrefix, liquidation.Symbol)).Result()
		if err == nil {
			var redisData map[string]interface{}
			if json.Unmarshal([]byte(val), &redisData) == nil {
				// Add additional fields that frontend expects
				if timeframe, ok := redisData["timeframe"].(string); ok {
					responseItem["timeframe"] = timeframe
				}
				if serviceVersion, ok := redisData["service_version"].(string); ok {
					responseItem["service_version"] = serviceVersion
				}
				if currentPrice, ok := redisData["current_price"].(float64); ok {
					responseItem["current_price"] = currentPrice
				}
				if nearestSupport, ok := redisData["nearest_support"]; ok {
					responseItem["nearest_support"] = nearestSupport
				}
				if nearestResistance, ok := redisData["nearest_resistance"]; ok {
					responseItem["nearest_resistance"] = nearestResistance
				}
			}
		}

		response["liquidations"].([]map[string]interface{})[i] = responseItem
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

// GetCandles handles candles requests
func (h *DataHandler) GetCandles(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	symbol := vars["symbol"]
	h.logger.Info().Str("symbol", symbol).Msg("GetCandles endpoint called")

	// Parse query parameters
	timeframe := r.URL.Query().Get("timeframe")
	limitStr := r.URL.Query().Get("limit")

	if symbol == "" {
		http.Error(w, "Symbol is required", http.StatusBadRequest)
		return
	}

	if timeframe == "" {
		timeframe = "5m" // default
	}

	limit := 100 // default
	if limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	// Fetch candles from exchange
	candlesData, err := h.exchangeAPI.GetKlines(ctx, symbol, timeframe, limit)
	if err != nil {
		h.logger.Error().Err(err).Str("symbol", symbol).Str("timeframe", timeframe).Int("limit", limit).Msg("Failed to fetch candles")
		http.Error(w, "Failed to fetch candles", http.StatusInternalServerError)
		return
	}

	// Transform candles data for charting library
	// Frontend expects: timestamp in milliseconds, not Unix seconds
	candles := make([]map[string]interface{}, len(candlesData))
	for i, candle := range candlesData {
		candles[i] = map[string]interface{}{
			"timestamp": candle.Timestamp.Unix() * 1000, // Convert to milliseconds for frontend
			"open":      candle.Open,
			"high":      candle.High,
			"low":       candle.Low,
			"close":     candle.Close,
			"volume":    candle.Volume,
		}
	}

	// Fetch zones for this symbol from liquidation data
	liquidationKey := fmt.Sprintf("%s:liquidation:%s", h.redisKeyPrefix, symbol)
	val, err := h.redisClient.Get(ctx, liquidationKey).Result()
	var zones []map[string]interface{}

	if err == nil {
		// Parse liquidation data to extract zones
		var redisData struct {
			LiquidationZones []struct {
				Type        string  `json:"type"`
				High        float64 `json:"high"`
				Low         float64 `json:"low"`
				Strength    float64 `json:"strength"`
				SizePercent float64 `json:"size_percent"`
			} `json:"liquidation_zones"`
		}

		if json.Unmarshal([]byte(val), &redisData) == nil {
			zones = make([]map[string]interface{}, len(redisData.LiquidationZones))
			for i, zone := range redisData.LiquidationZones {
				zones[i] = map[string]interface{}{
					"id":           fmt.Sprintf("zone_%d", i),
					"type":         zone.Type,
					"high":         zone.High,
					"low":          zone.Low,
					"strength":     zone.Strength,
					"size_percent": zone.SizePercent,
				}
			}
		}
	}

	// Wrap in the format the frontend expects
	response := map[string]interface{}{
		"symbol":          symbol,
		"candles":         candles,
		"zones":           zones, // Include zones data for this symbol
		"locked":          false,
		"manual_override": false,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode candles response")
	}
}

func (h *DataHandler) GetTrades(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Parse query parameters
	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")
	symbol := r.URL.Query().Get("symbol")
	direction := r.URL.Query().Get("direction")
	patternType := r.URL.Query().Get("pattern_type")
	positionStatus := r.URL.Query().Get("position_status")

	limit := 20
	if limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	offset := 0
	if offsetStr != "" {
		if parsed, err := strconv.Atoi(offsetStr); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	// Build filter
	filter := bson.M{}
	if symbol != "" {
		filter["symbol"] = bson.M{"$regex": symbol, "$options": "i"}
	}
	if direction != "" {
		filter["direction"] = direction
	}
	if patternType != "" {
		filter["pattern_type"] = patternType
	}
	if positionStatus != "" {
		if positionStatus == "open" {
			filter["position_status"] = bson.M{"$nin": []string{"win", "loss"}}
		} else {
			filter["position_status"] = positionStatus
		}
	}

	collection := h.mongoDB.Collection("orders")

	// Get total count
	totalCount, err := collection.CountDocuments(ctx, filter)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to count documents")
		http.Error(w, "Failed to count trades", http.StatusInternalServerError)
		return
	}

	// Aggregation pipeline with computed fields
	pipeline := []bson.M{
		{"$match": filter},
		{
			"$addFields": bson.M{
				"order_type": bson.M{
					"$cond": bson.M{
						"if":   bson.M{"$ne": []interface{}{"$entry_price", "$market_price"}},
						"then": "limit",
						"else": "market",
					},
				},
				"risk_reward_ratio": bson.M{
					"$cond": bson.M{
						"if": bson.M{"$and": []interface{}{
							bson.M{"$ne": []interface{}{"$sl_price", nil}},
							bson.M{"$ne": []interface{}{"$tp_price", nil}},
							bson.M{"$ne": []interface{}{"$entry_price", nil}},
						}},
						"then": bson.M{
							"$abs": bson.M{
								"$divide": []interface{}{
									bson.M{"$subtract": []interface{}{"$tp_price", "$entry_price"}},
									bson.M{"$subtract": []interface{}{"$sl_price", "$entry_price"}},
								},
							},
						},
						"else": 0,
					},
				},
				"pnl_usd": bson.M{
					"$switch": bson.M{
						"branches": []bson.M{
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "win"}},
								"then": bson.M{
									"$cond": bson.M{
										"if":   bson.M{"$eq": []interface{}{"$direction", "long"}},
										"then": bson.M{"$multiply": []interface{}{bson.M{"$subtract": []interface{}{"$tp_price", "$entry_price"}}, "$quantity"}},
										"else": bson.M{"$multiply": []interface{}{bson.M{"$subtract": []interface{}{"$entry_price", "$tp_price"}}, "$quantity"}},
									},
								},
							},
							{
								"case": bson.M{"$eq": []interface{}{"$position_status", "loss"}},
								"then": bson.M{
									"$cond": bson.M{
										"if":   bson.M{"$eq": []interface{}{"$direction", "long"}},
										"then": bson.M{"$multiply": []interface{}{bson.M{"$subtract": []interface{}{"$sl_price", "$entry_price"}}, "$quantity"}},
										"else": bson.M{"$multiply": []interface{}{bson.M{"$subtract": []interface{}{"$entry_price", "$sl_price"}}, "$quantity"}},
									},
								},
							},
						},
						"default": nil,
					},
				},
			},
		},
		{"$sort": bson.M{"timestamp": -1}},
		{"$skip": offset},
		{"$limit": limit},
	}

	cursor, err := collection.Aggregate(ctx, pipeline)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to aggregate trades")
		http.Error(w, "Failed to fetch trades", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var trades []models.TradeRecord
	if err = cursor.All(ctx, &trades); err != nil {
		h.logger.Error().Err(err).Msg("Failed to decode trades")
		http.Error(w, "Failed to decode trades", http.StatusInternalServerError)
		return
	}

	response := models.TradesResponse{
		Trades:     trades,
		TotalCount: int(totalCount),
		Page:       (offset / limit) + 1,
		Limit:      limit,
		HasMore:    offset+limit < int(totalCount),
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

func (h *DataHandler) GetSignals(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Parse query parameters
	limitStr := r.URL.Query().Get("limit")
	offsetStr := r.URL.Query().Get("offset")

	limit := 50
	if limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	offset := 0
	if offsetStr != "" {
		if parsed, err := strconv.Atoi(offsetStr); err == nil && parsed >= 0 {
			offset = parsed
		}
	}

	collection := h.mongoDB.Collection("signals")

	// Get total count
	totalCount, err := collection.CountDocuments(ctx, bson.M{})
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to count signals")
		http.Error(w, "Failed to count signals", http.StatusInternalServerError)
		return
	}

	opts := options.Find()
	opts.SetSort(bson.D{bson.E{Key: "timestamp", Value: -1}})
	opts.SetSkip(int64(offset))
	opts.SetLimit(int64(limit))

	cursor, err := collection.Find(ctx, bson.M{}, opts)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to find signals")
		http.Error(w, "Failed to fetch signals", http.StatusInternalServerError)
		return
	}
	defer cursor.Close(ctx)

	var signals []models.SignalRecord
	if err = cursor.All(ctx, &signals); err != nil {
		h.logger.Error().Err(err).Msg("Failed to decode signals")
		http.Error(w, "Failed to decode signals", http.StatusInternalServerError)
		return
	}

	// Format response to match frontend expectations
	response := map[string]interface{}{
		"success": true,
		"signals": signals,
		"total":   int(totalCount),
		"limit":   limit,
		"offset":  offset,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}

func (h *DataHandler) DeleteSignal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	vars := mux.Vars(r)
	signalID := vars["id"]

	if signalID == "" {
		http.Error(w, "Signal ID is required", http.StatusBadRequest)
		return
	}

	collection := h.mongoDB.Collection("signals")

	// Convert string ID to ObjectID
	objID, err := parseObjectID(signalID)
	if err != nil {
		http.Error(w, "Invalid signal ID format", http.StatusBadRequest)
		return
	}

	result, err := collection.DeleteOne(ctx, bson.M{"_id": objID})
	if err != nil {
		h.logger.Error().Err(err).Str("signal_id", signalID).Msg("Failed to delete signal")
		http.Error(w, "Failed to delete signal", http.StatusInternalServerError)
		return
	}

	if result.DeletedCount == 0 {
		http.Error(w, "Signal not found", http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"success": true,
		"message": fmt.Sprintf("Signal %s deleted successfully", signalID),
	})
}

// Helper function to parse ObjectID
func parseObjectID(id string) (primitive.ObjectID, error) {
	return primitive.ObjectIDFromHex(id)
}

// GetBalance returns account balance from CoinDCX API
func (h *DataHandler) GetBalance(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	// Call CoinDCX API to get actual account balance
	wallets, err := h.exchangeAPI.GetFuturesWallets(ctx)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to fetch wallets from CoinDCX")
		http.Error(w, "Failed to fetch balance", http.StatusInternalServerError)
		return
	}

	// Log raw response for debugging
	h.logger.Debug().Interface("raw_wallets", wallets).Msg("Raw CoinDCX wallets response")

	// Convert the CoinDCX wallet response to our expected format
	var balanceData []map[string]interface{}

	for _, wallet := range wallets {
		// Only include USDT wallets
		currencyShortName, ok := wallet["currency_short_name"].(string)
		if !ok || currencyShortName != "USDT" {
			continue // Skip non-USDT wallets
		}

		// Log the wallet for debugging
		h.logger.Debug().Interface("wallet", wallet).Msg("Processing USDT wallet")

		// Check if this wallet has locked balance (futures wallet)
		lockedFloat := 0.0
		if val, ok := wallet["locked_balance"]; ok && val != nil {
			if str, ok := val.(string); ok {
				if f, err := strconv.ParseFloat(str, 64); err == nil {
					lockedFloat = f
				}
			} else if num, ok := val.(float64); ok {
				lockedFloat = num
			}
		}

		// Only return the main futures wallet (the one with locked balance)
		if lockedFloat <= 0 {
			continue // Skip wallets without locked balance (dust wallets)
		}

		// Extract balance fields from CoinDCX response
		availableFloat := 0.0 // CoinDCX "balance" is actually available balance
		if val, ok := wallet["balance"]; ok && val != nil {
			if str, ok := val.(string); ok {
				if f, parseErr := strconv.ParseFloat(str, 64); parseErr == nil {
					availableFloat = f
				}
			} else if num, ok := val.(float64); ok {
				availableFloat = num
			}
		}

		h.logger.Debug().Float64("availableFloat", availableFloat).Msg("Extracted available balance")

		// Calculate total balance = available + locked
		totalBalance := availableFloat + lockedFloat

		h.logger.Debug().Float64("totalBalance", totalBalance).Msg("Calculated total balance")

		balanceItem := map[string]interface{}{
			"currency_short_name": "USDT",
			"balance":             fmt.Sprintf("%.8f", totalBalance),   // Total = Available + Locked
			"available_balance":   fmt.Sprintf("%.8f", availableFloat), // CoinDCX "balance" field
			"locked_balance":      fmt.Sprintf("%.8f", lockedFloat),    // CoinDCX "locked_balance" field
		}
		balanceData = append(balanceData, balanceItem)

		// Only return the first (and main) futures wallet
		break
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(balanceData); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode balance response")
	}
}

// SyncTrades handles trade synchronization requests
func (h *DataHandler) SyncTrades(w http.ResponseWriter, r *http.Request) {
	// Return mock response - actual sync would be handled by external process
	response := map[string]interface{}{
		"success": false,
		"message": "Auto-sync disabled. Use manual Python script (index.py)",
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode sync response")
		http.Error(w, "Internal server error", http.StatusInternalServerError)
	}
}

// UpdateZones handles PUT requests to update liquidation zones for a symbol
func (h *DataHandler) UpdateZones(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	vars := mux.Vars(r)
	symbol := vars["symbol"]

	if symbol == "" {
		http.Error(w, "Symbol is required", http.StatusBadRequest)
		return
	}

	h.logger.Info().Str("symbol", symbol).Msg("UpdateZones endpoint called")

	// Parse the request body
	var updateRequest struct {
		Zones []struct {
			Type        string  `json:"type"`
			High        float64 `json:"high"`
			Low         float64 `json:"low"`
			Strength    float64 `json:"strength,omitempty"`
			SizePercent float64 `json:"size_percent,omitempty"`
		} `json:"zones"`
		Locked         bool `json:"locked,omitempty"`
		ManualOverride bool `json:"manual_override,omitempty"`
	}

	if err := json.NewDecoder(r.Body).Decode(&updateRequest); err != nil {
		h.logger.Error().Err(err).Msg("Failed to decode update request")
		http.Error(w, "Invalid JSON payload", http.StatusBadRequest)
		return
	}

	// Get the current liquidation data from Redis to preserve other fields
	liquidationKey := fmt.Sprintf("%s:liquidation:%s", h.redisKeyPrefix, symbol)
	existingData, err := h.redisClient.Get(ctx, liquidationKey).Result()

	var liquidationData map[string]interface{}
	if err == nil {
		// Parse existing data
		if json.Unmarshal([]byte(existingData), &liquidationData) != nil {
			// If we can't parse existing data, create new structure
			liquidationData = make(map[string]interface{})
		}
	} else {
		// No existing data, create new structure
		liquidationData = make(map[string]interface{})
	}

	// Update the liquidation zones with new data
	zones := make([]map[string]interface{}, len(updateRequest.Zones))
	for i, zone := range updateRequest.Zones {
		zones[i] = map[string]interface{}{
			"type":         zone.Type,
			"high":         zone.High,
			"low":          zone.Low,
			"strength":     zone.Strength,
			"size_percent": zone.SizePercent,
			"confidence":   1.0, // Default confidence for manually edited zones
		}
	}

	// Preserve existing fields and update zones
	liquidationData["symbol"] = symbol
	liquidationData["liquidation_zones"] = zones
	liquidationData["timestamp"] = time.Now().Format("2006-01-02T15:04:05.999999999")
	liquidationData["service_version"] = "manual_override_v1.0"
	liquidationData["locked"] = updateRequest.Locked
	liquidationData["manual_override"] = updateRequest.ManualOverride

	// If direction is not set, try to infer it from zone types
	if _, hasDirection := liquidationData["direction"]; !hasDirection {
		// Simple heuristic: if we have resistance zones, likely bearish; if support zones, likely bullish
		direction := "unknown"
		if len(zones) > 0 {
			zoneType := zones[0]["type"].(string)
			switch zoneType {
			case "resistance":
				direction = "bearish"
			case "support":
				direction = "bullish"
			default:
				direction = "unknown"
			}
		}
		liquidationData["direction"] = direction
	}

	// Serialize and save to Redis
	updatedDataJSON, err := json.Marshal(liquidationData)
	if err != nil {
		h.logger.Error().Err(err).Msg("Failed to marshal updated liquidation data")
		http.Error(w, "Failed to save zones", http.StatusInternalServerError)
		return
	}

	// Save to Redis with appropriate TTL (24 hours for manual overrides)
	ttl := 24 * time.Hour
	if err := h.redisClient.Set(ctx, liquidationKey, updatedDataJSON, ttl).Err(); err != nil {
		h.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to save updated zones to Redis")
		http.Error(w, "Failed to save zones", http.StatusInternalServerError)
		return
	}

	h.logger.Info().
		Str("symbol", symbol).
		Int("zones_count", len(zones)).
		Bool("locked", updateRequest.Locked).
		Bool("manual_override", updateRequest.ManualOverride).
		Msg("Successfully updated liquidation zones")

	// Return success response
	response := map[string]interface{}{
		"success":         true,
		"message":         fmt.Sprintf("Successfully updated %d zones for %s", len(zones), symbol),
		"symbol":          symbol,
		"zones":           zones,
		"locked":          updateRequest.Locked,
		"manual_override": updateRequest.ManualOverride,
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
	}
}
