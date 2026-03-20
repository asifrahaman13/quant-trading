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

// detectCHOCHPureSMCWithHTFSwing implements BOS chain detection starting from an HTF swing point.
// For bearish: starts from the LTF candle at/after the HTF swing LOW
// For bullish: starts from the LTF candle at/after the HTF swing HIGH
func detectCHOCHPureSMCWithHTFSwing(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string, htfSwingPrice float64, htfSwingTimestamp int64) models.CHOCHResult {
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

	// Find the LTF candle index closest to the HTF swing timestamp
	startIdx := -1
	for i := 0; i < len(candles); i++ {
		if candles[i].Timestamp.Unix() >= htfSwingTimestamp {
			startIdx = i
			break
		}
	}

	// If no candle found at/after the timestamp, use the beginning
	if startIdx < 0 {
		startIdx = 0
	}

	// Ensure we have enough candles after the start point
	if len(candles)-startIdx < 10 {
		debug(cfg, "❌ Not enough candles after HTF swing point", map[string]any{
			"symbol":        symbol,
			"htf_swing_ts":  htfSwingTimestamp,
			"start_idx":     startIdx,
			"candles_after": len(candles) - startIdx,
		})
		return result
	}

	debug(cfg, "🚀 Pure SMC CHOCH with HTF Swing Started", map[string]any{
		"symbol":          symbol,
		"htf_direction":   htfDirection,
		"htf_swing_price": htfSwingPrice,
		"htf_swing_ts":    htfSwingTimestamp,
		"start_idx":       startIdx,
		"start_candle_ts": candles[startIdx].Timestamp.Unix(),
	})

	currentCandleIdx := len(candles) - 1
	maxAge := cfg.CHOCHMaxAgeCandles

	swingLookback := cfg.CHOCHSwingLookback
	if swingLookback <= 0 {
		swingLookback = 10
	}

	switch htfDirection {
	case models.DirectionBearish:
		// For bearish market, we start from HTF swing LOW and look for bullish BOS chain (higher highs)
		result = detectBearishCHOCHFromSwingLow(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol, htfSwingPrice)
	case models.DirectionBullish:
		// For bullish market, we start from HTF swing HIGH and look for bearish BOS chain (lower lows)
		result = detectBullishCHOCHFromSwingHigh(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol, htfSwingPrice)
	}

	return result
}

// detectBearishCHOCHFromSwingLow - BOS chain starting from HTF swing low
// For bearish market: start from the swing LOW, mark it as B1, find swing highs after it, build BOS chain of higher highs
func detectBearishCHOCHFromSwingLow(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string, htfSwingPrice float64) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBullish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: The starting point IS the HTF swing low candle - this IS B1
	swingLowIdx := startIdx

	debug(cfg, "📍 B1: Starting from HTF swing low candle", map[string]any{
		"symbol":          symbol,
		"swing_low_idx":   swingLowIdx,
		"htf_swing_price": htfSwingPrice,
		"ltf_candle_low":  candles[swingLowIdx].Low,
	})

	// Step 2: Mark the HTF swing low as B1 and start building BOS chain from there
	var allBOS []models.BOSInfoHigh
	var bosLevels []models.BOSLevel

	// B1 is the HTF swing low itself - mark it as the first BOS
	allBOS = append(allBOS, models.BOSInfoHigh{Idx: swingLowIdx, SwingHigh: candles[swingLowIdx].Low})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     swingLowIdx,
		Price:     candles[swingLowIdx].Low,
		BOSPrice:  candles[swingLowIdx].Low,
		Timestamp: candles[swingLowIdx].Timestamp.Unix(),
	})

	// Step 3: Find first swing high AFTER B1 (HTF swing low candle)
	firstSwingIdx := -1
	for i := swingLowIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingHighWithLookback(candles, i, swingLookback) {
			firstSwingIdx = i
			break
		}
	}

	if firstSwingIdx == -1 {
		debug(cfg, "❌ No swing high found after B1 (HTF swing low)", map[string]any{"symbol": symbol})
		result.BOSLevels = bosLevels
		return result
	}

	// Step 4: Find ALL subsequent BOS by extending higher highs
	currentSwingHigh := candles[firstSwingIdx].High
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle CLOSES above swing high - close required for BOS)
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

		// Extend the BOS: keep going as long as candles make higher highs (wicks count for extension)
		extendedHigh := candles[bosIdx].High
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].High > candles[extendedIdx].High {
				extendedHigh = candles[i].High
				extendedIdx = i
			} else {
				break
			}
		}

		// BOS Swing Validation
		if cfg.CHOCHSwingLookback > 0 {
			if !IsValidSwingHigh(candles, extendedIdx, cfg.CHOCHSwingLookback) {
				searchFrom = extendedIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSInfoHigh{Idx: extendedIdx, SwingHigh: currentSwingHigh})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentSwingHigh,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found (from HTF swing)", map[string]any{
			"symbol":        symbol,
			"bos_idx":       bosIdx,
			"extended_idx":  extendedIdx,
			"bos_num":       len(allBOS),
			"swing_high":    currentSwingHigh,
			"extended_high": extendedHigh,
		})

		currentSwingHigh = extendedHigh
		searchFrom = extendedIdx + 1
	}

	// Calculate internal levels between each consecutive BOS pair
	var internalLevels []models.InternalLevel
	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].Idx
		nextIdx := allBOS[i+1].Idx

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

	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels

	// Need at least 2 BOS for CHOCH detection
	if len(allBOS) < 2 {
		debug(cfg, "❌ Not enough BOS for CHOCH (from HTF swing)", map[string]any{
			"symbol":    symbol,
			"bos_count": len(allBOS),
		})
		return result
	}

	// Get last two BOS and internal level
	lastBOS := allBOS[len(allBOS)-1]
	priorBOS := allBOS[len(allBOS)-2]

	// Find internal LOW between prior and last BOS
	internalLow := candles[priorBOS.Idx+1].Low
	internalLowIdx := priorBOS.Idx + 1
	for j := priorBOS.Idx + 1; j < lastBOS.Idx; j++ {
		if candles[j].Low < internalLow {
			internalLow = candles[j].Low
			internalLowIdx = j
		}
	}

	result.InternalLevel = internalLow
	result.InternalLevelIdx = internalLowIdx
	result.SwingIndex = lastBOS.Idx
	result.ProtectedSwing = candles[lastBOS.Idx].High

	// Check for CHOCH: candle CLOSES below internal low
	for i := lastBOS.Idx + 1; i <= currentCandleIdx; i++ {
		if maxAge > 0 && currentCandleIdx-i > maxAge {
			continue
		}
		if candles[i].Close < internalLow {
			result.HasCHOCH = true
			result.NewStructure = models.DirectionBearish
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = append(result.BreakCandleIdxs, i)
			result.SwingType = "higher_low"

			debug(cfg, "✅ CHOCH detected (from HTF swing)", map[string]any{
				"symbol":       symbol,
				"break_idx":    i,
				"internal_low": internalLow,
				"break_price":  candles[i].Close,
			})
			break
		}
	}

	return result
}

// detectBullishCHOCHFromSwingHigh - BOS chain starting from HTF swing high
// For bullish market: start from the swing HIGH, mark it as B1, find swing lows after it, build BOS chain of lower lows
func detectBullishCHOCHFromSwingHigh(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string, htfSwingPrice float64) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBearish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: The starting point IS the HTF swing high candle - this IS B1
	swingHighIdx := startIdx

	debug(cfg, "📍 B1: Starting from HTF swing high candle", map[string]any{
		"symbol":          symbol,
		"swing_high_idx":  swingHighIdx,
		"htf_swing_price": htfSwingPrice,
		"ltf_candle_high": candles[swingHighIdx].High,
	})

	// Step 2: Mark the HTF swing high as B1 and start building BOS chain from there
	var allBOS []models.BOSInfoLow
	var bosLevels []models.BOSLevel

	// B1 is the HTF swing high itself - mark it as the first BOS
	allBOS = append(allBOS, models.BOSInfoLow{Idx: swingHighIdx, SwingLow: candles[swingHighIdx].High})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     swingHighIdx,
		Price:     candles[swingHighIdx].High,
		BOSPrice:  candles[swingHighIdx].High,
		Timestamp: candles[swingHighIdx].Timestamp.Unix(),
	})

	// Step 3: Find first swing low AFTER B1 (HTF swing high candle)
	firstSwingIdx := -1
	for i := swingHighIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingLowWithLookback(candles, i, swingLookback) {
			firstSwingIdx = i
			break
		}
	}

	if firstSwingIdx == -1 {
		debug(cfg, "❌ No swing low found after B1 (HTF swing high)", map[string]any{"symbol": symbol})
		result.BOSLevels = bosLevels
		return result
	}

	// Step 4: Find ALL subsequent BOS by extending lower lows
	currentSwingLow := candles[firstSwingIdx].Low
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle CLOSES below swing low - close required for BOS)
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

		// Extend the BOS: keep going as long as candles make lower lows (wicks count for extension)
		extendedLow := candles[bosIdx].Low
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].Low < candles[extendedIdx].Low {
				extendedLow = candles[i].Low
				extendedIdx = i
			} else {
				break
			}
		}

		// BOS Swing Validation
		if cfg.CHOCHSwingLookback > 0 {
			if !IsValidSwingLow(candles, extendedIdx, cfg.CHOCHSwingLookback) {
				searchFrom = extendedIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSInfoLow{Idx: extendedIdx, SwingLow: currentSwingLow})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentSwingLow,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "📍 BOS found (from HTF swing)", map[string]any{
			"symbol":       symbol,
			"bos_idx":      bosIdx,
			"extended_idx": extendedIdx,
			"bos_num":      len(allBOS),
			"swing_low":    currentSwingLow,
			"extended_low": extendedLow,
		})

		currentSwingLow = extendedLow
		searchFrom = extendedIdx + 1
	}

	// Calculate internal levels between each consecutive BOS pair
	var internalLevels []models.InternalLevel
	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].Idx
		nextIdx := allBOS[i+1].Idx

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

	result.BOSLevels = bosLevels
	result.InternalLevels = internalLevels

	// Need at least 2 BOS for CHOCH detection
	if len(allBOS) < 2 {
		debug(cfg, "❌ Not enough BOS for CHOCH (from HTF swing)", map[string]any{
			"symbol":    symbol,
			"bos_count": len(allBOS),
		})
		return result
	}

	// Get last two BOS and internal level
	lastBOS := allBOS[len(allBOS)-1]
	priorBOS := allBOS[len(allBOS)-2]

	// Find internal HIGH between prior and last BOS
	internalHigh := candles[priorBOS.Idx+1].High
	internalHighIdx := priorBOS.Idx + 1
	for j := priorBOS.Idx + 1; j < lastBOS.Idx; j++ {
		if candles[j].High > internalHigh {
			internalHigh = candles[j].High
			internalHighIdx = j
		}
	}

	result.InternalLevel = internalHigh
	result.InternalLevelIdx = internalHighIdx
	result.SwingIndex = lastBOS.Idx
	result.ProtectedSwing = candles[lastBOS.Idx].Low

	// Check for CHOCH: candle CLOSES above internal high
	for i := lastBOS.Idx + 1; i <= currentCandleIdx; i++ {
		if maxAge > 0 && currentCandleIdx-i > maxAge {
			continue
		}
		if candles[i].Close > internalHigh {
			result.HasCHOCH = true
			result.NewStructure = models.DirectionBullish
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i
			result.BreakCandleIdxs = append(result.BreakCandleIdxs, i)
			result.SwingType = "lower_high"

			debug(cfg, "✅ CHOCH detected (from HTF swing)", map[string]any{
				"symbol":        symbol,
				"break_idx":     i,
				"internal_high": internalHigh,
				"break_price":   candles[i].Close,
			})
			break
		}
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

	// Step 1: Find the LOWEST point - this IS B1
	lowestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].Low < candles[lowestIdx].Low {
			lowestIdx = i
		}
	}

	debug(cfg, "📍 B1: Lowest point found", map[string]any{
		"symbol":     symbol,
		"lowest_idx": lowestIdx,
		"lowest_low": candles[lowestIdx].Low,
	})

	// Step 2: Mark the lowest point as B1 and start building BOS chain from there
	var allBOS []models.BOSInfoHigh
	var bosLevels []models.BOSLevel

	// B1 is the lowest point itself - mark it as the first BOS
	allBOS = append(allBOS, models.BOSInfoHigh{Idx: lowestIdx, SwingHigh: candles[lowestIdx].Low})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     lowestIdx,
		Price:     candles[lowestIdx].Low,
		BOSPrice:  candles[lowestIdx].Low,
		Timestamp: candles[lowestIdx].Timestamp.Unix(),
	})

	// Step 3: Find first swing high after B1 (lowest point)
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
		debug(cfg, "❌ No swing high found after B1", map[string]any{"symbol": symbol})
		result.BOSLevels = bosLevels
		return result
	}

	// Step 4: Find ALL subsequent BOS by extending higher highs
	currentSwingHigh := candles[firstSwingIdx].High
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle CLOSES above swing high - close required for BOS)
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

		// Extend the BOS: keep going as long as candles make higher highs (wicks count for extension)
		extendedHigh := candles[bosIdx].High
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].High > candles[extendedIdx].High {
				// This candle's high is above the previous extended high - continuation
				extendedHigh = candles[i].High
				extendedIdx = i
			} else {
				// Stop extending when candle doesn't make higher high
				break
			}
		}

		// BOS Swing Validation: The extended BOS candle must be a valid swing high
		// This filters noise by ensuring BOS happens at significant price levels
		if cfg.CHOCHSwingLookback > 0 {
			if !IsValidSwingHigh(candles, extendedIdx, cfg.CHOCHSwingLookback) {
				debug(cfg, "📍 BOS rejected - not a valid swing high", map[string]any{
					"symbol":       symbol,
					"extended_idx": extendedIdx,
					"lookback":     cfg.CHOCHSwingLookback,
				})
				// Skip this BOS but continue searching from after it
				searchFrom = extendedIdx + 1
				continue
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

	// Step 7: Check if any candle AFTER last BOS CLOSES below internal low (close required for CHOCH)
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
	result.SwingType = models.CHOCHSwingTypeSwingHigh
	result.ProtectedSwing = candles[lastBOS.Idx].High // Use last BOS extended high
	result.BreakPrice = candles[chochIdx].Close
	result.BreakCandleIdx = chochIdx
	result.BreakCandleIdxs = []int{chochIdx}
	result.LatestSwingPrice = candles[lastBOS.Idx].High
	result.LatestSwingIndex = lastBOS.Idx
	result.InternalLevel = internalLow
	result.InternalLevelIdx = internalLowIdx

	// POI Zone FIB calculation for BEARISH CHOCH:
	// Point A (100%): Highest point of the latest BOS candle
	// Point B (0%): Lowest point of the candle that led to CHOCH
	// POI Zone: 0.618 to 1.0 (OTE zone)
	fibHigh := candles[lastBOS.Idx].High // Highest point of latest BOS
	fibLow := candles[chochIdx].Low      // Lowest point of CHOCH candle
	fullRange := fibHigh - fibLow
	result.POIZoneLow = fibLow + 0.618*fullRange
	result.POIZoneHigh = fibHigh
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

	// Step 1: Find the HIGHEST point - this IS B1
	highestIdx := startIdx
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].High > candles[highestIdx].High {
			highestIdx = i
		}
	}

	debug(cfg, "📍 B1: Highest point found", map[string]any{
		"symbol":       symbol,
		"highest_idx":  highestIdx,
		"highest_high": candles[highestIdx].High,
	})

	// Step 2: Mark the highest point as B1 and start building BOS chain from there
	var allBOS []models.BOSInfoLow
	var bosLevels []models.BOSLevel

	// B1 is the highest point itself - mark it as the first BOS
	allBOS = append(allBOS, models.BOSInfoLow{Idx: highestIdx, SwingLow: candles[highestIdx].High})
	bosLevels = append(bosLevels, models.BOSLevel{
		Index:     highestIdx,
		Price:     candles[highestIdx].High,
		BOSPrice:  candles[highestIdx].High,
		Timestamp: candles[highestIdx].Timestamp.Unix(),
	})

	// Step 3: Find first swing low after B1 (highest point)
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
		debug(cfg, "❌ No swing low found after B1", map[string]any{"symbol": symbol})
		result.BOSLevels = bosLevels
		return result
	}

	// Step 4: Find ALL subsequent BOS by extending lower lows
	currentSwingLow := candles[firstSwingIdx].Low
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle CLOSES below swing low - close required for BOS)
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

		// Extend the BOS: keep going as long as candles make lower lows (wicks count for extension)
		extendedLow := candles[bosIdx].Low
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].Low < candles[extendedIdx].Low {
				// This candle's low is below the previous extended low - continuation
				extendedLow = candles[i].Low
				extendedIdx = i
			} else {
				// Stop extending when candle doesn't make lower low
				break
			}
		}

		// BOS Swing Validation: The extended BOS candle must be a valid swing low
		// This filters noise by ensuring BOS happens at significant price levels
		if cfg.CHOCHSwingLookback > 0 {
			if !IsValidSwingLow(candles, extendedIdx, cfg.CHOCHSwingLookback) {
				debug(cfg, "📍 BOS rejected - not a valid swing low", map[string]any{
					"symbol":       symbol,
					"extended_idx": extendedIdx,
					"lookback":     cfg.CHOCHSwingLookback,
				})
				// Skip this BOS but continue searching from after it
				searchFrom = extendedIdx + 1
				continue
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

	// Step 7: Check if any candle AFTER last BOS CLOSES above internal high (close required for CHOCH)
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
	result.SwingType = models.CHOCHSwingTypeSwingLow
	result.ProtectedSwing = candles[lastBOS.Idx].Low // Use last BOS extended low
	result.BreakPrice = candles[chochIdx].Close
	result.BreakCandleIdx = chochIdx
	result.BreakCandleIdxs = []int{chochIdx}
	result.LatestSwingPrice = candles[lastBOS.Idx].Low
	result.LatestSwingIndex = lastBOS.Idx
	result.InternalLevel = internalHigh
	result.InternalLevelIdx = internalHighIdx

	// POI Zone FIB calculation for BULLISH CHOCH:
	// Point A (0%): Lowest point of the latest BOS candle
	// Point B (100%): Highest point of the candle that led to CHOCH
	// POI Zone: 0 to 0.382 (OTE zone)
	fibLow := candles[lastBOS.Idx].Low // Lowest point of latest BOS
	fibHigh := candles[chochIdx].High  // Highest point of CHOCH candle
	fullRange := fibHigh - fibLow
	result.POIZoneLow = fibLow
	result.POIZoneHigh = fibLow + 0.382*fullRange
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
