package handlers

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// API holds dependencies for API handlers.
type API struct {
	coindcx *exchange.CoinDCXAPI
	redis   *repository.RedisRepository
	symbols []string
}

// NewAPI creates a new API handlers instance.
func NewAPI(coindcx *exchange.CoinDCXAPI, redis *repository.RedisRepository, symbols []string) *API {
	return &API{
		coindcx: coindcx,
		redis:   redis,
		symbols: symbols,
	}
}

// Candles fetches candlestick data for charts.
func (h *API) Candles(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	timeframe := r.URL.Query().Get("timeframe")
	limitStr := r.URL.Query().Get("limit")

	if symbol == "" {
		symbol = "BTCUSDT"
	}
	if timeframe == "" {
		timeframe = "15m"
	}

	limit := 300
	if limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 3000 {
			limit = parsed
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	candles, err := h.coindcx.GetKlines(ctx, symbol, timeframe, limit)
	if err != nil {
		log.Printf("Failed to fetch candles for %s %s: %v", symbol, timeframe, err)
		Empty(w)
		return
	}

	// Convert to chart format
	result := make([]map[string]interface{}, 0, len(candles))
	for _, c := range candles {
		result = append(result, map[string]interface{}{
			"time":  c.Timestamp.Unix(),
			"open":  c.Open,
			"high":  c.High,
			"low":   c.Low,
			"close": c.Close,
		})
	}

	OK(w, result)
}

// Liquidation fetches liquidation zones for chart overlay.
func (h *API) Liquidation(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "BTCUSDT"
	}

	data := h.fetchLiquidationData(symbol)
	if data == nil {
		Empty(w)
		return
	}

	OK(w, convertToChartZones(data))
}

// AllLiquidation fetches liquidation data for all symbols with watchlist status.
func (h *API) AllLiquidation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Fetch all liquidation data
	pattern := h.redis.BuildKey("coindcx", "liquidation", "*")
	keys, err := h.redis.Keys(ctx, pattern)
	if err != nil {
		log.Printf("Failed to get liquidation keys: %v", err)
		Empty(w)
		return
	}

	// Fetch all watchlist keys to check which symbols have active zones
	// Watchlist keys are stored with exchange prefix: smc_go:coindcx:watchlist:SYMBOL
	watchlistPattern := h.redis.BuildKey("coindcx", "watchlist", "*")
	watchlistKeys, _ := h.redis.Keys(ctx, watchlistPattern)
	watchlistSymbols := make(map[string]bool)
	for _, key := range watchlistKeys {
		// Extract symbol from key (format: prefix:coindcx:watchlist:SYMBOL)
		parts := strings.Split(key, ":")
		if len(parts) >= 1 {
			watchlistSymbols[parts[len(parts)-1]] = true
		}
	}

	type LiquidationWithWatchlist struct {
		models.LiquidationCacheData
		HasWatchlist bool `json:"has_watchlist"`
	}

	results := make([]LiquidationWithWatchlist, 0, len(keys))
	for _, key := range keys {
		data, err := h.redis.Get(ctx, key)
		if err != nil || data == "" {
			continue
		}

		var item models.LiquidationCacheData
		if err := json.Unmarshal([]byte(data), &item); err != nil {
			continue
		}

		results = append(results, LiquidationWithWatchlist{
			LiquidationCacheData: item,
			HasWatchlist:         watchlistSymbols[item.Symbol],
		})
	}

	OK(w, results)
}

// Positions fetches open positions for chart display.
func (h *API) Positions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	positions, err := h.coindcx.GetOpenPositions(ctx)
	if err != nil {
		log.Printf("Failed to fetch positions: %v", err)
		Empty(w)
		return
	}

	OK(w, positions)
}

// Watchlist fetches watchlist data for chart overlay.
func (h *API) Watchlist(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		OK(w, models.WatchlistCacheData{})
		return
	}

	data := h.fetchWatchlistData(symbol)
	if data == nil {
		OK(w, models.WatchlistCacheData{})
		return
	}

	OK(w, data)
}

// AccountBalance fetches account balance from CoinDCX.
func (h *API) AccountBalance(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	balance, err := h.coindcx.GetCrossMarginDetails(ctx)
	if err != nil {
		Error(w, http.StatusInternalServerError, err.Error())
		return
	}

	OK(w, balance)
}

// Ticker fetches real-time futures prices.
func (h *API) Ticker(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	prices, err := h.coindcx.GetAllTickers(ctx)
	if err != nil {
		log.Printf("Failed to fetch ticker: %v", err)
		OK(w, map[string]float64{})
		return
	}

	OK(w, prices)
}

// Symbols returns configured trading symbols.
func (h *API) Symbols(w http.ResponseWriter, r *http.Request) {
	OK(w, h.symbols)
}

// ActiveTrades returns active trades from Redis.
func (h *API) ActiveTrades(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()

	pattern := h.redis.BuildKey("coindcx", "trade", "*")
	keys, err := h.redis.Keys(ctx, pattern)
	if err != nil {
		log.Printf("Failed to get trade keys: %v", err)
		Empty(w)
		return
	}

	trades := make([]models.Trade, 0, len(keys))
	for _, key := range keys {
		data, err := h.redis.Get(ctx, key)
		if err != nil || data == "" {
			continue
		}

		var trade models.Trade
		if err := json.Unmarshal([]byte(data), &trade); err != nil {
			continue
		}
		trades = append(trades, trade)
	}

	symbolFilter := r.URL.Query().Get("symbol")
	sideFilter := r.URL.Query().Get("side")

	OK(w, filterTrades(trades, symbolFilter, sideFilter))
}

// TradeHistory fetches and calculates PnL for completed trades.
func (h *API) TradeHistory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	allOrders := h.fetchAllOrders(ctx, 5)
	if len(allOrders) == 0 {
		Empty(w)
		return
	}

	trades := matchOrdersToTrades(allOrders, h.coindcx)
	sortTradesByExitTime(trades)

	OK(w, trades)
}

func (h *API) fetchLiquidationData(symbol string) *models.LiquidationCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := h.redis.BuildKey("coindcx", "liquidation", symbol)
	data, err := h.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.LiquidationCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

func (h *API) fetchWatchlistData(symbol string) *models.WatchlistCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := h.redis.BuildKey("coindcx", "watchlist", symbol)
	data, err := h.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.WatchlistCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

// LiquidationZone represents a zone for chart display.
type LiquidationZone struct {
	Price float64 `json:"price"`
	Low   float64 `json:"low,omitempty"`
	High  float64 `json:"high,omitempty"`
	Side  string  `json:"side"`
	Type  string  `json:"type"`
}

func convertToChartZones(data *models.LiquidationCacheData) []LiquidationZone {
	zones := make([]LiquidationZone, 0)

	// Parse POIZones which can be interface{}
	if data.POIZones != nil {
		if zonesSlice, ok := data.POIZones.([]interface{}); ok {
			for _, z := range zonesSlice {
				if zoneMap, ok := z.(map[string]interface{}); ok {
					low := GetFloat(zoneMap, "low")
					high := GetFloat(zoneMap, "high")
					zoneType := GetString(zoneMap, "type")

					side := "sell"
					if strings.Contains(strings.ToLower(zoneType), "support") {
						side = "buy"
					}

					zones = append(zones, LiquidationZone{
						Price: (low + high) / 2,
						Low:   low,
						High:  high,
						Side:  side,
						Type:  zoneType,
					})
				}
			}
		}
	}

	// Add liquidity targets
	if data.LiquidityTargets != nil {
		for _, t := range data.LiquidityTargets.SellSideLiquidity {
			zones = append(zones, LiquidationZone{
				Price: t.Price,
				Side:  "sell",
				Type:  "liquidity_target",
			})
		}
		for _, t := range data.LiquidityTargets.BuySideLiquidity {
			zones = append(zones, LiquidationZone{
				Price: t.Price,
				Side:  "buy",
				Type:  "liquidity_target",
			})
		}
	}

	return zones
}

func filterTrades(trades []models.Trade, symbol, side string) []models.Trade {
	if symbol == "" && side == "" {
		return trades
	}

	filtered := make([]models.Trade, 0)
	for _, t := range trades {
		if symbol != "" && t.Symbol != symbol {
			continue
		}
		if side != "" && !strings.EqualFold(t.Side, side) && !strings.EqualFold(t.Direction, side) {
			continue
		}
		filtered = append(filtered, t)
	}
	return filtered
}

func (h *API) fetchAllOrders(ctx context.Context, maxPages int) []map[string]interface{} {
	var allOrders []map[string]interface{}

	for page := 1; page <= maxPages; page++ {
		orders, err := h.coindcx.GetFuturesOrders(ctx, "filled", "", page, 100)
		if err != nil {
			log.Printf("Failed to fetch orders page %d: %v", page, err)
			break
		}

		if len(orders) == 0 {
			break
		}

		// Use Raw field which contains all original data
		for _, o := range orders {
			if o.Raw != nil {
				allOrders = append(allOrders, o.Raw)
			}
		}

		if len(orders) < 100 {
			break
		}
	}

	return allOrders
}

// TradeHistory represents a completed trade with PnL.
type TradeHistory struct {
	Pair       string  `json:"pair"`
	Symbol     string  `json:"symbol"`
	Side       string  `json:"side"`
	EntryPrice float64 `json:"entry_price"`
	ExitPrice  float64 `json:"exit_price"`
	Quantity   float64 `json:"quantity"`
	EntryValue float64 `json:"entry_value"`
	ExitValue  float64 `json:"exit_value"`
	PnL        float64 `json:"pnl"`
	PnLPercent float64 `json:"pnl_percent"`
	Fees       float64 `json:"fees"`
	NetPnL     float64 `json:"net_pnl"`
	Result     string  `json:"result"`
	ExitReason string  `json:"exit_reason"`
	EntryTime  int64   `json:"entry_time"`
	ExitTime   int64   `json:"exit_time"`
	Duration   string  `json:"duration"`
}

func matchOrdersToTrades(orders []map[string]interface{}, api *exchange.CoinDCXAPI) []TradeHistory {
	pairOrders := groupOrdersByPair(orders)
	var trades []TradeHistory

	for pair, pairOrderList := range pairOrders {
		entries, exits := separateEntryExitOrders(pairOrderList)
		pairTrades := matchPairOrders(pair, entries, exits, api)
		trades = append(trades, pairTrades...)
	}

	return trades
}

func groupOrdersByPair(orders []map[string]interface{}) map[string][]map[string]interface{} {
	grouped := make(map[string][]map[string]interface{})
	for _, order := range orders {
		pair := GetString(order, "pair")
		grouped[pair] = append(grouped[pair], order)
	}
	return grouped
}

func separateEntryExitOrders(orders []map[string]interface{}) (entries, exits []map[string]interface{}) {
	for _, o := range orders {
		stage := GetString(o, "stage")
		category := GetString(o, "order_category")

		if stage == "tpsl_exit" || stage == "exit" || category == "complete_tpsl" {
			exits = append(exits, o)
		} else if stage == "default" || stage == "" {
			entries = append(entries, o)
		}
	}
	return
}

func matchPairOrders(pair string, entries, exits []map[string]interface{}, api *exchange.CoinDCXAPI) []TradeHistory {
	var trades []TradeHistory

	for _, exit := range exits {
		exitQty := GetFloat(exit, "total_quantity")
		exitPrice := GetFloat(exit, "avg_price")
		exitSide := GetString(exit, "side")
		exitTime := GetInt64(exit, "updated_at")
		exitFee := GetFloat(exit, "fee_amount")

		for i, entry := range entries {
			entryQty := GetFloat(entry, "total_quantity")
			entrySide := GetString(entry, "side")

			if entryQty != exitQty || entrySide == exitSide {
				continue
			}

			trade := buildTradeHistory(pair, entry, exit, entrySide, entryQty, exitPrice, exitTime, exitFee, api)
			trades = append(trades, trade)

			entries = append(entries[:i], entries[i+1:]...)
			break
		}
	}

	return trades
}

func buildTradeHistory(pair string, entry, exit map[string]interface{}, entrySide string, qty, exitPrice float64, exitTime int64, exitFee float64, api *exchange.CoinDCXAPI) TradeHistory {
	entryPrice := GetFloat(entry, "avg_price")
	entryTime := GetInt64(entry, "created_at")
	entryFee := GetFloat(entry, "fee_amount")

	var pnl float64
	var side string
	if entrySide == "buy" {
		side = "LONG"
		pnl = (exitPrice - entryPrice) * qty
	} else {
		side = "SHORT"
		pnl = (entryPrice - exitPrice) * qty
	}

	entryValue := entryPrice * qty
	exitValue := exitPrice * qty
	totalFees := entryFee + exitFee
	netPnL := pnl - totalFees

	pnlPercent := 0.0
	if entryValue > 0 {
		pnlPercent = (pnl / entryValue) * 100
	}

	result := "WIN"
	if netPnL < 0 {
		result = "LOSS"
	}

	return TradeHistory{
		Pair:       pair,
		Symbol:     api.ConvertPairToSymbol(pair),
		Side:       side,
		EntryPrice: entryPrice,
		ExitPrice:  exitPrice,
		Quantity:   qty,
		EntryValue: entryValue,
		ExitValue:  exitValue,
		PnL:        pnl,
		PnLPercent: pnlPercent,
		Fees:       totalFees,
		NetPnL:     netPnL,
		Result:     result,
		ExitReason: determineExitReason(exit, side, entryPrice, exitPrice),
		EntryTime:  entryTime,
		ExitTime:   exitTime,
		Duration:   FormatDuration(exitTime - entryTime),
	}
}

func determineExitReason(exit map[string]interface{}, side string, entryPrice, exitPrice float64) string {
	category := GetString(exit, "order_category")
	if category != "complete_tpsl" {
		return "Manual"
	}

	stage := GetString(exit, "stage")
	if stage != "tpsl_exit" {
		return "Manual"
	}

	isProfit := (side == "LONG" && exitPrice > entryPrice) || (side == "SHORT" && exitPrice < entryPrice)
	if isProfit {
		return "Take Profit"
	}
	return "Stop Loss"
}

func sortTradesByExitTime(trades []TradeHistory) {
	sort.Slice(trades, func(i, j int) bool {
		return trades[i].ExitTime > trades[j].ExitTime
	})
}

// MarketPrecision returns the price precision for a symbol.
func (h *API) MarketPrecision(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		Error(w, http.StatusBadRequest, "symbol is required")
		return
	}

	precision := h.coindcx.GetPricePrecision(symbol)

	OK(w, map[string]interface{}{
		"symbol":    symbol,
		"precision": precision,
	})
}

// SwingPoints fetches swing points data including external highs/lows for chart overlay.
func (h *API) SwingPoints(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		OK(w, nil)
		return
	}

	data := h.fetchDirectionData(symbol)
	if data == nil {
		OK(w, nil)
		return
	}

	OK(w, data)
}

func (h *API) fetchDirectionData(symbol string) *models.DirectionCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Direction service uses exchange-specific prefix: smc_go:coindcx:direction:SYMBOL
	// Server redis uses smc_go prefix, so we need to add coindcx manually
	key := h.redis.BuildKey("coindcx", "direction", symbol)
	data, err := h.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.DirectionCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}
