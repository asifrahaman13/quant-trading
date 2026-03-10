package core

import (
	"fmt"
	"math"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

func debug(cfg models.PatternConfig, msg string, fields map[string]any) {
	if cfg.DebugLog == nil {
		return
	}
	cfg.DebugLog(msg, fields)
}

// DetectCHOCHPattern detects Change of Character (CHOCH) pattern.
// This pattern identifies trend reversals in market structure using TWO algorithms:
// 1. Original CHOCH: Extreme swing taken out → break of prior opposite swing
// 2. Exhaustion CHOCH: Failed swing attempts (swing fails to take out previous swing of same type)
// If EITHER algorithm detects CHOCH, we proceed with entry detection.
func DetectCHOCHPattern(
	candles CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	htfDirection string,
	chochCandles CandleSlice,
	cfg models.PatternConfig,
) *models.PatternResult {
	// Minimum candles needed for meaningful CHOCH analysis
	minCandlesRequired := 30
	if len(chochCandles) < minCandlesRequired {
		debug(cfg, "CHOCH rejected: insufficient candles", map[string]any{
			"fetched":  len(chochCandles),
			"required": minCandlesRequired,
		})
		return nil
	}

	// Use closed candles for structure analysis
	closedCandles := chochCandles[:len(chochCandles)-1]
	if len(closedCandles) < minCandlesRequired {
		return nil
	}

	// Helper function to validate zone touch for a CHOCH result
	validateZoneTouch := func(result models.CHOCHResult, algorithmName string) bool {
		if !cfg.CHOCHRequireLiquidationZoneTouch || poiHigh <= poiLow {
			return true // Zone validation disabled or no valid zone
		}

		extremeSwingCandle := &closedCandles[result.SwingIndex]
		extremeSwingOverlaps := extremeSwingCandle.Low <= poiHigh && extremeSwingCandle.High >= poiLow
		isAlreadyAligned := result.HasCHOCH && result.PrevStructure == htfDirection

		if !extremeSwingOverlaps && !isAlreadyAligned {
			debug(cfg, fmt.Sprintf("CHOCH %s: extreme swing doesn't touch zone", algorithmName), map[string]any{
				"swing_index":    result.SwingIndex,
				"swing_price":    result.ProtectedSwing,
				"swing_low":      extremeSwingCandle.Low,
				"swing_high":     extremeSwingCandle.High,
				"zone_low":       poiLow,
				"zone_high":      poiHigh,
				"prev_structure": result.PrevStructure,
			})
			return false
		}
		return true
	}

	var chochResult models.CHOCHResult
	var usedAlgorithm string

	// Try Algorithm 1: Original CHOCH (extreme swing break)
	algo1Result := detectCHOCH(closedCandles, htfDirection, cfg, "")
	if algo1Result.HasCHOCH && validateZoneTouch(algo1Result, "Algorithm 1") {
		chochResult = algo1Result
		usedAlgorithm = "structure_break"
		debug(cfg, "CHOCH detected via Algorithm 1 (Structure Break)", map[string]any{
			"new_structure":   chochResult.NewStructure,
			"protected_swing": chochResult.ProtectedSwing,
			"break_price":     chochResult.BreakPrice,
		})
	}

	// Try Algorithm 2: Exhaustion CHOCH if Algorithm 1 didn't produce valid result
	if chochResult.HasCHOCH == false && cfg.CHOCHExhaustionEnabled {
		exhaustionResult := DetectCHOCHExhaustion(closedCandles, htfDirection, poiLow, poiHigh, cfg)

		if exhaustionResult.HasConfirmation {
			// Convert exhaustion result to CHOCH result format
			chochResult.HasCHOCH = true
			chochResult.NewStructure = exhaustionResult.Direction
			chochResult.PrevStructure = htfDirection
			chochResult.SwingIndex = exhaustionResult.ExtremeSwingIdx
			chochResult.ProtectedSwing = exhaustionResult.ExtremeSwingPrice
			chochResult.LatestSwingPrice = exhaustionResult.SLPrice
			chochResult.LatestSwingIndex = exhaustionResult.ExtremeSwingIdx

			if exhaustionResult.Direction == models.DirectionBullish {
				chochResult.SwingType = "lower_high"
			} else {
				chochResult.SwingType = "higher_low"
			}

			chochResult.BreakCandleIdx = exhaustionResult.ExhaustedSwing2Idx
			if chochResult.BreakCandleIdx >= 0 && chochResult.BreakCandleIdx < len(closedCandles) {
				chochResult.BreakPrice = closedCandles[chochResult.BreakCandleIdx].Close
			}

			// Copy POI zone from exhaustion result
			chochResult.POIZoneHigh = exhaustionResult.POIZoneHigh
			chochResult.POIZoneLow = exhaustionResult.POIZoneLow
			chochResult.POIZoneStartIdx = exhaustionResult.POIZoneStartIdx
			chochResult.POIZoneEndIdx = exhaustionResult.POIZoneEndIdx

			usedAlgorithm = "trend_exhaustion"
			debug(cfg, "CHOCH detected via Algorithm 2 (Trend Exhaustion)", map[string]any{
				"htf_direction":       htfDirection,
				"exhausted_swing1":    exhaustionResult.ExhaustedSwing1,
				"exhausted_swing2":    exhaustionResult.ExhaustedSwing2,
				"extreme_swing_price": exhaustionResult.ExtremeSwingPrice,
				"new_direction":       exhaustionResult.Direction,
			})
		}
	}

	if !chochResult.HasCHOCH {
		debug(cfg, "CHOCH rejected: no valid structure change from either algorithm", map[string]any{
			"htf_direction":      htfDirection,
			"algo1_found":        algo1Result.HasCHOCH,
			"exhaustion_enabled": cfg.CHOCHExhaustionEnabled,
		})
		return nil
	}

	// CRITICAL: Only trade WITH the HTF bias, never against it
	// If HTF is bullish, only accept bullish CHOCH (long trades)
	// If HTF is bearish, only accept bearish CHOCH (short trades)
	if htfDirection == models.DirectionBullish && chochResult.NewStructure != models.DirectionBullish {
		debug(cfg, "CHOCH REJECTED: bearish CHOCH in bullish HTF - only trade with HTF bias", map[string]any{
			"htf_direction":   htfDirection,
			"choch_direction": chochResult.NewStructure,
		})
		return nil
	}
	if htfDirection == models.DirectionBearish && chochResult.NewStructure != models.DirectionBearish {
		debug(cfg, "CHOCH REJECTED: bullish CHOCH in bearish HTF - only trade with HTF bias", map[string]any{
			"htf_direction":   htfDirection,
			"choch_direction": chochResult.NewStructure,
		})
		return nil
	}

	// Get pattern candle
	patternCandle := &closedCandles[chochResult.BreakCandleIdx]

	// Convert string direction to models.TradeDirection
	var tradeDir models.TradeDirection
	if chochResult.NewStructure == models.DirectionBullish {
		tradeDir = models.DirectionLong
	} else {
		tradeDir = models.DirectionShort
	}

	debug(cfg, "CHOCH accepted", map[string]any{
		"algorithm":        usedAlgorithm,
		"prev_structure":   chochResult.PrevStructure,
		"new_structure":    chochResult.NewStructure,
		"protected_swing":  chochResult.ProtectedSwing,
		"break_price":      chochResult.BreakPrice,
		"break_candle_idx": chochResult.BreakCandleIdx,
		"pattern_ts":       patternCandle.Timestamp.Format(time.RFC3339),
	})

	// Use LatestSwingPrice for SL - no fallbacks, reject if not found
	slPrice := chochResult.LatestSwingPrice
	if slPrice == 0 {
		debug(cfg, "CHOCH REJECTED: no latest swing point found for SL", map[string]any{
			"prev_structure": chochResult.PrevStructure,
			"new_structure":  chochResult.NewStructure,
			"break_price":    chochResult.BreakPrice,
		})
		return nil
	}

	return &models.PatternResult{
		PatternType:    models.PatternCHOCH,
		Direction:      tradeDir,
		PatternCandle:  patternCandle,
		SwingCandle:    nil,     // Keep as nil for compatibility, swing info in CHOCHSwingPoint
		PatternSLPrice: slPrice, // Use LATEST swing point for tighter SL
		// Entry price will be calculated dynamically in execution service based on current market price
		EntryPrice:    0, // Will be calculated as: currentPrice + (swingPoint - currentPrice) / 2
		StructureHigh: math.Max(patternCandle.Open, patternCandle.Close),
		StructureLow:  math.Min(patternCandle.Open, patternCandle.Close),

		// CHOCH Swing Point Information for database analytics
		CHOCHSwingPoint: &models.CHOCHSwingPointInfo{
			SwingPrice: slPrice, // Use latest swing for consistency
			SwingIndex: func() int {
				if chochResult.LatestSwingIndex > 0 {
					return chochResult.LatestSwingIndex
				}
				return chochResult.SwingIndex
			}(),
			SwingType: chochResult.SwingType,
			SwingTimestamp: func() string {
				// Use latest swing index if available
				idx := chochResult.LatestSwingIndex
				if idx <= 0 {
					idx = chochResult.SwingIndex
				}
				if idx >= 0 && idx < len(candles) {
					return candles[idx].Timestamp.Format(time.RFC3339)
				}
				return time.Now().Format(time.RFC3339)
			}(),
			BreakIndex:     chochResult.BreakCandleIdx,
			BreakPrice:     chochResult.BreakPrice,
			BreakTimestamp: patternCandle.Timestamp.Format(time.RFC3339),
			CandleCount:    len(chochCandles),
		},

		// CHOCH POI Zone: Area from extreme swing to CHOCH break candle
		CHOCHPOIZone: func() *models.CHOCHPOIZoneInfo {
			if chochResult.POIZoneHigh == 0 && chochResult.POIZoneLow == 0 {
				return nil
			}
			startTs := ""
			endTs := ""
			if chochResult.POIZoneStartIdx >= 0 && chochResult.POIZoneStartIdx < len(closedCandles) {
				startTs = closedCandles[chochResult.POIZoneStartIdx].Timestamp.Format(time.RFC3339)
			}
			if chochResult.POIZoneEndIdx >= 0 && chochResult.POIZoneEndIdx < len(closedCandles) {
				endTs = closedCandles[chochResult.POIZoneEndIdx].Timestamp.Format(time.RFC3339)
			}
			return &models.CHOCHPOIZoneInfo{
				High:           chochResult.POIZoneHigh,
				Low:            chochResult.POIZoneLow,
				StartIdx:       chochResult.POIZoneStartIdx,
				EndIdx:         chochResult.POIZoneEndIdx,
				StartTimestamp: startTs,
				EndTimestamp:   endTs,
				Algorithm:      usedAlgorithm,
			}
		}(),
	}
}

// DetectCHOCHRaw exposes the raw CHOCH detection algorithm for timing validation
func DetectCHOCHRaw(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	return detectCHOCH(candles, htfDirection, cfg, symbol)
}

// detectCHOCH implements the CORRECT SMC CHOCH detection algorithm
// SMC Logic:
// - Bearish HTF: Find highest swing HIGH → Find previous swing HIGH (same type) → Find external LOW between them → Break below with candle CLOSE
// - Bullish HTF: Find lowest swing LOW → Find previous swing LOW (same type) → Find external HIGH between them → Break above with candle CLOSE
func detectCHOCH(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	result := models.CHOCHResult{
		HasCHOCH:       false,
		PrevStructure:  models.DirectionRanged,
		NewStructure:   models.DirectionRanged,
		SwingIndex:     -1,
		SwingType:      "",
		BreakPrice:     0,
		BreakCandleIdx: -1,
	}

	// Minimum candles needed for meaningful CHOCH analysis
	// We need at least enough candles to find swing points and a break
	minCandlesRequired := 30
	if len(candles) < minCandlesRequired {
		debug(cfg, "Insufficient candles for CHOCH analysis", map[string]any{
			"symbol":    symbol,
			"available": len(candles),
			"required":  minCandlesRequired,
		})
		return result
	}

	// Use all available candles for lookback (dynamic calculation already determined the right amount)
	// If we have more candles than configured, use the configured amount as max lookback
	lookbackCandles := len(candles)
	if cfg.CHOCHAnalysisCandles > 0 && lookbackCandles > cfg.CHOCHAnalysisCandles {
		lookbackCandles = cfg.CHOCHAnalysisCandles
	}
	startIdx := len(candles) - lookbackCandles
	if startIdx < 0 {
		startIdx = 0
	}

	debug(cfg, "🚀 SMC CHOCH Algorithm Started", map[string]any{
		"symbol":           symbol,
		"htf_direction":    htfDirection,
		"lookback_candles": lookbackCandles,
		"analysis_range":   fmt.Sprintf("candles %d to %d", startIdx, len(candles)-1),
	})

	var extremeSwingPoint SwingPoint
	var previousSwingPoint SwingPoint // Same type as extreme (SH for bearish, SL for bullish)
	var externalLevel float64         // External low (bearish) or external high (bullish)
	var externalLevelIdx int          // Index of the candle with the external level
	var found bool

	switch htfDirection {
	case models.DirectionBullish:
		// BULLISH HTF: Looking for bullish CHOCH (break above external high)
		// Step 1a: Find ABSOLUTE LOWEST candle (extreme point) among all fetched candles
		extremeSwingPoint, found = FindAbsoluteLowestCandle(candles, startIdx, len(candles))
		if !found {
			debug(cfg, "❌ No candles found in analysis window", map[string]any{
				"symbol":           symbol,
				"analysis_candles": lookbackCandles,
			})
			return result
		}

		debug(cfg, "✅ Bullish HTF: Found ABSOLUTE LOWEST candle (extreme)", map[string]any{
			"symbol":        symbol,
			"extreme_idx":   extremeSwingPoint.Index,
			"extreme_price": extremeSwingPoint.Price,
			"extreme_time":  candles[extremeSwingPoint.Index].Timestamp.Format("15:04:05"),
		})

		// Step 1b: Find PREVIOUS swing LOW (same type) before the extreme
		// We still need a swing point to define the range for external level
		previousSwingPoint, found = FindFirstSwingLowBefore(candles, extremeSwingPoint.Index, cfg.CHOCHSwingLookback)
		if !found {
			// If no swing low found, use the start of the analysis range
			previousSwingPoint = SwingPoint{Index: startIdx, Price: candles[startIdx].Low, Type: "low"}
			debug(cfg, "⚠️ No previous swing LOW found, using start of range", map[string]any{
				"symbol":      symbol,
				"start_idx":   startIdx,
				"start_price": candles[startIdx].Low,
			})
		} else {
			debug(cfg, "✅ Found PREVIOUS swing LOW (same type)", map[string]any{
				"symbol":           symbol,
				"prev_swing_idx":   previousSwingPoint.Index,
				"prev_swing_price": previousSwingPoint.Price,
				"prev_swing_time":  candles[previousSwingPoint.Index].Timestamp.Format("15:04:05"),
			})
		}

		// Step 1c: Find EXTERNAL HIGH between previous swing low and extreme point
		// This is the highest candle HIGH in the range - the level that must be broken
		externalLevel = 0
		externalLevelIdx = -1
		for i := previousSwingPoint.Index; i <= extremeSwingPoint.Index; i++ {
			if candles[i].High > externalLevel {
				externalLevel = candles[i].High
				externalLevelIdx = i
			}
		}

		if externalLevelIdx == -1 {
			debug(cfg, "❌ No external HIGH found between swing lows", map[string]any{
				"symbol":            symbol,
				"prev_swing_idx":    previousSwingPoint.Index,
				"extreme_swing_idx": extremeSwingPoint.Index,
			})
			return result
		}

		debug(cfg, "✅ Found EXTERNAL HIGH (level to break for CHOCH)", map[string]any{
			"symbol":             symbol,
			"external_high":      externalLevel,
			"external_high_idx":  externalLevelIdx,
			"external_high_time": candles[externalLevelIdx].Timestamp.Format("15:04:05"),
		})

	case models.DirectionBearish:
		// BEARISH HTF: Looking for bearish CHOCH (break below external low)
		// Step 1a: Find ABSOLUTE HIGHEST candle (extreme point) among all fetched candles
		extremeSwingPoint, found = FindAbsoluteHighestCandle(candles, startIdx, len(candles))
		if !found {
			debug(cfg, "❌ No candles found in analysis window", map[string]any{
				"symbol":           symbol,
				"analysis_candles": lookbackCandles,
			})
			return result
		}

		debug(cfg, "✅ Bearish HTF: Found ABSOLUTE HIGHEST candle (extreme)", map[string]any{
			"symbol":        symbol,
			"extreme_idx":   extremeSwingPoint.Index,
			"extreme_price": extremeSwingPoint.Price,
			"extreme_time":  candles[extremeSwingPoint.Index].Timestamp.Format("15:04:05"),
		})

		// Step 1b: Find PREVIOUS swing HIGH (same type) before the extreme
		// We still need a swing point to define the range for external level
		previousSwingPoint, found = FindFirstSwingHighBefore(candles, extremeSwingPoint.Index, cfg.CHOCHSwingLookback)
		if !found {
			// If no swing high found, use the start of the analysis range
			previousSwingPoint = SwingPoint{Index: startIdx, Price: candles[startIdx].High, Type: "high"}
			debug(cfg, "⚠️ No previous swing HIGH found, using start of range", map[string]any{
				"symbol":      symbol,
				"start_idx":   startIdx,
				"start_price": candles[startIdx].High,
			})
		} else {
			debug(cfg, "✅ Found PREVIOUS swing HIGH (same type)", map[string]any{
				"symbol":           symbol,
				"prev_swing_idx":   previousSwingPoint.Index,
				"prev_swing_price": previousSwingPoint.Price,
				"prev_swing_time":  candles[previousSwingPoint.Index].Timestamp.Format("15:04:05"),
			})
		}

		// Step 1c: Find EXTERNAL LOW between previous swing high and extreme point
		// This is the lowest candle LOW in the range - the level that must be broken
		externalLevel = candles[previousSwingPoint.Index].Low
		externalLevelIdx = previousSwingPoint.Index
		for i := previousSwingPoint.Index; i <= extremeSwingPoint.Index; i++ {
			if candles[i].Low < externalLevel {
				externalLevel = candles[i].Low
				externalLevelIdx = i
			}
		}

		debug(cfg, "✅ Found EXTERNAL LOW (level to break for CHOCH)", map[string]any{
			"symbol":            symbol,
			"external_low":      externalLevel,
			"external_low_idx":  externalLevelIdx,
			"external_low_time": candles[externalLevelIdx].Timestamp.Format("15:04:05"),
		})

	default:
		debug(cfg, "❌ Invalid HTF direction for CHOCH", map[string]any{
			"symbol":        symbol,
			"htf_direction": htfDirection,
		})
		return result
	}

	// Step 2: Find the FIRST candle after the extreme swing point that breaks the external level
	// IMPORTANT: Break must be with candle CLOSE, not just wick
	var firstBreakIdx = -1
	currentCandleIdx := len(candles) - 1

	// Look for the FIRST break AFTER the extreme swing point
	for i := extremeSwingPoint.Index + 1; i < len(candles); i++ {
		candle := candles[i]
		var breakCondition bool

		if htfDirection == models.DirectionBullish {
			// Check if candle CLOSES ABOVE the external high (bullish CHOCH)
			breakCondition = candle.Close > externalLevel
		} else {
			// Check if candle CLOSES BELOW the external low (bearish CHOCH)
			breakCondition = candle.Close < externalLevel
		}

		if breakCondition {
			// Found the FIRST break - this is the only one that matters
			firstBreakIdx = i
			debug(cfg, "📍 FIRST BREAK found (candle close beyond external level)", map[string]any{
				"symbol":            symbol,
				"htf_direction":     htfDirection,
				"extreme_swing_idx": extremeSwingPoint.Index,
				"first_break_idx":   i,
				"first_break_time":  candle.Timestamp.Format("15:04:05"),
				"first_break_close": candle.Close,
				"external_level":    externalLevel,
			})
			break // Stop looking - we only care about the FIRST break
		}
	}

	// Step 3: Check if the FIRST break is within the age limit
	if firstBreakIdx != -1 {
		candle := candles[firstBreakIdx]
		candlesAgo := currentCandleIdx - firstBreakIdx
		var breakAmount float64

		if htfDirection == models.DirectionBullish {
			breakAmount = candle.Close - externalLevel
		} else {
			breakAmount = externalLevel - candle.Close
		}

		// If CHOCHMaxAgeCandles is 0 or not set, allow any age (use total candles as limit)
		maxAge := cfg.CHOCHMaxAgeCandles
		if maxAge <= 0 {
			maxAge = len(candles) // No age limit - use all fetched candles
		}

		if candlesAgo <= maxAge {
			// The FIRST break is recent enough - CHOCH valid
			debug(cfg, "🎯 FIRST BREAK is recent - CHOCH VALID", map[string]any{
				"symbol":            symbol,
				"htf_direction":     htfDirection,
				"first_break_idx":   firstBreakIdx,
				"first_break_time":  candle.Timestamp.Format("15:04:05"),
				"first_break_close": candle.Close,
				"external_level":    externalLevel,
				"break_amount":      breakAmount,
				"candles_ago":       candlesAgo,
				"max_age":           maxAge,
			})

			// Determine CHOCH type based on break direction
			var chochType string
			if htfDirection == models.DirectionBullish {
				chochType = models.DirectionBullish // Breaking above external high in bullish HTF
			} else {
				chochType = models.DirectionBearish // Breaking below external low in bearish HTF
			}

			result.HasCHOCH = true
			result.NewStructure = chochType
			result.ProtectedSwing = extremeSwingPoint.Price // Keep extreme for reference
			result.SwingIndex = extremeSwingPoint.Index     // Index of the extreme swing point
			result.SwingType = func() string {
				if htfDirection == models.DirectionBullish {
					return "swing_low" // For bullish, we found the lowest swing
				}
				return "swing_high" // For bearish, we found the highest swing
			}()
			result.BreakPrice = candle.Close
			result.BreakCandleIdx = firstBreakIdx
			result.BreakCandleIdxs = []int{firstBreakIdx} // Only the first break matters

			// Find the LATEST swing point before or at the break candle for tighter entry/SL
			// For bullish: find latest swing LOW before break (for long entry SL) - must be BELOW break price
			// For bearish: find latest swing HIGH before break (for short entry SL) - must be ABOVE break price
			// No fallbacks - if no valid swing found, LatestSwingPrice stays 0 and pattern will be rejected
			if htfDirection == models.DirectionBullish {
				// For long: swing LOW must be BELOW break price
				latestSwing, found := FindLatestValidSwingLowForSL(candles, firstBreakIdx, cfg.CHOCHSwingLookback, candle.Close)
				if found {
					result.LatestSwingPrice = latestSwing.Price
					result.LatestSwingIndex = latestSwing.Index
					debug(cfg, "Found LATEST valid swing LOW before break candle", map[string]any{
						"symbol":             symbol,
						"latest_swing_price": latestSwing.Price,
						"latest_swing_index": latestSwing.Index,
						"break_price":        candle.Close,
						"break_candle_idx":   firstBreakIdx,
					})
				} else {
					debug(cfg, "No valid swing LOW found before break (must be below break price)", map[string]any{
						"symbol":      symbol,
						"break_price": candle.Close,
					})
				}
			} else {
				// For short: swing HIGH must be ABOVE break price
				latestSwing, found := FindLatestValidSwingHighForSL(candles, firstBreakIdx, cfg.CHOCHSwingLookback, candle.Close)
				if found {
					result.LatestSwingPrice = latestSwing.Price
					result.LatestSwingIndex = latestSwing.Index
					debug(cfg, "Found LATEST valid swing HIGH before break candle", map[string]any{
						"symbol":             symbol,
						"latest_swing_price": latestSwing.Price,
						"latest_swing_index": latestSwing.Index,
						"break_price":        candle.Close,
						"break_candle_idx":   firstBreakIdx,
					})
				} else {
					debug(cfg, "No valid swing HIGH found before break (must be above break price)", map[string]any{
						"symbol":      symbol,
						"break_price": candle.Close,
					})
				}
			}

			// Calculate POI Zone: 0.618-1 Fibonacci retracement of the move from extreme swing to break candle
			// For bearish CHOCH (bullish reversal): extreme is high, break is low
			// For bullish CHOCH (bearish reversal): extreme is low, break is high
			result.POIZoneStartIdx = extremeSwingPoint.Index
			result.POIZoneEndIdx = firstBreakIdx

			// First find the full range high and low
			fullRangeHigh := candles[extremeSwingPoint.Index].High
			fullRangeLow := candles[extremeSwingPoint.Index].Low
			for i := extremeSwingPoint.Index; i <= firstBreakIdx && i < len(candles); i++ {
				if candles[i].High > fullRangeHigh {
					fullRangeHigh = candles[i].High
				}
				if candles[i].Low < fullRangeLow {
					fullRangeLow = candles[i].Low
				}
			}

			// Calculate 0.618-1 Fibonacci retracement zone
			// For bullish reversal (bearish CHOCH): retracement from low back up toward high
			// For bearish reversal (bullish CHOCH): retracement from high back down toward low
			fullRange := fullRangeHigh - fullRangeLow
			var poiHigh, poiLow float64

			if htfDirection == models.DirectionBearish {
				// Bullish reversal: price moved down, retracement is upward
				// 0.618 level = low + 0.618 * range, 1.0 level = high
				poiLow = fullRangeLow + 0.618*fullRange
				poiHigh = fullRangeHigh
			} else {
				// Bearish reversal: price moved up, retracement is downward
				// 0.618 level = high - 0.618 * range, 1.0 level = low
				poiHigh = fullRangeHigh - 0.618*fullRange
				poiLow = fullRangeLow
			}

			result.POIZoneHigh = poiHigh
			result.POIZoneLow = poiLow

			debug(cfg, "📍 POI Zone calculated (Algorithm 1 - 0.618-1 Fib)", map[string]any{
				"symbol":          symbol,
				"full_range_high": fullRangeHigh,
				"full_range_low":  fullRangeLow,
				"poi_zone_high":   poiHigh,
				"poi_zone_low":    poiLow,
				"start_idx":       extremeSwingPoint.Index,
				"end_idx":         firstBreakIdx,
			})

			debug(cfg, "🔥 CHOCH CONFIRMED", map[string]any{
				"symbol":             symbol,
				"htf_direction":      htfDirection,
				"choch_type":         chochType,
				"extreme_swing":      fmt.Sprintf("%.6f@%d", extremeSwingPoint.Price, extremeSwingPoint.Index),
				"latest_swing":       fmt.Sprintf("%.6f@%d", result.LatestSwingPrice, result.LatestSwingIndex),
				"prev_swing":         fmt.Sprintf("%.6f@%d", previousSwingPoint.Price, previousSwingPoint.Index),
				"external_level":     fmt.Sprintf("%.6f@%d", externalLevel, externalLevelIdx),
				"first_break_candle": firstBreakIdx,
				"first_break_close":  candle.Close,
				"algorithm":          "SMC_CHOCH_EXTERNAL_LEVEL",
			})
		} else {
			// The FIRST break is too old - swing point is invalid
			debug(cfg, "⏰ FIRST BREAK is too old - swing point invalid", map[string]any{
				"symbol":            symbol,
				"htf_direction":     htfDirection,
				"first_break_idx":   firstBreakIdx,
				"first_break_time":  candle.Timestamp.Format("15:04:05"),
				"first_break_close": candle.Close,
				"external_level":    externalLevel,
				"candles_ago":       candlesAgo,
				"max_age":           maxAge,
			})
		}
	} else {
		debug(cfg, "❌ No breaks found after extreme swing point", map[string]any{
			"symbol":         symbol,
			"htf_direction":  htfDirection,
			"extreme_swing":  fmt.Sprintf("%.6f@%d", extremeSwingPoint.Price, extremeSwingPoint.Index),
			"prev_swing":     fmt.Sprintf("%.6f@%d", previousSwingPoint.Price, previousSwingPoint.Index),
			"external_level": fmt.Sprintf("%.6f@%d", externalLevel, externalLevelIdx),
			"checked_range":  fmt.Sprintf("candles %d to %d", extremeSwingPoint.Index+1, len(candles)-1),
		})
	}

	return result
}

// DetectCHOCHExhaustion detects trend exhaustion pattern (CHOCH Algorithm 2)
// For bearish HTF: Detects when a swing high fails to take out the previous swing high
// For bullish HTF: Detects when a swing low fails to take out the previous swing low
// This indicates trend exhaustion and potential reversal
func DetectCHOCHExhaustion(candles CandleSlice, htfDirection string, poiLow, poiHigh float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          "",
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	if !cfg.CHOCHExhaustionEnabled {
		return result
	}

	// Use the same swing lookback as Algorithm 1
	swingLookback := cfg.CHOCHSwingLookback
	if swingLookback <= 0 {
		swingLookback = 10
	}
	// Always need at least 2 swings to detect exhaustion (swing1 and swing2 to compare)
	const minSwings = 2

	analysisCandles := cfg.CHOCHAnalysisCandles
	if analysisCandles <= 0 {
		analysisCandles = 100
	}

	if len(candles) < analysisCandles {
		debug(cfg, "CHOCH Confirmation: insufficient candles", map[string]any{
			"available": len(candles),
			"required":  analysisCandles,
		})
		return result
	}

	startIdx := len(candles) - analysisCandles
	if startIdx < 0 {
		startIdx = 0
	}

	debug(cfg, "🔍 CHOCH Confirmation Algorithm Started", map[string]any{
		"htf_direction":  htfDirection,
		"swing_lookback": swingLookback,
		"min_swings":     minSwings,
		"analysis_range": fmt.Sprintf("candles %d to %d", startIdx, len(candles)-1),
		"poi_low":        poiLow,
		"poi_high":       poiHigh,
	})

	switch htfDirection {
	case models.DirectionBearish:
		// For BEARISH HTF: Look for swing highs failing to make higher highs
		// This indicates bullish exhaustion -> potential bullish reversal
		result = detectBearishExhaustion(candles, startIdx, swingLookback, minSwings, poiLow, poiHigh, cfg)

	case models.DirectionBullish:
		// For BULLISH HTF: Look for swing lows failing to make lower lows
		// This indicates bearish exhaustion -> potential bearish reversal
		result = detectBullishExhaustion(candles, startIdx, swingLookback, minSwings, poiLow, poiHigh, cfg)

	default:
		debug(cfg, "CHOCH Confirmation: invalid HTF direction", map[string]any{
			"htf_direction": htfDirection,
		})
	}

	return result
}

// detectBearishExhaustion detects when swing highs fail to make higher highs
// This indicates the bearish trend is exhausting -> potential bullish reversal
// NEW: Also validates that price took out the intermediate swing LOW between extreme and failed swing
func detectBearishExhaustion(candles CandleSlice, startIdx, swingLookback, minSwings int, poiLow, poiHigh float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBullish, // Exhaustion leads to bullish
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Find all swing highs and lows in the analysis window
	swingHighs, swingLows := FindSwingPointsInRange(candles, startIdx, len(candles), swingLookback)

	if len(swingHighs) < minSwings {
		debug(cfg, "CHOCH Confirmation (Bearish): not enough swing highs", map[string]any{
			"found":    len(swingHighs),
			"required": minSwings,
		})
		return result
	}

	// Find the highest swing high (extreme swing that should penetrate zone)
	var highestSwing SwingPoint
	highestSwingIdx := -1
	for i, sh := range swingHighs {
		if highestSwingIdx == -1 || sh.Price > highestSwing.Price {
			highestSwing = sh
			highestSwingIdx = i
		}
	}

	// Check if highest swing penetrates the resistance zone
	if poiHigh > poiLow {
		if highestSwing.Price < poiLow {
			debug(cfg, "CHOCH Confirmation (Bearish): highest swing doesn't reach zone", map[string]any{
				"highest_swing": highestSwing.Price,
				"zone_low":      poiLow,
				"zone_high":     poiHigh,
			})
			return result
		}
	}

	// Look for a subsequent swing high that FAILS to take out the highest swing
	// This swing high must come AFTER the highest swing
	for i := highestSwingIdx + 1; i < len(swingHighs); i++ {
		subsequentSwing := swingHighs[i]

		// Check if this swing high failed to take out the highest swing
		if subsequentSwing.Price < highestSwing.Price {
			// Found potential exhaustion pattern!
			// NEW VALIDATION: Price must take out the intermediate swing LOW between extreme and failed swing
			// Find swing lows between highestSwing.Index and subsequentSwing.Index
			var intermediateSwingLow *SwingPoint
			for _, sl := range swingLows {
				if sl.Index > highestSwing.Index && sl.Index < subsequentSwing.Index {
					if intermediateSwingLow == nil || sl.Price < intermediateSwingLow.Price {
						intermediateSwingLow = &SwingPoint{Index: sl.Index, Price: sl.Price}
					}
				}
			}

			if intermediateSwingLow == nil {
				debug(cfg, "CHOCH Confirmation (Bearish): no intermediate swing low found between extreme and failed swing", map[string]any{
					"highest_swing_idx": highestSwing.Index,
					"failed_swing_idx":  subsequentSwing.Index,
				})
				continue // Try next failed swing
			}

			// Check if price took out (broke below) the intermediate swing low AFTER the failed swing
			intermediateTaken := false
			breakCandleIdx := -1
			for j := subsequentSwing.Index + 1; j < len(candles); j++ {
				if candles[j].Close < intermediateSwingLow.Price {
					intermediateTaken = true
					breakCandleIdx = j
					debug(cfg, "✅ Intermediate swing LOW taken out", map[string]any{
						"intermediate_swing_price": intermediateSwingLow.Price,
						"intermediate_swing_idx":   intermediateSwingLow.Index,
						"break_candle_idx":         j,
						"break_price":              candles[j].Close,
					})
					break
				}
			}

			if !intermediateTaken {
				debug(cfg, "CHOCH Confirmation (Bearish): intermediate swing low NOT taken out yet", map[string]any{
					"intermediate_swing_price": intermediateSwingLow.Price,
					"intermediate_swing_idx":   intermediateSwingLow.Index,
				})
				continue // Try next failed swing
			}

			// All validations passed - exhaustion pattern confirmed!
			debug(cfg, "✅ CHOCH Confirmation (Bearish): Trend exhaustion detected with intermediate validation!", map[string]any{
				"highest_swing_price":      highestSwing.Price,
				"highest_swing_idx":        highestSwing.Index,
				"failed_swing_price":       subsequentSwing.Price,
				"failed_swing_idx":         subsequentSwing.Index,
				"intermediate_swing_price": intermediateSwingLow.Price,
				"intermediate_swing_idx":   intermediateSwingLow.Index,
				"price_diff":               highestSwing.Price - subsequentSwing.Price,
			})

			result.HasConfirmation = true
			result.ExhaustedSwing1 = highestSwing.Price
			result.ExhaustedSwing1Idx = highestSwing.Index
			result.ExhaustedSwing2 = subsequentSwing.Price
			result.ExhaustedSwing2Idx = subsequentSwing.Index
			result.ExtremeSwingPrice = highestSwing.Price
			result.ExtremeSwingIdx = highestSwing.Index
			result.SLPrice = highestSwing.Price // SL above the highest swing
			result.IntermediateSwingPrice = intermediateSwingLow.Price
			result.IntermediateSwingIdx = intermediateSwingLow.Index
			result.IntermediateSwingTaken = true

			// Calculate POI Zone: From failed swing to break candle, then 0.618-1 Fib retracement
			// For bearish exhaustion (bullish reversal): zone is the retracement area
			result.POIZoneStartIdx = subsequentSwing.Index
			result.POIZoneEndIdx = breakCandleIdx

			// Find the full range from failed swing to break candle
			fullRangeHigh := candles[subsequentSwing.Index].High
			fullRangeLow := candles[subsequentSwing.Index].Low
			for k := subsequentSwing.Index; k <= breakCandleIdx && k < len(candles); k++ {
				if candles[k].High > fullRangeHigh {
					fullRangeHigh = candles[k].High
				}
				if candles[k].Low < fullRangeLow {
					fullRangeLow = candles[k].Low
				}
			}

			// Calculate 0.618-1 Fibonacci retracement zone
			// For bullish reversal: price moved down from failed swing, retracement is upward
			fullRange := fullRangeHigh - fullRangeLow
			poiLow := fullRangeLow + 0.618*fullRange
			poiHigh := fullRangeHigh

			result.POIZoneHigh = poiHigh
			result.POIZoneLow = poiLow

			debug(cfg, "📍 POI Zone calculated (Algorithm 2 - Bearish Exhaustion - 0.618-1 Fib)", map[string]any{
				"full_range_high": fullRangeHigh,
				"full_range_low":  fullRangeLow,
				"poi_zone_high":   poiHigh,
				"poi_zone_low":    poiLow,
				"start_idx":       subsequentSwing.Index,
				"end_idx":         breakCandleIdx,
			})

			return result
		}
	}

	debug(cfg, "CHOCH Confirmation (Bearish): no failed swing high found", map[string]any{
		"highest_swing":     highestSwing.Price,
		"swings_after_high": len(swingHighs) - highestSwingIdx - 1,
	})

	return result
}

// detectBullishExhaustion detects when swing lows fail to make lower lows
// This indicates the bullish trend is exhausting -> potential bearish reversal
// NEW: Also validates that price took out the intermediate swing HIGH between extreme and failed swing
func detectBullishExhaustion(candles CandleSlice, startIdx, swingLookback, minSwings int, poiLow, poiHigh float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBearish, // Exhaustion leads to bearish
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Find all swing highs and lows in the analysis window
	swingHighs, swingLows := FindSwingPointsInRange(candles, startIdx, len(candles), swingLookback)

	if len(swingLows) < minSwings {
		debug(cfg, "CHOCH Confirmation (Bullish): not enough swing lows", map[string]any{
			"found":    len(swingLows),
			"required": minSwings,
		})
		return result
	}

	// Find the lowest swing low (extreme swing that should penetrate zone)
	var lowestSwing SwingPoint
	lowestSwingIdx := -1
	for i, sl := range swingLows {
		if lowestSwingIdx == -1 || sl.Price < lowestSwing.Price {
			lowestSwing = sl
			lowestSwingIdx = i
		}
	}

	// Check if lowest swing penetrates the support zone
	if poiHigh > poiLow {
		if lowestSwing.Price > poiHigh {
			debug(cfg, "CHOCH Confirmation (Bullish): lowest swing doesn't reach zone", map[string]any{
				"lowest_swing": lowestSwing.Price,
				"zone_low":     poiLow,
				"zone_high":    poiHigh,
			})
			return result
		}
	}

	// Look for a subsequent swing low that FAILS to take out the lowest swing
	// This swing low must come AFTER the lowest swing
	for i := lowestSwingIdx + 1; i < len(swingLows); i++ {
		subsequentSwing := swingLows[i]

		// Check if this swing low failed to take out the lowest swing
		if subsequentSwing.Price > lowestSwing.Price {
			// Found potential exhaustion pattern!
			// NEW VALIDATION: Price must take out the intermediate swing HIGH between extreme and failed swing
			// Find swing highs between lowestSwing.Index and subsequentSwing.Index
			var intermediateSwingHigh *SwingPoint
			for _, sh := range swingHighs {
				if sh.Index > lowestSwing.Index && sh.Index < subsequentSwing.Index {
					if intermediateSwingHigh == nil || sh.Price > intermediateSwingHigh.Price {
						intermediateSwingHigh = &SwingPoint{Index: sh.Index, Price: sh.Price}
					}
				}
			}

			if intermediateSwingHigh == nil {
				debug(cfg, "CHOCH Confirmation (Bullish): no intermediate swing high found between extreme and failed swing", map[string]any{
					"lowest_swing_idx": lowestSwing.Index,
					"failed_swing_idx": subsequentSwing.Index,
				})
				continue // Try next failed swing
			}

			// Check if price took out (broke above) the intermediate swing high AFTER the failed swing
			intermediateTaken := false
			breakCandleIdx := -1
			for j := subsequentSwing.Index + 1; j < len(candles); j++ {
				if candles[j].Close > intermediateSwingHigh.Price {
					intermediateTaken = true
					breakCandleIdx = j
					debug(cfg, "✅ Intermediate swing HIGH taken out", map[string]any{
						"intermediate_swing_price": intermediateSwingHigh.Price,
						"intermediate_swing_idx":   intermediateSwingHigh.Index,
						"break_candle_idx":         j,
						"break_price":              candles[j].Close,
					})
					break
				}
			}

			if !intermediateTaken {
				debug(cfg, "CHOCH Confirmation (Bullish): intermediate swing high NOT taken out yet", map[string]any{
					"intermediate_swing_price": intermediateSwingHigh.Price,
					"intermediate_swing_idx":   intermediateSwingHigh.Index,
				})
				continue // Try next failed swing
			}

			// All validations passed - exhaustion pattern confirmed!
			debug(cfg, "✅ CHOCH Confirmation (Bullish): Trend exhaustion detected with intermediate validation!", map[string]any{
				"lowest_swing_price":       lowestSwing.Price,
				"lowest_swing_idx":         lowestSwing.Index,
				"failed_swing_price":       subsequentSwing.Price,
				"failed_swing_idx":         subsequentSwing.Index,
				"intermediate_swing_price": intermediateSwingHigh.Price,
				"intermediate_swing_idx":   intermediateSwingHigh.Index,
				"price_diff":               subsequentSwing.Price - lowestSwing.Price,
			})

			result.HasConfirmation = true
			result.ExhaustedSwing1 = lowestSwing.Price
			result.ExhaustedSwing1Idx = lowestSwing.Index
			result.ExhaustedSwing2 = subsequentSwing.Price
			result.ExhaustedSwing2Idx = subsequentSwing.Index
			result.ExtremeSwingPrice = lowestSwing.Price
			result.ExtremeSwingIdx = lowestSwing.Index
			result.SLPrice = lowestSwing.Price // SL below the lowest swing
			result.IntermediateSwingPrice = intermediateSwingHigh.Price
			result.IntermediateSwingIdx = intermediateSwingHigh.Index
			result.IntermediateSwingTaken = true

			// Calculate POI Zone: From failed swing to break candle, then 0.618-1 Fib retracement
			// For bullish exhaustion (bearish reversal): zone is the retracement area
			result.POIZoneStartIdx = subsequentSwing.Index
			result.POIZoneEndIdx = breakCandleIdx

			// Find the full range from failed swing to break candle
			fullRangeHigh := candles[subsequentSwing.Index].High
			fullRangeLow := candles[subsequentSwing.Index].Low
			for k := subsequentSwing.Index; k <= breakCandleIdx && k < len(candles); k++ {
				if candles[k].High > fullRangeHigh {
					fullRangeHigh = candles[k].High
				}
				if candles[k].Low < fullRangeLow {
					fullRangeLow = candles[k].Low
				}
			}

			// Calculate 0.618-1 Fibonacci retracement zone
			// For bearish reversal: price moved up from failed swing, retracement is downward
			fullRange := fullRangeHigh - fullRangeLow
			poiHigh := fullRangeHigh
			poiLow := fullRangeHigh - 0.618*fullRange

			result.POIZoneHigh = poiHigh
			result.POIZoneLow = poiLow

			debug(cfg, "📍 POI Zone calculated (Algorithm 2 - Bullish Exhaustion - 0.618-1 Fib)", map[string]any{
				"full_range_high": fullRangeHigh,
				"full_range_low":  fullRangeLow,
				"poi_zone_high":   poiHigh,
				"poi_zone_low":    poiLow,
				"start_idx":       subsequentSwing.Index,
				"end_idx":         breakCandleIdx,
			})

			return result
		}
	}

	debug(cfg, "CHOCH Confirmation (Bullish): no failed swing low found", map[string]any{
		"lowest_swing":     lowestSwing.Price,
		"swings_after_low": len(swingLows) - lowestSwingIdx - 1,
	})

	return result
}

// DetectAllOrderBlockPatterns detects ALL valid Order Block patterns in the zone.
// candles: timeframe candles for OB detection (e.g., 15m)
// swingCandles: timeframe candles for SL swing detection (e.g., 5m), if nil uses candles
// Order Blocks are detected within the max lookback range. Invalidation logic filters stale OBs.
func DetectAllOrderBlockPatterns(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, swingCandles CandleSlice) []*models.PatternResult {
	debug(cfg, "Order Block pattern detection started", map[string]any{
		"direction":     direction,
		"candles":       len(candles),
		"swing_candles": len(swingCandles),
		"enabled":       cfg.OrderBlockEnabled,
	})

	if !cfg.OrderBlockEnabled || len(candles) < 10 {
		debug(cfg, "Order Block skipped: disabled or insufficient candles", map[string]any{
			"enabled": cfg.OrderBlockEnabled,
			"candles": len(candles),
		})
		return nil
	}

	// Use swingCandles for SL detection if provided, otherwise use candles
	slCandles := candles
	if len(swingCandles) > 0 {
		slCandles = swingCandles
	}

	// Convert trade direction to internal direction for order block detection
	internalDirection := direction
	switch direction {
	case models.TradeSideLong:
		internalDirection = models.DirectionBullish
	case models.TradeSideShort:
		internalDirection = models.DirectionBearish
	}

	// Use the max lookback from the end for Order Block detection
	// Invalidation logic will filter out stale OBs
	startIdx := len(candles) - cfg.OrderBlockMaxLookback
	if startIdx < 0 {
		startIdx = 0
	}

	// Slice candles from the starting point to detect Order Blocks
	obCandles := candles[startIdx:]

	// Detect Order Blocks in the sliced candles
	orderBlocks := DetectOrderBlocks(obCandles, internalDirection, cfg)
	if len(orderBlocks) == 0 {
		debug(cfg, "Order Block: no valid order blocks found", map[string]any{
			"direction": direction,
		})
		return nil
	}

	// Adjust Order Block indices back to original candle array indices
	for i := range orderBlocks {
		orderBlocks[i].StartIdx += startIdx
		orderBlocks[i].EndIdx += startIdx
		orderBlocks[i].ImpulsiveStartIdx += startIdx
		orderBlocks[i].ImpulsiveEndIdx += startIdx
	}

	// Collect ALL valid order blocks that align with the liquidation zone
	var results []*models.PatternResult
	for _, ob := range orderBlocks {
		if ob.Direction != internalDirection || !ob.IsValid {
			continue
		}

		// Invalidation check using shared function
		// Start checking from after the impulsive move ends, exclude developing candle
		invalidationStartIdx := ob.ImpulsiveEndIdx + 1
		if invalidationStartIdx <= ob.EndIdx {
			invalidationStartIdx = ob.EndIdx + 1
		}
		lastClosedIdx := len(candles) - 2

		if invalidIdx := IsZoneInvalidatedByMidpoint(ob.Low, ob.High, internalDirection, candles, invalidationStartIdx, lastClosedIdx); invalidIdx >= 0 {
			debug(cfg, "Order Block INVALIDATED: candle closed beyond 50% of OB zone", map[string]any{
				"direction":          direction,
				"ob_high":            ob.High,
				"ob_low":             ob.Low,
				"invalidate_idx":     invalidIdx,
				"close_price":        candles[invalidIdx].Close,
				"impulsive_end_idx":  ob.ImpulsiveEndIdx,
				"invalidation_start": invalidationStartIdx,
			})
			continue
		}

		// Accept order block
		entryPrice := ob.Low + (ob.High-ob.Low)*cfg.OrderBlockEntryLevelPct

		var slPrice float64
		buffer := cfg.SLBufferPercent

		// Determine which candles to use for SL swing detection
		// Try swing candles first, fall back to OB candles if swing candles don't have enough history
		slDetectionCandles := slCandles
		slBeforeIdx := -1

		// Get the timestamp of the OB start candle
		obStartTime := candles[ob.StartIdx].Timestamp

		// Try to find corresponding index in swing candles
		for i := len(slCandles) - 1; i >= 0; i-- {
			if slCandles[i].Timestamp.Before(obStartTime) {
				slBeforeIdx = i
				break
			}
		}

		// If swing candles don't have enough history, use OB candles instead
		if slBeforeIdx < cfg.CHOCHSwingLookback {
			slDetectionCandles = candles
			slBeforeIdx = ob.StartIdx - 1
			if slBeforeIdx < cfg.CHOCHSwingLookback {
				debug(cfg, "Order Block REJECTED: not enough candles before OB for swing detection", map[string]any{
					"direction": direction,
					"ob_idx":    ob.StartIdx,
					"ob_time":   obStartTime,
				})
				continue
			}
		}

		if internalDirection == models.DirectionBullish {
			swing, found := FindLatestValidSwingLowForSL(slDetectionCandles, slBeforeIdx, cfg.CHOCHSwingLookback, entryPrice)
			if !found {
				debug(cfg, "Order Block REJECTED: no valid swing low found before OB", map[string]any{
					"direction":   direction,
					"ob_idx":      ob.StartIdx,
					"entry_price": entryPrice,
				})
				continue
			}
			slPrice = swing.Price * (1 - buffer)
		} else {
			swing, found := FindLatestValidSwingHighForSL(slDetectionCandles, slBeforeIdx, cfg.CHOCHSwingLookback, entryPrice)
			if !found {
				debug(cfg, "Order Block REJECTED: no valid swing high found before OB", map[string]any{
					"direction":   direction,
					"ob_idx":      ob.StartIdx,
					"entry_price": entryPrice,
				})
				continue
			}
			slPrice = swing.Price * (1 + buffer)
		}

		debug(cfg, "Order Block pattern detected", map[string]any{
			"direction":   direction,
			"ob_high":     ob.High,
			"ob_low":      ob.Low,
			"entry_price": entryPrice,
			"sl_price":    slPrice,
		})

		results = append(results, &models.PatternResult{
			PatternType:       models.PatternOrderBlock,
			Direction:         models.TradeDirection(direction),
			PatternSLPrice:    slPrice,
			PatternCandle:     nil,
			SwingCandle:       nil,
			EntryPrice:        entryPrice,
			StructureHigh:     ob.High,
			StructureLow:      ob.Low,
			PatternCandleIdx:  ob.StartIdx,
			ImpulsiveStartIdx: ob.ImpulsiveStartIdx,
			ImpulsiveEndIdx:   ob.ImpulsiveEndIdx,
		})
	}

	if len(results) == 0 {
		debug(cfg, "Order Block: no aligned patterns found", map[string]any{
			"direction":    direction,
			"order_blocks": len(orderBlocks),
		})
	}

	return results
}

// DetectFVGPattern detects Fair Value Gap entry patterns for SMC
// DetectAllFVGPatterns detects ALL valid FVG patterns in the zone.
// DetectAllFVGPatterns detects ALL valid FVG patterns in the zone.
// candles: timeframe candles for FVG detection (e.g., 15m)
// swingCandles: timeframe candles for SL swing detection (e.g., 1m), if nil uses candles
func DetectAllFVGPatterns(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, symbol string, swingCandles CandleSlice) []*models.PatternResult {
	if !cfg.FVGEnabled || len(candles) < 10 {
		return nil
	}

	// Use swingCandles for SL detection if provided, otherwise use candles
	slCandles := candles
	if len(swingCandles) > 0 {
		slCandles = swingCandles
	}

	// Convert trade direction to internal direction
	internalDirection := normalizeDirection(direction)

	// Build FVG config from pattern config - NO defaults, must be set in config
	swingLookback := cfg.FVGSwingLookback
	if swingLookback == 0 {
		swingLookback = 10
	}
	fvgConfig := models.FVGConfig{
		MinGapATRPct:  cfg.FVGMinGapATRPct,
		ATRPeriod:     20,
		SwingLookback: swingLookback,
	}
	fvgZones := FindFairValueGaps(candles, internalDirection, fvgConfig)
	if len(fvgZones) == 0 {
		return nil
	}

	// Create and run the detection pipeline to get ALL valid FVGs
	pipeline := NewFVGDetectionPipeline(cfg, candles, slCandles, direction, poiLow, poiHigh)
	results := pipeline.RunAll(fvgZones, direction, poiLow, poiHigh, cfg)

	if len(results) == 0 {
		return nil
	}

	var patterns []*models.PatternResult
	for _, result := range results {
		patterns = append(patterns, &models.PatternResult{
			PatternType:      models.PatternFVG,
			Direction:        models.TradeDirection(direction),
			PatternSLPrice:   result.StopLoss,
			PatternCandle:    result.FVG.POICandle,
			SwingCandle:      nil,
			EntryPrice:       result.EntryPrice,
			StructureHigh:    result.FVG.GapTop,
			StructureLow:     result.FVG.GapBottom,
			PatternCandleIdx: result.FVG.FVGCandleIdx,
		})
	}
	return patterns
}

// normalizeDirection converts trade direction to internal direction.
func normalizeDirection(direction string) string {
	switch direction {
	case models.TradeSideLong:
		return models.DirectionBullish
	case models.TradeSideShort:
		return models.DirectionBearish
	default:
		return direction
	}
}

// DetectOrderBlocks identifies Order Blocks in the candle data (exported for liquidation service).
// Uses the shared OrderBlockDetector for consistent detection across all services.
func DetectOrderBlocks(candles CandleSlice, direction string, cfg models.PatternConfig) []models.OrderBlock {
	detector := NewOrderBlockDetector(models.OrderBlockConfig{
		MinImpulsive:      cfg.OrderBlockMinImpulsive,
		MaxLookback:       cfg.OrderBlockMaxLookback,
		DisplacementMult:  cfg.OrderBlockDisplacementMult,
		MaxOppositeInMove: cfg.OrderBlockMaxOppositeInMove,
		ATRPeriod:         cfg.OrderBlockATRPeriod,
		ATRMultiplier:     cfg.OrderBlockATRMultiplier,
		SwingLookback:     cfg.OrderBlockSwingLookback,
	}, cfg.Logger)

	results := detector.DetectOrderBlocks(candles, direction)

	// Convert OrderBlockResult to OrderBlock
	var orderBlocks []models.OrderBlock
	for _, r := range results {
		orderBlocks = append(orderBlocks, models.OrderBlock{
			StartIdx:          r.CandleIdx,
			EndIdx:            r.CandleIdx,
			High:              r.High,
			Low:               r.Low,
			Direction:         r.Direction,
			Strength:          r.Strength,
			IsValid:           true,
			Age:               r.Age,
			ImpulsiveStartIdx: r.ImpulsiveStartIdx,
			ImpulsiveEndIdx:   r.ImpulsiveEndIdx,
		})
	}

	return orderBlocks
}

// DetectHTFCHOCH detects Change of Character on Higher Timeframe using SMC external level approach.
// This is used by the Direction Service to detect when market structure changes.
//
// SMC External Level Algorithm:
// - Find the extreme swing point (highest SH for bullish, lowest SL for bearish)
// - Find the previous same-type swing point before the extreme
// - Find the external level (highest HIGH between two SLs, or lowest LOW between two SHs)
// - CHOCH is confirmed when a candle CLOSES beyond the external level
//
// For a BEARISH market transitioning to BULLISH:
//   - Find the lowest swing LOW (extreme)
//   - Find previous swing LOW before it
//   - Find external HIGH between the two swing lows
//   - Break = candle CLOSES above external high
//
// For a BULLISH market transitioning to BEARISH:
//   - Find the highest swing HIGH (extreme)
//   - Find previous swing HIGH before it
//   - Find external LOW between the two swing highs
//   - Break = candle CLOSES below external low
func DetectHTFCHOCH(candles CandleSlice, currentDirection string, cfg models.HTFCHOCHConfig) *models.HTFCHOCHResult {
	if len(candles) < cfg.MinSwings*2+cfg.SwingLookback {
		return nil
	}

	// Find raw swing points (unfiltered)
	swingHighs, swingLows := FindSwingPointsSimple(candles, cfg.SwingLookback)

	if len(swingHighs) < cfg.MinSwings || len(swingLows) < cfg.MinSwings {
		return nil
	}

	var result *models.HTFCHOCHResult

	switch currentDirection {
	case models.DirectionBearish:
		// In bearish market, look for bullish CHOCH (break above swing high)
		result = detectBearishToBullishCHOCH(candles, swingHighs, swingLows)

	case models.DirectionBullish:
		// In bullish market, look for bearish CHOCH (break below swing low)
		result = detectBullishToBearishCHOCH(candles, swingHighs, swingLows)
	}

	// Apply max age filter if configured
	if result != nil && cfg.MaxAgeCandles > 0 {
		candlesAgo := len(candles) - 1 - result.BreakCandleIdx
		if candlesAgo > cfg.MaxAgeCandles {
			// CHOCH is too old - invalidated
			return nil
		}
	}

	return result
}

// detectBearishToBullishCHOCH detects CHOCH from bearish to bullish using SMC external level
// SMC Algorithm:
// 1. Find the LOWEST swing LOW (extreme point of bearish move)
// 2. Find the PREVIOUS swing LOW (same type) before the extreme
// 3. Find the EXTERNAL HIGH - highest candle HIGH between the two swing lows
// 4. Check if ANY candle AFTER the extreme low CLOSES above the external high
// 5. If yes → CHOCH detected, direction changes to BULLISH
func detectBearishToBullishCHOCH(candles CandleSlice, _, swingLows []SwingPoint) *models.HTFCHOCHResult {
	if len(swingLows) < 2 {
		return nil
	}

	// Step 1: Find the lowest swing low (extreme point in bearish move)
	lowestLow := swingLows[0]
	for _, sl := range swingLows {
		if sl.Price < lowestLow.Price {
			lowestLow = sl
		}
	}

	// Step 2: Find PREVIOUS swing LOW (same type) before the extreme
	var previousSwingLow *SwingPoint
	for i := len(swingLows) - 1; i >= 0; i-- {
		if swingLows[i].Index < lowestLow.Index {
			previousSwingLow = &swingLows[i]
			break
		}
	}

	if previousSwingLow == nil {
		return nil // Need a previous swing low before the extreme
	}

	// Step 3: Find EXTERNAL HIGH - highest candle HIGH between the two swing lows
	// This is the real swing high that caused the move down to the extreme
	externalHigh := candles[previousSwingLow.Index].High
	externalHighIdx := previousSwingLow.Index
	for i := previousSwingLow.Index; i <= lowestLow.Index && i < len(candles); i++ {
		if candles[i].High > externalHigh {
			externalHigh = candles[i].High
			externalHighIdx = i
		}
	}

	// Step 4: Check if ANY candle AFTER the extreme low CLOSES above the external high
	for i := lowestLow.Index + 1; i < len(candles); i++ {
		if candles[i].Close > externalHigh {
			// CHOCH detected! Bearish -> Bullish (external high broken with close)
			return &models.HTFCHOCHResult{
				HasCHOCH:          true,
				PreviousDirection: models.DirectionBearish,
				NewDirection:      models.DirectionBullish,
				ExtremeSwingPoint: models.SwingPoint{
					Index: lowestLow.Index,
					Price: lowestLow.Price,
					Type:  "low",
				},
				PreviousSwingPoint: models.SwingPoint{
					Index: previousSwingLow.Index,
					Price: previousSwingLow.Price,
					Type:  "low",
				},
				BrokenSwingPoint: models.SwingPoint{
					Index: externalHighIdx,
					Price: externalHigh,
					Type:  "high",
				},
				BreakCandleIdx:    i,
				BreakPrice:        candles[i].Close,
				LiquidationOrigin: lowestLow.Price,
			}
		}
	}

	return nil
}

// detectBullishToBearishCHOCH detects CHOCH from bullish to bearish using SMC external level
// SMC Algorithm:
// 1. Find the HIGHEST swing HIGH (extreme point of bullish move)
// 2. Find the PREVIOUS swing HIGH (same type) before the extreme
// 3. Find the EXTERNAL LOW - lowest candle LOW between the two swing highs
// 4. Check if ANY candle AFTER the extreme high CLOSES below the external low
// 5. If yes → CHOCH detected, direction changes to BEARISH
func detectBullishToBearishCHOCH(candles CandleSlice, swingHighs, _ []SwingPoint) *models.HTFCHOCHResult {
	if len(swingHighs) < 2 {
		return nil
	}

	// Step 1: Find the highest swing high (extreme point in bullish move)
	highestHigh := swingHighs[0]
	for _, sh := range swingHighs {
		if sh.Price > highestHigh.Price {
			highestHigh = sh
		}
	}

	// Step 2: Find PREVIOUS swing HIGH (same type) before the extreme
	var previousSwingHigh *SwingPoint
	for i := len(swingHighs) - 1; i >= 0; i-- {
		if swingHighs[i].Index < highestHigh.Index {
			previousSwingHigh = &swingHighs[i]
			break
		}
	}

	if previousSwingHigh == nil {
		return nil // Need a previous swing high before the extreme
	}

	// Step 3: Find EXTERNAL LOW - lowest candle LOW between the two swing highs
	// This is the real swing low that caused the move up to the extreme
	externalLow := candles[previousSwingHigh.Index].Low
	externalLowIdx := previousSwingHigh.Index
	for i := previousSwingHigh.Index; i <= highestHigh.Index && i < len(candles); i++ {
		if candles[i].Low < externalLow {
			externalLow = candles[i].Low
			externalLowIdx = i
		}
	}

	// Step 4: Check if ANY candle AFTER the extreme high CLOSES below the external low
	for i := highestHigh.Index + 1; i < len(candles); i++ {
		if candles[i].Close < externalLow {
			// CHOCH detected! Bullish -> Bearish (external low broken with close)
			return &models.HTFCHOCHResult{
				HasCHOCH:          true,
				PreviousDirection: models.DirectionBullish,
				NewDirection:      models.DirectionBearish,
				ExtremeSwingPoint: models.SwingPoint{
					Index: highestHigh.Index,
					Price: highestHigh.Price,
					Type:  "high",
				},
				PreviousSwingPoint: models.SwingPoint{
					Index: previousSwingHigh.Index,
					Price: previousSwingHigh.Price,
					Type:  "high",
				},
				BrokenSwingPoint: models.SwingPoint{
					Index: externalLowIdx,
					Price: externalLow,
					Type:  "low",
				},
				BreakCandleIdx:    i,
				BreakPrice:        candles[i].Close,
				LiquidationOrigin: highestHigh.Price,
			}
		}
	}

	return nil
}
