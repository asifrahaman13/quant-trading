package orderflow

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/rs/zerolog/log"
)

var (
	binanceRetryAfter   time.Time
	binanceRetryAfterMu sync.RWMutex
)

// Analyzer runs all orderflow algorithms and combines signals.
type Analyzer struct {
	cfg Config
}

// NewAnalyzer creates a new orderflow analyzer with the given config.
func NewAnalyzer(cfg Config) *Analyzer {
	return &Analyzer{cfg: cfg}
}

// Analyze runs all enabled algorithms and returns a combined signal.
// If ANY pattern is detected on the last 2 candles, it returns a valid signal.
// Max age = 2 candles (current forming candle + previous closed candle)
func (a *Analyzer) Analyze(candles []FootprintCandle, atr float64) *CombinedSignal {
	if !a.cfg.Enabled || len(candles) < 2 {
		return nil
	}

	var signals []Signal

	// Get timestamps for max age check (last 2 candles)
	currentCandle := candles[len(candles)-1]
	prevCandle := candles[len(candles)-2]
	minValidTime := prevCandle.Timestamp // Pattern must be on current or previous candle

	// Helper to check if signal is recent enough (max 2 candles old)
	isRecentSignal := func(sig *Signal) bool {
		if sig == nil {
			return false
		}
		// Signal timestamp must be >= previous candle's timestamp
		return !sig.Timestamp.Before(minValidTime)
	}

	// Run each algorithm - only accept signals from last 2 candles
	if sig := DetectDeltaExhaustion(candles, atr, a.cfg.DeltaExhaustion); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := DetectAbsorption(candles, atr, a.cfg.Absorption); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := DetectImbalanceFlip(candles, a.cfg.ImbalanceFlip); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := DetectVolumeSpikeNoProgress(candles, atr, a.cfg.VolumeSpikeNoProgress); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if sig := DetectStackedImbalanceFailure(candles, atr, a.cfg.StackedImbalanceFailure); isRecentSignal(sig) {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Str("description", sig.Description).
			Time("signal_time", sig.Timestamp).
			Time("current_candle", currentCandle.Timestamp).
			Msg("Orderflow pattern detected")
	}

	if len(signals) == 0 {
		return &CombinedSignal{
			Direction:    DirectionNone,
			TotalScore:   0,
			Signals:      nil,
			IsValid:      false,
			Confirmation: "No orderflow patterns detected",
		}
	}

	// Combine signals - any pattern found = valid signal
	return a.combineSignals(signals)
}

// combineSignals combines multiple signals into a single result.
// No scoring - if any signal matches a direction, that direction is valid.
func (a *Analyzer) combineSignals(signals []Signal) *CombinedSignal {
	// Count signals by direction
	var longSignals []Signal
	var shortSignals []Signal

	for _, sig := range signals {
		switch sig.Direction {
		case DirectionLong:
			longSignals = append(longSignals, sig)
		case DirectionShort:
			shortSignals = append(shortSignals, sig)
		}
	}

	// Determine direction based on which has more signals
	// If tied, use the first signal's direction
	var direction Direction
	var confirmation string

	if len(longSignals) > len(shortSignals) {
		direction = DirectionLong
		confirmation = fmt.Sprintf("LONG: %d pattern(s) detected", len(longSignals))
	} else if len(shortSignals) > len(longSignals) {
		direction = DirectionShort
		confirmation = fmt.Sprintf("SHORT: %d pattern(s) detected", len(shortSignals))
	} else if len(longSignals) > 0 {
		// Tied - use first signal
		direction = DirectionLong
		confirmation = fmt.Sprintf("LONG: %d pattern(s) detected", len(longSignals))
	} else if len(shortSignals) > 0 {
		direction = DirectionShort
		confirmation = fmt.Sprintf("SHORT: %d pattern(s) detected", len(shortSignals))
	} else {
		direction = DirectionNone
		confirmation = "No directional patterns"
	}

	return &CombinedSignal{
		Direction:    direction,
		TotalScore:   float64(len(signals)), // Just count of patterns for logging
		Signals:      signals,
		IsValid:      direction != DirectionNone,
		Confirmation: confirmation,
	}
}

// AnalyzeWithDirection checks if orderflow pattern matches HTF direction.
// Pattern is only valid if it aligns with the HTF direction.
func (a *Analyzer) AnalyzeWithDirection(candles []FootprintCandle, atr float64, expectedDirection Direction) *CombinedSignal {
	result := a.Analyze(candles, atr)
	if result == nil {
		return nil
	}

	// Direction MUST match HTF - no exceptions
	if expectedDirection != DirectionNone && result.Direction != DirectionNone {
		if result.Direction != expectedDirection {
			result.IsValid = false
			result.Confirmation = fmt.Sprintf("Pattern %s contradicts HTF direction %s - rejected", result.Direction, expectedDirection)
		} else {
			result.Confirmation = fmt.Sprintf("Pattern %s confirms HTF direction", result.Direction)
		}
	}

	return result
}

// FetchFootprintCandles fetches footprint candles from Binance aggTrades API.
// This function is rate-limit aware and fetches data efficiently.
func FetchFootprintCandles(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) ([]FootprintCandle, error) {
	if limit <= 0 {
		limit = 20 // Reduced default for rate limit safety
	}
	if limit > 50 {
		limit = 50 // Cap at 50 candles to reduce API calls
	}

	// Calculate time range
	endTime = endTime.Truncate(timeframe)
	startTime := endTime.Add(-time.Duration(limit) * timeframe)

	// Fetch aggTrades from Binance
	var allTrades []struct {
		AggTradeID   int64  `json:"a"`
		Price        string `json:"p"`
		Quantity     string `json:"q"`
		FirstTradeID int64  `json:"f"`
		LastTradeID  int64  `json:"l"`
		Timestamp    int64  `json:"T"`
		IsBuyerMaker bool   `json:"m"`
	}

	// Fetch in larger chunks to reduce API calls
	// For 5m timeframe with 20 candles = 100 minutes, use single request if possible
	totalDuration := endTime.Sub(startTime)
	chunkDuration := totalDuration // Try to fetch all in one request
	if chunkDuration > 60*time.Minute {
		chunkDuration = 60 * time.Minute // Max 60 minutes per chunk
	}

	currentEnd := endTime
	maxRequests := 3 // Limit number of API requests per symbol

	for currentEnd.After(startTime) && maxRequests > 0 {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		binanceRetryAfterMu.RLock()
		retryAt := binanceRetryAfter
		binanceRetryAfterMu.RUnlock()
		if time.Now().Before(retryAt) {
			return nil, fmt.Errorf("binance rate limit: backing off until %s", retryAt.Format(time.RFC3339))
		}

		currentStart := currentEnd.Add(-chunkDuration)
		if currentStart.Before(startTime) {
			currentStart = startTime
		}

		url := fmt.Sprintf("https://fapi.binance.com/fapi/v1/aggTrades?symbol=%s&startTime=%d&endTime=%d&limit=1000",
			symbol, currentStart.UnixMilli(), currentEnd.UnixMilli())

		req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
		if err != nil {
			return nil, fmt.Errorf("create request: %w", err)
		}

		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("fetch aggTrades: %w", err)
		}

		if resp.StatusCode == 418 || resp.StatusCode == 429 {
			retrySeconds, _ := strconv.Atoi(resp.Header.Get("Retry-After"))
			if retrySeconds <= 0 {
				retrySeconds = 60
			}
			binanceRetryAfterMu.Lock()
			binanceRetryAfter = time.Now().Add(time.Duration(retrySeconds) * time.Second)
			binanceRetryAfterMu.Unlock()
			resp.Body.Close()
			log.Warn().
				Int("status", resp.StatusCode).
				Int("retry_after_seconds", retrySeconds).
				Str("symbol", symbol).
				Msg("Binance rate limit hit, backing off")
			return nil, fmt.Errorf("binance rate limit: %d (retry after %ds)", resp.StatusCode, retrySeconds)
		}

		if resp.StatusCode != 200 {
			resp.Body.Close()
			return nil, fmt.Errorf("binance API error: %d", resp.StatusCode)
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
			return nil, fmt.Errorf("decode aggTrades: %w", err)
		}
		resp.Body.Close()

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
	return aggregateToFootprintCandles(allTrades, timeframe, limit), nil
}

func aggregateToFootprintCandles(trades []struct {
	AggTradeID   int64  `json:"a"`
	Price        string `json:"p"`
	Quantity     string `json:"q"`
	FirstTradeID int64  `json:"f"`
	LastTradeID  int64  `json:"l"`
	Timestamp    int64  `json:"T"`
	IsBuyerMaker bool   `json:"m"`
}, timeframe time.Duration, limit int) []FootprintCandle {

	timeframeSecs := int64(timeframe.Seconds())

	type candleData struct {
		Open, High, Low, Close float64
		BuyVol, SellVol        float64
		FirstTime              int64
		Levels                 map[string]*PriceLevel
	}

	candleMap := make(map[int64]*candleData)

	for _, trade := range trades {
		price, _ := strconv.ParseFloat(trade.Price, 64)
		qty, _ := strconv.ParseFloat(trade.Quantity, 64)
		candleTime := (trade.Timestamp / 1000 / timeframeSecs) * timeframeSecs
		isBuy := !trade.IsBuyerMaker

		candle, exists := candleMap[candleTime]
		if !exists {
			candle = &candleData{
				Open:      price,
				High:      price,
				Low:       price,
				Close:     price,
				FirstTime: trade.Timestamp,
				Levels:    make(map[string]*PriceLevel),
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
			level = &PriceLevel{Price: price}
			candle.Levels[priceKey] = level
		}
		if isBuy {
			level.BuyVol += qty
			level.BuyCount++
		} else {
			level.SellVol += qty
			level.SellCount++
		}
		level.Delta = level.BuyVol - level.SellVol
	}

	// Convert to slice
	var candles []FootprintCandle
	for ts, data := range candleMap {
		levels := make([]PriceLevel, 0, len(data.Levels))
		for _, level := range data.Levels {
			levels = append(levels, *level)
		}

		// Sort levels by price descending
		sort.Slice(levels, func(i, j int) bool {
			return levels[i].Price > levels[j].Price
		})

		candles = append(candles, FootprintCandle{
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

// CalculateATR calculates ATR from footprint candles.
func CalculateATR(candles []FootprintCandle, period int) float64 {
	if len(candles) < period {
		period = len(candles)
	}
	if period == 0 {
		return 0
	}

	var sum float64
	for i := len(candles) - period; i < len(candles); i++ {
		c := candles[i]
		tr := c.High - c.Low
		if i > 0 {
			prevClose := candles[i-1].Close
			highLowTR := c.High - c.Low
			highPrevTR := c.High - prevClose
			if highPrevTR < 0 {
				highPrevTR = -highPrevTR
			}
			lowPrevTR := c.Low - prevClose
			if lowPrevTR < 0 {
				lowPrevTR = -lowPrevTR
			}
			tr = highLowTR
			if highPrevTR > tr {
				tr = highPrevTR
			}
			if lowPrevTR > tr {
				tr = lowPrevTR
			}
		}
		sum += tr
	}

	return sum / float64(period)
}
