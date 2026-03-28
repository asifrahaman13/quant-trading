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
		Index:         highestIdx,
		Price:         candles[highestIdx].Low,
		BOSPrice:      candles[highestIdx].Low,
		Timestamp:     candles[highestIdx].Timestamp.Unix(),
		IsValid:       true,
		InvalidatedBy: -1,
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
			Index:         bosIdx,
			Price:         currentLevel,
			BOSPrice:      candles[bosIdx].Close,
			Timestamp:     candles[bosIdx].Timestamp.Unix(),
			IsValid:       true,
			InvalidatedBy: -1,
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

	// Calculate internal levels with validation (highest HIGH between consecutive BOS)
	retracementPct := cfg.CHOCHInternalRetracementPct
	if retracementPct <= 0 {
		retracementPct = 0.5 // Default to 50%
	}
	internalLevels := calculateInternalLevelsWithValidation(candles, allBOS, bosLevels, true, retracementPct)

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

	// Find the LAST VALID internal level for CHOCH detection
	// Only valid internal levels can trigger CHOCH
	var validInternalHigh float64
	var validInternalHighIdx int
	var validInternalFound bool

	for i := len(internalLevels) - 1; i >= 0; i-- {
		if internalLevels[i].IsValid {
			validInternalHigh = internalLevels[i].Price
			validInternalHighIdx = internalLevels[i].Index
			validInternalFound = true
			break
		}
	}

	if !validInternalFound {
		debug(cfg, "❌ No valid internal level for CHOCH", map[string]any{
			"symbol":          symbol,
			"internal_count":  len(internalLevels),
			"all_invalidated": true,
		})
		return result
	}

	// Get the BOS after the valid internal level
	// We need to find which BOS pair this internal belongs to
	var lastValidBOSIdx int
	for i := len(internalLevels) - 1; i >= 0; i-- {
		if internalLevels[i].IsValid {
			lastValidBOSIdx = internalLevels[i].ToBOS
			break
		}
	}

	if lastValidBOSIdx >= len(allBOS) {
		lastValidBOSIdx = len(allBOS) - 1
	}
	lastBOS := allBOS[lastValidBOSIdx]

	debug(cfg, "📊 Internal structure (valid only)", map[string]any{
		"symbol":             symbol,
		"valid_internal":     validInternalHigh,
		"valid_internal_idx": validInternalHighIdx,
		"last_valid_bos_idx": lastValidBOSIdx,
	})

	// Check for CHOCH: candle CLOSES above valid internal high
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].Close > validInternalHigh {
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
			result.InternalLevel = validInternalHigh
			result.InternalLevelIdx = validInternalHighIdx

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
		Index:         lowestIdx,
		Price:         candles[lowestIdx].High,
		BOSPrice:      candles[lowestIdx].High,
		Timestamp:     candles[lowestIdx].Timestamp.Unix(),
		IsValid:       true,
		InvalidatedBy: -1,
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
			Index:         bosIdx,
			Price:         currentLevel,
			BOSPrice:      candles[bosIdx].Close,
			Timestamp:     candles[bosIdx].Timestamp.Unix(),
			IsValid:       true,
			InvalidatedBy: -1,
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

	// Calculate internal levels with validation (lowest LOW between consecutive BOS)
	retracementPct := cfg.CHOCHInternalRetracementPct
	if retracementPct <= 0 {
		retracementPct = 0.5 // Default to 50%
	}
	internalLevels := calculateInternalLevelsWithValidation(candles, allBOS, bosLevels, false, retracementPct)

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

	// Find the LAST VALID internal level for CHOCH detection
	// Only valid internal levels can trigger CHOCH
	var validInternalLow float64
	var validInternalLowIdx int
	var validInternalFound bool

	for i := len(internalLevels) - 1; i >= 0; i-- {
		if internalLevels[i].IsValid {
			validInternalLow = internalLevels[i].Price
			validInternalLowIdx = internalLevels[i].Index
			validInternalFound = true
			break
		}
	}

	if !validInternalFound {
		debug(cfg, "❌ No valid internal level for CHOCH", map[string]any{
			"symbol":          symbol,
			"internal_count":  len(internalLevels),
			"all_invalidated": true,
		})
		return result
	}

	// Get the BOS after the valid internal level
	var lastValidBOSIdx int
	for i := len(internalLevels) - 1; i >= 0; i-- {
		if internalLevels[i].IsValid {
			lastValidBOSIdx = internalLevels[i].ToBOS
			break
		}
	}

	if lastValidBOSIdx >= len(allBOS) {
		lastValidBOSIdx = len(allBOS) - 1
	}
	lastBOS := allBOS[lastValidBOSIdx]

	debug(cfg, "📊 Internal structure (valid only)", map[string]any{
		"symbol":             symbol,
		"valid_internal":     validInternalLow,
		"valid_internal_idx": validInternalLowIdx,
		"last_valid_bos_idx": lastValidBOSIdx,
	})

	// Check for CHOCH: candle CLOSES below valid internal low
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].Close < validInternalLow {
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
			result.InternalLevel = validInternalLow
			result.InternalLevelIdx = validInternalLowIdx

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
// with retracement validation and structure invalidation checks.
//
// Parameters:
//   - candles: The candle data
//   - allBOS: All BOS points found
//   - bosLevels: BOS level details (will be updated with validity)
//   - findHigh: true for bullish CHOCH (find internal highs), false for bearish CHOCH (find internal lows)
//   - retracementPct: Minimum retracement percentage required (0.5 = 50%)
//
// Returns internal levels with validity flags set.
func calculateInternalLevels(candles models.CandleSlice, allBOS []models.BOSInfo, findHigh bool) []models.InternalLevel {
	return calculateInternalLevelsWithValidation(candles, allBOS, nil, findHigh, 0.0)
}

// calculateInternalLevelsWithValidation calculates internal levels with full validation.
// This is the main function that implements:
// 1. Retracement validation: Internal level must retrace at least retracementPct into the previous range
// 2. Structure invalidation: If a later internal breaks beyond an earlier one, the earlier becomes invalid
func calculateInternalLevelsWithValidation(candles models.CandleSlice, allBOS []models.BOSInfo, bosLevels []models.BOSLevel, findHigh bool, retracementPct float64) []models.InternalLevel {
	var internalLevels []models.InternalLevel

	// Step 1: Calculate all internal levels
	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].Idx
		nextIdx := allBOS[i+1].Idx

		if nextIdx-priorIdx < 2 {
			continue
		}

		var internal models.InternalLevel
		internal.FromBOS = i
		internal.ToBOS = i + 1
		internal.IsValid = true // Default to valid
		internal.InvalidatedBy = -1

		if findHigh {
			// Find highest HIGH between BOS (for bullish CHOCH - bearish BOS chain tracking lower lows)
			internalHigh := candles[priorIdx+1].High
			internalHighIdx := priorIdx + 1
			for j := priorIdx + 1; j < nextIdx; j++ {
				if candles[j].High > internalHigh {
					internalHigh = candles[j].High
					internalHighIdx = j
				}
			}
			internal.Price = internalHigh
			internal.Index = internalHighIdx
			internal.Timestamp = candles[internalHighIdx].Timestamp.Unix()
		} else {
			// Find lowest LOW between BOS (for bearish CHOCH - bullish BOS chain tracking higher highs)
			internalLow := candles[priorIdx+1].Low
			internalLowIdx := priorIdx + 1
			for j := priorIdx + 1; j < nextIdx; j++ {
				if candles[j].Low < internalLow {
					internalLow = candles[j].Low
					internalLowIdx = j
				}
			}
			internal.Price = internalLow
			internal.Index = internalLowIdx
			internal.Timestamp = candles[internalLowIdx].Timestamp.Unix()
		}

		internalLevels = append(internalLevels, internal)
	}

	// Step 2: Validate retracement for each internal level
	if retracementPct > 0 {
		for i := range internalLevels {
			validateInternalRetracement(candles, allBOS, internalLevels, i, findHigh, retracementPct)
		}
	}

	// Step 3: Check for structure invalidation (later internal breaks earlier)
	// Process from end to start to properly cascade invalidations
	applyStructureInvalidation(internalLevels, bosLevels, findHigh)

	return internalLevels
}

// validateInternalRetracement checks if an internal level has sufficient retracement
// into the range between the previous BOS and previous internal level.
//
// For bearish CHOCH (findHigh=false, tracking higher highs, internal = lowest LOW):
//   - Range: from B_n.High (top) to I_{n-1}.Low (bottom), or B1.Low for first internal
//   - 50% level = bottom + 0.5 * (top - bottom)
//   - Valid if: internal.Price (the low) <= 50% level (retraced down into the range)
//
// For bullish CHOCH (findHigh=true, tracking lower lows, internal = highest HIGH):
//   - Range: from B_n.Low (bottom) to I_{n-1}.High (top), or B1.High for first internal
//   - 50% level = top - 0.5 * (top - bottom)
//   - Valid if: internal.Price (the high) >= 50% level (retraced up into the range)
func validateInternalRetracement(candles models.CandleSlice, allBOS []models.BOSInfo, internalLevels []models.InternalLevel, idx int, findHigh bool, retracementPct float64) {
	internal := &internalLevels[idx]
	bosIdx := internal.FromBOS // The BOS before this internal

	if bosIdx >= len(allBOS) {
		return
	}

	var rangeTop, rangeBottom float64

	if findHigh {
		// Bullish CHOCH: tracking lower lows, internal = highest HIGH
		// Range is from current BOS low to previous internal high (or B1 high)
		rangeBottom = candles[allBOS[bosIdx].Idx].Low

		if idx == 0 {
			// First internal: compare against B1's high
			rangeTop = candles[allBOS[0].Idx].High
		} else {
			// Subsequent internals: compare against previous internal's high
			rangeTop = internalLevels[idx-1].Price
		}

		// Calculate 50% retracement level (from bottom going up)
		rangeSize := rangeTop - rangeBottom
		if rangeSize <= 0 {
			internal.IsValid = true
			internal.RetracementPct = 1.0
			return
		}

		retracementLevel := rangeBottom + retracementPct*rangeSize

		// For bullish CHOCH, internal is a HIGH - it must reach UP to the retracement level
		// Actually, we need to check if price retraced INTO the range
		// The internal HIGH should be >= retracement level (price went up into the range)
		actualRetracement := (internal.Price - rangeBottom) / rangeSize
		internal.RetracementPct = actualRetracement

		if internal.Price < retracementLevel {
			internal.IsValid = false
			internal.InvalidReason = "no_retracement"
		}
	} else {
		// Bearish CHOCH: tracking higher highs, internal = lowest LOW
		// Range is from current BOS high to previous internal low (or B1 low)
		rangeTop = candles[allBOS[bosIdx].Idx].High

		if idx == 0 {
			// First internal: compare against B1's low
			rangeBottom = candles[allBOS[0].Idx].Low
		} else {
			// Subsequent internals: compare against previous internal's low
			rangeBottom = internalLevels[idx-1].Price
		}

		// Calculate 50% retracement level (from top going down)
		rangeSize := rangeTop - rangeBottom
		if rangeSize <= 0 {
			internal.IsValid = true
			internal.RetracementPct = 1.0
			return
		}

		retracementLevel := rangeTop - retracementPct*rangeSize

		// For bearish CHOCH, internal is a LOW - it must reach DOWN to the retracement level
		// The internal LOW should be <= retracement level (price went down into the range)
		actualRetracement := (rangeTop - internal.Price) / rangeSize
		internal.RetracementPct = actualRetracement

		if internal.Price > retracementLevel {
			internal.IsValid = false
			internal.InvalidReason = "no_retracement"
		}
	}
}

// applyStructureInvalidation marks internal levels and BOS as invalid when
// a later internal level breaks beyond an earlier one.
//
// For bearish CHOCH (findHigh=false, internal = lowest LOW):
//   - If I_{n+1}.Low < I_n.Low: I_n and B_{n} become invalid (structure broken)
//
// For bullish CHOCH (findHigh=true, internal = highest HIGH):
//   - If I_{n+1}.High > I_n.High: I_n and B_{n} become invalid (structure broken)
//
// Note: I_n is between B_n (FromBOS) and B_{n+1} (ToBOS).
// When I_n is invalidated, we invalidate B_{n+1} (ToBOS) because that's the BOS
// that was supposed to be protected by I_n.
//
// Example: B1 → I1 → B2 → I2 → B3 → I3 → B4 → I4 → B5 → I5 → B6 → I6 → B7 → I7 → B8
// If I7 < I6: I6 is invalidated, and B7 (I6.ToBOS) should be invalidated
// Wait - user says B6 should be grey, not B7.
//
// Re-reading: I6 is between B6 and B7. If I7 breaks below I6, then:
//   - I6 is no longer protecting the structure
//   - B6 (the BOS before I6) should be invalidated because the internal that was
//     supposed to hold after B6 (which is I6) got broken
//
// So we invalidate FromBOS+1 which is the BOS index in the array.
// Actually, FromBOS is already the index of the prior BOS in the array.
// I6.FromBOS = 5 means B6 is at index 5 in bosLevels (0-indexed).
// So we should invalidate bosLevels[prev.FromBOS+1] = bosLevels[6] = B7... no that's wrong.
//
// Let me think again with 1-indexed for clarity:
// - B1 (idx 0), I1 (FromBOS=0, ToBOS=1), B2 (idx 1), I2 (FromBOS=1, ToBOS=2), ...
// - B6 (idx 5), I6 (FromBOS=5, ToBOS=6), B7 (idx 6), I7 (FromBOS=6, ToBOS=7), B8 (idx 7)
//
// If I7 < I6, user wants B6 (idx 5) to be grey.
// I6.FromBOS = 5, so we should invalidate bosLevels[I6.FromBOS] = bosLevels[5] = B6. But wait,
// that's the BOS BEFORE I6, not after.
//
// Actually I think the user means: when I7 breaks I6, the BOS that I6 was protecting
// (which is B6, the one that came before I6) becomes invalid because its protection (I6) failed.
func applyStructureInvalidation(internalLevels []models.InternalLevel, bosLevels []models.BOSLevel, findHigh bool) {
	if len(internalLevels) < 2 {
		return
	}

	// Process from second-to-last to first
	// If a later internal breaks an earlier one, mark the earlier as invalid
	for i := len(internalLevels) - 1; i > 0; i-- {
		current := internalLevels[i]
		prev := &internalLevels[i-1]

		if findHigh {
			// Bullish CHOCH: tracking lower lows, internal = highest HIGH
			// If current HIGH > previous HIGH, previous structure is broken
			if current.Price > prev.Price {
				prev.IsValid = false
				prev.InvalidReason = "structure_broken"
				prev.InvalidatedBy = current.Index

				// Invalidate the BOS that the previous internal was protecting
				// I_n is between B_n (FromBOS) and B_{n+1} (ToBOS)
				// When I_n fails, B_n (FromBOS) becomes invalid - it's no longer protected
				// But we skip B1 (index 0) as it's the starting point
				if bosLevels != nil && prev.FromBOS > 0 && prev.FromBOS < len(bosLevels) {
					bosLevels[prev.FromBOS].IsValid = false
					bosLevels[prev.FromBOS].InvalidatedBy = current.Index
				}
			}
		} else {
			// Bearish CHOCH: tracking higher highs, internal = lowest LOW
			// If current LOW < previous LOW, previous structure is broken
			if current.Price < prev.Price {
				prev.IsValid = false
				prev.InvalidReason = "structure_broken"
				prev.InvalidatedBy = current.Index

				// Invalidate the BOS that the previous internal was protecting
				// When I6 fails (I7 < I6), B6 (I6.FromBOS) becomes invalid
				// But we skip B1 (index 0) as it's the starting point
				if bosLevels != nil && prev.FromBOS > 0 && prev.FromBOS < len(bosLevels) {
					bosLevels[prev.FromBOS].IsValid = false
					bosLevels[prev.FromBOS].InvalidatedBy = current.Index
				}
			}
		}
	}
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
