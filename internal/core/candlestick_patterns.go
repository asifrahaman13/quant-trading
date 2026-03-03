// Package core provides candlestick pattern detection for LTF confirmation.
package core

import (
	"math"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
)

// CandlestickConfig holds configuration for candlestick pattern detection.
type CandlestickConfig struct {
	// Engulfing pattern
	EngulfingMinBodyRatio float64
	EngulfingMaxWickRatio float64 // Max wick as % of candle range (0.3 = 30%)

	// Star patterns (Morning Star, Evening Star)
	StarBodyRatio           float64
	ThreeConsecutiveMinBody float64

	// Tweezer patterns
	TweezerTolerancePct float64

	// Three White Soldiers / Three Black Crows
	ThreeConsecutiveMaxWick float64

	// Zone touch buffer
	ZoneTouchBufferPct float64
}

// CandlestickDetector detects candlestick patterns for LTF confirmation.
type CandlestickDetector struct {
	config CandlestickConfig
}

// Compile-time interface verification
var _ interfaces.CandlestickPatternDetector = (*CandlestickDetector)(nil)

// NewCandlestickDetector creates a new candlestick pattern detector.
func NewCandlestickDetector(cfg CandlestickConfig) *CandlestickDetector {
	return &CandlestickDetector{config: cfg}
}

// GetRejectionWickRatio calculates the rejection wick ratio for a candle.
// For bullish direction: rejection wick is the upper wick (selling pressure)
// For bearish direction: rejection wick is the lower wick (buying pressure)
// Returns the wick size as a ratio of the total candle range (0.0 to 1.0).
func GetRejectionWickRatio(candle *models.Candle, direction string) float64 {
	candleRange := candle.High - candle.Low
	if candleRange == 0 {
		return 0
	}

	var rejectionWick float64
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		// For bearish: lower wick is rejection (buying pressure that failed)
		rejectionWick = math.Min(candle.Open, candle.Close) - candle.Low
	} else {
		// For bullish: upper wick is rejection (selling pressure that failed)
		rejectionWick = candle.High - math.Max(candle.Open, candle.Close)
	}

	return rejectionWick / candleRange
}

// ValidateWickRatio checks if a candle's rejection wick is within the allowed ratio.
// Returns true if the wick is acceptable (below maxRatio), false otherwise.
// If maxRatio is 0 or negative, validation is skipped (returns true).
func ValidateWickRatio(candle *models.Candle, direction string, maxRatio float64) bool {
	if maxRatio <= 0 {
		return true
	}
	return GetRejectionWickRatio(candle, direction) <= maxRatio
}

// CheckEngulfingPair checks if a single candle pair forms an engulfing pattern.
func (d *CandlestickDetector) CheckEngulfingPair(current, previous *models.Candle, direction string, candleIdx int) *models.ConfirmationResult {
	currentBody := math.Abs(current.Close - current.Open)
	previousBody := math.Abs(previous.Close - previous.Open)

	if previousBody == 0 {
		return nil
	}

	bodyRatio := currentBody / previousBody
	if bodyRatio < d.config.EngulfingMinBodyRatio {
		return nil
	}

	// Wick validation for the engulfing (current) candle
	if !ValidateWickRatio(current, direction, d.config.EngulfingMaxWickRatio) {
		return nil
	}

	// For short: bearish engulfing (current is red, engulfs previous green)
	// For long: bullish engulfing (current is green, engulfs previous red)
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		isCurrentRed := current.Close < current.Open
		isPrevGreen := previous.Close > previous.Open
		engulfsBody := current.Open >= previous.Close && current.Close <= previous.Open

		if isCurrentRed && isPrevGreen && engulfsBody {
			return &models.ConfirmationResult{
				Type:      "engulfing",
				CandleIdx: candleIdx,
				Candle:    current,
			}
		}
	} else {
		isCurrentGreen := current.Close > current.Open
		isPrevRed := previous.Close < previous.Open
		engulfsBody := current.Open <= previous.Close && current.Close >= previous.Open

		if isCurrentGreen && isPrevRed && engulfsBody {
			return &models.ConfirmationResult{
				Type:      "engulfing",
				CandleIdx: candleIdx,
				Candle:    current,
			}
		}
	}

	return nil
}

// IsMorningStar checks if three candles form a Morning Star pattern.
// Pattern: Large bearish -> Small body (doji/spinning top) -> Large bullish
func (d *CandlestickDetector) IsMorningStar(first, star, third *models.Candle) bool {
	// First candle must be bearish with significant body
	firstBody := first.Open - first.Close
	firstRange := first.High - first.Low
	if firstBody <= 0 || firstRange == 0 {
		return false
	}
	if firstBody/firstRange < d.config.ThreeConsecutiveMinBody {
		return false
	}

	// Star candle must have small body
	starBody := math.Abs(star.Close - star.Open)
	starRange := star.High - star.Low
	if starRange == 0 {
		starRange = 0.0001
	}
	if starBody/starRange > d.config.StarBodyRatio {
		return false
	}

	// Third candle must be bullish with significant body
	thirdBody := third.Close - third.Open
	thirdRange := third.High - third.Low
	if thirdBody <= 0 || thirdRange == 0 {
		return false
	}
	if thirdBody/thirdRange < d.config.ThreeConsecutiveMinBody {
		return false
	}

	// Third candle should close above midpoint of first candle
	firstMidpoint := (first.Open + first.Close) / 2
	if third.Close < firstMidpoint {
		return false
	}

	// Star should be below first candle's close
	starMidpoint := (star.Open + star.Close) / 2
	if starMidpoint > first.Close {
		return false
	}

	return true
}

// IsEveningStar checks if three candles form an Evening Star pattern.
// Pattern: Large bullish -> Small body (doji/spinning top) -> Large bearish
func (d *CandlestickDetector) IsEveningStar(first, star, third *models.Candle) bool {
	// First candle must be bullish with significant body
	firstBody := first.Close - first.Open
	firstRange := first.High - first.Low
	if firstBody <= 0 || firstRange == 0 {
		return false
	}
	if firstBody/firstRange < d.config.ThreeConsecutiveMinBody {
		return false
	}

	// Star candle must have small body
	starBody := math.Abs(star.Close - star.Open)
	starRange := star.High - star.Low
	if starRange == 0 {
		starRange = 0.0001
	}
	if starBody/starRange > d.config.StarBodyRatio {
		return false
	}

	// Third candle must be bearish with significant body
	thirdBody := third.Open - third.Close
	thirdRange := third.High - third.Low
	if thirdBody <= 0 || thirdRange == 0 {
		return false
	}
	if thirdBody/thirdRange < d.config.ThreeConsecutiveMinBody {
		return false
	}

	// Third candle should close below midpoint of first candle
	firstMidpoint := (first.Open + first.Close) / 2
	if third.Close > firstMidpoint {
		return false
	}

	// Star should be above first candle's close
	starMidpoint := (star.Open + star.Close) / 2
	if starMidpoint < first.Close {
		return false
	}

	return true
}

// IsTweezerBottom checks if two candles form a Tweezer Bottom pattern.
// Pattern: First bearish, second bullish, matching lows
func (d *CandlestickDetector) IsTweezerBottom(first, second *models.Candle) bool {
	// First candle should be bearish
	if first.Close >= first.Open {
		return false
	}

	// Second candle should be bullish
	if second.Close <= second.Open {
		return false
	}

	// Lows should match within tolerance
	avgLow := (first.Low + second.Low) / 2
	tolerance := avgLow * d.config.TweezerTolerancePct / 100
	if math.Abs(first.Low-second.Low) > tolerance {
		return false
	}

	return true
}

// IsTweezerTop checks if two candles form a Tweezer Top pattern.
// Pattern: First bullish, second bearish, matching highs
func (d *CandlestickDetector) IsTweezerTop(first, second *models.Candle) bool {
	// First candle should be bullish
	if first.Close <= first.Open {
		return false
	}

	// Second candle should be bearish
	if second.Close >= second.Open {
		return false
	}

	// Highs should match within tolerance
	avgHigh := (first.High + second.High) / 2
	tolerance := avgHigh * d.config.TweezerTolerancePct / 100
	if math.Abs(first.High-second.High) > tolerance {
		return false
	}

	return true
}

// IsThreeWhiteSoldiers checks if three candles form Three White Soldiers pattern.
// Pattern: Three consecutive bullish candles, each closing higher, with small upper wicks
func (d *CandlestickDetector) IsThreeWhiteSoldiers(first, second, third *models.Candle) bool {
	// All three must be bullish
	if first.Close <= first.Open || second.Close <= second.Open || third.Close <= third.Open {
		return false
	}

	// Each must close higher than the previous
	if second.Close <= first.Close || third.Close <= second.Close {
		return false
	}

	// Each must open within the body of the previous candle
	if second.Open < first.Open || second.Open > first.Close {
		return false
	}
	if third.Open < second.Open || third.Open > second.Close {
		return false
	}

	// Check body size and wick requirements
	candles := []*models.Candle{first, second, third}
	for _, c := range candles {
		body := c.Close - c.Open
		candleRange := c.High - c.Low
		if candleRange == 0 {
			return false
		}
		// Body must be large enough
		if body/candleRange < d.config.ThreeConsecutiveMinBody {
			return false
		}
		// Upper wick (rejection wick) must be small - indicates strong buying pressure
		upperWick := c.High - c.Close
		if d.config.ThreeConsecutiveMaxWick > 0 && upperWick/candleRange > d.config.ThreeConsecutiveMaxWick {
			return false
		}
	}

	return true
}

// IsThreeBlackCrows checks if three candles form Three Black Crows pattern.
// Pattern: Three consecutive bearish candles, each closing lower, with small lower wicks
func (d *CandlestickDetector) IsThreeBlackCrows(first, second, third *models.Candle) bool {
	// All three must be bearish
	if first.Close >= first.Open || second.Close >= second.Open || third.Close >= third.Open {
		return false
	}

	// Each must close lower than the previous
	if second.Close >= first.Close || third.Close >= second.Close {
		return false
	}

	// Each must open within the body of the previous candle
	if second.Open > first.Open || second.Open < first.Close {
		return false
	}
	if third.Open > second.Open || third.Open < second.Close {
		return false
	}

	// Check body size and wick requirements
	candles := []*models.Candle{first, second, third}
	for _, c := range candles {
		body := c.Open - c.Close
		candleRange := c.High - c.Low
		if candleRange == 0 {
			return false
		}
		// Body must be large enough
		if body/candleRange < d.config.ThreeConsecutiveMinBody {
			return false
		}
		// Lower wick (rejection wick) must be small - indicates strong selling pressure
		lowerWick := c.Close - c.Low
		if d.config.ThreeConsecutiveMaxWick > 0 && lowerWick/candleRange > d.config.ThreeConsecutiveMaxWick {
			return false
		}
	}

	return true
}

// CalculateSLFromCandles calculates stop loss from extreme of last N candles.
// CalculateSLFromCandles finds the extreme price among the candles for stop loss placement.
// For short: highest high among the candles (SL above entry)
// For long: lowest low among the candles (SL below entry)
// lookback specifies how many candles to look back from patternEndIdx
func CalculateSLFromCandles(candles models.CandleSlice, patternEndIdx int, direction string, lookback int) float64 {
	if lookback <= 0 {
		lookback = 5
	}

	// Calculate the range of candles to check
	// We want to look at 'lookback' candles ending at patternEndIdx
	endIdx := patternEndIdx
	if endIdx >= len(candles) {
		endIdx = len(candles) - 1
	}

	startIdx := endIdx - lookback + 1
	if startIdx < 0 {
		startIdx = 0
	}

	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		// For short: find highest high (SL goes above)
		highestHigh := candles[startIdx].High
		for i := startIdx + 1; i <= endIdx; i++ {
			if candles[i].High > highestHigh {
				highestHigh = candles[i].High
			}
		}
		return highestHigh
	}

	// For long: find lowest low (SL goes below)
	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i <= endIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
		}
	}
	return lowestLow
}

// CandleTouchesZone checks if a candle touches/overlaps with a zone.
// Optionally applies a buffer to expand the zone.
func CandleTouchesZone(candle *models.Candle, zoneLow, zoneHigh, bufferPct float64) bool {
	buffer := (zoneHigh - zoneLow) * bufferPct
	expandedLow := zoneLow - buffer
	expandedHigh := zoneHigh + buffer

	return candle.Low <= expandedHigh && candle.High >= expandedLow
}
