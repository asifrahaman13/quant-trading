package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// DetectLiquiditySweepCHOCH detects CHOCH using the Liquidity Sweep Reversal algorithm.
// This algorithm detects when price sweeps liquidity above/below a BOS level and rejects,
// then breaks an internal level to confirm the reversal.
//
// For Bearish HTF (looking for bearish entry - short):
//  1. Build bullish BOS chain (higher highs)
//  2. Find sweep candle: wicks above last BOS high, closes below it
//  3. Find internal low between sweep candle and last BOS
//  4. Find break candle: closes below internal low
//  5. POI zone: sweep candle to break candle
//
// For Bullish HTF (looking for bullish entry - long):
//  1. Build bearish BOS chain (lower lows)
//  2. Find sweep candle: wicks below last BOS low, closes above it
//  3. Find internal high between sweep candle and last BOS
//  4. Find break candle: closes above internal high
//  5. POI zone: sweep candle to break candle
func DetectLiquiditySweepCHOCH(candles models.CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string, startTimestamp int64) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		Algorithm:      models.CHOCHAlgorithmLiquiditySweep,
		PrevStructure:  models.DirectionRanged,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		SwingType:      "",
		BreakPrice:     0,
		BreakCandleIdx: -1,
		SweepCandleIdx: -1,
		CandleCount:    len(candles),
	}

	if len(candles) < 10 {
		return result
	}

	// Determine start index
	startIdx := 0
	if startTimestamp > 0 {
		for i := 0; i < len(candles); i++ {
			if candles[i].Timestamp.Unix() >= startTimestamp {
				startIdx = i
				break
			}
		}
		if len(candles)-startIdx < 10 {
			return result
		}
	} else {
		lookbackCandles := len(candles)
		if cfg.CHOCHAnalysisCandles > 0 && lookbackCandles > cfg.CHOCHAnalysisCandles {
			lookbackCandles = cfg.CHOCHAnalysisCandles
		}
		startIdx = len(candles) - lookbackCandles
		if startIdx < 0 {
			startIdx = 0
		}
	}

	currentCandleIdx := len(candles) - 1
	// Use pattern-specific max age from LiquiditySweep config
	maxAge := cfg.Patterns.LiquiditySweep.MaxAgeCandles
	if maxAge <= 0 {
		maxAge = cfg.CHOCHMaxAgeCandles // Fallback to legacy config
	}
	if maxAge <= 0 {
		maxAge = 100 // Default fallback
	}
	swingLookback := cfg.CHOCHSwingLookback

	switch htfDirection {
	case models.DirectionBearish:
		return detectBearishLiquiditySweep(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	case models.DirectionBullish:
		return detectBullishLiquiditySweep(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	}

	return result
}

// detectBearishLiquiditySweep detects bearish CHOCH via liquidity sweep.
// In bearish HTF, we build a bullish BOS chain (higher highs), then look for:
// 1. Sweep candle: wicks above last BOS high, closes below it (failed breakout)
// 2. Internal low: lowest low between last BOS and sweep candle
// 3. Break candle: closes below internal low (confirms reversal)
func detectBearishLiquiditySweep(candles models.CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		Algorithm:      models.CHOCHAlgorithmLiquiditySweep,
		PrevStructure:  models.DirectionBullish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
		SweepCandleIdx: -1,
		CandleCount:    len(candles),
	}

	// Step 1: Find the LOWEST point from startIdx - this IS B1
	lowestIdx := findLowestLow(candles, startIdx)

	debug(cfg, "🔍 Liquidity Sweep (Bearish): B1 found", map[string]any{
		"symbol": symbol,
		"b1_idx": lowestIdx,
		"b1_low": candles[lowestIdx].Low,
	})

	// Step 2: Build BOS chain (higher highs)
	var allBOS []models.BOSInfo
	var bosLevels []models.BOSLevel

	allBOS = append(allBOS, models.BOSInfo{Idx: lowestIdx, Level: candles[lowestIdx].High})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:         lowestIdx,
		Price:         candles[lowestIdx].High,
		BOSPrice:      candles[lowestIdx].High,
		Timestamp:     candles[lowestIdx].Timestamp.Unix(),
		IsValid:       true,
		InvalidatedBy: -1,
	})

	currentLevel := candles[lowestIdx].High
	searchFrom := lowestIdx + 1

	for {
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			if candles[i].Close > currentLevel {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Validate as swing high
		if swingLookback > 0 {
			if bosIdx < swingLookback {
				searchFrom = bosIdx + 1
				continue
			}

			currentHigh := candles[bosIdx].High
			isValid := true
			for j := bosIdx - swingLookback; j < bosIdx; j++ {
				if candles[j].High > currentHigh {
					isValid = false
					break
				}
			}

			if isValid {
				rightEnd := bosIdx + swingLookback + 1
				if rightEnd > len(candles) {
					rightEnd = len(candles)
				}
				for j := bosIdx + 1; j < rightEnd; j++ {
					if candles[j].High > currentHigh {
						isValid = false
						break
					}
				}
			}

			if !isValid {
				searchFrom = bosIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSInfo{Idx: bosIdx, Level: currentLevel})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:         bosIdx,
			Price:         currentLevel,
			BOSPrice:      candles[bosIdx].Close,
			Timestamp:     candles[bosIdx].Timestamp.Unix(),
			IsValid:       true,
			InvalidatedBy: -1,
		})

		currentLevel = candles[bosIdx].High
		searchFrom = bosIdx + 1
	}

	result.BOSLevels = bosLevels

	if len(allBOS) < 2 {
		debug(cfg, "❌ Liquidity Sweep: Need at least 2 BOS", map[string]any{
			"symbol":    symbol,
			"bos_count": len(allBOS),
		})
		return result
	}

	// Step 3: Get the last BOS and find sweep candle
	lastBOS := allBOS[len(allBOS)-1]
	lastBOSHigh := candles[lastBOS.Idx].High

	debug(cfg, "📊 Liquidity Sweep: Looking for sweep above last BOS", map[string]any{
		"symbol":        symbol,
		"last_bos_idx":  lastBOS.Idx,
		"last_bos_high": lastBOSHigh,
	})

	// Step 4: Find sweep candle - must be the EXTREME candle (highest high after last BOS)
	// that wicks above last BOS high and closes below it
	if lastBOS.Idx+1 >= len(candles) {
		debug(cfg, "❌ Liquidity Sweep: No candles after last BOS", map[string]any{
			"symbol": symbol,
		})
		return result
	}

	// Find the highest high after the last BOS - this is the extreme candle
	extremeIdx := lastBOS.Idx + 1
	extremeHigh := candles[extremeIdx].High
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].High > extremeHigh {
			extremeHigh = candles[i].High
			extremeIdx = i
		}
	}

	// Check if the extreme candle is a valid sweep (wicks above BOS high, closes below it)
	sweepCandleIdx := -1
	if candles[extremeIdx].High >= lastBOSHigh && candles[extremeIdx].Close < lastBOSHigh {
		sweepCandleIdx = extremeIdx
		debug(cfg, "🎯 Liquidity Sweep: Extreme candle is valid sweep", map[string]any{
			"symbol":      symbol,
			"sweep_idx":   extremeIdx,
			"sweep_high":  candles[extremeIdx].High,
			"sweep_close": candles[extremeIdx].Close,
			"bos_high":    lastBOSHigh,
		})
	} else {
		debug(cfg, "❌ Liquidity Sweep: Extreme candle is not a valid sweep", map[string]any{
			"symbol":        symbol,
			"extreme_idx":   extremeIdx,
			"extreme_high":  extremeHigh,
			"extreme_close": candles[extremeIdx].Close,
			"bos_high":      lastBOSHigh,
			"reason":        "extreme candle must wick at/above BOS high AND close below it",
		})
		return result
	}

	// Step 5: Find internal low between last BOS and sweep candle
	internalLow := candles[lastBOS.Idx].Low
	internalLowIdx := lastBOS.Idx
	for i := lastBOS.Idx; i <= sweepCandleIdx; i++ {
		if candles[i].Low < internalLow {
			internalLow = candles[i].Low
			internalLowIdx = i
		}
	}

	debug(cfg, "📍 Liquidity Sweep: Internal low found", map[string]any{
		"symbol":           symbol,
		"internal_low":     internalLow,
		"internal_low_idx": internalLowIdx,
	})

	result.InternalLevel = internalLow
	result.InternalLevelIdx = internalLowIdx

	// Step 6: Find break candle - closes below internal low
	for i := sweepCandleIdx + 1; i < len(candles); i++ {
		if candles[i].Close < internalLow {
			// Found break - check age
			if maxAge > 0 && currentCandleIdx-i > maxAge {
				debug(cfg, "⏰ Liquidity Sweep: Break too old", map[string]any{
					"symbol":      symbol,
					"break_idx":   i,
					"current_idx": currentCandleIdx,
					"age":         currentCandleIdx - i,
					"max_age":     maxAge,
				})
				break
			}

			result.HasCHOCH = true
			result.NewStructure = models.DirectionBearish
			result.SwingIndex = sweepCandleIdx
			result.SwingType = models.CHOCHSwingTypeSwingHigh
			result.ProtectedSwing = candles[sweepCandleIdx].High
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = []int{i}
			result.LatestSwingPrice = candles[sweepCandleIdx].High
			result.LatestSwingIndex = sweepCandleIdx
			result.SweepCandleIdx = sweepCandleIdx
			result.SweepHigh = candles[sweepCandleIdx].High
			result.SweepLow = candles[sweepCandleIdx].Low

			// POI Zone: from sweep candle to break candle
			result.POIZoneStartIdx = sweepCandleIdx
			result.POIZoneEndIdx = i
			result.POIZoneHigh = candles[sweepCandleIdx].High
			result.POIZoneLow = min(candles[sweepCandleIdx].Low, candles[i].Low)

			debug(cfg, "🔥 BEARISH LIQUIDITY SWEEP CHOCH CONFIRMED", map[string]any{
				"symbol":          symbol,
				"sweep_idx":       sweepCandleIdx,
				"break_idx":       i,
				"protected_swing": result.ProtectedSwing,
				"poi_zone_high":   result.POIZoneHigh,
				"poi_zone_low":    result.POIZoneLow,
			})
			break
		}
	}

	return result
}

// detectBullishLiquiditySweep detects bullish CHOCH via liquidity sweep.
// In bullish HTF, we build a bearish BOS chain (lower lows), then look for:
// 1. Sweep candle: wicks below last BOS low, closes above it (failed breakdown)
// 2. Internal high: highest high between last BOS and sweep candle
// 3. Break candle: closes above internal high (confirms reversal)
func detectBullishLiquiditySweep(candles models.CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		Algorithm:      models.CHOCHAlgorithmLiquiditySweep,
		PrevStructure:  models.DirectionBearish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
		SweepCandleIdx: -1,
		CandleCount:    len(candles),
	}

	// Step 1: Find the HIGHEST point from startIdx - this IS B1
	highestIdx := findHighestHigh(candles, startIdx)

	debug(cfg, "🔍 Liquidity Sweep (Bullish): B1 found", map[string]any{
		"symbol":  symbol,
		"b1_idx":  highestIdx,
		"b1_high": candles[highestIdx].High,
	})

	// Step 2: Build BOS chain (lower lows)
	var allBOS []models.BOSInfo
	var bosLevels []models.BOSLevel

	allBOS = append(allBOS, models.BOSInfo{Idx: highestIdx, Level: candles[highestIdx].Low})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:         highestIdx,
		Price:         candles[highestIdx].Low,
		BOSPrice:      candles[highestIdx].Low,
		Timestamp:     candles[highestIdx].Timestamp.Unix(),
		IsValid:       true,
		InvalidatedBy: -1,
	})

	currentLevel := candles[highestIdx].Low
	searchFrom := highestIdx + 1

	for {
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			if candles[i].Close < currentLevel {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Validate as swing low
		if swingLookback > 0 {
			if bosIdx < swingLookback {
				searchFrom = bosIdx + 1
				continue
			}

			currentLow := candles[bosIdx].Low
			isValid := true
			for j := bosIdx - swingLookback; j < bosIdx; j++ {
				if candles[j].Low < currentLow {
					isValid = false
					break
				}
			}

			if isValid {
				rightEnd := bosIdx + swingLookback + 1
				if rightEnd > len(candles) {
					rightEnd = len(candles)
				}
				for j := bosIdx + 1; j < rightEnd; j++ {
					if candles[j].Low < currentLow {
						isValid = false
						break
					}
				}
			}

			if !isValid {
				searchFrom = bosIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSInfo{Idx: bosIdx, Level: currentLevel})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:         bosIdx,
			Price:         currentLevel,
			BOSPrice:      candles[bosIdx].Close,
			Timestamp:     candles[bosIdx].Timestamp.Unix(),
			IsValid:       true,
			InvalidatedBy: -1,
		})

		currentLevel = candles[bosIdx].Low
		searchFrom = bosIdx + 1
	}

	result.BOSLevels = bosLevels

	if len(allBOS) < 2 {
		debug(cfg, "❌ Liquidity Sweep: Need at least 2 BOS", map[string]any{
			"symbol":    symbol,
			"bos_count": len(allBOS),
		})
		return result
	}

	// Step 3: Get the last BOS and find sweep candle
	lastBOS := allBOS[len(allBOS)-1]
	lastBOSLow := candles[lastBOS.Idx].Low

	debug(cfg, "📊 Liquidity Sweep: Looking for sweep below last BOS", map[string]any{
		"symbol":       symbol,
		"last_bos_idx": lastBOS.Idx,
		"last_bos_low": lastBOSLow,
	})

	// Step 4: Find sweep candle - must be the EXTREME candle (lowest low after last BOS)
	// that wicks below last BOS low and closes above it
	if lastBOS.Idx+1 >= len(candles) {
		debug(cfg, "❌ Liquidity Sweep: No candles after last BOS", map[string]any{
			"symbol": symbol,
		})
		return result
	}

	// Find the lowest low after the last BOS - this is the extreme candle
	extremeIdx := lastBOS.Idx + 1
	extremeLow := candles[extremeIdx].Low
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].Low < extremeLow {
			extremeLow = candles[i].Low
			extremeIdx = i
		}
	}

	// Check if the extreme candle is a valid sweep (wicks below BOS low, closes above it)
	sweepCandleIdx := -1
	if candles[extremeIdx].Low <= lastBOSLow && candles[extremeIdx].Close > lastBOSLow {
		sweepCandleIdx = extremeIdx
		debug(cfg, "🎯 Liquidity Sweep: Extreme candle is valid sweep", map[string]any{
			"symbol":      symbol,
			"sweep_idx":   extremeIdx,
			"sweep_low":   candles[extremeIdx].Low,
			"sweep_close": candles[extremeIdx].Close,
			"bos_low":     lastBOSLow,
		})
	} else {
		debug(cfg, "❌ Liquidity Sweep: Extreme candle is not a valid sweep", map[string]any{
			"symbol":        symbol,
			"extreme_idx":   extremeIdx,
			"extreme_low":   extremeLow,
			"extreme_close": candles[extremeIdx].Close,
			"bos_low":       lastBOSLow,
			"reason":        "extreme candle must wick at/below BOS low AND close above it",
		})
		return result
	}

	// Step 5: Find internal high between last BOS and sweep candle
	internalHigh := candles[lastBOS.Idx].High
	internalHighIdx := lastBOS.Idx
	for i := lastBOS.Idx; i <= sweepCandleIdx; i++ {
		if candles[i].High > internalHigh {
			internalHigh = candles[i].High
			internalHighIdx = i
		}
	}

	debug(cfg, "📍 Liquidity Sweep: Internal high found", map[string]any{
		"symbol":            symbol,
		"internal_high":     internalHigh,
		"internal_high_idx": internalHighIdx,
	})

	result.InternalLevel = internalHigh
	result.InternalLevelIdx = internalHighIdx

	// Step 6: Find break candle - closes above internal high
	for i := sweepCandleIdx + 1; i < len(candles); i++ {
		if candles[i].Close > internalHigh {
			// Found break - check age
			if maxAge > 0 && currentCandleIdx-i > maxAge {
				debug(cfg, "⏰ Liquidity Sweep: Break too old", map[string]any{
					"symbol":      symbol,
					"break_idx":   i,
					"current_idx": currentCandleIdx,
					"age":         currentCandleIdx - i,
					"max_age":     maxAge,
				})
				break
			}

			result.HasCHOCH = true
			result.NewStructure = models.DirectionBullish
			result.SwingIndex = sweepCandleIdx
			result.SwingType = models.CHOCHSwingTypeSwingLow
			result.ProtectedSwing = candles[sweepCandleIdx].Low
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = []int{i}
			result.LatestSwingPrice = candles[sweepCandleIdx].Low
			result.LatestSwingIndex = sweepCandleIdx
			result.SweepCandleIdx = sweepCandleIdx
			result.SweepHigh = candles[sweepCandleIdx].High
			result.SweepLow = candles[sweepCandleIdx].Low

			// POI Zone: from sweep candle to break candle
			result.POIZoneStartIdx = sweepCandleIdx
			result.POIZoneEndIdx = i
			result.POIZoneLow = candles[sweepCandleIdx].Low
			result.POIZoneHigh = max(candles[sweepCandleIdx].High, candles[i].High)

			debug(cfg, "🔥 BULLISH LIQUIDITY SWEEP CHOCH CONFIRMED", map[string]any{
				"symbol":          symbol,
				"sweep_idx":       sweepCandleIdx,
				"break_idx":       i,
				"protected_swing": result.ProtectedSwing,
				"poi_zone_high":   result.POIZoneHigh,
				"poi_zone_low":    result.POIZoneLow,
			})
			break
		}
	}

	return result
}

// min returns the minimum of two float64 values
func min(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// max returns the maximum of two float64 values
func max(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
