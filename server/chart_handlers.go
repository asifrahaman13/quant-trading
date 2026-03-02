package main

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
	"gopkg.in/yaml.v3"
)

// ChartCandle represents a candle for the chart API.
type ChartCandle struct {
	Time  int64   `json:"time"`
	Open  float64 `json:"open"`
	High  float64 `json:"high"`
	Low   float64 `json:"low"`
	Close float64 `json:"close"`
}

// LiquidationZone represents a liquidation zone for the chart.
type LiquidationZone struct {
	Price float64 `json:"price"`
	Side  string  `json:"side"` // "buy" or "sell"
	Type  string  `json:"type"` // "swing_high", "swing_low", etc.
	Low   float64 `json:"low,omitempty"`
	High  float64 `json:"high,omitempty"`
}

// LiquidationCacheData represents the full liquidation data from Redis.
type LiquidationCacheData struct {
	Symbol            string                `json:"symbol"`
	Direction         interface{}           `json:"direction"`
	Timestamp         string                `json:"timestamp"`
	Timeframe         string                `json:"timeframe"`
	LiquidationZones  []LiquidationZoneData `json:"liquidation_zones"`
	CurrentPrice      float64               `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistanceData     `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistanceData     `json:"nearest_resistance,omitempty"`
	LiquidityTargets  *LiquidityTargetsData `json:"liquidity_targets,omitempty"`
}

// LiquidationZoneData represents a single zone from Redis.
type LiquidationZoneData struct {
	Low       float64 `json:"low"`
	High      float64 `json:"high"`
	Type      string  `json:"type"`
	Direction string  `json:"direction"`
}

// ZoneDistanceData represents distance to nearest zone.
type ZoneDistanceData struct {
	Type            string  `json:"type"`
	Distance        float64 `json:"distance"`
	DistancePercent float64 `json:"distance_pct"`
	ZoneLow         float64 `json:"zone_low"`
	ZoneHigh        float64 `json:"zone_high"`
}

// LiquidityTargetsData represents liquidity targets.
type LiquidityTargetsData struct {
	SellSideLiquidity []LiquidityTargetData `json:"sell_side_liquidity,omitempty"`
	BuySideLiquidity  []LiquidityTargetData `json:"buy_side_liquidity,omitempty"`
}

// LiquidityTargetData represents a single liquidity target.
type LiquidityTargetData struct {
	Price       float64 `json:"price"`
	DistancePct float64 `json:"distance_pct"`
}

// HandleChartCandles fetches candles from CoinDCX public API.
func (s *Server) HandleChartCandles(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	timeframe := r.URL.Query().Get("timeframe")

	if symbol == "" {
		symbol = "BTCUSDT"
	}
	if timeframe == "" {
		timeframe = "15m"
	}

	// Convert symbol to CoinDCX pair format
	pair := convertSymbolToPair(symbol)

	// Convert timeframe to resolution
	resolution := map[string]string{
		"1m": "1", "5m": "5", "15m": "15", "30m": "30",
		"1h": "60", "2h": "120", "4h": "240", "1d": "1D", "1w": "1W",
	}[timeframe]
	if resolution == "" {
		resolution = "15"
	}

	// Calculate time range (last 500 candles)
	limit := 500
	endTime := time.Now().Unix()
	intervalMinutes := map[string]int{
		"1m": 1, "5m": 5, "15m": 15, "30m": 30,
		"1h": 60, "2h": 120, "4h": 240, "1d": 1440, "1w": 10080,
	}[timeframe]
	if intervalMinutes == 0 {
		intervalMinutes = 15
	}
	startTime := endTime - int64(limit*intervalMinutes*60)

	// Fetch from CoinDCX public API
	url := fmt.Sprintf("https://public.coindcx.com/market_data/candlesticks?pair=%s&from=%d&to=%d&resolution=%s&pcode=f",
		pair, startTime, endTime, resolution)

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		http.Error(w, "Failed to create request", http.StatusInternalServerError)
		return
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		http.Error(w, "Failed to fetch candles: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		http.Error(w, "CoinDCX API error: "+resp.Status, http.StatusBadGateway)
		return
	}

	var apiResp struct {
		Status string `json:"s"`
		Data   []struct {
			Time   int64   `json:"time"`
			Open   float64 `json:"open"`
			High   float64 `json:"high"`
			Low    float64 `json:"low"`
			Close  float64 `json:"close"`
			Volume float64 `json:"volume"`
		} `json:"data"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		http.Error(w, "Failed to parse response", http.StatusInternalServerError)
		return
	}

	// Convert to chart format (time in seconds for lightweight-charts)
	candles := make([]ChartCandle, 0, len(apiResp.Data))
	for _, c := range apiResp.Data {
		// CoinDCX returns time in milliseconds
		timeSeconds := c.Time
		if timeSeconds > 1_000_000_000_000 {
			timeSeconds = c.Time / 1000
		}
		candles = append(candles, ChartCandle{
			Time:  timeSeconds,
			Open:  c.Open,
			High:  c.High,
			Low:   c.Low,
			Close: c.Close,
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(candles)
}

// HandleChartLiquidation fetches liquidation zones from Redis.
func (s *Server) HandleChartLiquidation(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "BTCUSDT"
	}

	data := fetchLiquidationDataFromRedis(symbol)
	if data == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]LiquidationZone{})
		return
	}

	// Convert to chart zones format
	var zones []LiquidationZone
	for _, z := range data.LiquidationZones {
		side := "sell"
		if strings.Contains(strings.ToLower(z.Type), "support") {
			side = "buy"
		}
		zones = append(zones, LiquidationZone{
			Price: (z.Low + z.High) / 2,
			Low:   z.Low,
			High:  z.High,
			Side:  side,
			Type:  z.Type,
		})
	}

	// Also add liquidity targets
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

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(zones)
}

// getRedisClient creates a Redis client.
func getRedisClient() *redis.Client {
	host := os.Getenv("REDIS_HOST")
	if host == "" {
		host = "localhost"
	}
	port := os.Getenv("REDIS_PORT")
	if port == "" {
		port = "6379"
	}
	password := os.Getenv("REDIS_PASSWORD")
	useTLS := os.Getenv("REDIS_TLS") == "true"

	db := 0
	if dbStr := os.Getenv("REDIS_DB"); dbStr != "" {
		if d, err := strconv.Atoi(dbStr); err == nil {
			db = d
		}
	}

	opts := &redis.Options{
		Addr:     fmt.Sprintf("%s:%s", host, port),
		Password: password,
		DB:       db,
	}

	if useTLS {
		opts.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}

	return redis.NewClient(opts)
}

// getRedisKeyPrefix returns the Redis key prefix from config or env.
func getRedisKeyPrefix() string {
	prefix := os.Getenv("REDIS_KEY_PREFIX")
	if prefix != "" {
		return prefix
	}

	// Try to read from config
	configPaths := []string{"configs/shared.yaml", "../configs/shared.yaml", "/app/configs/shared.yaml"}
	for _, p := range configPaths {
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var cfg struct {
			Redis struct {
				KeyPrefix string `yaml:"key_prefix"`
			} `yaml:"redis"`
		}
		if yaml.Unmarshal(data, &cfg) == nil && cfg.Redis.KeyPrefix != "" {
			return cfg.Redis.KeyPrefix
		}
	}

	return "smc_go"
}

// fetchLiquidationDataFromRedis fetches full liquidation data for a symbol.
func fetchLiquidationDataFromRedis(symbol string) *LiquidationCacheData {
	client := getRedisClient()
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	prefix := getRedisKeyPrefix()
	// Key format: {prefix}:coindcx:liquidation:{symbol}
	key := fmt.Sprintf("%s:coindcx:liquidation:%s", prefix, symbol)

	data, err := client.Get(ctx, key).Result()
	if err != nil {
		return nil
	}

	var result LiquidationCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

// HandleAllLiquidation fetches liquidation data for all symbols.
func (s *Server) HandleAllLiquidation(w http.ResponseWriter, r *http.Request) {
	client := getRedisClient()
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	prefix := getRedisKeyPrefix()
	// Key format: {prefix}:coindcx:liquidation:*
	pattern := fmt.Sprintf("%s:coindcx:liquidation:*", prefix)

	keys, err := client.Keys(ctx, pattern).Result()
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte("[]"))
		return
	}

	results := make([]LiquidationCacheData, 0)
	for _, key := range keys {
		data, err := client.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var item LiquidationCacheData
		if err := json.Unmarshal([]byte(data), &item); err != nil {
			continue
		}
		results = append(results, item)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(results)
}

func convertSymbolToPair(symbol string) string {
	symbol = strings.ToUpper(symbol)
	if strings.HasPrefix(symbol, "B-") || strings.HasPrefix(symbol, "KC-") {
		return symbol
	}
	if strings.HasSuffix(symbol, "USDT") {
		base := strings.TrimSuffix(symbol, "USDT")
		return fmt.Sprintf("B-%s_USDT", base)
	}
	return symbol
}

// doAuthedRequest makes an authenticated request to CoinDCX API.
func doAuthedRequest(ctx context.Context, method, endpoint string, body map[string]interface{}) (*http.Response, error) {
	apiKey := os.Getenv("COINDCX_API_KEY")
	apiSecret := os.Getenv("COINDCX_API_SECRET")

	if apiKey == "" || apiSecret == "" {
		return nil, fmt.Errorf("API credentials not configured")
	}

	jsonBody, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}

	mac := hmac.New(sha256.New, []byte(apiSecret))
	mac.Write(jsonBody)
	signature := hex.EncodeToString(mac.Sum(nil))

	url := "https://api.coindcx.com" + endpoint
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(string(jsonBody)))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-AUTH-APIKEY", apiKey)
	req.Header.Set("X-AUTH-SIGNATURE", signature)

	client := &http.Client{Timeout: 10 * time.Second}
	return client.Do(req)
}

// HandleChartPositions fetches open positions for display on chart.
func (s *Server) HandleChartPositions(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	body := map[string]interface{}{
		"margin_currency_short_name": []string{"USDT"},
	}

	resp, err := doAuthedRequest(ctx, "POST", "/exchange/v1/derivatives/futures/positions", body)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]interface{}{})
		return
	}

	bodyBytes, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json")
	w.Write(bodyBytes)
}

// HandleChartWatchlist fetches watchlist data from Redis.
func (s *Server) HandleChartWatchlist(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(WatchlistChartData{})
		return
	}

	data := fetchWatchlistDataFromRedis(symbol)
	if data == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(WatchlistChartData{})
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(data)
}

// WatchlistChartData represents watchlist data for the chart.
type WatchlistChartData struct {
	Symbol      string         `json:"symbol"`
	Direction   string         `json:"direction"`
	Zone        *WatchlistZone `json:"zone,omitempty"`
	FVGs        []WatchlistFVG `json:"fvgs"`
	OrderBlocks []WatchlistOB  `json:"order_blocks"`
}

// WatchlistZone represents the HTF zone from watchlist.
type WatchlistZone struct {
	Low  float64 `json:"low"`
	High float64 `json:"high"`
	Type string  `json:"type"`
}

// WatchlistFVG represents a Fair Value Gap.
type WatchlistFVG struct {
	GapTop    float64 `json:"gap_top"`
	GapBottom float64 `json:"gap_bottom"`
	FVGType   string  `json:"fvg_type"`
	Entry     float64 `json:"entry_price"`
	StopLoss  float64 `json:"stop_loss"`
}

// WatchlistOB represents an Order Block.
type WatchlistOB struct {
	High     float64 `json:"high"`
	Low      float64 `json:"low"`
	OBType   string  `json:"ob_type"`
	Entry    float64 `json:"entry_price"`
	StopLoss float64 `json:"stop_loss"`
}

// fetchWatchlistDataFromRedis fetches watchlist data for a symbol.
func fetchWatchlistDataFromRedis(symbol string) *WatchlistChartData {
	client := getRedisClient()
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	prefix := getRedisKeyPrefix()
	key := fmt.Sprintf("%s:coindcx:watchlist:%s", prefix, symbol)

	data, err := client.Get(ctx, key).Result()
	if err != nil {
		return nil
	}

	var raw struct {
		Symbol    string `json:"symbol"`
		Direction string `json:"direction"`
		Zone      *struct {
			Low  float64 `json:"low"`
			High float64 `json:"high"`
			Type string  `json:"type"`
		} `json:"zone"`
		FVGs []struct {
			GapTop    float64 `json:"gap_top"`
			GapBottom float64 `json:"gap_bottom"`
			FVGType   string  `json:"fvg_type"`
			Entry     float64 `json:"entry_price"`
			StopLoss  float64 `json:"stop_loss"`
		} `json:"fvgs"`
		OrderBlocks []struct {
			High     float64 `json:"high"`
			Low      float64 `json:"low"`
			OBType   string  `json:"ob_type"`
			Entry    float64 `json:"entry_price"`
			StopLoss float64 `json:"stop_loss"`
		} `json:"order_blocks"`
	}

	if err := json.Unmarshal([]byte(data), &raw); err != nil {
		return nil
	}

	result := &WatchlistChartData{
		Symbol:      raw.Symbol,
		Direction:   raw.Direction,
		FVGs:        make([]WatchlistFVG, 0),
		OrderBlocks: make([]WatchlistOB, 0),
	}

	if raw.Zone != nil {
		result.Zone = &WatchlistZone{
			Low:  raw.Zone.Low,
			High: raw.Zone.High,
			Type: raw.Zone.Type,
		}
	}

	for _, f := range raw.FVGs {
		result.FVGs = append(result.FVGs, WatchlistFVG{
			GapTop:    f.GapTop,
			GapBottom: f.GapBottom,
			FVGType:   f.FVGType,
			Entry:     f.Entry,
			StopLoss:  f.StopLoss,
		})
	}

	for _, ob := range raw.OrderBlocks {
		result.OrderBlocks = append(result.OrderBlocks, WatchlistOB{
			High:     ob.High,
			Low:      ob.Low,
			OBType:   ob.OBType,
			Entry:    ob.Entry,
			StopLoss: ob.StopLoss,
		})
	}

	return result
}

// HandleAccountBalance fetches account balance from CoinDCX.
func (s *Server) HandleAccountBalance(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	body := map[string]interface{}{
		"timestamp": time.Now().UnixMilli(),
	}

	resp, err := doAuthedRequest(ctx, "GET", "/exchange/v1/derivatives/futures/positions/cross_margin_details", body)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": err.Error()})
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{"error": "API error: " + resp.Status})
		return
	}

	bodyBytes, _ := io.ReadAll(resp.Body)
	w.Header().Set("Content-Type", "application/json")
	w.Write(bodyBytes)
}

// HandleTicker fetches current futures market prices from CoinDCX.
func HandleTicker(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Use the futures real-time prices endpoint
	req, err := http.NewRequestWithContext(ctx, "GET", "https://public.coindcx.com/market_data/v3/current_prices/futures/rt", nil)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{})
		return
	}
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{})
		return
	}
	defer resp.Body.Close()

	// Response format: {"ts":..., "prices": {"B-BTC_USDT": {"ls": 12345.67, ...}, ...}}
	var response struct {
		Prices map[string]struct {
			LastPrice float64 `json:"ls"`
			MarkPrice float64 `json:"mp"`
		} `json:"prices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{})
		return
	}

	// Convert to map keyed by symbol (e.g., "BTCUSDT") for easy lookup
	priceMap := make(map[string]float64)
	for pair, ticker := range response.Prices {
		if ticker.LastPrice <= 0 {
			continue
		}
		// Convert "B-BTC_USDT" to "BTCUSDT"
		symbol := strings.TrimPrefix(pair, "B-")
		symbol = strings.ReplaceAll(symbol, "_", "")
		priceMap[symbol] = ticker.LastPrice
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(priceMap)
}

// TradeHistoryItem represents a completed trade with PnL.
type TradeHistoryItem struct {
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

// HandleTradeHistory fetches completed trades from CoinDCX and calculates PnL.
func HandleTradeHistory(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()

	// Fetch multiple pages of filled orders
	var allOrders []map[string]interface{}
	maxPages := 5 // Fetch up to 5 pages (500 orders)

	for page := 1; page <= maxPages; page++ {
		body := map[string]interface{}{
			"status":                     "filled",
			"page":                       strconv.Itoa(page),
			"size":                       "100",
			"margin_currency_short_name": []string{"USDT"},
		}

		resp, err := doAuthedRequest(ctx, "POST", "/exchange/v1/derivatives/futures/orders", body)
		if err != nil {
			log.Printf("Failed to fetch orders page %d: %v", page, err)
			break
		}

		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			break
		}

		var orders []map[string]interface{}
		if err := json.NewDecoder(resp.Body).Decode(&orders); err != nil {
			resp.Body.Close()
			break
		}
		resp.Body.Close()

		if len(orders) == 0 {
			break
		}

		allOrders = append(allOrders, orders...)

		// If we got less than 100, no more pages
		if len(orders) < 100 {
			break
		}
	}

	if len(allOrders) == 0 {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]TradeHistoryItem{})
		return
	}

	// Group orders by pair
	pairOrders := make(map[string][]map[string]interface{})
	for _, order := range allOrders {
		pair, _ := order["pair"].(string)
		pairOrders[pair] = append(pairOrders[pair], order)
	}

	var trades []TradeHistoryItem

	// Match entry and exit orders for each pair
	for pair, pairOrderList := range pairOrders {
		// Separate entry and exit orders
		var entries, exits []map[string]interface{}
		for _, o := range pairOrderList {
			stage, _ := o["stage"].(string)
			category, _ := o["order_category"].(string)

			if stage == "tpsl_exit" || stage == "exit" || category == "complete_tpsl" {
				exits = append(exits, o)
			} else if stage == "default" || stage == "" {
				entries = append(entries, o)
			}
		}

		// Match entries with exits (simple matching by quantity)
		for _, exit := range exits {
			exitQty := getFloat(exit, "total_quantity")
			exitPrice := getFloat(exit, "avg_price")
			exitSide, _ := exit["side"].(string)
			exitTime := getInt64(exit, "updated_at")
			exitFee := getFloat(exit, "fee_amount")

			// Find matching entry
			for i, entry := range entries {
				entryQty := getFloat(entry, "total_quantity")
				entrySide, _ := entry["side"].(string)

				// Match by quantity and opposite side
				if entryQty == exitQty && entrySide != exitSide {
					entryPrice := getFloat(entry, "avg_price")
					entryTime := getInt64(entry, "created_at")
					entryFee := getFloat(entry, "fee_amount")

					// Calculate PnL
					var pnl float64
					var side string
					if entrySide == "buy" {
						// Long trade: bought then sold
						side = "LONG"
						pnl = (exitPrice - entryPrice) * exitQty
					} else {
						// Short trade: sold then bought
						side = "SHORT"
						pnl = (entryPrice - exitPrice) * exitQty
					}

					entryValue := entryPrice * entryQty
					exitValue := exitPrice * exitQty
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

					// Determine exit reason
					exitReason := "Manual"
					category, _ := exit["order_category"].(string)
					if category == "complete_tpsl" {
						stage, _ := exit["stage"].(string)
						if stage == "tpsl_exit" {
							// Check if it was TP or SL based on price movement
							if (side == "LONG" && exitPrice > entryPrice) || (side == "SHORT" && exitPrice < entryPrice) {
								exitReason = "Take Profit"
							} else {
								exitReason = "Stop Loss"
							}
						}
					}

					// Calculate duration
					durationMs := exitTime - entryTime
					duration := formatDuration(durationMs)

					// Convert pair to symbol
					symbol := strings.Replace(strings.Replace(pair, "B-", "", 1), "_", "", 1)

					trade := TradeHistoryItem{
						Pair:       pair,
						Symbol:     symbol,
						Side:       side,
						EntryPrice: entryPrice,
						ExitPrice:  exitPrice,
						Quantity:   exitQty,
						EntryValue: entryValue,
						ExitValue:  exitValue,
						PnL:        pnl,
						PnLPercent: pnlPercent,
						Fees:       totalFees,
						NetPnL:     netPnL,
						Result:     result,
						ExitReason: exitReason,
						EntryTime:  entryTime,
						ExitTime:   exitTime,
						Duration:   duration,
					}
					trades = append(trades, trade)

					// Remove matched entry
					entries = append(entries[:i], entries[i+1:]...)
					break
				}
			}
		}
	}

	// Sort by exit time (most recent first)
	for i := 0; i < len(trades)-1; i++ {
		for j := i + 1; j < len(trades); j++ {
			if trades[j].ExitTime > trades[i].ExitTime {
				trades[i], trades[j] = trades[j], trades[i]
			}
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(trades)
}

func getFloat(m map[string]interface{}, key string) float64 {
	if v, ok := m[key].(float64); ok {
		return v
	}
	return 0
}

func getInt64(m map[string]interface{}, key string) int64 {
	if v, ok := m[key].(float64); ok {
		return int64(v)
	}
	return 0
}

func formatDuration(ms int64) string {
	if ms <= 0 {
		return "--"
	}
	seconds := ms / 1000
	if seconds < 60 {
		return fmt.Sprintf("%ds", seconds)
	}
	minutes := seconds / 60
	if minutes < 60 {
		return fmt.Sprintf("%dm", minutes)
	}
	hours := minutes / 60
	if hours < 24 {
		return fmt.Sprintf("%dh %dm", hours, minutes%60)
	}
	days := hours / 24
	return fmt.Sprintf("%dd %dh", days, hours%24)
}

// HandleSymbols returns the list of symbols from config.
func (s *Server) HandleSymbols(w http.ResponseWriter, r *http.Request) {
	symbols := loadSymbolsFromConfig()
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(symbols)
}

// loadSymbolsFromConfig reads symbols from shared.yaml config.
func loadSymbolsFromConfig() []string {
	configPaths := []string{
		"configs/shared.yaml",
		"../configs/shared.yaml",
		"/app/configs/shared.yaml",
	}

	var configPath string
	for _, p := range configPaths {
		if _, err := os.Stat(p); err == nil {
			configPath = p
			break
		}
		absPath, _ := filepath.Abs(p)
		if _, err := os.Stat(absPath); err == nil {
			configPath = absPath
			break
		}
	}

	if configPath == "" {
		return []string{"BTCUSDT", "ETHUSDT"}
	}

	data, err := os.ReadFile(configPath)
	if err != nil {
		return []string{"BTCUSDT", "ETHUSDT"}
	}

	var config struct {
		Market struct {
			Symbols []string `yaml:"symbols"`
		} `yaml:"market"`
	}

	if err := yaml.Unmarshal(data, &config); err != nil {
		return []string{"BTCUSDT", "ETHUSDT"}
	}

	if len(config.Market.Symbols) == 0 {
		return []string{"BTCUSDT", "ETHUSDT"}
	}

	return config.Market.Symbols
}

// TradeData represents trade data from Redis.
type TradeData struct {
	Pair                  string  `json:"pair"`
	Symbol                string  `json:"symbol"`
	Exchange              string  `json:"exchange"`
	OrderID               string  `json:"order_id"`
	Side                  string  `json:"side"`
	Direction             string  `json:"direction"`
	Entry                 float64 `json:"entry"`
	Quantity              float64 `json:"quantity"`
	OriginalSL            float64 `json:"original_sl"`
	OriginalTP            float64 `json:"original_tp"`
	OriginalSLDistancePct float64 `json:"original_sl_distance_pct"`
	EntryZoneType         string  `json:"entry_zone_type"`
	ConfirmationType      string  `json:"confirmation_type"`
	CreatedAt             string  `json:"created_at"`
	Status                string  `json:"status"`
}

// HandleTrades returns all trades from Redis.
func HandleTrades(w http.ResponseWriter, r *http.Request) {
	ctx := context.Background()
	client := getRedisClient()
	if client == nil {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]TradeData{})
		return
	}
	defer client.Close()

	prefix := getRedisKeyPrefix()
	pattern := fmt.Sprintf("%s:coindcx:trade:*", prefix)

	keys, err := client.Keys(ctx, pattern).Result()
	if err != nil {
		log.Printf("Failed to get trade keys: %v", err)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode([]TradeData{})
		return
	}

	var trades []TradeData
	for _, key := range keys {
		data, err := client.Get(ctx, key).Result()
		if err != nil {
			continue
		}

		var trade TradeData
		if err := json.Unmarshal([]byte(data), &trade); err != nil {
			continue
		}

		trade.Status = "open"
		trades = append(trades, trade)
	}

	// Filter by symbol if provided
	symbolFilter := r.URL.Query().Get("symbol")
	sideFilter := r.URL.Query().Get("side")

	var filtered []TradeData
	for _, t := range trades {
		if symbolFilter != "" && t.Symbol != symbolFilter {
			continue
		}
		if sideFilter != "" && !strings.EqualFold(t.Side, sideFilter) && !strings.EqualFold(t.Direction, sideFilter) {
			continue
		}
		filtered = append(filtered, t)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(filtered)
}
