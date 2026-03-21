package core

import (
	"math"

	"github.com/asifr/quant-trading/internal/models"
)

// SwingPoint is an alias for models.SwingPoint.
// This alias is kept because SwingPoint is used extensively throughout the core package.
type SwingPoint = models.SwingPoint

// FindSwingPoints detects swing highs and swing lows in the candle data.
// A swing high is a candle whose high is greater than all candles within lookback on both sides.
// A swing low is a candle whose low is less than all candles within lookback on both sides.
// Optional ATR validation: requires price movement of ATRSwingMultiplier * ATR from swing candle.
func FindSwingPoints(candles CandleSlice, cfg models.SwingConfig) (swingHighs, swingLows []SwingPoint) {
	n := len(candles)

	// Need at least lookback*2 + 1 candles for swing detection
	minCandles := cfg.Lookback*2 + 1
	if n < minCandles {
		return nil, nil
	}

	// Calculate ATR for manipulation detection and/or swing validation
	var atr []float64
	if cfg.FilterManipulation || cfg.ATRSwingValidation {
		atrPeriod := cfg.ATRSwingPeriod
		if atrPeriod <= 0 {
			atrPeriod = 14 // Default ATR period for manipulation detection
		}
		atr = CalculateATR(candles, atrPeriod)
	}

	// Pre-compute effective highs and lows for all candles
	effectiveHighs := make([]float64, n)
	effectiveLows := make([]float64, n)

	for i := 0; i < n; i++ {
		candle := &candles[i]
		if cfg.FilterManipulation && atr != nil && !math.IsNaN(atr[i]) {
			effectiveHighs[i], effectiveLows[i] = GetEffectiveHighLow(
				candle,
				atr[i],
				cfg.ManipulationWickThreshold,
				cfg.ManipulationATRMultiplier,
			)
		} else {
			effectiveHighs[i] = candle.High
			effectiveLows[i] = candle.Low
		}
	}

	// ATR swing multiplier from config (no default - must be configured)
	atrSwingMult := cfg.ATRSwingMultiplier

	// Find swing points
	for i := cfg.Lookback; i < n-cfg.Lookback; i++ {
		currentHigh := effectiveHighs[i]
		currentLow := effectiveLows[i]
		currentATR := 0.0
		if atr != nil && i < len(atr) && !math.IsNaN(atr[i]) {
			currentATR = atr[i]
		}

		// Check for swing high
		// A swing high is the highest point in the lookback window
		// If equal highs exist, the FIRST one (leftmost) in the window is the swing high
		isSwingHigh := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 {
				neighborHigh := effectiveHighs[i+j]
				// Fail if neighbor is strictly higher, OR if neighbor is equal but comes before (j < 0)
				if neighborHigh > currentHigh || (neighborHigh == currentHigh && j < 0) {
					isSwingHigh = false
					break
				}
			}
		}

		// ATR validation for swing high: check price movement on both sides
		// For a valid swing high, price must have moved UP significantly from both sides
		// Measure: lowest low on each side should be at least ATR*mult BELOW the swing candle's low
		if isSwingHigh && cfg.ATRSwingValidation && currentATR > 0 {
			requiredMove := currentATR * atrSwingMult
			swingCandleLow := candles[i].Low

			// Check left side: find lowest low in lookback range to the left
			leftLowest := swingCandleLow
			for j := i - cfg.Lookback; j < i; j++ {
				if candles[j].Low < leftLowest {
					leftLowest = candles[j].Low
				}
			}
			// Movement = how much lower the left lowest is compared to swing candle's low
			leftMove := swingCandleLow - leftLowest

			// Check right side: find lowest low in lookback range to the right
			rightLowest := swingCandleLow
			for j := i + 1; j <= i+cfg.Lookback; j++ {
				if candles[j].Low < rightLowest {
					rightLowest = candles[j].Low
				}
			}
			// Movement = how much lower the right lowest is compared to swing candle's low
			rightMove := swingCandleLow - rightLowest

			// Both sides must have price dropped at least requiredMove below swing candle's low
			if leftMove < requiredMove || rightMove < requiredMove {
				isSwingHigh = false
			}
		}

		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{Index: i, Price: currentHigh})
		}

		// Check for swing low
		// A swing low is the lowest point in the lookback window
		// If equal lows exist, the FIRST one (leftmost) in the window is the swing low
		isSwingLow := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 {
				neighborLow := effectiveLows[i+j]
				// Fail if neighbor is strictly lower, OR if neighbor is equal but comes before (j < 0)
				if neighborLow < currentLow || (neighborLow == currentLow && j < 0) {
					isSwingLow = false
					break
				}
			}
		}

		// ATR validation for swing low: check price movement on both sides
		// For a valid swing low, price must have moved DOWN significantly from both sides
		// Measure: highest high on each side should be at least ATR*mult ABOVE the swing candle's high
		if isSwingLow && cfg.ATRSwingValidation && currentATR > 0 {
			requiredMove := currentATR * atrSwingMult
			swingCandleHigh := candles[i].High

			// Check left side: find highest high in lookback range to the left
			leftHighest := swingCandleHigh
			for j := i - cfg.Lookback; j < i; j++ {
				if candles[j].High > leftHighest {
					leftHighest = candles[j].High
				}
			}
			// Movement = how much higher the left highest is compared to swing candle's high
			leftMove := leftHighest - swingCandleHigh

			// Check right side: find highest high in lookback range to the right
			rightHighest := swingCandleHigh
			for j := i + 1; j <= i+cfg.Lookback; j++ {
				if candles[j].High > rightHighest {
					rightHighest = candles[j].High
				}
			}
			// Movement = how much higher the right highest is compared to swing candle's high
			rightMove := rightHighest - swingCandleHigh

			// Both sides must have price risen at least requiredMove above swing candle's high
			if leftMove < requiredMove || rightMove < requiredMove {
				isSwingLow = false
			}
		}

		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{Index: i, Price: currentLow})
		}
	}

	return swingHighs, swingLows
}

// IsValidSwingHigh checks if a specific candle index is a valid swing high.
// A swing high must have its high greater than or equal to all candles within lookback on both sides.
// If equal highs exist, the FIRST one (leftmost) is considered the swing high.
func IsValidSwingHigh(candles CandleSlice, idx, lookback int) bool {
	n := len(candles)
	if idx < lookback || idx >= n-lookback {
		return false
	}

	currentHigh := candles[idx].High
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx {
			neighborHigh := candles[j].High
			// Fail if neighbor is strictly higher, OR if neighbor is equal but comes before (j < idx)
			if neighborHigh > currentHigh || (neighborHigh == currentHigh && j < idx) {
				return false
			}
		}
	}
	return true
}

// IsValidSwingLow checks if a specific candle index is a valid swing low.
// A swing low must have its low less than or equal to all candles within lookback on both sides.
// If equal lows exist, the FIRST one (leftmost) is considered the swing low.
func IsValidSwingLow(candles CandleSlice, idx, lookback int) bool {
	n := len(candles)
	if idx < lookback || idx >= n-lookback {
		return false
	}

	currentLow := candles[idx].Low
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx {
			neighborLow := candles[j].Low
			// Fail if neighbor is strictly lower, OR if neighbor is equal but comes before (j < idx)
			if neighborLow < currentLow || (neighborLow == currentLow && j < idx) {
				return false
			}
		}
	}
	return true
}

// FindSwingLowInRange finds the lowest low price within a range (not necessarily a swing point).
// Used for FVG stop loss calculation.
func FindSwingLowInRange(candles CandleSlice, startIdx, endIdx int) float64 {
	if startIdx < 0 {
		startIdx = 0
	}
	if endIdx > len(candles) {
		endIdx = len(candles)
	}
	if startIdx >= endIdx {
		return 0
	}

	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i < endIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
		}
	}
	return lowestLow
}

// FindSwingHighInRange finds the highest high price within a range (not necessarily a swing point).
// Used for FVG stop loss calculation.
func FindSwingHighInRange(candles CandleSlice, startIdx, endIdx int) float64 {
	if startIdx < 0 {
		startIdx = 0
	}
	if endIdx > len(candles) {
		endIdx = len(candles)
	}
	if startIdx >= endIdx {
		return 0
	}

	highestHigh := candles[startIdx].High
	for i := startIdx + 1; i < endIdx; i++ {
		if candles[i].High > highestHigh {
			highestHigh = candles[i].High
		}
	}
	return highestHigh
}
