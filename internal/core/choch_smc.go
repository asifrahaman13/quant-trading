package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// detectCHOCHPureSMC implements Algorithm 1 (Structure Break)
// 1. Find BOS after BOS until no more BOS
// 2. Take LAST BOS and BOS PRIOR to it
// 3. Find internal structure between these two BOS
// 4. Check if any candle AFTER last BOS closes beyond that internal structure
func detectCHOCHPureSMC(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionRanged,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		SwingType:      "",
		BreakPrice:     0,
		BreakCandleIdx: -1,
	}

	minCandlesRequired := 30
	if len(candles) < minCandlesRequired {
		return result
	}

	lookbackCandles := len(candles)
	if cfg.CHOCHAnalysisCandles > 0 && lookbackCandles > cfg.CHOCHAnalysisCandles {
		lookbackCandles = cfg.CHOCHAnalysisCandles
	}
	startIdx := len(candles) - lookbackCandles
	if startIdx < 0 {
		startIdx = 0
	}

	debug(cfg, "🚀 Pure SMC CHOCH Algorithm Started", map[string]any{
		"symbol":           symbol,
		"htf_direction":    htfDirection,
		"lookback_candles": lookbackCandles,
	})

	currentCandleIdx := len(candles) - 1
	maxAge := cfg.CHOCHMaxAgeCandles

	swingLookback := cfg.CHOCHSwingLookback
	if swingLookback <= 0 {
		swingLookback = 10
	}

	switch htfDirection {
	case models.DirectionBearish:
		result = detectBearishCHOCHPureSMC(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	case models.DirectionBullish:
		result = detectBullishCHOCHPureSMC(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)
	}

	return result
}

// detectBearishCHOCHPureSMC - Algorithm 1 for bearish
func detectBearishCHOCHPureSMC(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBullish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: Find the LOWEST point
	lowestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].Low < candles[lowestIdx].Low {
			lowestIdx = i
		}
	}

	// Step 2: Find first swing high after lowest
	firstSwingIdx := -1
	for i := lowestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingHighWithLookback(candles, i, swingLookback) {
			firstSwingIdx = i
			break
		}
	}

	if firstSwingIdx == -1 {
		debug(cfg, "❌ No swing high found", map[string]any{"symbol": symbol})
		return result
	}

	// Step 3: Find ALL BOS by extending higher highs
	var allBOS []models.BOSInfoHigh
	var bosLevels []models.BOSLevel

	currentSwingHigh := candles[firstSwingIdx].High
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle closes above swing high)
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			if candles[i].Close > currentSwingHigh {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Extend the BOS: keep going as long as candles CLOSE at higher highs
		extendedHigh := candles[bosIdx].High
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].Close > candles[extendedIdx].High {
				// This candle closed above the previous extended high - continuation
				extendedHigh = candles[i].High
				extendedIdx = i
			} else {
				// Stop extending when candle doesn't close above previous high
				break
			}
		}

		allBOS = append(allBOS, models.BOSInfoHigh{Idx: extendedIdx, SwingHigh: currentSwingHigh})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentSwingHigh,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found", map[string]any{
			"symbol":        symbol,
			"bos_idx":       bosIdx,
			"extended_idx":  extendedIdx,
			"bos_num":       len(allBOS),
			"swing_high":    currentSwingHigh,
			"extended_high": extendedHigh,
		})

		// The new swing high to break is the extended high
		currentSwingHigh = extendedHigh
		searchFrom = extendedIdx + 1
	}

	// Calculate internal levels between each consecutive BOS pair
	// For bearish structure (bullish BOS chain), internal level is the LOW between BOS candles
	var internalLevels []models.InternalLevel
	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].Idx
		nextIdx := allBOS[i+1].Idx

		// Find internal LOW between this BOS and next BOS (excluding both BOS candles)
		if nextIdx-priorIdx >= 2 {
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

	// Always populate BOS levels and internal levels in result, even if we don't have enough for CHOCH
	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels
	if len(internalLevels) > 0 {
		result.InternalLevel = internalLevels[len(internalLevels)-1].Price
	}

	if len(allBOS) < 2 {
		debug(cfg, "❌ Need at least 2 BOS for CHOCH (but returning BOS/internal levels)", map[string]any{
			"symbol":         symbol,
			"bos_count":      len(allBOS),
			"internal_count": len(internalLevels),
		})
		return result
	}

	// Step 4: Take LAST BOS and PRIOR BOS
	lastBOS := allBOS[len(allBOS)-1]
	priorBOS := allBOS[len(allBOS)-2]

	debug(cfg, "✅ Last two BOS", map[string]any{
		"symbol":        symbol,
		"prior_bos_idx": priorBOS.Idx,
		"last_bos_idx":  lastBOS.Idx,
	})

	// Check if there are candles between the two BOS (excluding both BOS candles)
	if lastBOS.Idx-priorBOS.Idx < 2 {
		debug(cfg, "❌ No candles between BOS - cannot find internal structure", map[string]any{
			"symbol":        symbol,
			"prior_bos_idx": priorBOS.Idx,
			"last_bos_idx":  lastBOS.Idx,
		})
		return result
	}

	// Step 5: Find internal LOW between prior BOS and last BOS (EXCLUDING the BOS candles themselves)
	// This is the level to break for CHOCH
	internalLow := candles[priorBOS.Idx+1].Low // Start with first candle AFTER prior BOS
	internalLowIdx := priorBOS.Idx + 1
	for i := priorBOS.Idx + 1; i < lastBOS.Idx; i++ {
		if candles[i].Low < internalLow {
			internalLow = candles[i].Low
			internalLowIdx = i
		}
	}

	// Step 6: Find highest HIGH between prior BOS and last BOS (EXCLUDING the BOS candles) for SL
	highestHigh := candles[priorBOS.Idx+1].High
	for i := priorBOS.Idx + 1; i < lastBOS.Idx; i++ {
		if candles[i].High > highestHigh {
			highestHigh = candles[i].High
		}
	}

	debug(cfg, "📊 Internal structure", map[string]any{
		"symbol":           symbol,
		"internal_low":     internalLow,
		"internal_low_idx": internalLowIdx,
		"highest_high":     highestHigh,
	})

	// Step 7: Check if any candle AFTER last BOS closes BELOW internal low
	chochIdx := -1
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].Close < internalLow {
			chochIdx = i
			break
		}
	}

	if chochIdx == -1 {
		debug(cfg, "❌ No CHOCH - no close below internal low", map[string]any{
			"symbol":       symbol,
			"internal_low": internalLow,
		})
		return result
	}

	candlesAgo := currentCandleIdx - chochIdx
	if candlesAgo > maxAge {
		debug(cfg, "❌ CHOCH too old", map[string]any{
			"symbol":      symbol,
			"candles_ago": candlesAgo,
			"max_age":     maxAge,
		})
		return result
	}

	debug(cfg, "🔥 BEARISH CHOCH CONFIRMED", map[string]any{
		"symbol":       symbol,
		"highest_high": highestHigh,
		"choch_idx":    chochIdx,
		"candles_ago":  candlesAgo,
	})

	// Build result
	result.HasCHOCH = true
	result.NewStructure = models.DirectionBearish
	result.PrevStructure = models.DirectionBullish
	result.SwingIndex = lastBOS.Idx // Use last BOS extended index as the extreme point
	result.SwingType = "swing_high"
	result.ProtectedSwing = candles[lastBOS.Idx].High // Use last BOS extended high
	result.BreakPrice = candles[chochIdx].Close
	result.BreakCandleIdx = chochIdx
	result.BreakCandleIdxs = []int{chochIdx}
	result.LatestSwingPrice = candles[lastBOS.Idx].High
	result.LatestSwingIndex = lastBOS.Idx
	result.InternalLevel = internalLow
	result.InternalLevelIdx = internalLowIdx

	// POI Zone (0.618-1 Fib from last BOS high to CHOCH low)
	// Use the last BOS extended high as the extreme point for fib calculation
	extremeHigh := candles[lastBOS.Idx].High
	fullRangeLow := candles[chochIdx].Low
	for i := lastBOS.Idx; i <= chochIdx; i++ {
		if candles[i].Low < fullRangeLow {
			fullRangeLow = candles[i].Low
		}
	}
	fullRange := extremeHigh - fullRangeLow
	result.POIZoneLow = fullRangeLow + 0.618*fullRange
	result.POIZoneHigh = extremeHigh
	result.POIZoneStartIdx = lastBOS.Idx
	result.POIZoneEndIdx = chochIdx
	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels

	return result
}

// detectBullishCHOCHPureSMC - Algorithm 1 for bullish
func detectBullishCHOCHPureSMC(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBearish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: Find the HIGHEST point
	highestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].High > candles[highestIdx].High {
			highestIdx = i
		}
	}

	// Step 2: Find first swing low after highest
	firstSwingIdx := -1
	for i := highestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingLowWithLookback(candles, i, swingLookback) {
			firstSwingIdx = i
			break
		}
	}

	if firstSwingIdx == -1 {
		debug(cfg, "❌ No swing low found", map[string]any{"symbol": symbol})
		return result
	}

	// Step 3: Find ALL BOS by extending lower lows
	var allBOS []models.BOSInfoLow
	var bosLevels []models.BOSLevel

	currentSwingLow := candles[firstSwingIdx].Low
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle closes below swing low)
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			if candles[i].Close < currentSwingLow {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Extend the BOS: keep going as long as candles CLOSE at lower lows
		extendedLow := candles[bosIdx].Low
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].Close < candles[extendedIdx].Low {
				// This candle closed below the previous extended low - continuation
				extendedLow = candles[i].Low
				extendedIdx = i
			} else {
				// Stop extending when candle doesn't close below previous low
				break
			}
		}

		allBOS = append(allBOS, models.BOSInfoLow{Idx: extendedIdx, SwingLow: currentSwingLow})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentSwingLow,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found", map[string]any{
			"symbol":       symbol,
			"bos_idx":      bosIdx,
			"extended_idx": extendedIdx,
			"bos_num":      len(allBOS),
			"swing_low":    currentSwingLow,
			"extended_low": extendedLow,
		})

		// The new swing low to break is the extended low
		currentSwingLow = extendedLow
		searchFrom = extendedIdx + 1
	}

	// Calculate internal levels between each consecutive BOS pair
	// For bullish structure (bearish BOS chain), internal level is the HIGH between BOS candles
	var internalLevels []models.InternalLevel
	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].Idx
		nextIdx := allBOS[i+1].Idx

		// Find internal HIGH between this BOS and next BOS (excluding both BOS candles)
		if nextIdx-priorIdx >= 2 {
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
		}
	}

	// Always populate BOS levels and internal levels in result, even if we don't have enough for CHOCH
	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels
	if len(internalLevels) > 0 {
		result.InternalLevel = internalLevels[len(internalLevels)-1].Price
	}

	if len(allBOS) < 2 {
		debug(cfg, "❌ Need at least 2 BOS for CHOCH (but returning BOS/internal levels)", map[string]any{
			"symbol":         symbol,
			"bos_count":      len(allBOS),
			"internal_count": len(internalLevels),
		})
		return result
	}

	// Step 4: Take LAST BOS and PRIOR BOS
	lastBOS := allBOS[len(allBOS)-1]
	priorBOS := allBOS[len(allBOS)-2]

	debug(cfg, "✅ Last two BOS", map[string]any{
		"symbol":        symbol,
		"prior_bos_idx": priorBOS.Idx,
		"last_bos_idx":  lastBOS.Idx,
	})

	// Check if there are candles between the two BOS (excluding both BOS candles)
	if lastBOS.Idx-priorBOS.Idx < 2 {
		debug(cfg, "❌ No candles between BOS - cannot find internal structure", map[string]any{
			"symbol":        symbol,
			"prior_bos_idx": priorBOS.Idx,
			"last_bos_idx":  lastBOS.Idx,
		})
		return result
	}

	// Step 5: Find internal HIGH between prior BOS and last BOS (EXCLUDING the BOS candles themselves)
	// This is the level to break for CHOCH
	internalHigh := candles[priorBOS.Idx+1].High // Start with first candle AFTER prior BOS
	internalHighIdx := priorBOS.Idx + 1
	for i := priorBOS.Idx + 1; i < lastBOS.Idx; i++ {
		if candles[i].High > internalHigh {
			internalHigh = candles[i].High
			internalHighIdx = i
		}
	}

	// Step 6: Find lowest LOW between prior BOS and last BOS (EXCLUDING the BOS candles) for SL
	lowestLow := candles[priorBOS.Idx+1].Low
	for i := priorBOS.Idx + 1; i < lastBOS.Idx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
		}
	}

	debug(cfg, "📊 Internal structure", map[string]any{
		"symbol":            symbol,
		"internal_high":     internalHigh,
		"internal_high_idx": internalHighIdx,
		"lowest_low":        lowestLow,
	})

	// Step 7: Check if any candle AFTER last BOS closes ABOVE internal high
	chochIdx := -1
	for i := lastBOS.Idx + 1; i < len(candles); i++ {
		if candles[i].Close > internalHigh {
			chochIdx = i
			break
		}
	}

	if chochIdx == -1 {
		debug(cfg, "❌ No CHOCH - no close above internal high", map[string]any{
			"symbol":        symbol,
			"internal_high": internalHigh,
		})
		return result
	}

	candlesAgo := currentCandleIdx - chochIdx
	if candlesAgo > maxAge {
		debug(cfg, "❌ CHOCH too old", map[string]any{
			"symbol":      symbol,
			"candles_ago": candlesAgo,
			"max_age":     maxAge,
		})
		return result
	}

	debug(cfg, "🔥 BULLISH CHOCH CONFIRMED", map[string]any{
		"symbol":      symbol,
		"lowest_low":  lowestLow,
		"choch_idx":   chochIdx,
		"candles_ago": candlesAgo,
	})

	// Build result
	result.HasCHOCH = true
	result.NewStructure = models.DirectionBullish
	result.PrevStructure = models.DirectionBearish
	result.SwingIndex = lastBOS.Idx // Use last BOS extended index as the extreme point
	result.SwingType = "swing_low"
	result.ProtectedSwing = candles[lastBOS.Idx].Low // Use last BOS extended low
	result.BreakPrice = candles[chochIdx].Close
	result.BreakCandleIdx = chochIdx
	result.BreakCandleIdxs = []int{chochIdx}
	result.LatestSwingPrice = candles[lastBOS.Idx].Low
	result.LatestSwingIndex = lastBOS.Idx
	result.InternalLevel = internalHigh
	result.InternalLevelIdx = internalHighIdx

	// POI Zone (0-0.382 Fib from last BOS low to CHOCH high)
	// Use the last BOS extended low as the extreme point for fib calculation
	extremeLow := candles[lastBOS.Idx].Low
	fullRangeHigh := candles[chochIdx].High
	for i := lastBOS.Idx; i <= chochIdx; i++ {
		if candles[i].High > fullRangeHigh {
			fullRangeHigh = candles[i].High
		}
	}
	fullRange := fullRangeHigh - extremeLow
	result.POIZoneHigh = fullRangeHigh - 0.618*fullRange
	result.POIZoneLow = extremeLow
	result.POIZoneStartIdx = lastBOS.Idx
	result.POIZoneEndIdx = chochIdx
	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels

	return result
}

func isSwingHighWithLookback(candles CandleSlice, idx, lookback int) bool {
	if idx < lookback || idx >= len(candles)-lookback {
		return false
	}
	currentHigh := candles[idx].High
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx && candles[j].High >= currentHigh {
			return false
		}
	}
	return true
}

func isSwingLowWithLookback(candles CandleSlice, idx, lookback int) bool {
	if idx < lookback || idx >= len(candles)-lookback {
		return false
	}
	currentLow := candles[idx].Low
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx && candles[j].Low <= currentLow {
			return false
		}
	}
	return true
}
