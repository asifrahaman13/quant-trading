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
func DetectCHOCH(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string, startTimestamp int64) models.CHOCHResult {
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
	if swingLookback <= 0 {
		swingLookback = 3
	}

	switch htfDirection {
	case models.DirectionBearish:
		// Bearish HTF → Build bullish BOS chain (higher highs) → Detect bearish CHOCH
		return detectBearishCHOCH(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	case models.DirectionBullish:
		// Bullish HTF → Build bearish BOS chain (lower lows) → Detect bullish CHOCH
		return detectBullishCHOCH(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	}

	return result
}

// detectBullishCHOCH detects bullish CHOCH by building a bearish BOS chain (lower lows)
// and finding when price breaks above the internal high.
func detectBullishCHOCH(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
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
	highestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].High > candles[highestIdx].High {
			highestIdx = i
		}
	}

	debug(cfg, "📍 B1: Highest point found", map[string]any{
		"symbol":  symbol,
		"b1_idx":  highestIdx,
		"b1_high": candles[highestIdx].High,
	})

	// Step 2: Build BOS chain (lower lows)
	var allBOS []bosInfo
	var bosLevels []models.BOSLevel

	// B1 is the highest point itself
	allBOS = append(allBOS, bosInfo{idx: highestIdx, level: candles[highestIdx].High})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     highestIdx,
		Price:     candles[highestIdx].High,
		BOSPrice:  candles[highestIdx].High,
		Timestamp: candles[highestIdx].Timestamp.Unix(),
	})

	// Find subsequent BOS - candles that CLOSE below the LOW (full range) of previous BOS
	currentLevel := candles[highestIdx].Low // Use LOW of B1 as the level to break
	searchFrom := highestIdx + 1

	for {
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			// Candle must CLOSE below the LOW (wick) of previous BOS
			if candles[i].Close < currentLevel {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Extend while making lower lows
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].Low < candles[extendedIdx].Low {
				extendedIdx = i
			} else {
				break
			}
		}

		// Validate as swing low
		if swingLookback > 0 && !IsValidSwingLow(candles, extendedIdx, swingLookback) {
			debug(cfg, "📍 BOS rejected - not a valid swing low", map[string]any{
				"symbol":       symbol,
				"extended_idx": extendedIdx,
				"lookback":     swingLookback,
			})
			searchFrom = extendedIdx + 1
			continue
		}

		allBOS = append(allBOS, bosInfo{idx: extendedIdx, level: currentLevel})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentLevel,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found", map[string]any{
			"symbol":       symbol,
			"bos_num":      len(allBOS),
			"extended_idx": extendedIdx,
			"level":        currentLevel,
		})

		// Next BOS must close below the LOW (full range/wick) of this BOS candle
		currentLevel = candles[extendedIdx].Low
		searchFrom = extendedIdx + 1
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

	if lastBOS.idx-priorBOS.idx < 2 {
		debug(cfg, "❌ No candles between BOS", map[string]any{"symbol": symbol})
		return result
	}

	// Find internal HIGH between prior and last BOS
	internalHigh, internalHighIdx := findInternalHigh(candles, priorBOS.idx, lastBOS.idx)

	debug(cfg, "📊 Internal structure", map[string]any{
		"symbol":            symbol,
		"internal_high":     internalHigh,
		"internal_high_idx": internalHighIdx,
	})

	// Check for CHOCH: candle CLOSES above internal high
	for i := lastBOS.idx + 1; i < len(candles); i++ {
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
			result.SwingIndex = lastBOS.idx
			result.SwingType = models.CHOCHSwingTypeSwingLow
			result.ProtectedSwing = candles[lastBOS.idx].Low
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = []int{i}
			result.LatestSwingPrice = candles[lastBOS.idx].Low
			result.LatestSwingIndex = lastBOS.idx
			result.InternalLevel = internalHigh
			result.InternalLevelIdx = internalHighIdx

			// POI Zone calculation
			fibLow := candles[lastBOS.idx].Low
			fibHigh := candles[i].High
			fullRange := fibHigh - fibLow
			result.POIZoneLow = fibLow
			result.POIZoneHigh = fibLow + 0.382*fullRange
			result.POIZoneStartIdx = lastBOS.idx
			result.POIZoneEndIdx = i

			debug(cfg, "🔥 BULLISH CHOCH CONFIRMED", map[string]any{
				"symbol":    symbol,
				"choch_idx": i,
			})
			break
		}
	}

	return result
}

// detectBearishCHOCH detects bearish CHOCH by building a bullish BOS chain (higher highs)
// and finding when price breaks below the internal low.
func detectBearishCHOCH(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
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
	lowestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].Low < candles[lowestIdx].Low {
			lowestIdx = i
		}
	}

	debug(cfg, "📍 B1: Lowest point found", map[string]any{
		"symbol": symbol,
		"b1_idx": lowestIdx,
		"b1_low": candles[lowestIdx].Low,
	})

	// Step 2: Build BOS chain (higher highs)
	var allBOS []bosInfo
	var bosLevels []models.BOSLevel

	// B1 is the lowest point itself
	allBOS = append(allBOS, bosInfo{idx: lowestIdx, level: candles[lowestIdx].Low})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     lowestIdx,
		Price:     candles[lowestIdx].Low,
		BOSPrice:  candles[lowestIdx].Low,
		Timestamp: candles[lowestIdx].Timestamp.Unix(),
	})

	// Find subsequent BOS - candles that CLOSE above the HIGH (full range) of previous BOS
	currentLevel := candles[lowestIdx].High // Use HIGH of B1 as the level to break
	searchFrom := lowestIdx + 1

	for {
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			// Candle must CLOSE above the HIGH (wick) of previous BOS
			if candles[i].Close > currentLevel {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Extend while making higher highs
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].High > candles[extendedIdx].High {
				extendedIdx = i
			} else {
				break
			}
		}

		// Validate as swing high
		if swingLookback > 0 && !IsValidSwingHigh(candles, extendedIdx, swingLookback) {
			debug(cfg, "📍 BOS rejected - not a valid swing high", map[string]any{
				"symbol":       symbol,
				"extended_idx": extendedIdx,
				"lookback":     swingLookback,
			})
			searchFrom = extendedIdx + 1
			continue
		}

		allBOS = append(allBOS, bosInfo{idx: extendedIdx, level: currentLevel})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentLevel,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found", map[string]any{
			"symbol":       symbol,
			"bos_num":      len(allBOS),
			"extended_idx": extendedIdx,
			"level":        currentLevel,
		})

		// Next BOS must close above the HIGH (full range/wick) of this BOS candle
		currentLevel = candles[extendedIdx].High
		searchFrom = extendedIdx + 1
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

	if lastBOS.idx-priorBOS.idx < 2 {
		debug(cfg, "❌ No candles between BOS", map[string]any{"symbol": symbol})
		return result
	}

	// Find internal LOW between prior and last BOS
	internalLow, internalLowIdx := findInternalLow(candles, priorBOS.idx, lastBOS.idx)

	debug(cfg, "📊 Internal structure", map[string]any{
		"symbol":           symbol,
		"internal_low":     internalLow,
		"internal_low_idx": internalLowIdx,
	})

	// Check for CHOCH: candle CLOSES below internal low
	for i := lastBOS.idx + 1; i < len(candles); i++ {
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
			result.SwingIndex = lastBOS.idx
			result.SwingType = models.CHOCHSwingTypeSwingHigh
			result.ProtectedSwing = candles[lastBOS.idx].High
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = []int{i}
			result.LatestSwingPrice = candles[lastBOS.idx].High
			result.LatestSwingIndex = lastBOS.idx
			result.InternalLevel = internalLow
			result.InternalLevelIdx = internalLowIdx

			// POI Zone calculation
			fibHigh := candles[lastBOS.idx].High
			fibLow := candles[i].Low
			fullRange := fibHigh - fibLow
			result.POIZoneLow = fibLow + 0.618*fullRange
			result.POIZoneHigh = fibHigh
			result.POIZoneStartIdx = lastBOS.idx
			result.POIZoneEndIdx = i

			debug(cfg, "🔥 BEARISH CHOCH CONFIRMED", map[string]any{
				"symbol":    symbol,
				"choch_idx": i,
			})
			break
		}
	}

	return result
}

// bosInfo holds BOS information during chain building
type bosInfo struct {
	idx   int
	level float64
}

// calculateInternalLevels calculates internal levels between consecutive BOS pairs
func calculateInternalLevels(candles CandleSlice, allBOS []bosInfo, findHigh bool) []models.InternalLevel {
	var internalLevels []models.InternalLevel

	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].idx
		nextIdx := allBOS[i+1].idx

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
func findInternalHigh(candles CandleSlice, fromIdx, toIdx int) (float64, int) {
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
func findInternalLow(candles CandleSlice, fromIdx, toIdx int) (float64, int) {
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

// Swing validation helpers

func isSwingHighWithLookback(candles CandleSlice, idx, lookback int) bool {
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

func isSwingLowWithLookback(candles CandleSlice, idx, lookback int) bool {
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
