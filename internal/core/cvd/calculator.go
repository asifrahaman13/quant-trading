// Package cvd provides Cumulative Volume Delta calculation from aggTrades data.
package cvd

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
)

// Calculator calculates CVD from footprint candles.
type Calculator struct {
	provider interfaces.OrderflowDataProvider
}

// NewCalculator creates a new CVD calculator.
func NewCalculator(provider interfaces.OrderflowDataProvider) *Calculator {
	return &Calculator{provider: provider}
}

// CVDPoint represents a single CVD data point.
type CVDPoint struct {
	Time      time.Time `json:"time"`
	Timestamp int64     `json:"timestamp"`
	Delta     float64   `json:"delta"`    // Per-candle delta (buy - sell)
	CVD       float64   `json:"cvd"`      // Cumulative delta
	BuyVol    float64   `json:"buy_vol"`  // Buy volume for this candle
	SellVol   float64   `json:"sell_vol"` // Sell volume for this candle
}

// CVDResult contains the full CVD calculation result.
type CVDResult struct {
	Symbol    string     `json:"symbol"`
	Timeframe string     `json:"timeframe"`
	StartTime time.Time  `json:"start_time"`
	EndTime   time.Time  `json:"end_time"`
	Points    []CVDPoint `json:"points"`

	// Summary stats
	TotalDelta    float64 `json:"total_delta"`    // Final CVD value
	MaxCVD        float64 `json:"max_cvd"`        // Highest CVD reached
	MinCVD        float64 `json:"min_cvd"`        // Lowest CVD reached
	TotalBuyVol   float64 `json:"total_buy_vol"`  // Total buy volume
	TotalSellVol  float64 `json:"total_sell_vol"` // Total sell volume
	BuyDominance  float64 `json:"buy_dominance"`  // Buy volume / total volume
	SellDominance float64 `json:"sell_dominance"` // Sell volume / total volume
}

// Calculate computes CVD from footprint candles.
func (c *Calculator) Calculate(candles []models.FootprintCandle) *CVDResult {
	if len(candles) == 0 {
		return nil
	}

	result := &CVDResult{
		Points: make([]CVDPoint, 0, len(candles)),
	}

	var cvd float64
	var maxCVD, minCVD float64
	var totalBuy, totalSell float64

	for i, candle := range candles {
		delta := candle.BuyVolume - candle.SellVolume
		cvd += delta

		if i == 0 {
			result.StartTime = candle.Timestamp
			maxCVD = cvd
			minCVD = cvd
		}

		if cvd > maxCVD {
			maxCVD = cvd
		}
		if cvd < minCVD {
			minCVD = cvd
		}

		totalBuy += candle.BuyVolume
		totalSell += candle.SellVolume

		result.Points = append(result.Points, CVDPoint{
			Time:      candle.Timestamp,
			Timestamp: candle.Timestamp.Unix(),
			Delta:     delta,
			CVD:       cvd,
			BuyVol:    candle.BuyVolume,
			SellVol:   candle.SellVolume,
		})

		result.EndTime = candle.Timestamp
	}

	result.TotalDelta = cvd
	result.MaxCVD = maxCVD
	result.MinCVD = minCVD
	result.TotalBuyVol = totalBuy
	result.TotalSellVol = totalSell

	totalVol := totalBuy + totalSell
	if totalVol > 0 {
		result.BuyDominance = totalBuy / totalVol
		result.SellDominance = totalSell / totalVol
	}

	return result
}

// CalculateFromProvider fetches footprint candles and calculates CVD.
func (c *Calculator) CalculateFromProvider(ctx context.Context, symbol string, timeframe time.Duration, limit int, endTime time.Time) (*CVDResult, error) {
	candles, err := c.provider.FetchFootprintCandles(ctx, symbol, timeframe, limit, endTime)
	if err != nil {
		return nil, err
	}

	result := c.Calculate(candles)
	if result != nil {
		result.Symbol = symbol
		result.Timeframe = timeframe.String()
	}

	return result, nil
}

// CalculateFromTime calculates CVD starting from a specific time (e.g., impulsive move end).
func (c *Calculator) CalculateFromTime(ctx context.Context, symbol string, timeframe time.Duration, startTime time.Time) (*CVDResult, error) {
	// Calculate how many candles from startTime to now
	candleCount := int(time.Since(startTime) / timeframe)
	if candleCount < 10 {
		candleCount = 10
	}
	if candleCount > 500 {
		candleCount = 500
	}

	candles, err := c.provider.FetchFootprintCandles(ctx, symbol, timeframe, candleCount, time.Now())
	if err != nil {
		return nil, err
	}

	// Filter candles to only include those after startTime
	filtered := make([]models.FootprintCandle, 0)
	for _, candle := range candles {
		if candle.Timestamp.After(startTime) || candle.Timestamp.Equal(startTime) {
			filtered = append(filtered, candle)
		}
	}

	result := c.Calculate(filtered)
	if result != nil {
		result.Symbol = symbol
		result.Timeframe = timeframe.String()
	}

	return result, nil
}

// IsBullishDivergence checks if price is falling but CVD is rising (bullish signal).
func (r *CVDResult) IsBullishDivergence(priceChange float64) bool {
	if len(r.Points) < 2 {
		return false
	}
	// Price falling (negative change) but CVD rising (positive total delta)
	return priceChange < 0 && r.TotalDelta > 0
}

// IsBearishDivergence checks if price is rising but CVD is falling (bearish signal).
func (r *CVDResult) IsBearishDivergence(priceChange float64) bool {
	if len(r.Points) < 2 {
		return false
	}
	// Price rising (positive change) but CVD falling (negative total delta)
	return priceChange > 0 && r.TotalDelta < 0
}

// GetTrend returns the CVD trend direction.
func (r *CVDResult) GetTrend() string {
	if r.TotalDelta > 0 {
		return "bullish"
	} else if r.TotalDelta < 0 {
		return "bearish"
	}
	return "neutral"
}

// GetStrength returns the CVD strength as a percentage (0-100).
// Based on how far CVD moved relative to its range.
func (r *CVDResult) GetStrength() float64 {
	cvdRange := r.MaxCVD - r.MinCVD
	if cvdRange == 0 {
		return 0
	}

	// How far is current CVD from the midpoint?
	midpoint := (r.MaxCVD + r.MinCVD) / 2
	deviation := r.TotalDelta - midpoint
	strength := (deviation / (cvdRange / 2)) * 100

	if strength < -100 {
		strength = -100
	}
	if strength > 100 {
		strength = 100
	}

	return strength
}

// CVDConfirmation holds the result of CVD slope confirmation check.
type CVDConfirmation struct {
	IsValid      bool    `json:"is_valid"`
	Slope        float64 `json:"slope"`
	Direction    string  `json:"direction"` // "bullish", "bearish", "neutral"
	LookbackUsed int     `json:"lookback_used"`
	StartCVD     float64 `json:"start_cvd"`
	EndCVD       float64 `json:"end_cvd"`
}

// CheckBuyConfirmation checks if CVD slope confirms a BUY setup.
// Returns true if CVD is increasing (slope > 0) over the lookback period.
func (r *CVDResult) CheckBuyConfirmation(lookback int) *CVDConfirmation {
	conf := r.calculateSlope(lookback)
	conf.IsValid = conf.Slope > 0
	return conf
}

// CheckSellConfirmation checks if CVD slope confirms a SELL setup.
// Returns true if CVD is decreasing (slope < 0) over the lookback period.
func (r *CVDResult) CheckSellConfirmation(lookback int) *CVDConfirmation {
	conf := r.calculateSlope(lookback)
	conf.IsValid = conf.Slope < 0
	return conf
}

// CheckConfirmation checks if CVD confirms the given direction.
// direction should be "long"/"bullish" for buy, "short"/"bearish" for sell.
func (r *CVDResult) CheckConfirmation(direction string, lookback int) *CVDConfirmation {
	switch direction {
	case "long", "bullish", "buy":
		return r.CheckBuyConfirmation(lookback)
	case "short", "bearish", "sell":
		return r.CheckSellConfirmation(lookback)
	default:
		return &CVDConfirmation{IsValid: false, Direction: "unknown"}
	}
}

// calculateSlope calculates the CVD slope over the lookback period.
// slope = (CVD[current] - CVD[current - lookback]) / lookback
func (r *CVDResult) calculateSlope(lookback int) *CVDConfirmation {
	if len(r.Points) < 2 {
		return &CVDConfirmation{
			IsValid:      false,
			Slope:        0,
			Direction:    "neutral",
			LookbackUsed: 0,
		}
	}

	// Adjust lookback if we don't have enough data
	actualLookback := lookback
	if actualLookback >= len(r.Points) {
		actualLookback = len(r.Points) - 1
	}
	if actualLookback < 1 {
		actualLookback = 1
	}

	// Get CVD values
	currentIdx := len(r.Points) - 1
	startIdx := currentIdx - actualLookback

	endCVD := r.Points[currentIdx].CVD
	startCVD := r.Points[startIdx].CVD

	// Calculate slope
	slope := (endCVD - startCVD) / float64(actualLookback)

	// Determine direction
	direction := "neutral"
	if slope > 0 {
		direction = "bullish"
	} else if slope < 0 {
		direction = "bearish"
	}

	return &CVDConfirmation{
		Slope:        slope,
		Direction:    direction,
		LookbackUsed: actualLookback,
		StartCVD:     startCVD,
		EndCVD:       endCVD,
	}
}
