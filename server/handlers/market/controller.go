package market

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/server/dto"
	"github.com/asifr/quant-trading/server/handlers"
)

// Controller handles market data API endpoints.
type Controller struct {
	api           interfaces.ExchangeAPI
	redis         *repository.RedisRepository
	symbols       []string
	exchangeName  string
	profileConfig *ProfileConfig
}

// ProfileConfig holds timeframe settings from the trading profile.
type ProfileConfig struct {
	Profile               string
	DirectionTimeframe    string
	DirectionMaxCandles   int
	LiquidationTimeframe  string
	LiquidationMaxCandles int
	CHOCHTimeframe        string
	CHOCHMaxAgeCandles    int
	ExecutionTimeframe    string
	LTFTimeframe          string
	LTFCandles            int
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

// SetProfileConfig sets the profile configuration for timeframes.
func (c *Controller) SetProfileConfig(cfg *ProfileConfig) {
	c.profileConfig = cfg
}

// Candles fetches candlestick data for charts.
// @Summary Get candlestick data
// @Description Fetches OHLC candlestick data for a trading symbol
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param timeframe query string false "Candle timeframe" default(15m) Enums(1m, 5m, 15m, 30m, 1h, 4h, 1d)
// @Param limit query int false "Number of candles" default(300) minimum(1) maximum(3000)
// @Param end_time query int false "End timestamp (unix seconds) for historical data"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} dto.ChartCandle
// @Router /chart/candles [get]
func (c *Controller) Candles(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	timeframe := r.URL.Query().Get("timeframe")
	limitStr := r.URL.Query().Get("limit")
	endTimeStr := r.URL.Query().Get("end_time")

	limit := 300
	if limitStr != "" {
		if parsed, err := strconv.Atoi(limitStr); err == nil && parsed > 0 && parsed <= 3000 {
			limit = parsed
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	var candles models.CandleSlice
	var err error

	// If end_time is provided, fetch historical data ending at that time
	if endTimeStr != "" {
		endTime, parseErr := strconv.ParseInt(endTimeStr, 10, 64)
		if parseErr == nil && endTime > 0 {
			candles, err = c.api.GetKlinesWithEndTime(ctx, symbol, timeframe, limit, endTime)
		} else {
			candles, err = c.api.GetKlines(ctx, symbol, timeframe, limit, false)
		}
	} else {
		candles, err = c.api.GetKlines(ctx, symbol, timeframe, limit, false)
	}

	if err != nil {
		log.Printf("Failed to fetch candles for %s %s: %v", symbol, timeframe, err)
		handlers.Empty(w)
		return
	}

	result := make([]dto.ChartCandle, 0, len(candles))
	for _, candle := range candles {
		result = append(result, dto.ChartCandle{
			Time:   candle.Timestamp.Unix(),
			Open:   candle.Open,
			High:   candle.High,
			Low:    candle.Low,
			Close:  candle.Close,
			Volume: candle.Volume,
		})
	}

	handlers.OK(w, result)
}

// Liquidation fetches liquidation zones for chart overlay.
// @Summary Get liquidation zones for a symbol
// @Description Fetches support/resistance zones and liquidity targets for chart overlay
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} dto.LiquidationZone
// @Router /chart/liquidation [get]
func (c *Controller) Liquidation(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")

	data := c.fetchLiquidationData(symbol)
	if data == nil {
		handlers.Empty(w)
		return
	}

	handlers.OK(w, convertToChartZones(data))
}

// AllLiquidation fetches liquidation data for all symbols with watchlist status.
// @Summary Get all liquidation data
// @Description Fetches liquidation zones for all symbols with watchlist status
// @Tags Liquidation
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} models.LiquidationWithWatchlist
// @Router /liquidation/all [get]
func (c *Controller) AllLiquidation(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Use Volume Profile data instead of old liquidation data
	vpPattern := c.redis.BuildKey(c.exchangeName, "volumeprofile", "*")
	vpKeys, err := c.redis.Keys(ctx, vpPattern)
	if err != nil {
		log.Printf("Failed to get volume profile keys: %v", err)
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

	// Fetch all volume profile data in parallel
	type fetchResult struct {
		key  string
		data string
		err  error
	}

	resultsChan := make(chan fetchResult, len(vpKeys))
	var wg sync.WaitGroup

	for _, key := range vpKeys {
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

	// Collect volume profile data and convert to liquidation format
	vpData := make(map[string]models.VolumeProfileCacheData)
	for result := range resultsChan {
		if result.err != nil || result.data == "" {
			continue
		}
		var item models.VolumeProfileCacheData
		if err := json.Unmarshal([]byte(result.data), &item); err != nil {
			continue
		}
		vpData[item.Symbol] = item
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

	// Build results - convert VP data to liquidation-like format for frontend compatibility
	results := make([]models.VolumeProfileWithWatchlist, 0, len(vpData))
	for _, vp := range vpData {
		entry := ""
		hasCHOCH := false
		if wd, ok := watchlistData[vp.Symbol]; ok {
			// Priority order: Volume Rejection > FVG > OB > CHOCH
			if wd.VolumeRejection != nil {
				entry = "volume_rejection"
			} else if len(wd.FVGs) > 0 {
				entry = models.EntryZoneTypeFVG
			} else if len(wd.OrderBlocks) > 0 {
				entry = models.EntryZoneTypeOB
			} else if wd.CHOCH != nil && wd.CHOCH.HasCHOCH {
				if wd.CHOCH.POIZone != nil && wd.CHOCH.POIZone.Algorithm != "" {
					entry = wd.CHOCH.POIZone.Algorithm
				} else {
					entry = "structure_break"
				}
			}
			if (wd.CHOCH != nil && wd.CHOCH.HasCHOCH) || wd.VolumeRejection != nil {
				hasCHOCH = true
			}
		}

		results = append(results, models.VolumeProfileWithWatchlist{
			VolumeProfileCacheData: vp,
			HasWatchlist:           watchlistSymbols[vp.Symbol],
			HasCHOCH:               hasCHOCH,
			WatchlistEntry:         entry,
		})
	}

	handlers.OK(w, results)
}

// Watchlist fetches watchlist data for chart overlay.
// @Summary Get watchlist data for a symbol
// @Description Fetches FVGs, Order Blocks, and CHOCH data for a symbol
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} models.WatchlistCacheData
// @Router /chart/watchlist [get]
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

// Execution fetches execution CHOCH data for a symbol from Redis.
// @Summary Get execution CHOCH data
// @Description Fetches LTF CHOCH detection data including BOS levels and internal levels
// @Tags Liquidation
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} models.LTFCHOCHCacheData
// @Router /liquidation/execution [get]
func (c *Controller) Execution(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		handlers.Error(w, http.StatusBadRequest, "symbol is required")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, "execution", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		handlers.OK(w, map[string]interface{}{
			"symbol":          symbol,
			"bos_levels":      []interface{}{},
			"internal_levels": []interface{}{},
			"message":         "No execution data found",
		})
		return
	}

	var result models.LTFCHOCHCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to parse execution data")
		return
	}

	handlers.OK(w, result)
}

// OrderManagerBOS calculates and returns the BOS chain for order manager CHOCH exit visualization.
// @Summary Get Order Manager BOS chain
// @Description Calculates BOS chain for order manager CHOCH exit visualization
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param timeframe query string false "Candle timeframe" default(5m)
// @Param limit query int false "Number of candles" default(250)
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} map[string]interface{}
// @Router /chart/ordermanager-bos [get]
func (c *Controller) OrderManagerBOS(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		handlers.Error(w, http.StatusBadRequest, "symbol is required")
		return
	}

	timeframe := r.URL.Query().Get("timeframe")
	if timeframe == "" {
		timeframe = "5m"
	}

	limitStr := r.URL.Query().Get("limit")
	limit := 250
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 {
			limit = l
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()

	// Get trade entry info from Redis
	pair := c.api.ConvertSymbolToPair(symbol)
	tradeKey := c.redis.BuildKey(c.exchangeName, "trade", pair)
	tradeData, err := c.redis.Get(ctx, tradeKey)

	var entryTime time.Time
	var entryPrice float64
	var side string
	var hasTradeData bool

	if err == nil && tradeData != "" {
		var trade models.Trade
		if json.Unmarshal([]byte(tradeData), &trade) == nil {
			entryTime = trade.CreatedAt
			entryPrice = trade.Entry
			side = trade.Side
			hasTradeData = true
		}
	}

	// Fetch candles
	candles, err := c.api.GetKlines(ctx, symbol, timeframe, limit, false)
	if err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to fetch candles: "+err.Error())
		return
	}

	if len(candles) < 10 {
		handlers.OK(w, map[string]interface{}{
			"symbol":          symbol,
			"has_trade_data":  hasTradeData,
			"bos_chain":       []interface{}{},
			"internal_levels": []interface{}{},
			"message":         "Not enough candles",
		})
		return
	}

	// Find entry candle index
	entryIdx := 0
	if hasTradeData {
		entryIdx = findEntryCandleIndex(candles, entryTime)
	}

	// Build BOS chain based on side
	// Use swing_lookback=5 to match order manager config
	swingLookback := 5
	var bosChain []map[string]interface{}
	var internalLevels []map[string]interface{}

	if side == models.TradeSideShort || side == models.OrderSideSell {
		bosChain, internalLevels = buildBearishBOSChainForViz(candles, entryIdx, swingLookback)
	} else {
		bosChain, internalLevels = buildBullishBOSChainForViz(candles, entryIdx, swingLookback)
	}

	handlers.OK(w, map[string]interface{}{
		"symbol":          symbol,
		"has_trade_data":  hasTradeData,
		"entry_time":      entryTime,
		"entry_price":     entryPrice,
		"entry_idx":       entryIdx,
		"side":            side,
		"bos_chain":       bosChain,
		"internal_levels": internalLevels,
		"candle_count":    len(candles),
	})
}

// findEntryCandleIndex finds the candle index for the entry time.
func findEntryCandleIndex(candles []models.Candle, entryTime time.Time) int {
	if len(candles) == 0 {
		return 0
	}

	entryTimeUTC := entryTime.UTC()

	// Find candle that contains the entry time
	for i, candle := range candles {
		candleTimeUTC := candle.Timestamp.UTC()
		candleEnd := candleTimeUTC.Add(5 * time.Minute)
		if !entryTimeUTC.Before(candleTimeUTC) && entryTimeUTC.Before(candleEnd) {
			return i
		}
	}

	// Fallback: find closest candle
	minDiff := time.Duration(1<<63 - 1)
	closestIdx := 0
	for i, candle := range candles {
		candleTimeUTC := candle.Timestamp.UTC()
		diff := entryTimeUTC.Sub(candleTimeUTC)
		if diff < 0 {
			diff = -diff
		}
		if diff < minDiff {
			minDiff = diff
			closestIdx = i
		}
	}

	return closestIdx
}

// buildBullishBOSChainForViz builds a bullish BOS chain for visualization.
func buildBullishBOSChainForViz(candles []models.Candle, startIdx int, swingLookback int) ([]map[string]interface{}, []map[string]interface{}) {
	if startIdx >= len(candles)-1 || startIdx < 0 {
		return nil, nil
	}

	var bosChain []map[string]interface{}
	var internalLevels []map[string]interface{}
	endIdx := len(candles) - 2 // Exclude developing candle

	// Convert to CandleSlice for swing validation
	candleSlice := models.CandleSlice(candles)

	// First BOS is the entry candle
	bosChain = append(bosChain, map[string]interface{}{
		"index":     startIdx,
		"price":     candles[startIdx].High,
		"timestamp": candles[startIdx].Timestamp.Unix(),
		"type":      models.BOSChainTypeEntry,
	})

	currentBOSHigh := candles[startIdx].High
	prevBOSIdx := startIdx

	// Find subsequent BOS
	for i := startIdx + 1; i <= endIdx; i++ {
		if candles[i].Close > currentBOSHigh {
			// Extend to highest high
			extendedIdx := i
			extendedHigh := candles[i].High

			for j := i + 1; j <= endIdx; j++ {
				if candles[j].High > extendedHigh {
					extendedHigh = candles[j].High
					extendedIdx = j
				} else {
					break
				}
			}

			// BOS Swing Validation: The extended BOS candle must be a valid swing high
			if swingLookback > 0 {
				if !core.IsValidSwingHigh(candleSlice, extendedIdx, swingLookback) {
					// Skip this BOS but continue searching
					i = extendedIdx
					continue
				}
			}

			// Calculate internal level between previous BOS and this one
			if extendedIdx-prevBOSIdx >= 2 {
				internalLow := candles[prevBOSIdx+1].Low
				internalLowIdx := prevBOSIdx + 1
				for k := prevBOSIdx + 1; k < extendedIdx; k++ {
					if candles[k].Low < internalLow {
						internalLow = candles[k].Low
						internalLowIdx = k
					}
				}
				internalLevels = append(internalLevels, map[string]interface{}{
					"price":        internalLow,
					"index":        internalLowIdx,
					"timestamp":    candles[internalLowIdx].Timestamp.Unix(),
					"from_bos_idx": prevBOSIdx,
					"to_bos_idx":   extendedIdx,
					"type":         "internal_low",
				})
			}

			bosChain = append(bosChain, map[string]interface{}{
				"index":     extendedIdx,
				"price":     extendedHigh,
				"timestamp": candles[extendedIdx].Timestamp.Unix(),
				"type":      models.BOSChainTypeBOS,
			})

			prevBOSIdx = extendedIdx
			currentBOSHigh = extendedHigh
			i = extendedIdx
		}
	}

	return bosChain, internalLevels
}

// buildBearishBOSChainForViz builds a bearish BOS chain for visualization.
func buildBearishBOSChainForViz(candles []models.Candle, startIdx int, swingLookback int) ([]map[string]interface{}, []map[string]interface{}) {
	if startIdx >= len(candles)-1 || startIdx < 0 {
		return nil, nil
	}

	var bosChain []map[string]interface{}
	var internalLevels []map[string]interface{}
	endIdx := len(candles) - 2 // Exclude developing candle

	// Convert to CandleSlice for swing validation
	candleSlice := models.CandleSlice(candles)

	// First BOS is the entry candle
	bosChain = append(bosChain, map[string]interface{}{
		"index":     startIdx,
		"price":     candles[startIdx].Low,
		"timestamp": candles[startIdx].Timestamp.Unix(),
		"type":      models.BOSChainTypeEntry,
	})

	currentBOSLow := candles[startIdx].Low
	prevBOSIdx := startIdx

	// Find subsequent BOS
	for i := startIdx + 1; i <= endIdx; i++ {
		if candles[i].Close < currentBOSLow {
			// Extend to lowest low
			extendedIdx := i
			extendedLow := candles[i].Low

			for j := i + 1; j <= endIdx; j++ {
				if candles[j].Low < extendedLow {
					extendedLow = candles[j].Low
					extendedIdx = j
				} else {
					break
				}
			}

			// BOS Swing Validation: The extended BOS candle must be a valid swing low
			if swingLookback > 0 {
				if !core.IsValidSwingLow(candleSlice, extendedIdx, swingLookback) {
					// Skip this BOS but continue searching
					i = extendedIdx
					continue
				}
			}

			// Calculate internal level between previous BOS and this one
			if extendedIdx-prevBOSIdx >= 2 {
				internalHigh := candles[prevBOSIdx+1].High
				internalHighIdx := prevBOSIdx + 1
				for k := prevBOSIdx + 1; k < extendedIdx; k++ {
					if candles[k].High > internalHigh {
						internalHigh = candles[k].High
						internalHighIdx = k
					}
				}
				internalLevels = append(internalLevels, map[string]interface{}{
					"price":        internalHigh,
					"index":        internalHighIdx,
					"timestamp":    candles[internalHighIdx].Timestamp.Unix(),
					"from_bos_idx": prevBOSIdx,
					"to_bos_idx":   extendedIdx,
					"type":         "internal_high",
				})
			}

			bosChain = append(bosChain, map[string]interface{}{
				"index":     extendedIdx,
				"price":     extendedLow,
				"timestamp": candles[extendedIdx].Timestamp.Unix(),
				"type":      models.BOSChainTypeBOS,
			})

			prevBOSIdx = extendedIdx
			currentBOSLow = extendedLow
			i = extendedIdx
		}
	}

	return bosChain, internalLevels
}

// Ticker fetches real-time futures prices with short-term caching.
// @Summary Get real-time ticker prices
// @Description Fetches current prices for all trading symbols with 5-second caching
// @Tags Market
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} map[string]float64
// @Router /ticker [get]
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
		_ = c.redis.Set(ctx, cacheKey, string(cacheBytes), 5*time.Second)
	}

	handlers.OK(w, prices)
}

// Symbols returns configured trading symbols.
// @Summary Get configured symbols
// @Description Returns list of configured trading symbols for the exchange
// @Tags Config
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {array} string
// @Router /config/symbols [get]
func (c *Controller) Symbols(w http.ResponseWriter, r *http.Request) {
	handlers.OK(w, c.symbols)
}

// MarketPrecision returns the price precision for a symbol.
// @Summary Get price precision
// @Description Returns the price precision (decimal places) for a trading symbol
// @Tags Market
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} dto.PrecisionResponse
// @Router /market/precision [get]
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
// @Summary Get swing points data
// @Description Fetches market structure swing points and direction data
// SwingPoints is deprecated - direction service has been removed.
// @Summary Get swing points (DEPRECATED)
// @Description Returns nil - direction service has been removed
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} nil
// @Router /chart/swingpoints [get]
func (c *Controller) SwingPoints(w http.ResponseWriter, r *http.Request) {
	handlers.OK(w, nil)
}

// ChartConfig returns configuration values for the chart UI.
// @Summary Get chart configuration
// @Description Returns timeframe and candle configuration for the chart UI
// @Tags Config
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} map[string]interface{}
// @Router /config/chart [get]
func (c *Controller) ChartConfig(w http.ResponseWriter, r *http.Request) {
	// Use profile config if available, otherwise use defaults
	dirTF := "4h"
	dirCandles := 186
	liqTF := "4h"
	liqCandles := 400
	chochTF := "5m"
	chochMaxAge := 180
	execTF := "15m"
	ltfTF := "5m"
	ltfCandles := 5
	profile := "swing"

	if c.profileConfig != nil {
		profile = c.profileConfig.Profile
		if c.profileConfig.DirectionTimeframe != "" {
			dirTF = c.profileConfig.DirectionTimeframe
		}
		if c.profileConfig.DirectionMaxCandles > 0 {
			dirCandles = c.profileConfig.DirectionMaxCandles
		}
		if c.profileConfig.LiquidationTimeframe != "" {
			liqTF = c.profileConfig.LiquidationTimeframe
		}
		if c.profileConfig.LiquidationMaxCandles > 0 {
			liqCandles = c.profileConfig.LiquidationMaxCandles
		}
		if c.profileConfig.CHOCHTimeframe != "" {
			chochTF = c.profileConfig.CHOCHTimeframe
		}
		if c.profileConfig.CHOCHMaxAgeCandles > 0 {
			chochMaxAge = c.profileConfig.CHOCHMaxAgeCandles
		}
		if c.profileConfig.ExecutionTimeframe != "" {
			execTF = c.profileConfig.ExecutionTimeframe
		}
		if c.profileConfig.LTFTimeframe != "" {
			ltfTF = c.profileConfig.LTFTimeframe
		}
		if c.profileConfig.LTFCandles > 0 {
			ltfCandles = c.profileConfig.LTFCandles
		}
	}

	config := map[string]interface{}{
		"profile": profile,
		"direction": map[string]interface{}{
			"timeframe":      dirTF,
			"max_candles":    dirCandles,
			"swing_lookback": 5,
		},
		"liquidation": map[string]interface{}{
			"timeframe":      liqTF,
			"max_candles":    liqCandles,
			"swing_lookback": 5,
		},
		"watchlist": map[string]interface{}{
			"choch_timeframe":       chochTF,
			"choch_max_age_candles": chochMaxAge,
			"execution_timeframe":   execTF,
		},
		"execution": map[string]interface{}{
			"ltf_timeframe": ltfTF,
			"ltf_candles":   ltfCandles,
		},
		"chart": map[string]interface{}{
			"default_timeframe": dirTF,
			"default_candles":   dirCandles,
			"candle_options":    []int{100, 186, 200, 300, 400, 500, 1000, 1500, 2000, 3000, 5000},
			"timeframe_options": []string{"1m", "5m", "15m", "30m", "1h", "4h", "1d"},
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

func convertToChartZones(data *models.LiquidationCacheData) []dto.LiquidationZone {
	zones := make([]dto.LiquidationZone, 0)

	if data.POIZones != nil {
		if zonesSlice, ok := data.POIZones.([]interface{}); ok {
			for _, z := range zonesSlice {
				if zoneMap, ok := z.(map[string]interface{}); ok {
					low := handlers.GetFloat(zoneMap, "low")
					high := handlers.GetFloat(zoneMap, "high")
					zoneType := handlers.GetString(zoneMap, "type")
					origin := models.NormalizeZoneOrigin(handlers.GetString(zoneMap, "origin"))

					side := models.OrderSideSell
					if strings.Contains(strings.ToLower(zoneType), models.ZoneTypeSupport) {
						side = models.OrderSideBuy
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
				Side:  models.OrderSideSell,
				Type:  models.LiquidityTypeLiquidityTarget,
			})
		}
		for _, t := range data.LiquidityTargets.BuySideLiquidity {
			zones = append(zones, dto.LiquidationZone{
				Price: t.Price,
				Side:  models.OrderSideBuy,
				Type:  models.LiquidityTypeLiquidityTarget,
			})
		}
	}

	return zones
}

// BinanceFootprint returns real orderflow footprint data from Binance aggTrade stream.
// @Summary Get Binance footprint data
// @Description Fetches real orderflow footprint data with actual executed trades (buy vs sell)
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param timeframe query string false "Candle timeframe" default(5m)
// @Param limit query int false "Number of candles" default(50)
// @Param endTime query int false "End timestamp for pagination (unix ms)"
// @Success 200 {array} object "Footprint candles with price levels"
// @Router /chart/binance-footprint [get]
func (c *Controller) BinanceFootprint(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	timeframeStr := r.URL.Query().Get("timeframe")
	limitStr := r.URL.Query().Get("limit")
	endTimeStr := r.URL.Query().Get("endTime")

	if symbol == "" {
		symbol = "BTCUSDT"
	}

	// Parse timeframe (default 5m for orderflow)
	timeframe := 5 * time.Minute
	timeframeLabel := "5m"
	switch timeframeStr {
	case "1m":
		timeframe = time.Minute
		timeframeLabel = "1m"
	case "3m":
		timeframe = 3 * time.Minute
		timeframeLabel = "3m"
	case "5m":
		timeframe = 5 * time.Minute
		timeframeLabel = "5m"
	case "15m":
		timeframe = 15 * time.Minute
		timeframeLabel = "15m"
	case "30m":
		timeframe = 30 * time.Minute
		timeframeLabel = "30m"
	case "1h":
		timeframe = time.Hour
		timeframeLabel = "1h"
	case "4h":
		timeframe = 4 * time.Hour
		timeframeLabel = "4h"
	}

	limit := 100
	if limitStr != "" {
		if l, err := strconv.Atoi(limitStr); err == nil && l > 0 && l <= 500 {
			limit = l
		}
	}

	// Parse endTime for pagination (load older data)
	var endTime time.Time
	if endTimeStr != "" {
		if et, err := strconv.ParseInt(endTimeStr, 10, 64); err == nil {
			endTime = time.UnixMilli(et)
		}
	}
	if endTime.IsZero() {
		endTime = time.Now()
	}

	// Fetch from Binance REST API
	candles := c.fetchBinanceHistoricalFootprint(symbol, limit, timeframe, timeframeLabel, endTime)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Data-Source", "binance-aggtrade-rest")
	w.Header().Set("X-Candle-Count", fmt.Sprintf("%d", len(candles)))
	w.Header().Set("X-Timeframe", timeframeLabel)
	json.NewEncoder(w).Encode(candles)
}

// fetchBinanceHistoricalFootprint fetches historical aggTrades and builds footprint candles
func (c *Controller) fetchBinanceHistoricalFootprint(symbol string, candleCount int, timeframe time.Duration, timeframeLabel string, endTime time.Time) []map[string]interface{} {
	if candleCount <= 0 {
		candleCount = 100
	}
	if candleCount > 500 {
		candleCount = 500
	}

	// Calculate time range based on timeframe
	endTime = endTime.Truncate(timeframe)
	startTime := endTime.Add(-time.Duration(candleCount) * timeframe)

	// Binance aggTrades limit is 1000 per request, may need multiple requests for longer timeframes
	var allTrades []struct {
		AggTradeID   int64  `json:"a"`
		Price        string `json:"p"`
		Quantity     string `json:"q"`
		FirstTradeID int64  `json:"f"`
		LastTradeID  int64  `json:"l"`
		Timestamp    int64  `json:"T"`
		IsBuyerMaker bool   `json:"m"`
	}

	// Fetch in chunks if needed (for longer timeframes)
	chunkDuration := 60 * time.Minute // Fetch 60 minutes at a time
	currentEnd := endTime

	for currentEnd.After(startTime) {
		currentStart := currentEnd.Add(-chunkDuration)
		if currentStart.Before(startTime) {
			currentStart = startTime
		}

		url := fmt.Sprintf("https://fapi.binance.com/fapi/v1/aggTrades?symbol=%s&startTime=%d&endTime=%d&limit=1000",
			symbol, currentStart.UnixMilli(), currentEnd.UnixMilli())

		resp, err := http.Get(url)
		if err != nil {
			break
		}

		if resp.StatusCode != 200 {
			resp.Body.Close()
			break
		}

		var trades []struct {
			AggTradeID   int64  `json:"a"`
			Price        string `json:"p"`
			Quantity     string `json:"q"`
			FirstTradeID int64  `json:"f"`
			LastTradeID  int64  `json:"l"`
			Timestamp    int64  `json:"T"`
			IsBuyerMaker bool   `json:"m"`
		}

		if err := json.NewDecoder(resp.Body).Decode(&trades); err != nil {
			resp.Body.Close()
			break
		}
		resp.Body.Close()

		allTrades = append(trades, allTrades...) // Prepend older trades
		currentEnd = currentStart

		// Stop if we have enough data
		if len(allTrades) > candleCount*100 {
			break
		}
	}

	if len(allTrades) == 0 {
		return nil
	}

	// Aggregate trades into candles based on timeframe
	timeframeSecs := int64(timeframe.Seconds())
	candleMap := make(map[int64]*struct {
		Open, High, Low, Close float64
		BuyVol, SellVol        float64
		TradeCount             int
		FirstTradeTime         int64
		Levels                 map[string]*struct {
			Price               float64
			BuyVol, SellVol     float64
			BuyCount, SellCount int
		}
	})

	for _, trade := range allTrades {
		price, _ := strconv.ParseFloat(trade.Price, 64)
		qty, _ := strconv.ParseFloat(trade.Quantity, 64)
		// Round to timeframe boundary (unix seconds)
		candleTime := (trade.Timestamp / 1000 / timeframeSecs) * timeframeSecs
		isBuy := !trade.IsBuyerMaker

		candle, exists := candleMap[candleTime]
		if !exists {
			candle = &struct {
				Open, High, Low, Close float64
				BuyVol, SellVol        float64
				TradeCount             int
				FirstTradeTime         int64
				Levels                 map[string]*struct {
					Price               float64
					BuyVol, SellVol     float64
					BuyCount, SellCount int
				}
			}{
				Open:           price,
				High:           price,
				Low:            price,
				Close:          price,
				FirstTradeTime: trade.Timestamp,
				Levels: make(map[string]*struct {
					Price               float64
					BuyVol, SellVol     float64
					BuyCount, SellCount int
				}),
			}
			candleMap[candleTime] = candle
		}

		// Update OHLC
		if price > candle.High {
			candle.High = price
		}
		if price < candle.Low {
			candle.Low = price
		}
		candle.Close = price
		candle.TradeCount++

		// Update volumes
		if isBuy {
			candle.BuyVol += qty
		} else {
			candle.SellVol += qty
		}

		// Update price level
		priceKey := fmt.Sprintf("%.8f", price)
		level, exists := candle.Levels[priceKey]
		if !exists {
			level = &struct {
				Price               float64
				BuyVol, SellVol     float64
				BuyCount, SellCount int
			}{Price: price}
			candle.Levels[priceKey] = level
		}
		if isBuy {
			level.BuyVol += qty
			level.BuyCount++
		} else {
			level.SellVol += qty
			level.SellCount++
		}
	}

	// Convert to output format
	var result []map[string]interface{}
	for ts, candle := range candleMap {
		levels := make([]map[string]interface{}, 0, len(candle.Levels))
		var maxLevelVol float64
		for _, level := range candle.Levels {
			totalVol := level.BuyVol + level.SellVol
			if totalVol > maxLevelVol {
				maxLevelVol = totalVol
			}
			levels = append(levels, map[string]interface{}{
				"price":     level.Price,
				"buyVol":    level.BuyVol,
				"sellVol":   level.SellVol,
				"buyCount":  level.BuyCount,
				"sellCount": level.SellCount,
				"delta":     level.BuyVol - level.SellVol,
			})
		}

		// Sort levels by price descending
		sort.Slice(levels, func(i, j int) bool {
			return levels[i]["price"].(float64) > levels[j]["price"].(float64)
		})

		result = append(result, map[string]interface{}{
			"symbol":      symbol,
			"timestamp":   ts,
			"timeframe":   timeframeLabel,
			"open":        candle.Open,
			"high":        candle.High,
			"low":         candle.Low,
			"close":       candle.Close,
			"volume":      candle.BuyVol + candle.SellVol,
			"buyVolume":   candle.BuyVol,
			"sellVolume":  candle.SellVol,
			"delta":       candle.BuyVol - candle.SellVol,
			"tradeCount":  candle.TradeCount,
			"levels":      levels,
			"maxLevelVol": maxLevelVol,
		})
	}

	// Sort by timestamp
	sort.Slice(result, func(i, j int) bool {
		return result[i]["timestamp"].(int64) < result[j]["timestamp"].(int64)
	})

	// Limit to requested count
	if len(result) > candleCount {
		result = result[len(result)-candleCount:]
	}

	return result
}

// VolumeProfile fetches Volume Profile data for a symbol.
// @Summary Get Volume Profile data
// @Description Fetches Volume Profile analysis including POC, VAH, VAL, HVNs, and LVNs
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string false "Trading symbol" default(BTCUSDT)
// @Param exchange query string false "Exchange name" default(binance)
// @Success 200 {object} models.VolumeProfileCacheData
// @Router /chart/volume-profile [get]
func (c *Controller) VolumeProfile(w http.ResponseWriter, r *http.Request) {
	symbol := r.URL.Query().Get("symbol")
	if symbol == "" {
		symbol = "BTCUSDT"
	}

	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()

	// Try to get from Redis cache first (include exchange name in key)
	key := c.redis.BuildKey(c.exchangeName, "volumeprofile", symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		handlers.Error(w, http.StatusNotFound, "Volume Profile data not found for "+symbol)
		return
	}

	var vpData models.VolumeProfileCacheData
	if err := json.Unmarshal([]byte(data), &vpData); err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to parse Volume Profile data")
		return
	}

	handlers.OK(w, vpData)
}

// AllVolumeProfiles fetches Volume Profile data for all symbols.
// @Summary Get all Volume Profile data
// @Description Fetches Volume Profile analysis for all symbols with watchlist status
// @Tags Chart
// @Accept json
// @Produce json
// @Param exchange query string false "Exchange name" default(binance)
// @Success 200 {array} models.VolumeProfileWithWatchlist
// @Router /volumeprofile/all [get]
func (c *Controller) AllVolumeProfiles(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()

	// Get all volume profile keys (include exchange name in pattern)
	pattern := c.redis.BuildKey(c.exchangeName, "volumeprofile", "*")
	keys, err := c.redis.Keys(ctx, pattern)
	if err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to fetch Volume Profile keys")
		return
	}

	var results []models.VolumeProfileWithWatchlist

	for _, key := range keys {
		data, err := c.redis.Get(ctx, key)
		if err != nil || data == "" {
			continue
		}

		var vpData models.VolumeProfileCacheData
		if err := json.Unmarshal([]byte(data), &vpData); err != nil {
			continue
		}

		// Check if symbol has watchlist entry (include exchange name)
		watchlistKey := c.redis.BuildKey(c.exchangeName, "watchlist", vpData.Symbol)
		watchlistData, _ := c.redis.Get(ctx, watchlistKey)
		hasWatchlist := watchlistData != ""

		var watchlistEntry string
		if hasWatchlist {
			var wl map[string]interface{}
			if json.Unmarshal([]byte(watchlistData), &wl) == nil {
				if entry, ok := wl["entry_type"].(string); ok {
					watchlistEntry = entry
				}
			}
		}

		results = append(results, models.VolumeProfileWithWatchlist{
			VolumeProfileCacheData: vpData,
			HasWatchlist:           hasWatchlist,
			WatchlistEntry:         watchlistEntry,
		})
	}

	// Sort by symbol
	sort.Slice(results, func(i, j int) bool {
		return results[i].Symbol < results[j].Symbol
	})

	handlers.OK(w, results)
}
