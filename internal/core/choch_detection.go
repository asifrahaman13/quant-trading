package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// DetectCHOCH detects Change of Character (CHOCH) pattern using the Structure Break algorithm.
// It builds a BOS chain and detects when price breaks the internal level.
//
// Parameters:
//   - candles: The candle data to analyze
//   - htfDirection: The higher timeframe direction ("bullish" or "bearish")
//   - cfg: Pattern configuration
//   - symbol: Symbol name for logging
//   - startTimestamp: Optional timestamp to start analysis from (0 = find extreme point automatically)
func DetectCHOCH(candles models.CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string, startTimestamp int64) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionRanged,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		SwingType:      "",
		BreakPrice:     0,
		BreakCandleIdx: -1,
	}

	if len(candles) < 5 {
		return result
	}

	// Determine start index
	startIdx := 0
	if startTimestamp > 0 {
		// Find the candle at/after the given timestamp
		for i := 0; i < len(candles); i++ {
			if candles[i].Timestamp.Unix() >= startTimestamp {
				startIdx = i
				break
			}
		}
		// Ensure we have enough candles after the start point
		if len(candles)-startIdx < 10 {
			debug(cfg, "❌ Not enough candles after start timestamp", map[string]any{
				"symbol":          symbol,
				"start_timestamp": startTimestamp,
				"start_idx":       startIdx,
				"candles_after":   len(candles) - startIdx,
			})
			return result
		}
	} else {
		// Use lookback candles config
		lookbackCandles := len(candles)
		if cfg.CHOCHAnalysisCandles > 0 && lookbackCandles > cfg.CHOCHAnalysisCandles {
			lookbackCandles = cfg.CHOCHAnalysisCandles
		}
		startIdx = len(candles) - lookbackCandles
		if startIdx < 0 {
			startIdx = 0
		}
	}

	debug(cfg, "🚀 CHOCH Detection Started", map[string]any{
		"symbol":        symbol,
		"htf_direction": htfDirection,
		"start_idx":     startIdx,
		"total_candles": len(candles),
	})

	currentCandleIdx := len(candles) - 1
	maxAge := cfg.CHOCHMaxAgeCandles
	swingLookback := cfg.CHOCHSwingLookback

	switch htfDirection {
	case models.DirectionBearish:
		// Bearish HTF → We want bearish CHOCH (short entry)
		// Build bullish BOS chain (higher highs during retracement) → Detect bearish CHOCH (break below internal low)
		return detectBearishCHOCH(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	case models.DirectionBullish:
		// Bullish HTF → We want bullish CHOCH (long entry)
		// Build bearish BOS chain (lower lows during retracement) → Detect bullish CHOCH (break above internal high)
		return detectBullishCHOCH(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	}

	return result
}

// detectBullishCHOCH detects bullish CHOCH by building a bearish BOS chain (lower lows)
// and finding when price breaks above the internal high.
func detectBullishCHOCH(candles models.CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBearish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: Find the HIGHEST point from startIdx to the end - this IS B1
	// For bullish CHOCH (in bearish HTF), we need to find the highest point first,
	// then build a bearish BOS chain (lower lows) from there
	highestIdx := findHighestHigh(candles, startIdx)

	debug(cfg, "📍 B1: Highest point found", map[string]any{
		"symbol":  symbol,
		"b1_idx":  highestIdx,
		"b1_high": candles[highestIdx].High,
	})

	// Step 2: Build BOS chain (lower lows)
	var allBOS []models.BOSInfo
	var bosLevels []models.BOSLevel

	// B1 is the highest point itself - store the LOW as the first level to break
	// (for bearish structure, we track lower lows, so B1's low is the first reference)
	allBOS = append(allBOS, models.BOSInfo{Idx: highestIdx, Level: candles[highestIdx].Low})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     highestIdx,
		Price:     candles[highestIdx].Low,
		BOSPrice:  candles[highestIdx].Low,
		Timestamp: candles[highestIdx].Timestamp.Unix(),
	})

	// Find subsequent BOS - candles that CLOSE below the LOW of previous BOS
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

		// Validate as swing low (relaxed for points near end of data)
		if swingLookback > 0 {
			// Must have enough candles on the left
			if bosIdx < swingLookback {
				debug(cfg, "📍 BOS rejected - not enough left context", map[string]any{
					"symbol":   symbol,
					"bos_idx":  bosIdx,
					"lookback": swingLookback,
				})
				searchFrom = bosIdx + 1
				continue
			}

			// Check left side - must be lowest or equal
			currentLow := candles[bosIdx].Low
			isValid := true
			for j := bosIdx - swingLookback; j < bosIdx; j++ {
				if candles[j].Low < currentLow {
					isValid = false
					break
				}
			}

			// Check right side only for candles that exist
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
				debug(cfg, "📍 BOS rejected - not a valid swing low", map[string]any{
					"symbol":   symbol,
					"bos_idx":  bosIdx,
					"lookback": swingLookback,
				})
				searchFrom = bosIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSInfo{Idx: bosIdx, Level: currentLevel})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     bosIdx,
			Price:     currentLevel,
			BOSPrice:  candles[bosIdx].Close,
			Timestamp: candles[bosIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found", map[string]any{
			"symbol":  symbol,
			"bos_num": len(allBOS),
			"bos_idx": bosIdx,
			"level":   currentLevel,
		})

		// Next BOS must close below the LOW of this BOS candle
		currentLevel = candles[bosIdx].Low
		searchFrom = bosIdx + 1
	}

	// Calculate internal levels (highest HIGH between consecutive BOS)
	internalLevels := calculateInternalLevels(candles, allBOS, true)

	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels
	if len(internalLevels) > 0 {
		result.InternalLevel = internalLevels[len(internalLevels)-1].Price
	}

	if len(allBOS) < 2 {
		debug(cfg, "❌ Need at least 2 BOS for CHOCH", map[string]any{
			"symbol":    symbol,
			"bos_count": len(allBOS),
		})
		return result
	}

	// Get last two BOS
	lastBOS := allBOS[len(allBOS)-1]
	priorBOS := allBOS[len(allBOS)-2]

	if lastBOS.Idx-priorBOS.Idx < 2 {
		debug(cfg, "❌ No candles between BOS", map[string]any{"symbol": symbol})
		return result
	}

	// Find internal HIGH between prior and last BOS
	internalHigh, internalHighIdx := findInternalHigh(candles, priorBOS.Idx, lastBOS.Idx)

	debug(cfg, "📊 Internal structure", map[string]any{
		"symbol":            symbol,
		"internal_high":     internalHigh,
		"internal_high_idx": internalHighIdx,
	})

	// Check for CHOCH: candle CLOSES above internal high
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].Close > internalHigh {
			// Found CHOCH - now check if it's within maxAge
			if maxAge > 0 && currentCandleIdx-i > maxAge {
				debug(cfg, "⏰ CHOCH too old, rejecting", map[string]any{
					"symbol":      symbol,
					"choch_idx":   i,
					"current_idx": currentCandleIdx,
					"age":         currentCandleIdx - i,
					"max_age":     maxAge,
				})
				// CHOCH is too old, don't accept it
				break
			}
			result.HasCHOCH = true
			result.NewStructure = models.DirectionBullish
			result.SwingIndex = lastBOS.Idx
			result.SwingType = models.CHOCHSwingTypeSwingLow
			result.ProtectedSwing = candles[lastBOS.Idx].Low
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = []int{i}
			result.LatestSwingPrice = candles[lastBOS.Idx].Low
			result.LatestSwingIndex = lastBOS.Idx
			result.InternalLevel = internalHigh
			result.InternalLevelIdx = internalHighIdx

			result.POIZoneLow, result.POIZoneHigh, result.POIZoneStartIdx, result.POIZoneEndIdx =
				calculateBullishPOIZone(candles, lastBOS.Idx, cfg.CHOCHPOIZoneFibLevel)

			debug(cfg, "🔥 BULLISH CHOCH CONFIRMED", map[string]any{
				"symbol":         symbol,
				"choch_idx":      i,
				"poi_zone_start": result.POIZoneStartIdx,
				"poi_zone_end":   result.POIZoneEndIdx,
			})
			break
		}
	}

	return result
}

// detectBearishCHOCH detects bearish CHOCH by building a bullish BOS chain (higher highs)
// and finding when price breaks below the internal low.
func detectBearishCHOCH(candles models.CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBullish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: Find the LOWEST point from startIdx to the end - this IS B1
	// For bearish CHOCH (in bullish HTF), we need to find the lowest point first,
	// then build a bullish BOS chain (higher highs) from there
	lowestIdx := findLowestLow(candles, startIdx)

	debug(cfg, "📍 B1: Lowest point found", map[string]any{
		"symbol": symbol,
		"b1_idx": lowestIdx,
		"b1_low": candles[lowestIdx].Low,
	})

	// Step 2: Build BOS chain (higher highs)
	var allBOS []models.BOSInfo
	var bosLevels []models.BOSLevel

	// B1 is the lowest point itself - store the HIGH as the first level to break
	// (for bullish structure, we track higher highs, so B1's high is the first reference)
	allBOS = append(allBOS, models.BOSInfo{Idx: lowestIdx, Level: candles[lowestIdx].High})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     lowestIdx,
		Price:     candles[lowestIdx].High,
		BOSPrice:  candles[lowestIdx].High,
		Timestamp: candles[lowestIdx].Timestamp.Unix(),
	})

	// Find subsequent BOS - candles that CLOSE above the HIGH of previous BOS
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

		// Validate as swing high (relaxed for points near end of data)
		if swingLookback > 0 {
			// Must have enough candles on the left
			if bosIdx < swingLookback {
				debug(cfg, "📍 BOS rejected - not enough left context", map[string]any{
					"symbol":   symbol,
					"bos_idx":  bosIdx,
					"lookback": swingLookback,
				})
				searchFrom = bosIdx + 1
				continue
			}

			// Check left side - must be highest or equal
			currentHigh := candles[bosIdx].High
			isValid := true
			for j := bosIdx - swingLookback; j < bosIdx; j++ {
				if candles[j].High > currentHigh {
					isValid = false
					break
				}
			}

			// Check right side only for candles that exist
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
				debug(cfg, "📍 BOS rejected - not a valid swing high", map[string]any{
					"symbol":   symbol,
					"bos_idx":  bosIdx,
					"lookback": swingLookback,
				})
				searchFrom = bosIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSInfo{Idx: bosIdx, Level: currentLevel})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     bosIdx,
			Price:     currentLevel,
			BOSPrice:  candles[bosIdx].Close,
			Timestamp: candles[bosIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found", map[string]any{
			"symbol":  symbol,
			"bos_num": len(allBOS),
			"bos_idx": bosIdx,
			"level":   currentLevel,
		})

		// Next BOS must close above the HIGH of this BOS candle
		currentLevel = candles[bosIdx].High
		searchFrom = bosIdx + 1
	}

	// Calculate internal levels (lowest LOW between consecutive BOS)
	internalLevels := calculateInternalLevels(candles, allBOS, false)

	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels
	if len(internalLevels) > 0 {
		result.InternalLevel = internalLevels[len(internalLevels)-1].Price
	}

	if len(allBOS) < 2 {
		debug(cfg, "❌ Need at least 2 BOS for CHOCH", map[string]any{
			"symbol":    symbol,
			"bos_count": len(allBOS),
		})
		return result
	}

	// Get last two BOS
	lastBOS := allBOS[len(allBOS)-1]
	priorBOS := allBOS[len(allBOS)-2]

	if lastBOS.Idx-priorBOS.Idx < 2 {
		debug(cfg, "❌ No candles between BOS", map[string]any{"symbol": symbol})
		return result
	}

	// Find internal LOW between prior and last BOS
	internalLow, internalLowIdx := findInternalLow(candles, priorBOS.Idx, lastBOS.Idx)

	debug(cfg, "📊 Internal structure", map[string]any{
		"symbol":           symbol,
		"internal_low":     internalLow,
		"internal_low_idx": internalLowIdx,
	})

	// Check for CHOCH: candle CLOSES below internal low
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].Close < internalLow {
			// Found CHOCH - now check if it's within maxAge
			if maxAge > 0 && currentCandleIdx-i > maxAge {
				debug(cfg, "⏰ CHOCH too old, rejecting", map[string]any{
					"symbol":      symbol,
					"choch_idx":   i,
					"current_idx": currentCandleIdx,
					"age":         currentCandleIdx - i,
					"max_age":     maxAge,
				})
				// CHOCH is too old, don't accept it
				break
			}
			result.HasCHOCH = true
			result.NewStructure = models.DirectionBearish
			result.SwingIndex = lastBOS.Idx
			result.SwingType = models.CHOCHSwingTypeSwingHigh
			result.ProtectedSwing = candles[lastBOS.Idx].High
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = []int{i}
			result.LatestSwingPrice = candles[lastBOS.Idx].High
			result.LatestSwingIndex = lastBOS.Idx
			result.InternalLevel = internalLow
			result.InternalLevelIdx = internalLowIdx

			result.POIZoneLow, result.POIZoneHigh, result.POIZoneStartIdx, result.POIZoneEndIdx =
				calculateBearishPOIZone(candles, lastBOS.Idx, cfg.CHOCHPOIZoneFibLevel)

			debug(cfg, "🔥 BEARISH CHOCH CONFIRMED", map[string]any{
				"symbol":         symbol,
				"choch_idx":      i,
				"poi_zone_start": result.POIZoneStartIdx,
				"poi_zone_end":   result.POIZoneEndIdx,
			})
			break
		}
	}

	return result
}

// calculateInternalLevels calculates internal levels between consecutive BOS pairs
func calculateInternalLevels(candles models.CandleSlice, allBOS []models.BOSInfo, findHigh bool) []models.InternalLevel {
	var internalLevels []models.InternalLevel

	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].Idx
		nextIdx := allBOS[i+1].Idx

		if nextIdx-priorIdx < 2 {
			continue
		}

		if findHigh {
			// Find highest HIGH between BOS
			internalHigh := candles[priorIdx+1].High
			internalHighIdx := priorIdx + 1
			for j := priorIdx + 1; j < nextIdx; j++ {
				if candles[j].High > internalHigh {
					internalHigh = candles[j].High
					internalHighIdx = j
				}
			}
			internalLevels = append(internalLevels, models.InternalLevel{
				Price:     internalHigh,
				Index:     internalHighIdx,
				Timestamp: candles[internalHighIdx].Timestamp.Unix(),
				FromBOS:   i,
				ToBOS:     i + 1,
			})
		} else {
			// Find lowest LOW between BOS
			internalLow := candles[priorIdx+1].Low
			internalLowIdx := priorIdx + 1
			for j := priorIdx + 1; j < nextIdx; j++ {
				if candles[j].Low < internalLow {
					internalLow = candles[j].Low
					internalLowIdx = j
				}
			}
			internalLevels = append(internalLevels, models.InternalLevel{
				Price:     internalLow,
				Index:     internalLowIdx,
				Timestamp: candles[internalLowIdx].Timestamp.Unix(),
				FromBOS:   i,
				ToBOS:     i + 1,
			})
		}
	}

	return internalLevels
}

// findInternalHigh finds the highest HIGH between two indices (excluding boundaries)
func findInternalHigh(candles models.CandleSlice, fromIdx, toIdx int) (float64, int) {
	internalHigh := candles[fromIdx+1].High
	internalHighIdx := fromIdx + 1
	for i := fromIdx + 1; i < toIdx; i++ {
		if candles[i].High > internalHigh {
			internalHigh = candles[i].High
			internalHighIdx = i
		}
	}
	return internalHigh, internalHighIdx
}

// findInternalLow finds the lowest LOW between two indices (excluding boundaries)
func findInternalLow(candles models.CandleSlice, fromIdx, toIdx int) (float64, int) {
	internalLow := candles[fromIdx+1].Low
	internalLowIdx := fromIdx + 1
	for i := fromIdx + 1; i < toIdx; i++ {
		if candles[i].Low < internalLow {
			internalLow = candles[i].Low
			internalLowIdx = i
		}
	}
	return internalLow, internalLowIdx
}

// findHighestHigh finds the candle with highest HIGH from startIdx to end of slice (inclusive)
func findHighestHigh(candles models.CandleSlice, startIdx int) int {
	highestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].High > candles[highestIdx].High {
			highestIdx = i
		}
	}
	return highestIdx
}

// findLowestLow finds the candle with lowest LOW from startIdx to end of slice (inclusive)
func findLowestLow(candles models.CandleSlice, startIdx int) int {
	lowestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].Low < candles[lowestIdx].Low {
			lowestIdx = i
		}
	}
	return lowestIdx
}

// calculateBullishPOIZone calculates POI zone for bullish CHOCH
// Draws fibs from lastBOS low to the highest high candle
func calculateBullishPOIZone(candles models.CandleSlice, lastBOSIdx int, fibLevel float64) (low, high float64, startIdx, endIdx int) {
	highestIdx := findHighestHigh(candles, lastBOSIdx)
	fibLow := candles[lastBOSIdx].Low
	fibHigh := candles[highestIdx].High
	fullRange := fibHigh - fibLow

	return fibLow, fibHigh - fibLevel*fullRange, lastBOSIdx, highestIdx
}

// calculateBearishPOIZone calculates POI zone for bearish CHOCH
// Draws fibs from lastBOS high to the lowest low candle
func calculateBearishPOIZone(candles models.CandleSlice, lastBOSIdx int, fibLevel float64) (low, high float64, startIdx, endIdx int) {
	lowestIdx := findLowestLow(candles, lastBOSIdx)
	fibHigh := candles[lastBOSIdx].High
	fibLow := candles[lowestIdx].Low
	fullRange := fibHigh - fibLow

	return fibLow + fibLevel*fullRange, fibHigh, lastBOSIdx, lowestIdx
}

// Swing validation helpers

func isSwingHighWithLookback(candles models.CandleSlice, idx, lookback int) bool {
	if idx < lookback || idx >= len(candles)-lookback {
		return false
	}
	for i := idx - lookback; i <= idx+lookback; i++ {
		if i != idx && candles[i].High >= candles[idx].High {
			return false
		}
	}
	return true
}

func isSwingLowWithLookback(candles models.CandleSlice, idx, lookback int) bool {
	if idx < lookback || idx >= len(candles)-lookback {
		return false
	}
	for i := idx - lookback; i <= idx+lookback; i++ {
		if i != idx && candles[i].Low <= candles[idx].Low {
			return false
		}
	}
	return true
}
