package core

import (
	"fmt"

	"github.com/asifr/quant-trading/internal/models"
)

// detectCHOCHPureSMC implements the pure SMC CHOCH detection algorithm.
//
// For Bearish HTF (looking for bearish CHOCH):
// 1. Find the LOWEST point among all fetched candles (starting point)
// 2. Find the first swing high after that (using lookback only for this first swing)
// 3. From swing high A, find candle that closes above A's high
// 4. Keep extending while subsequent candles have highs above - find the last one (C)
// 5. Check if any candle after C closes below the lowest between A and C
//   - YES → CHOCH confirmed
//   - NO → Take C as new reference, repeat
//
// For Bullish HTF: Mirror logic (start from highest, find swing low, etc.)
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
		debug(cfg, "Insufficient candles for CHOCH analysis", map[string]any{
			"symbol":    symbol,
			"available": len(candles),
			"required":  minCandlesRequired,
		})
		return result
	}

	// Determine analysis range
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
		"analysis_range":   fmt.Sprintf("candles %d to %d", startIdx, len(candles)-1),
	})

	currentCandleIdx := len(candles) - 1
	maxAge := cfg.CHOCHMaxAgeCandles
	if maxAge <= 0 {
		maxAge = len(candles)
	}

	swingLookback := cfg.CHOCHSwingLookback
	if swingLookback <= 0 {
		swingLookback = 10
	}

	switch htfDirection {
	case models.DirectionBearish:
		// Looking for BEARISH CHOCH (bullish structure breaking down)
		result = detectBearishCHOCHPureSMC(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)

	case models.DirectionBullish:
		// Looking for BULLISH CHOCH (bearish structure breaking up)
		result = detectBullishCHOCHPureSMC(candles, startIdx, currentCandleIdx, maxAge, swingLookback, cfg, symbol)

	default:
		debug(cfg, "❌ Invalid HTF direction for CHOCH", map[string]any{
			"symbol":        symbol,
			"htf_direction": htfDirection,
		})
	}

	return result
}

// detectBearishCHOCHPureSMC detects bearish CHOCH using pure SMC logic
func detectBearishCHOCHPureSMC(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBullish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: Find the LOWEST point among all fetched candles
	lowestIdx := startIdx
	lowestPrice := candles[startIdx].Low
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].Low < lowestPrice {
			lowestPrice = candles[i].Low
			lowestIdx = i
		}
	}

	debug(cfg, "📍 Starting from LOWEST point", map[string]any{
		"symbol":       symbol,
		"lowest_idx":   lowestIdx,
		"lowest_price": lowestPrice,
		"lowest_time":  candles[lowestIdx].Timestamp.Format("15:04:05"),
	})

	// Step 2: Find the first swing high after the lowest point (only time we use lookback)
	var swingHighA SwingPoint
	found := false
	for i := lowestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingHighWithLookback(candles, i, swingLookback) {
			swingHighA = SwingPoint{Index: i, Price: candles[i].High}
			found = true
			break
		}
	}

	if !found {
		debug(cfg, "❌ No swing high found after lowest point", map[string]any{
			"symbol":     symbol,
			"lowest_idx": lowestIdx,
		})
		return result
	}

	debug(cfg, "✅ Found first swing high (A)", map[string]any{
		"symbol":     symbol,
		"swing_a":    fmt.Sprintf("%.6f@%d", swingHighA.Price, swingHighA.Index),
		"swing_time": candles[swingHighA.Index].Timestamp.Format("15:04:05"),
	})

	// Step 3: Rolling algorithm - keep finding BOS and checking for CHOCH
	currentSwingHigh := swingHighA

	for currentSwingHigh.Index < len(candles)-1 {
		// Find candle that closes above current swing high
		bosStartIdx := -1
		for i := currentSwingHigh.Index + 1; i < len(candles); i++ {
			if candles[i].Close > currentSwingHigh.Price {
				bosStartIdx = i
				break
			}
		}

		if bosStartIdx == -1 {
			debug(cfg, "❌ No BOS found above swing high", map[string]any{
				"symbol":     symbol,
				"swing_high": fmt.Sprintf("%.6f@%d", currentSwingHigh.Price, currentSwingHigh.Index),
			})
			break
		}

		// Step 4: Keep extending while subsequent candles have highs above
		// Find the LAST candle in this upward extension (C)
		lastExtensionIdx := bosStartIdx
		lastExtensionHigh := candles[bosStartIdx].High

		for i := bosStartIdx + 1; i < len(candles); i++ {
			if candles[i].High > lastExtensionHigh {
				lastExtensionIdx = i
				lastExtensionHigh = candles[i].High
			} else {
				// No longer extending upward, stop here
				break
			}
		}

		debug(cfg, "📍 BOS extension found", map[string]any{
			"symbol":          symbol,
			"swing_a":         fmt.Sprintf("%.6f@%d", currentSwingHigh.Price, currentSwingHigh.Index),
			"bos_start":       bosStartIdx,
			"extension_end_c": lastExtensionIdx,
			"extension_high":  lastExtensionHigh,
		})

		// Step 5: Find the lowest low between swing high (A) and extension end (C)
		internalLow := candles[currentSwingHigh.Index].Low
		for i := currentSwingHigh.Index; i <= lastExtensionIdx; i++ {
			if candles[i].Low < internalLow {
				internalLow = candles[i].Low
			}
		}

		debug(cfg, "📍 Internal low between A and C", map[string]any{
			"symbol":       symbol,
			"internal_low": internalLow,
			"range":        fmt.Sprintf("%d to %d", currentSwingHigh.Index, lastExtensionIdx),
		})

		// Step 6: Check if any candle AFTER C closes below the internal low
		chochIdx := -1
		for i := lastExtensionIdx + 1; i < len(candles); i++ {
			if candles[i].Close < internalLow {
				chochIdx = i
				break
			}
		}

		if chochIdx != -1 {
			// CHOCH found! Check if within max age
			candlesAgo := currentCandleIdx - chochIdx
			if candlesAgo <= maxAge {
				debug(cfg, "🔥 BEARISH CHOCH CONFIRMED", map[string]any{
					"symbol":       symbol,
					"swing_high_a": fmt.Sprintf("%.6f@%d", currentSwingHigh.Price, currentSwingHigh.Index),
					"extension_c":  fmt.Sprintf("%.6f@%d", lastExtensionHigh, lastExtensionIdx),
					"internal_low": internalLow,
					"choch_idx":    chochIdx,
					"choch_close":  candles[chochIdx].Close,
					"candles_ago":  candlesAgo,
				})

				result.HasCHOCH = true
				result.NewStructure = models.DirectionBearish
				result.PrevStructure = models.DirectionBullish
				result.SwingIndex = lastExtensionIdx
				result.SwingType = "swing_high"
				result.ProtectedSwing = lastExtensionHigh
				result.BreakPrice = candles[chochIdx].Close
				result.BreakCandleIdx = chochIdx
				result.BreakCandleIdxs = []int{chochIdx}

				// Use the extension high for SL
				result.LatestSwingPrice = lastExtensionHigh
				result.LatestSwingIndex = lastExtensionIdx

				// Calculate POI Zone (0.618-1 Fib)
				fullRangeHigh := lastExtensionHigh
				fullRangeLow := candles[chochIdx].Low
				for i := lastExtensionIdx; i <= chochIdx && i < len(candles); i++ {
					if candles[i].High > fullRangeHigh {
						fullRangeHigh = candles[i].High
					}
					if candles[i].Low < fullRangeLow {
						fullRangeLow = candles[i].Low
					}
				}
				fullRange := fullRangeHigh - fullRangeLow
				result.POIZoneLow = fullRangeLow + 0.618*fullRange
				result.POIZoneHigh = fullRangeHigh
				result.POIZoneStartIdx = lastExtensionIdx
				result.POIZoneEndIdx = chochIdx

				debug(cfg, "📍 POI Zone calculated", map[string]any{
					"symbol":        symbol,
					"poi_zone_high": result.POIZoneHigh,
					"poi_zone_low":  result.POIZoneLow,
				})

				return result
			}

			debug(cfg, "⏰ CHOCH too old, continuing search", map[string]any{
				"symbol":      symbol,
				"choch_idx":   chochIdx,
				"candles_ago": candlesAgo,
				"max_age":     maxAge,
			})
		}

		// No CHOCH found, move forward
		// Take C (lastExtensionIdx) as new reference point
		// Find next swing high after C
		newSwingFound := false
		for i := lastExtensionIdx + 1; i < len(candles)-3; i++ {
			// Just need any local high point, no strict lookback needed now
			if i > 0 && i < len(candles)-1 {
				if candles[i].High > candles[i-1].High && candles[i].High > candles[i+1].High {
					currentSwingHigh = SwingPoint{Index: i, Price: candles[i].High}
					newSwingFound = true
					debug(cfg, "📍 Moving to next swing high", map[string]any{
						"symbol":    symbol,
						"new_swing": fmt.Sprintf("%.6f@%d", currentSwingHigh.Price, currentSwingHigh.Index),
					})
					break
				}
			}
		}

		if !newSwingFound {
			debug(cfg, "❌ No more swing highs found", map[string]any{
				"symbol": symbol,
			})
			break
		}
	}

	debug(cfg, "❌ No bearish CHOCH found", map[string]any{
		"symbol": symbol,
	})
	return result
}

// detectBullishCHOCHPureSMC detects bullish CHOCH using pure SMC logic
func detectBullishCHOCHPureSMC(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionBearish,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		BreakCandleIdx: -1,
	}

	// Step 1: Find the HIGHEST point among all fetched candles
	highestIdx := startIdx
	highestPrice := candles[startIdx].High
	for i := startIdx + 1; i < len(candles); i++ {
		if candles[i].High > highestPrice {
			highestPrice = candles[i].High
			highestIdx = i
		}
	}

	debug(cfg, "📍 Starting from HIGHEST point", map[string]any{
		"symbol":        symbol,
		"highest_idx":   highestIdx,
		"highest_price": highestPrice,
		"highest_time":  candles[highestIdx].Timestamp.Format("15:04:05"),
	})

	// Step 2: Find the first swing low after the highest point
	var swingLowA SwingPoint
	found := false
	for i := highestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingLowWithLookback(candles, i, swingLookback) {
			swingLowA = SwingPoint{Index: i, Price: candles[i].Low}
			found = true
			break
		}
	}

	if !found {
		debug(cfg, "❌ No swing low found after highest point", map[string]any{
			"symbol":      symbol,
			"highest_idx": highestIdx,
		})
		return result
	}

	debug(cfg, "✅ Found first swing low (A)", map[string]any{
		"symbol":     symbol,
		"swing_a":    fmt.Sprintf("%.6f@%d", swingLowA.Price, swingLowA.Index),
		"swing_time": candles[swingLowA.Index].Timestamp.Format("15:04:05"),
	})

	// Step 3: Rolling algorithm
	currentSwingLow := swingLowA

	for currentSwingLow.Index < len(candles)-1 {
		// Find candle that closes below current swing low
		bosStartIdx := -1
		for i := currentSwingLow.Index + 1; i < len(candles); i++ {
			if candles[i].Close < currentSwingLow.Price {
				bosStartIdx = i
				break
			}
		}

		if bosStartIdx == -1 {
			debug(cfg, "❌ No BOS found below swing low", map[string]any{
				"symbol":    symbol,
				"swing_low": fmt.Sprintf("%.6f@%d", currentSwingLow.Price, currentSwingLow.Index),
			})
			break
		}

		// Step 4: Keep extending while subsequent candles have lows below
		lastExtensionIdx := bosStartIdx
		lastExtensionLow := candles[bosStartIdx].Low

		for i := bosStartIdx + 1; i < len(candles); i++ {
			if candles[i].Low < lastExtensionLow {
				lastExtensionIdx = i
				lastExtensionLow = candles[i].Low
			} else {
				break
			}
		}

		debug(cfg, "📍 BOS extension found", map[string]any{
			"symbol":          symbol,
			"swing_a":         fmt.Sprintf("%.6f@%d", currentSwingLow.Price, currentSwingLow.Index),
			"bos_start":       bosStartIdx,
			"extension_end_c": lastExtensionIdx,
			"extension_low":   lastExtensionLow,
		})

		// Step 5: Find the highest high between swing low (A) and extension end (C)
		internalHigh := candles[currentSwingLow.Index].High
		for i := currentSwingLow.Index; i <= lastExtensionIdx; i++ {
			if candles[i].High > internalHigh {
				internalHigh = candles[i].High
			}
		}

		debug(cfg, "📍 Internal high between A and C", map[string]any{
			"symbol":        symbol,
			"internal_high": internalHigh,
			"range":         fmt.Sprintf("%d to %d", currentSwingLow.Index, lastExtensionIdx),
		})

		// Step 6: Check if any candle AFTER C closes above the internal high
		chochIdx := -1
		for i := lastExtensionIdx + 1; i < len(candles); i++ {
			if candles[i].Close > internalHigh {
				chochIdx = i
				break
			}
		}

		if chochIdx != -1 {
			candlesAgo := currentCandleIdx - chochIdx
			if candlesAgo <= maxAge {
				debug(cfg, "🔥 BULLISH CHOCH CONFIRMED", map[string]any{
					"symbol":        symbol,
					"swing_low_a":   fmt.Sprintf("%.6f@%d", currentSwingLow.Price, currentSwingLow.Index),
					"extension_c":   fmt.Sprintf("%.6f@%d", lastExtensionLow, lastExtensionIdx),
					"internal_high": internalHigh,
					"choch_idx":     chochIdx,
					"choch_close":   candles[chochIdx].Close,
					"candles_ago":   candlesAgo,
				})

				result.HasCHOCH = true
				result.NewStructure = models.DirectionBullish
				result.PrevStructure = models.DirectionBearish
				result.SwingIndex = lastExtensionIdx
				result.SwingType = "swing_low"
				result.ProtectedSwing = lastExtensionLow
				result.BreakPrice = candles[chochIdx].Close
				result.BreakCandleIdx = chochIdx
				result.BreakCandleIdxs = []int{chochIdx}

				result.LatestSwingPrice = lastExtensionLow
				result.LatestSwingIndex = lastExtensionIdx

				// Calculate POI Zone
				fullRangeHigh := candles[chochIdx].High
				fullRangeLow := lastExtensionLow
				for i := lastExtensionIdx; i <= chochIdx && i < len(candles); i++ {
					if candles[i].High > fullRangeHigh {
						fullRangeHigh = candles[i].High
					}
					if candles[i].Low < fullRangeLow {
						fullRangeLow = candles[i].Low
					}
				}
				fullRange := fullRangeHigh - fullRangeLow
				result.POIZoneHigh = fullRangeHigh - 0.618*fullRange
				result.POIZoneLow = fullRangeLow
				result.POIZoneStartIdx = lastExtensionIdx
				result.POIZoneEndIdx = chochIdx

				debug(cfg, "📍 POI Zone calculated", map[string]any{
					"symbol":        symbol,
					"poi_zone_high": result.POIZoneHigh,
					"poi_zone_low":  result.POIZoneLow,
				})

				return result
			}

			debug(cfg, "⏰ CHOCH too old, continuing search", map[string]any{
				"symbol":      symbol,
				"choch_idx":   chochIdx,
				"candles_ago": candlesAgo,
				"max_age":     maxAge,
			})
		}

		// No CHOCH found, move forward
		newSwingFound := false
		for i := lastExtensionIdx + 1; i < len(candles)-3; i++ {
			if i > 0 && i < len(candles)-1 {
				if candles[i].Low < candles[i-1].Low && candles[i].Low < candles[i+1].Low {
					currentSwingLow = SwingPoint{Index: i, Price: candles[i].Low}
					newSwingFound = true
					debug(cfg, "📍 Moving to next swing low", map[string]any{
						"symbol":    symbol,
						"new_swing": fmt.Sprintf("%.6f@%d", currentSwingLow.Price, currentSwingLow.Index),
					})
					break
				}
			}
		}

		if !newSwingFound {
			debug(cfg, "❌ No more swing lows found", map[string]any{
				"symbol": symbol,
			})
			break
		}
	}

	debug(cfg, "❌ No bullish CHOCH found", map[string]any{
		"symbol": symbol,
	})
	return result
}

// isSwingHighWithLookback checks if candle at idx is a swing high with given lookback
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

// isSwingLowWithLookback checks if candle at idx is a swing low with given lookback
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
