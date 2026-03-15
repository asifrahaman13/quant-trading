package market

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/dto"
	"github.com/asifr/quant-trading/server/handlers"
)

// Controller handles market data API endpoints.
type Controller struct {
	api          interfaces.ExchangeAPI
	redis        *repository.RedisRepository
	symbols      []string
	exchangeName string
}

// NewController creates a new market controller.
func NewController(api interfaces.ExchangeAPI, redis *repository.RedisRepository, symbols []string, exchangeName string) *Controller {
	return &Controller{
		api:          api,
		redis:        redis,
		symbols:      symbols,
		exchangeName: exchangeName,
	}
}

// Candles fetches candlestick data for charts.
func (c *Controller) Candles(w http.ResponseWriter, r *http.Request) {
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

	candles, err := c.api.GetKlines(ctx, symbol, timeframe, limit)
	if err != nil {
		log.Printf("Failed to fetch candles for %s %s: %v", symbol, timeframe, err)
		handlers.Empty(w)
		return
	}

	result := make([]dto.ChartCandle, 0, len(candles))
	for _, candle := range candles {
		result = append(result, dto.ChartCandle{
			Time:  candle.Timestamp.Unix(),
			Open:  candle.Open,
			High:  candle.High,
			Low:   candle.Low,
			Close: candle.Close,
		})
	}

	handlers.OK(w, result)
}

// Liquidation fetches liquidation zones for chart overlay.
func (c *Controller) Liquidation(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "BTCUSDT"
	}

	data := c.fetchLiquidationData(symbol)
	if data == nil {
		handlers.Empty(w)
		return
	}

	handlers.OK(w, convertToChartZones(data))
}

// AllLiquidation fetches liquidation data for all symbols with watchlist status.
func (c *Controller) AllLiquidation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	pattern := c.redis.BuildKey(c.exchangeName, "liquidation", "*")
	keys, err := c.redis.Keys(ctx, pattern)
	if err != nil {
		log.Printf("Failed to get liquidation keys: %v", err)
		handlers.Empty(w)
		return
	}

	watchlistPattern := c.redis.BuildKey(c.exchangeName, "watchlist", "*")
	watchlistKeys, _ := c.redis.Keys(ctx, watchlistPattern)
	watchlistSymbols := make(map[string]bool)
	for _, key := range watchlistKeys {
		parts := strings.Split(key, ":")
		if len(parts) >= 1 {
			watchlistSymbols[parts[len(parts)-1]] = true
		}
	}

	// Fetch all liquidation data in parallel
	type fetchResult struct {
		key  string
		data string
		err  error
	}

	resultsChan := make(chan fetchResult, len(keys))
	var wg sync.WaitGroup

	for _, key := range keys {
		wg.Add(1)
		go func(k string) {
			defer wg.Done()
			data, err := c.redis.Get(ctx, k)
			resultsChan <- fetchResult{key: k, data: data, err: err}
		}(key)
	}

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect liquidation data
	liquidationData := make(map[string]models.LiquidationCacheData)
	for result := range resultsChan {
		if result.err != nil || result.data == "" {
			continue
		}
		var item models.LiquidationCacheData
		if err := json.Unmarshal([]byte(result.data), &item); err != nil {
			continue
		}
		liquidationData[item.Symbol] = item
	}

	// Fetch watchlist data in parallel for symbols that have watchlist
	watchlistData := make(map[string]models.WatchlistCacheData)
	if len(watchlistSymbols) > 0 {
		wlResultsChan := make(chan struct {
			symbol string
			data   models.WatchlistCacheData
		}, len(watchlistSymbols))
		var wlWg sync.WaitGroup

		for symbol := range watchlistSymbols {
			wlWg.Add(1)
			go func(sym string) {
				defer wlWg.Done()
				wKey := c.redis.BuildKey(c.exchangeName, "watchlist", sym)
				if wData, err := c.redis.Get(ctx, wKey); err == nil && wData != "" {
					var wd models.WatchlistCacheData
					if json.Unmarshal([]byte(wData), &wd) == nil {
						wlResultsChan <- struct {
							symbol string
							data   models.WatchlistCacheData
						}{symbol: sym, data: wd}
					}
				}
			}(symbol)
		}

		go func() {
			wlWg.Wait()
			close(wlResultsChan)
		}()

		for result := range wlResultsChan {
			watchlistData[result.symbol] = result.data
		}
	}

	// Build results
	results := make([]models.LiquidationWithWatchlist, 0, len(liquidationData))
	for _, item := range liquidationData {
		entry := ""
		if wd, ok := watchlistData[item.Symbol]; ok {
			if len(wd.FVGs) > 0 {
				entry = "FVG"
			} else if len(wd.OrderBlocks) > 0 {
				entry = "OB"
			} else if wd.CHOCH != nil && wd.CHOCH.HasCHOCH {
				entry = "CHOCH"
			}
		}

		results = append(results, models.LiquidationWithWatchlist{
			LiquidationCacheData: item,
			HasWatchlist:         watchlistSymbols[item.Symbol],
			WatchlistEntry:       entry,
		})
	}

	handlers.OK(w, results)
}

// Watchlist fetches watchlist data for chart overlay.
func (c *Controller) Watchlist(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		handlers.OK(w, models.WatchlistCacheData{})
		return
	}

	data := c.fetchWatchlistData(symbol)
	if data == nil {
		handlers.OK(w, models.WatchlistCacheData{})
		return
	}

	handlers.OK(w, data)
}

// Ticker fetches real-time futures prices with short-term caching.
func (c *Controller) Ticker(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Try cache first (5 second TTL for ticker data)
	cacheKey := c.redis.BuildKey("cache", c.exchangeName, "ticker")
	if cached, err := c.redis.Get(ctx, cacheKey); err == nil && cached != "" {
		var prices map[string]float64
		if json.Unmarshal([]byte(cached), &prices) == nil {
			handlers.OK(w, prices)
			return
		}
	}

	prices, err := c.api.GetAllTickers(ctx)
	if err != nil {
		log.Printf("Failed to fetch ticker: %v", err)
		handlers.OK(w, map[string]float64{})
		return
	}

	// Cache for 5 seconds
	if cacheBytes, err := json.Marshal(prices); err == nil {
		c.redis.Set(ctx, cacheKey, string(cacheBytes), 5*time.Second)
	}

	handlers.OK(w, prices)
}

// Symbols returns configured trading symbols.
func (c *Controller) Symbols(w http.ResponseWriter, r *http.Request) {
	handlers.OK(w, c.symbols)
}

// MarketPrecision returns the price precision for a symbol.
func (c *Controller) MarketPrecision(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		handlers.Error(w, http.StatusBadRequest, "symbol is required")
		return
	}

	precision := c.api.GetPricePrecision(symbol)

	handlers.OK(w, dto.PrecisionResponse{
		Symbol:    symbol,
		Precision: precision,
	})
}

// SwingPoints fetches swing points data including external highs/lows for chart overlay.
func (c *Controller) SwingPoints(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		handlers.OK(w, nil)
		return
	}

	data := c.fetchDirectionData(symbol)
	if data == nil {
		handlers.OK(w, nil)
		return
	}

	handlers.OK(w, data)
}

// ChartConfig returns configuration values for the chart UI.
func (c *Controller) ChartConfig(w http.ResponseWriter, r *http.Request) {
	config := map[string]interface{}{
		"direction": map[string]interface{}{
			"timeframe":      "4h",
			"max_candles":    186,
			"swing_lookback": 5,
		},
		"liquidation": map[string]interface{}{
			"timeframe":      "4h",
			"max_candles":    400,
			"swing_lookback": 5,
		},
		"watchlist": map[string]interface{}{
			"choch_timeframe":       "5m",
			"choch_max_age_candles": 180,
			"execution_timeframe":   "15m",
		},
		"execution": map[string]interface{}{
			"ltf_timeframe": "5m",
			"ltf_candles":   5,
		},
		"chart": map[string]interface{}{
			"default_timeframe": "4h",
			"default_candles":   186,
			"candle_options":    []int{100, 186, 200, 300, 400, 500, 1000, 1500, 2000, 3000, 5000},
			"timeframe_options": []string{"1m", "5m", "15m", "1h", "4h", "1d"},
		},
	}

	handlers.OK(w, config)
}

func (c *Controller) fetchLiquidationData(symbol string) *models.LiquidationCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, "liquidation", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.LiquidationCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

func (c *Controller) fetchWatchlistData(symbol string) *models.WatchlistCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, "watchlist", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.WatchlistCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

func (c *Controller) fetchDirectionData(symbol string) *models.DirectionCacheData {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, "direction", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var result models.DirectionCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil
	}

	return &result
}

func convertToChartZones(data *models.LiquidationCacheData) []dto.LiquidationZone {
	zones := make([]dto.LiquidationZone, 0)

	if data.POIZones != nil {
		if zonesSlice, ok := data.POIZones.([]interface{}); ok {
			for _, z := range zonesSlice {
				if zoneMap, ok := z.(map[string]interface{}); ok {
					low := handlers.GetFloat(zoneMap, "low")
					high := handlers.GetFloat(zoneMap, "high")
					zoneType := handlers.GetString(zoneMap, "type")
					origin := handlers.GetString(zoneMap, "origin")

					switch origin {
					case "htf_fvg":
						origin = "FVG"
					case "htf_order_block":
						origin = "OB"
					case "ote_fib":
						origin = "OTE"
					}

					side := "sell"
					if strings.Contains(strings.ToLower(zoneType), "support") {
						side = "buy"
					}

					zones = append(zones, dto.LiquidationZone{
						Price:  (low + high) / 2,
						Low:    low,
						High:   high,
						Side:   side,
						Type:   zoneType,
						Origin: origin,
					})
				}
			}
		}
	}

	if data.LiquidityTargets != nil {
		for _, t := range data.LiquidityTargets.SellSideLiquidity {
			zones = append(zones, dto.LiquidationZone{
				Price: t.Price,
				Side:  "sell",
				Type:  "liquidity_target",
			})
		}
		for _, t := range data.LiquidityTargets.BuySideLiquidity {
			zones = append(zones, dto.LiquidationZone{
				Price: t.Price,
				Side:  "buy",
				Type:  "liquidity_target",
			})
		}
	}

	return zones
}
