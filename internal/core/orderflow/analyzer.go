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
func (a *Analyzer) Analyze(candles []FootprintCandle, atr float64) *CombinedSignal {
	if !a.cfg.Enabled || len(candles) == 0 {
		return nil
	}

	var signals []Signal

	// Run each algorithm
	if sig := DetectDeltaExhaustion(candles, atr, a.cfg.DeltaExhaustion); sig != nil {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Float64("strength", sig.Strength).
			Str("description", sig.Description).
			Msg("Orderflow signal detected")
	}

	if sig := DetectAbsorption(candles, atr, a.cfg.Absorption); sig != nil {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Float64("strength", sig.Strength).
			Str("description", sig.Description).
			Msg("Orderflow signal detected")
	}

	if sig := DetectImbalanceFlip(candles, a.cfg.ImbalanceFlip); sig != nil {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Float64("strength", sig.Strength).
			Str("description", sig.Description).
			Msg("Orderflow signal detected")
	}

	if sig := DetectVolumeSpikeNoProgress(candles, atr, a.cfg.VolumeSpikeNoProgress); sig != nil {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Float64("strength", sig.Strength).
			Str("description", sig.Description).
			Msg("Orderflow signal detected")
	}

	if sig := DetectStackedImbalanceFailure(candles, atr, a.cfg.StackedImbalanceFailure); sig != nil {
		signals = append(signals, *sig)
		log.Debug().
			Str("algorithm", string(sig.Algorithm)).
			Str("direction", sig.Direction.String()).
			Float64("strength", sig.Strength).
			Str("description", sig.Description).
			Msg("Orderflow signal detected")
	}

	if len(signals) == 0 {
		return &CombinedSignal{
			Direction:    DirectionNone,
			TotalScore:   0,
			Signals:      nil,
			IsValid:      false,
			Confirmation: "No orderflow signals detected",
		}
	}

	// Combine signals
	return a.combineSignals(signals)
}

// combineSignals combines multiple signals into a single result.
func (a *Analyzer) combineSignals(signals []Signal) *CombinedSignal {
	// Count signals by direction
	longScore := 0.0
	shortScore := 0.0
	longCount := 0
	shortCount := 0

	for _, sig := range signals {
		weightedScore := sig.Strength * sig.Weight
		if sig.Direction == DirectionLong {
			longScore += weightedScore
			longCount++
		} else if sig.Direction == DirectionShort {
			shortScore += weightedScore
			shortCount++
		}
	}

	// Determine dominant direction
	var direction Direction
	var totalScore float64
	var confirmation string

	if longScore > shortScore && longScore >= a.cfg.MinCombinedScore {
		direction = DirectionLong
		totalScore = longScore
		confirmation = fmt.Sprintf("LONG confirmed: %d signals, score=%.2f", longCount, longScore)
	} else if shortScore > longScore && shortScore >= a.cfg.MinCombinedScore {
		direction = DirectionShort
		totalScore = shortScore
		confirmation = fmt.Sprintf("SHORT confirmed: %d signals, score=%.2f", shortCount, shortScore)
	} else {
		direction = DirectionNone
		totalScore = 0
		confirmation = fmt.Sprintf("No confirmation: long=%.2f, short=%.2f (min=%.2f)", longScore, shortScore, a.cfg.MinCombinedScore)
	}

	// Check if multiple signals required
	isValid := totalScore >= a.cfg.MinCombinedScore
	if a.cfg.RequireMultipleSignal {
		if direction == DirectionLong && longCount < 2 {
			isValid = false
			confirmation = "Requires 2+ signals for LONG"
		} else if direction == DirectionShort && shortCount < 2 {
			isValid = false
			confirmation = "Requires 2+ signals for SHORT"
		}
	}

	return &CombinedSignal{
		Direction:    direction,
		TotalScore:   totalScore,
		Signals:      signals,
		IsValid:      isValid,
		Confirmation: confirmation,
	}
}

// AnalyzeWithDirection checks if orderflow confirms a given direction.
func (a *Analyzer) AnalyzeWithDirection(candles []FootprintCandle, atr float64, expectedDirection Direction) *CombinedSignal {
	result := a.Analyze(candles, atr)
	if result == nil {
		return nil
	}

	// Check confirmation mode
	switch a.cfg.ConfirmationMode {
	case "required":
		// Orderflow must match expected direction
		if result.Direction != expectedDirection {
			result.IsValid = false
			result.Confirmation = fmt.Sprintf("Orderflow does not confirm %s (got %s)", expectedDirection, result.Direction)
		}

	case "filter":
		// Orderflow contradiction filters out signal
		if result.Direction != DirectionNone && result.Direction != expectedDirection {
			result.IsValid = false
			result.Confirmation = fmt.Sprintf("Orderflow contradicts %s (signals %s)", expectedDirection, result.Direction)
		}

	case "boost":
		// Orderflow confirmation boosts score (default behavior)
		if result.Direction == expectedDirection {
			result.TotalScore *= 1.5 // 50% boost
			result.Confirmation = fmt.Sprintf("Orderflow confirms %s (boosted score=%.2f)", expectedDirection, result.TotalScore)
		}

	case "independent":
		// Orderflow can generate signals independently
		// No modification needed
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
