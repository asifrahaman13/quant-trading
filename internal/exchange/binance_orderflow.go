// Package exchange provides exchange API implementations and factory functions.
package exchange

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog/log"
	"golang.org/x/time/rate"
)

// BinanceOrderflowProvider implements OrderflowDataProvider for Binance Futures.
type BinanceOrderflowProvider struct {
	baseURL      string
	client       *http.Client
	retryAfter   time.Time
	retryAfterMu sync.RWMutex
	rateLimiter  *rate.Limiter // Rate limiter for API calls
}

// NewBinanceOrderflowProvider creates a new Binance orderflow data provider.
// Uses default rate limit of 2 requests per second (very conservative).
func NewBinanceOrderflowProvider() *BinanceOrderflowProvider {
	return &BinanceOrderflowProvider{
		baseURL: "https://fapi.binance.com",
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
		rateLimiter: rate.NewLimiter(rate.Limit(2), 1), // 2 requests per second, burst of 1
	}
}

// NewBinanceOrderflowProviderWithConfig creates a new Binance orderflow provider with custom config.
func NewBinanceOrderflowProviderWithConfig(baseURL string, timeout time.Duration, rateLimit float64) *BinanceOrderflowProvider {
	if baseURL == "" {
		baseURL = "https://fapi.binance.com"
	}
	if rateLimit <= 0 {
		rateLimit = 2 // Default to 2 requests per second
	}

	log.Info().
		Float64("rate_limit", rateLimit).
		Str("base_url", baseURL).
		Msg("🔧 Creating Binance orderflow provider with rate limiter")

	return &BinanceOrderflowProvider{
		baseURL: baseURL,
		client: &http.Client{
			Timeout: timeout,
		},
		rateLimiter: rate.NewLimiter(rate.Limit(rateLimit), 1),
	}
}

// IsRateLimited returns true if the provider is currently rate limited.
func (p *BinanceOrderflowProvider) IsRateLimited() (bool, time.Time) {
	p.retryAfterMu.RLock()
	defer p.retryAfterMu.RUnlock()
	if time.Now().Before(p.retryAfter) {
		return true, p.retryAfter
	}
	return false, time.Time{}
}

// CheckBanStatus makes a lightweight test request to check if we're currently banned.
// Call this at startup before processing symbols.
func (p *BinanceOrderflowProvider) CheckBanStatus(ctx context.Context) error {
	// Make a simple ping request to check status
	url := fmt.Sprintf("%s/fapi/v1/ping", p.baseURL)

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return fmt.Errorf("create ping request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("ping request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == 418 || resp.StatusCode == 429 {
		retryAfter := resp.Header.Get("Retry-After")
		if retryAfter != "" {
			if seconds, err := strconv.Atoi(retryAfter); err == nil {
				p.retryAfterMu.Lock()
				p.retryAfter = time.Now().Add(time.Duration(seconds) * time.Second)
				p.retryAfterMu.Unlock()
				return fmt.Errorf("binance API is rate limited, retry after %d seconds", seconds)
			}
		}
		return fmt.Errorf("binance API returned %d, likely rate limited", resp.StatusCode)
	}

	log.Info().Msg("✅ Binance API is accessible (not rate limited)")
	return nil
}

// FetchFootprintCandles fetches footprint candles from Binance aggTrades API.
// Uses fromId pagination to fetch all trades in the time range.
func (p *BinanceOrderflowProvider) FetchFootprintCandles(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) ([]models.FootprintCandle, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 50 {
		limit = 50 // Cap at 50 candles to reduce API calls
	}

	// Check rate limit
	if limited, retryAt := p.IsRateLimited(); limited {
		return nil, fmt.Errorf("binance rate limit: backing off until %s", retryAt.Format(time.RFC3339))
	}

	// Calculate time range
	endTime = endTime.Truncate(timeframe).Add(timeframe) // Include current forming candle
	startTime := endTime.Add(-time.Duration(limit) * timeframe)

	// Fetch all trades in the time range using fromId pagination
	var allTrades []interfaces.AggTrade
	var lastTradeID int64 = 0
	maxRequests := 20 // Allow enough requests to cover active symbols

	for i := 0; i < maxRequests; i++ {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		// Re-check rate limit before each request
		if limited, retryAt := p.IsRateLimited(); limited {
			return nil, fmt.Errorf("binance rate limit: backing off until %s", retryAt.Format(time.RFC3339))
		}

		var trades []interfaces.AggTrade
		var err error

		if lastTradeID == 0 {
			// First request: use time range
			trades, err = p.fetchAggTradesByTime(ctx, symbol, startTime.UnixMilli(), endTime.UnixMilli())
		} else {
			// Subsequent requests: use fromId for pagination
			trades, err = p.fetchAggTradesByID(ctx, symbol, lastTradeID+1)
		}

		if err != nil {
			return nil, err
		}

		if len(trades) == 0 {
			break
		}

		// Filter trades within our time range
		for _, t := range trades {
			tradeTime := time.UnixMilli(t.Timestamp)
			if tradeTime.Before(startTime) {
				continue
			}
			if tradeTime.After(endTime) {
				// We've gone past our end time, stop
				break
			}
			allTrades = append(allTrades, t)
		}

		// Check if last trade is past our end time
		lastTrade := trades[len(trades)-1]
		if time.UnixMilli(lastTrade.Timestamp).After(endTime) {
			break
		}

		// If we got less than 1000 trades, we've reached the end
		if len(trades) < 1000 {
			break
		}

		// Update lastTradeID for next pagination
		lastTradeID = lastTrade.AggTradeID
	}

	if len(allTrades) == 0 {
		return nil, nil
	}

	// Log trade coverage
	firstTrade := allTrades[0]
	lastTrade := allTrades[len(allTrades)-1]
	actualDuration := time.UnixMilli(lastTrade.Timestamp).Sub(time.UnixMilli(firstTrade.Timestamp))

	log.Debug().
		Str("symbol", symbol).
		Int("total_trades", len(allTrades)).
		Time("first_trade", time.UnixMilli(firstTrade.Timestamp)).
		Time("last_trade", time.UnixMilli(lastTrade.Timestamp)).
		Dur("duration", actualDuration).
		Msg("🔍 Orderflow: trades fetched")

	// Aggregate into footprint candles
	candles := p.aggregateToFootprintCandles(allTrades, timeframe, limit)

	log.Debug().
		Str("symbol", symbol).
		Int("candles_created", len(candles)).
		Msg("🔍 Orderflow: aggregation complete")

	return candles, nil
}

// fetchAggTradesByTime fetches trades using startTime/endTime.
func (p *BinanceOrderflowProvider) fetchAggTradesByTime(ctx context.Context, symbol string, startTimeMs, endTimeMs int64) ([]interfaces.AggTrade, error) {
	url := fmt.Sprintf("%s/fapi/v1/aggTrades?symbol=%s&startTime=%d&endTime=%d&limit=1000",
		p.baseURL, symbol, startTimeMs, endTimeMs)
	return p.doFetchAggTrades(ctx, url, symbol)
}

// fetchAggTradesByID fetches trades using fromId for pagination.
func (p *BinanceOrderflowProvider) fetchAggTradesByID(ctx context.Context, symbol string, fromID int64) ([]interfaces.AggTrade, error) {
	url := fmt.Sprintf("%s/fapi/v1/aggTrades?symbol=%s&fromId=%d&limit=1000",
		p.baseURL, symbol, fromID)
	return p.doFetchAggTrades(ctx, url, symbol)
}

// doFetchAggTrades performs the actual HTTP request to fetch trades.
func (p *BinanceOrderflowProvider) doFetchAggTrades(ctx context.Context, url string, symbol string) ([]interfaces.AggTrade, error) {
	// Wait for rate limiter before making request
	if p.rateLimiter != nil {
		if err := p.rateLimiter.Wait(ctx); err != nil {
			return nil, fmt.Errorf("rate limiter wait: %w", err)
		}
	}

	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	resp, err := p.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch aggTrades: %w", err)
	}
	defer resp.Body.Close()

	// Handle rate limiting
	if resp.StatusCode == 418 || resp.StatusCode == 429 {
		retrySeconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
		if retrySeconds <= 0 {
			retrySeconds = 60
		}
		p.retryAfterMu.Lock()
		p.retryAfter = time.Now().Add(time.Duration(retrySeconds) * time.Second)
		p.retryAfterMu.Unlock()
		log.Warn().
			Int("status", resp.StatusCode).
			Int("retry_after_seconds", retrySeconds).
			Str("symbol", symbol).
			Msg("Binance rate limit hit, backing off")
		return nil, fmt.Errorf("binance rate limit: %d (retry after %ds)", resp.StatusCode, retrySeconds)
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("binance API error: %d", resp.StatusCode)
	}

	// Parse response
	var rawTrades []struct {
		AggTradeID   int64  `json:"a"`
		Price        string `json:"p"`
		Quantity     string `json:"q"`
		FirstTradeID int64  `json:"f"`
		LastTradeID  int64  `json:"l"`
		Timestamp    int64  `json:"T"`
		IsBuyerMaker bool   `json:"m"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&rawTrades); err != nil {
		return nil, fmt.Errorf("decode aggTrades: %w", err)
	}

	// Convert to interface type
	trades := make([]interfaces.AggTrade, len(rawTrades))
	for i, t := range rawTrades {
		price, _ := strconv.ParseFloat(t.Price, 64)
		qty, _ := strconv.ParseFloat(t.Quantity, 64)
		trades[i] = interfaces.AggTrade{
			AggTradeID:   t.AggTradeID,
			Price:        price,
			Quantity:     qty,
			FirstTradeID: t.FirstTradeID,
			LastTradeID:  t.LastTradeID,
			Timestamp:    t.Timestamp,
			IsBuyerMaker: t.IsBuyerMaker,
		}
	}

	return trades, nil
}

// FetchAggTradesRange fetches aggTrades for a time range with parallel chunking.
// This is useful for CVD calculation where we need all trades in a range.
func (p *BinanceOrderflowProvider) FetchAggTradesRange(ctx context.Context, symbol string, startTime, endTime time.Time, maxConcurrent int) ([]interfaces.AggTrade, error) {
	if maxConcurrent <= 0 {
		maxConcurrent = 5
	}

	// Chunk into 2-hour segments (Binance returns max 1000 trades per request)
	chunkDuration := 2 * time.Hour

	type chunkResult struct {
		startTime int64
		trades    []interfaces.AggTrade
		err       error
	}

	var chunks []struct{ start, end time.Time }
	currentEnd := endTime
	for currentEnd.After(startTime) {
		currentStart := currentEnd.Add(-chunkDuration)
		if currentStart.Before(startTime) {
			currentStart = startTime
		}
		chunks = append(chunks, struct{ start, end time.Time }{currentStart, currentEnd})
		currentEnd = currentStart
	}

	// Fetch chunks in parallel with semaphore
	results := make(chan chunkResult, len(chunks))
	semaphore := make(chan struct{}, maxConcurrent)

	var wg sync.WaitGroup
	for _, chunk := range chunks {
		wg.Add(1)
		go func(start, end time.Time) {
			defer wg.Done()
			semaphore <- struct{}{}        // Acquire
			defer func() { <-semaphore }() // Release

			trades, err := p.fetchAggTradesByTime(ctx, symbol, start.UnixMilli(), end.UnixMilli())
			results <- chunkResult{startTime: start.UnixMilli(), trades: trades, err: err}
		}(chunk.start, chunk.end)
	}

	// Close results channel when all goroutines complete
	go func() {
		wg.Wait()
		close(results)
	}()

	// Collect results
	chunkMap := make(map[int64][]interfaces.AggTrade)
	for result := range results {
		if result.err != nil {
			log.Warn().Err(result.err).Str("symbol", symbol).Msg("Chunk fetch failed")
			continue
		}
		chunkMap[result.startTime] = result.trades
	}

	// Sort chunks by start time and combine
	var sortedKeys []int64
	for k := range chunkMap {
		sortedKeys = append(sortedKeys, k)
	}
	sort.Slice(sortedKeys, func(i, j int) bool { return sortedKeys[i] < sortedKeys[j] })

	var allTrades []interfaces.AggTrade
	for _, k := range sortedKeys {
		allTrades = append(allTrades, chunkMap[k]...)
	}

	return allTrades, nil
}

// aggregateToFootprintCandles converts raw trades to footprint candles.
func (p *BinanceOrderflowProvider) aggregateToFootprintCandles(trades []interfaces.AggTrade, timeframe time.Duration, limit int) []models.FootprintCandle {
	timeframeSecs := int64(timeframe.Seconds())

	type candleData struct {
		Open, High, Low, Close float64
		BuyVol, SellVol        float64
		FirstTime              int64
		Levels                 map[string]*models.PriceLevel
	}

	candleMap := make(map[int64]*candleData)

	for _, trade := range trades {
		candleTime := (trade.Timestamp / 1000 / timeframeSecs) * timeframeSecs
		isBuy := !trade.IsBuyerMaker

		candle, exists := candleMap[candleTime]
		if !exists {
			candle = &candleData{
				Open:      trade.Price,
				High:      trade.Price,
				Low:       trade.Price,
				Close:     trade.Price,
				FirstTime: trade.Timestamp,
				Levels:    make(map[string]*models.PriceLevel),
			}
			candleMap[candleTime] = candle
		}

		// Update OHLC
		if trade.Price > candle.High {
			candle.High = trade.Price
		}
		if trade.Price < candle.Low {
			candle.Low = trade.Price
		}
		candle.Close = trade.Price

		// Update volumes
		if isBuy {
			candle.BuyVol += trade.Quantity
		} else {
			candle.SellVol += trade.Quantity
		}

		// Update price level
		priceKey := fmt.Sprintf("%.8f", trade.Price)
		level, exists := candle.Levels[priceKey]
		if !exists {
			level = &models.PriceLevel{Price: trade.Price}
			candle.Levels[priceKey] = level
		}
		if isBuy {
			level.BuyVol += trade.Quantity
			level.BuyCount++
		} else {
			level.SellVol += trade.Quantity
			level.SellCount++
		}
		level.Delta = level.BuyVol - level.SellVol
	}

	// Convert to slice
	var candles []models.FootprintCandle
	for ts, data := range candleMap {
		levels := make([]models.PriceLevel, 0, len(data.Levels))
		for _, level := range data.Levels {
			levels = append(levels, *level)
		}

		// Sort levels by price descending
		sort.Slice(levels, func(i, j int) bool {
			return levels[i].Price > levels[j].Price
		})

		candles = append(candles, models.FootprintCandle{
			Timestamp:  time.Unix(ts, 0),
			Open:       data.Open,
			High:       data.High,
			Low:        data.Low,
			Close:      data.Close,
			BuyVolume:  data.BuyVol,
			SellVolume: data.SellVol,
			Delta:      data.BuyVol - data.SellVol,
			Levels:     levels,
		})
	}

	// Sort by timestamp
	sort.Slice(candles, func(i, j int) bool {
		return candles[i].Timestamp.Before(candles[j].Timestamp)
	})

	// Limit to requested count (most recent)
	if len(candles) > limit {
		candles = candles[len(candles)-limit:]
	}

	return candles
}

// Ensure BinanceOrderflowProvider implements OrderflowDataProvider
var _ interfaces.OrderflowDataProvider = (*BinanceOrderflowProvider)(nil)
