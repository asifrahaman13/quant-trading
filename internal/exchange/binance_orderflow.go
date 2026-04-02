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
)

// BinanceOrderflowProvider implements OrderflowDataProvider for Binance Futures.
type BinanceOrderflowProvider struct {
	baseURL      string
	client       *http.Client
	retryAfter   time.Time
	retryAfterMu sync.RWMutex
}

// NewBinanceOrderflowProvider creates a new Binance orderflow data provider.
func NewBinanceOrderflowProvider() *BinanceOrderflowProvider {
	return &BinanceOrderflowProvider{
		baseURL: "https://fapi.binance.com",
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

// NewBinanceOrderflowProviderWithConfig creates a new Binance orderflow provider with custom config.
func NewBinanceOrderflowProviderWithConfig(baseURL string, timeout time.Duration) *BinanceOrderflowProvider {
	if baseURL == "" {
		baseURL = "https://fapi.binance.com"
	}
	return &BinanceOrderflowProvider{
		baseURL: baseURL,
		client: &http.Client{
			Timeout: timeout,
		},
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

// FetchFootprintCandles fetches footprint candles from Binance aggTrades API.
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
	endTime = endTime.Truncate(timeframe)
	startTime := endTime.Add(-time.Duration(limit) * timeframe)

	// Fetch aggTrades
	var allTrades []interfaces.AggTrade

	// Fetch in larger chunks to reduce API calls
	totalDuration := endTime.Sub(startTime)
	chunkDuration := totalDuration
	if chunkDuration > 60*time.Minute {
		chunkDuration = 60 * time.Minute
	}

	currentEnd := endTime
	maxRequests := 3 // Limit number of API requests per symbol

	for currentEnd.After(startTime) && maxRequests > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		// Re-check rate limit before each request
		if limited, retryAt := p.IsRateLimited(); limited {
			return nil, fmt.Errorf("binance rate limit: backing off until %s", retryAt.Format(time.RFC3339))
		}

		currentStart := currentEnd.Add(-chunkDuration)
		if currentStart.Before(startTime) {
			currentStart = startTime
		}

		trades, err := p.fetchAggTrades(ctx, symbol, currentStart.UnixMilli(), currentEnd.UnixMilli())
		if err != nil {
			return nil, err
		}

		allTrades = append(trades, allTrades...)
		currentEnd = currentStart
		maxRequests--

		// Stop if we have enough data
		if len(allTrades) > limit*30 {
			break
		}
	}

	if len(allTrades) == 0 {
		return nil, nil
	}

	// Aggregate into footprint candles
	return p.aggregateToFootprintCandles(allTrades, timeframe, limit), nil
}

// fetchAggTrades fetches aggregated trades from Binance API.
func (p *BinanceOrderflowProvider) fetchAggTrades(ctx context.Context, symbol string, startTimeMs, endTimeMs int64) ([]interfaces.AggTrade, error) {
	url := fmt.Sprintf("%s/fapi/v1/aggTrades?symbol=%s&startTime=%d&endTime=%d&limit=1000",
		p.baseURL, symbol, startTimeMs, endTimeMs)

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
