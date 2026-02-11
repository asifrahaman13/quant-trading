package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"

	"github.com/redis/go-redis/v9"
	"github.com/gorilla/mux"
	"github.com/rs/zerolog"
	"go.mongodb.org/mongo-driver/bson"
	"go.mongodb.org/mongo-driver/mongo"
	"go.mongodb.org/mongo-driver/mongo/options"
	"go.mongodb.org/mongo-driver/bson/primitive"

	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/services/chart/models"
)

type DataHandler struct {
	redisClient *redis.Client
	mongoDB     *mongo.Database
	coinDCXAPI  *exchange.CoinDCXAPI
	logger      zerolog.Logger
}

func NewDataHandler(redisClient *redis.Client, mongoDB *mongo.Database, coinDCXAPI *exchange.CoinDCXAPI, logger zerolog.Logger) *DataHandler {
	return &DataHandler{
		redisClient: redisClient,
		mongoDB:     mongoDB,
		coinDCXAPI:  coinDCXAPI,
		logger:      logger.With().Str("handler", "data").Logger(),
	}
}

func (h *DataHandler) GetDirections(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	
	// Get all direction keys from Redis
	keys, err := h.redisClient.Keys(ctx, "smc_go:direction:*").Result()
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
	
	// Get all liquidation keys from Redis
	keys, err := h.redisClient.Keys(ctx, "smc_go:liquidation:*").Result()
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

		var liquidation models.LiquidationData
		if err := json.Unmarshal([]byte(val), &liquidation); err != nil {
			h.logger.Warn().Str("key", key).Err(err).Msg("Failed to unmarshal liquidation data")
			continue
		}

		liquidations = append(liquidations, liquidation)
	}

	// Wrap in the format the frontend expects
	response := map[string]interface{}{
		"liquidations": liquidations,
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(response); err != nil {
		h.logger.Error().Err(err).Msg("Failed to encode response")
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
	opts.SetSort(bson.D{{"timestamp", -1}})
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
	wallets, err := h.coinDCXAPI.GetFuturesWallets(ctx)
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
		availableFloat := 0.0  // CoinDCX "balance" is actually available balance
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
			"balance":             fmt.Sprintf("%.8f", totalBalance),     // Total = Available + Locked
			"available_balance":   fmt.Sprintf("%.8f", availableFloat),  // CoinDCX "balance" field
			"locked_balance":      fmt.Sprintf("%.8f", lockedFloat),     // CoinDCX "locked_balance" field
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