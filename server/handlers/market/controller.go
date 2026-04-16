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

	volumeMA := computeVolumeSMA(candles, 20)

	result := make([]dto.ChartCandle, 0, len(candles))
	for i, candle := range candles {
		result = append(result, dto.ChartCandle{
			Time:       candle.Timestamp.Unix(),
			Open:       candle.Open,
			High:       candle.High,
			Low:        candle.Low,
			Close:      candle.Close,
			Volume:     candle.Volume,
			VolumeMA20: volumeMA[i],
		})
	}

	handlers.OK(w, result)
}

func computeVolumeSMA(candles models.CandleSlice, period int) []*float64 {
	out := make([]*float64, len(candles))
	if period <= 0 || len(candles) == 0 {
		return out
	}

	var sum float64
	for i := 0; i < len(candles); i++ {
		sum += candles[i].Volume
		if i >= period {
			sum -= candles[i-period].Volume
		}
		if i >= period-1 {
			v := sum / float64(period)
			out[i] = &v
		}
	}
	return out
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
		hasCHOCH := false
		if wd, ok := watchlistData[item.Symbol]; ok {
			// Priority order: Volume Rejection > Volume Profile > FVG > OB > BOS-chain-aligned > CHOCH
			if wd.VolumeRejection != nil {
				entry = "volume_rejection"
			} else if wd.VolumeProfile != nil && wd.VolumeProfile.HasCHOCH {
				entry = "volume_profile"
			} else if len(wd.FVGs) > 0 {
				entry = models.EntryZoneTypeFVG
			} else if len(wd.OrderBlocks) > 0 {
				entry = models.EntryZoneTypeOB
			} else if wd.BOSChainAligned != nil && wd.BOSChainAligned.HasPattern {
				entry = models.EntryZoneTypeBOSChainAligned
			} else if wd.CHOCH != nil && wd.CHOCH.HasCHOCH {
				// Use the algorithm type (structure_break or liquidity_sweep) instead of generic "CHOCH"
				if wd.CHOCH.POIZone != nil && wd.CHOCH.POIZone.Algorithm != "" {
					entry = wd.CHOCH.POIZone.Algorithm
				} else {
					entry = "structure_break" // Default to structure_break
				}
			}
			// HasCHOCH is used by the UI "Watchlist" tab to filter rows.
			// Treat any actionable watchlist signal as "watchlist=true" (FVG/OB/VR/VP/CHOCH).
			if wd.VolumeRejection != nil ||
				(wd.VolumeProfile != nil && wd.VolumeProfile.HasCHOCH) ||
				len(wd.FVGs) > 0 ||
				len(wd.OrderBlocks) > 0 ||
				(wd.BOSChainAligned != nil && wd.BOSChainAligned.HasPattern) ||
				(wd.CHOCH != nil && wd.CHOCH.HasCHOCH) {
				hasCHOCH = true
			}
		}

		results = append(results, models.LiquidationWithWatchlist{
			LiquidationCacheData: item,
			HasWatchlist:         watchlistSymbols[item.Symbol],
			HasCHOCH:             hasCHOCH,
			WatchlistEntry:       entry,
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

// ExecutionVP fetches execution Volume Profile data for a symbol from Redis.
// @Summary Get execution Volume Profile data
// @Description Fetches Volume Profile data used for SL calculation during trade execution
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol path string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} models.ExecutionVolumeProfileData
// @Router /chart/execution-vp/{symbol} [get]
func (c *Controller) ExecutionVP(w http.ResponseWriter, r *http.Request) {
	// Extract symbol from path (Gin sets it as a path param)
	path := r.URL.Path
	parts := strings.Split(path, "/")
	symbol := ""
	for i, part := range parts {
		if part == "execution-vp" && i+1 < len(parts) {
			symbol = parts[i+1]
			break
		}
	}

	if symbol == "" {
		handlers.Error(w, http.StatusBadRequest, "symbol is required")
		return
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	key := c.redis.BuildKey(c.exchangeName, models.RedisNSExecutionVP, symbol)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		handlers.OK(w, map[string]interface{}{
			"symbol":  symbol,
			"message": "No execution VP data found",
		})
		return
	}

	var result models.ExecutionVolumeProfileData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		handlers.Error(w, http.StatusInternalServerError, "Failed to parse execution VP data")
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
// @Tags Chart
// @Accept json
// @Produce json
// @Param symbol query string true "Trading symbol"
// @Param exchange query string false "Exchange name" default(coindcx)
// @Success 200 {object} models.DirectionCacheData
// @Router /chart/swingpoints [get]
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
