package core

import "github.com/asifr/quant-trading/internal/models"

func findHighestHighFromIdx(candles models.CandleSlice, startIdx int) int {
	highestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].High > candles[highestIdx].High {
			highestIdx = i
		}
	}
	return highestIdx
}

func findLowestLowFromIdx(candles models.CandleSlice, startIdx int) int {
	lowestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].Low < candles[lowestIdx].Low {
			lowestIdx = i
		}
	}
	return lowestIdx
}

// CalculateFibPOIZoneFromLastBOS calculates a CHOCH-style POI zone using a fib retracement.
//
// This matches the logic used by CHOCH POI zones:
// - Bullish: draw fibs from lastBOS low to the highest high after lastBOS; POI is [fibLow, fibHigh - fibLevel*(range)]
// - Bearish: draw fibs from lastBOS high to the lowest low after lastBOS; POI is [fibLow + fibLevel*(range), fibHigh]
//
// Returns (low, high, startIdx, endIdx). If inputs are invalid, returns zeros and -1 indices.
func CalculateFibPOIZoneFromLastBOS(candles models.CandleSlice, lastBOSIdx int, direction string, fibLevel float64) (low, high float64, startIdx, endIdx int) {
	if len(candles) == 0 || lastBOSIdx < 0 || lastBOSIdx >= len(candles) {
		return 0, 0, -1, -1
	}

	// Default fib level if unset
	if fibLevel <= 0 {
		fibLevel = 0.5
	}

	switch direction {
	case models.DirectionBullish, models.TradeSideLong:
		highestIdx := findHighestHighFromIdx(candles, lastBOSIdx)
		fibLow := candles[lastBOSIdx].Low
		fibHigh := candles[highestIdx].High
		fullRange := fibHigh - fibLow
		return fibLow, fibHigh - fibLevel*fullRange, lastBOSIdx, highestIdx

	case models.DirectionBearish, models.TradeSideShort:
		lowestIdx := findLowestLowFromIdx(candles, lastBOSIdx)
		fibHigh := candles[lastBOSIdx].High
		fibLow := candles[lowestIdx].Low
		fullRange := fibHigh - fibLow
		return fibLow + fibLevel*fullRange, fibHigh, lastBOSIdx, lowestIdx
	}

	return 0, 0, -1, -1
}
