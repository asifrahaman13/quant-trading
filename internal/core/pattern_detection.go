package core

import (
	"fmt"
	"math"
	"sort"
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
	if !cfg.CHOCHEnabled {
		return nil
	}

	// Use provided CHOCH candles for structure analysis
	if len(chochCandles) < cfg.CHOCHAnalysisCandles {
		debug(cfg, "CHOCH rejected: insufficient candles", map[string]any{
			"fetched":  len(chochCandles),
			"required": cfg.CHOCHAnalysisCandles,
		})
		return nil
	}

	// Use closed candles for structure analysis
	closedCandles := chochCandles[:len(chochCandles)-1]
	if len(closedCandles) < cfg.CHOCHAnalysisCandles {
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
		},
	}
}

// DetectCHOCHRaw exposes the raw CHOCH detection algorithm for timing validation
func DetectCHOCHRaw(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	return detectCHOCH(candles, htfDirection, cfg, symbol)
}

// detectCHOCH implements the CORRECT CHOCH detection algorithm as specified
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

	if len(candles) < cfg.CHOCHAnalysisCandles {
		debug(cfg, "Insufficient candles for CHOCH analysis", map[string]any{
			"symbol":    symbol,
			"available": len(candles),
			"required":  cfg.CHOCHAnalysisCandles,
		})
		return result
	}

	// Step 1: Lookback at the last N candles (use choch_analysis_candles from config)
	lookbackCandles := cfg.CHOCHAnalysisCandles
	startIdx := len(candles) - lookbackCandles
	if startIdx < 0 {
		startIdx = 0
	}

	debug(cfg, "🚀 CORRECT CHOCH Algorithm Started", map[string]any{
		"symbol":           symbol,
		"htf_direction":    htfDirection,
		"lookback_candles": lookbackCandles,
		"analysis_range":   fmt.Sprintf("candles %d to %d", startIdx, len(candles)-1),
	})

	var extremeSwingPoint SwingPoint
	var targetSwingPoint SwingPoint
	var found bool

	switch htfDirection {
	case models.DirectionBullish:
		// BULLISH HTF: Find LOWEST swing point among those N candles
		extremeSwingPoint, found = FindLowestSwingLow(candles, startIdx, len(candles), cfg.CHOCHSwingLookback)
		if !found {
			debug(cfg, "❌ No LOWEST swing point found in analysis window", map[string]any{
				"symbol":           symbol,
				"analysis_candles": lookbackCandles,
			})
			return result
		}

		debug(cfg, "✅ Bullish HTF: Found LOWEST swing point", map[string]any{
			"symbol":             symbol,
			"lowest_swing_index": extremeSwingPoint.Index,
			"lowest_swing_price": extremeSwingPoint.Price,
			"lowest_swing_time":  candles[extremeSwingPoint.Index].Timestamp.Format("15:04:05"),
		})

		// Find the first HIGH swing point PRIOR to this lowest swing
		targetSwingPoint, found = FindFirstSwingHighBefore(candles, extremeSwingPoint.Index, cfg.CHOCHSwingLookback)
		if !found {
			debug(cfg, "❌ No HIGH swing found prior to lowest swing point", map[string]any{
				"symbol":             symbol,
				"lowest_swing_index": extremeSwingPoint.Index,
			})
			return result
		}

		debug(cfg, "✅ Found HIGH swing PRIOR to lowest swing point", map[string]any{
			"symbol":             symbol,
			"target_swing_index": targetSwingPoint.Index,
			"target_swing_price": targetSwingPoint.Price,
			"target_swing_time":  candles[targetSwingPoint.Index].Timestamp.Format("15:04:05"),
		})

	case models.DirectionBearish:
		// BEARISH HTF: Find HIGHEST swing point among those N candles
		extremeSwingPoint, found = FindHighestSwingHigh(candles, startIdx, len(candles), cfg.CHOCHSwingLookback)
		if !found {
			debug(cfg, "❌ No HIGHEST swing point found in analysis window", map[string]any{
				"symbol":           symbol,
				"analysis_candles": lookbackCandles,
			})
			return result
		}

		debug(cfg, "✅ Bearish HTF: Found HIGHEST swing point", map[string]any{
			"symbol":              symbol,
			"highest_swing_index": extremeSwingPoint.Index,
			"highest_swing_price": extremeSwingPoint.Price,
			"highest_swing_time":  candles[extremeSwingPoint.Index].Timestamp.Format("15:04:05"),
		})

		// Find the first LOW swing point PRIOR to this highest swing
		targetSwingPoint, found = FindFirstSwingLowBefore(candles, extremeSwingPoint.Index, cfg.CHOCHSwingLookback)
		if !found {
			debug(cfg, "❌ No LOW swing found prior to highest swing point", map[string]any{
				"symbol":              symbol,
				"highest_swing_index": extremeSwingPoint.Index,
			})
			return result
		}

		debug(cfg, "✅ Found LOW swing PRIOR to highest swing point", map[string]any{
			"symbol":             symbol,
			"target_swing_index": targetSwingPoint.Index,
			"target_swing_price": targetSwingPoint.Price,
			"target_swing_time":  candles[targetSwingPoint.Index].Timestamp.Format("15:04:05"),
		})

	default:
		debug(cfg, "❌ Invalid HTF direction for CHOCH", map[string]any{
			"symbol":        symbol,
			"htf_direction": htfDirection,
		})
		return result
	}

	// Step 2: Find the FIRST candle after the extreme swing point that breaks the target swing point
	// This is the ONLY break that matters - subsequent breaks should be ignored
	var firstBreakIdx = -1
	currentCandleIdx := len(candles) - 1

	// Look for the FIRST break AFTER the extreme swing point
	for i := extremeSwingPoint.Index + 1; i < len(candles); i++ {
		candle := candles[i]
		var breakCondition bool

		if htfDirection == models.DirectionBullish {
			// Check if candle breaks ABOVE the HIGH swing point (target)
			breakCondition = candle.Close > targetSwingPoint.Price
		} else {
			// Check if candle breaks BELOW the LOW swing point (target)
			breakCondition = candle.Close < targetSwingPoint.Price
		}

		if breakCondition {
			// Found the FIRST break - this is the only one that matters
			firstBreakIdx = i
			debug(cfg, "📍 FIRST BREAK found after extreme swing", map[string]any{
				"symbol":             symbol,
				"htf_direction":      htfDirection,
				"extreme_swing_idx":  extremeSwingPoint.Index,
				"first_break_idx":    i,
				"first_break_time":   candle.Timestamp.Format("15:04:05"),
				"first_break_price":  candle.Close,
				"target_swing_price": targetSwingPoint.Price,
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
			breakAmount = candle.Close - targetSwingPoint.Price
		} else {
			breakAmount = targetSwingPoint.Price - candle.Close
		}

		if candlesAgo <= cfg.CHOCHMaxAgeCandles {
			// The FIRST break is recent enough - CHOCH valid
			debug(cfg, "🎯 FIRST BREAK is recent - CHOCH VALID", map[string]any{
				"symbol":             symbol,
				"htf_direction":      htfDirection,
				"first_break_idx":    firstBreakIdx,
				"first_break_time":   candle.Timestamp.Format("15:04:05"),
				"first_break_price":  candle.Close,
				"target_swing_price": targetSwingPoint.Price,
				"break_amount":       breakAmount,
				"candles_ago":        candlesAgo,
				"max_age":            cfg.CHOCHMaxAgeCandles,
			})

			// Determine CHOCH type based on break direction
			var chochType string
			if htfDirection == models.DirectionBullish {
				chochType = models.DirectionBullish // Breaking above previous high in bullish HTF
			} else {
				chochType = models.DirectionBearish // Breaking below previous low in bearish HTF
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

			debug(cfg, "🔥 CHOCH CONFIRMED", map[string]any{
				"symbol":             symbol,
				"htf_direction":      htfDirection,
				"choch_type":         chochType,
				"extreme_swing":      fmt.Sprintf("%.6f@%d", extremeSwingPoint.Price, extremeSwingPoint.Index),
				"latest_swing":       fmt.Sprintf("%.6f@%d", result.LatestSwingPrice, result.LatestSwingIndex),
				"target_swing":       fmt.Sprintf("%.6f@%d", targetSwingPoint.Price, targetSwingPoint.Index),
				"first_break_candle": firstBreakIdx,
				"first_break_price":  candle.Close,
				"algorithm":          "CORRECTED_CHOCH_FIRST_BREAK_ONLY",
			})
		} else {
			// The FIRST break is too old - swing point is invalid
			debug(cfg, "⏰ FIRST BREAK is too old - swing point invalid", map[string]any{
				"symbol":             symbol,
				"htf_direction":      htfDirection,
				"first_break_idx":    firstBreakIdx,
				"first_break_time":   candle.Timestamp.Format("15:04:05"),
				"first_break_price":  candle.Close,
				"target_swing_price": targetSwingPoint.Price,
				"candles_ago":        candlesAgo,
				"max_age":            cfg.CHOCHMaxAgeCandles,
			})
		}
	} else {
		debug(cfg, "❌ No breaks found after extreme swing point", map[string]any{
			"symbol":        symbol,
			"htf_direction": htfDirection,
			"extreme_swing": fmt.Sprintf("%.6f@%d", extremeSwingPoint.Price, extremeSwingPoint.Index),
			"target_swing":  fmt.Sprintf("%.6f@%d", targetSwingPoint.Price, targetSwingPoint.Index),
			"checked_range": fmt.Sprintf("candles %d to %d", extremeSwingPoint.Index+1, len(candles)-1),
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
func detectBearishExhaustion(candles CandleSlice, startIdx, swingLookback, minSwings int, poiLow, poiHigh float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBullish, // Exhaustion leads to bullish
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Find all swing highs in the analysis window
	swingHighs, _ := FindSwingPointsInRange(candles, startIdx, len(candles), swingLookback)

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
			// Found exhaustion pattern!
			debug(cfg, "✅ CHOCH Confirmation (Bearish): Trend exhaustion detected!", map[string]any{
				"highest_swing_price": highestSwing.Price,
				"highest_swing_idx":   highestSwing.Index,
				"failed_swing_price":  subsequentSwing.Price,
				"failed_swing_idx":    subsequentSwing.Index,
				"price_diff":          highestSwing.Price - subsequentSwing.Price,
			})

			result.HasConfirmation = true
			result.ExhaustedSwing1 = highestSwing.Price
			result.ExhaustedSwing1Idx = highestSwing.Index
			result.ExhaustedSwing2 = subsequentSwing.Price
			result.ExhaustedSwing2Idx = subsequentSwing.Index
			result.ExtremeSwingPrice = highestSwing.Price
			result.ExtremeSwingIdx = highestSwing.Index
			result.SLPrice = highestSwing.Price // SL above the highest swing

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
func detectBullishExhaustion(candles CandleSlice, startIdx, swingLookback, minSwings int, poiLow, poiHigh float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBearish, // Exhaustion leads to bearish
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Find all swing lows in the analysis window
	_, swingLows := FindSwingPointsInRange(candles, startIdx, len(candles), swingLookback)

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
			// Found exhaustion pattern!
			debug(cfg, "✅ CHOCH Confirmation (Bullish): Trend exhaustion detected!", map[string]any{
				"lowest_swing_price": lowestSwing.Price,
				"lowest_swing_idx":   lowestSwing.Index,
				"failed_swing_price": subsequentSwing.Price,
				"failed_swing_idx":   subsequentSwing.Index,
				"price_diff":         subsequentSwing.Price - lowestSwing.Price,
			})

			result.HasConfirmation = true
			result.ExhaustedSwing1 = lowestSwing.Price
			result.ExhaustedSwing1Idx = lowestSwing.Index
			result.ExhaustedSwing2 = subsequentSwing.Price
			result.ExhaustedSwing2Idx = subsequentSwing.Index
			result.ExtremeSwingPrice = lowestSwing.Price
			result.ExtremeSwingIdx = lowestSwing.Index
			result.SLPrice = lowestSwing.Price // SL below the lowest swing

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
// Order Blocks are detected from the extreme swing point (from CHOCH) to the latest candle.
func DetectAllOrderBlockPatterns(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, chochResult *models.CHOCHResult, swingCandles CandleSlice) []*models.PatternResult {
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

	// Determine the starting index for Order Block detection
	// If we have a CHOCH result with an extreme swing, start from there
	// Otherwise, use the max lookback from the end
	startIdx := len(candles) - cfg.OrderBlockMaxLookback
	if startIdx < 0 {
		startIdx = 0
	}

	// If CHOCH result has an extreme swing index, use that as the starting point
	// Start 5 candles before the swing to include potential OB candles
	// (OB candle is typically just before the swing high/low)
	if chochResult != nil && chochResult.SwingIndex >= 0 {
		startIdx = chochResult.SwingIndex - 5
		if startIdx < 0 {
			startIdx = 0
		}
		debug(cfg, "Order Block detection starting from extreme swing", map[string]any{
			"direction":         direction,
			"extreme_swing_idx": chochResult.SwingIndex,
			"start_idx":         startIdx,
			"candles_to_scan":   len(candles) - startIdx,
		})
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

		// Invalidation check: if any candle AFTER the impulsive move closes 50% into the opposite side, OB is invalid
		// Only check candles after ImpulsiveEndIdx (not within the impulsive move)
		// Skip the latest candle (index len-1) as it's still developing
		obMidPoint := ob.Low + (ob.High-ob.Low)*0.5
		isInvalidated := false
		lastClosedIdx := len(candles) - 2 // Exclude the latest developing candle

		// Start checking from after the impulsive move ends
		invalidationStartIdx := ob.ImpulsiveEndIdx + 1
		if invalidationStartIdx <= ob.EndIdx {
			// Fallback: if ImpulsiveEndIdx is not set properly, use EndIdx + 1
			invalidationStartIdx = ob.EndIdx + 1
		}

		for i := invalidationStartIdx; i <= lastClosedIdx; i++ {
			closePrice := candles[i].Close
			if internalDirection == models.DirectionBearish {
				// For bearish OB (short): invalidated if candle closes above 50% of OB
				if closePrice > obMidPoint {
					debug(cfg, "Order Block INVALIDATED: candle closed above 50% of OB zone", map[string]any{
						"direction":          direction,
						"ob_high":            ob.High,
						"ob_low":             ob.Low,
						"ob_mid":             obMidPoint,
						"invalidate_idx":     i,
						"close_price":        closePrice,
						"impulsive_end_idx":  ob.ImpulsiveEndIdx,
						"invalidation_start": invalidationStartIdx,
					})
					isInvalidated = true
					break
				}
			} else {
				// For bullish OB (long): invalidated if candle closes below 50% of OB
				if closePrice < obMidPoint {
					debug(cfg, "Order Block INVALIDATED: candle closed below 50% of OB zone", map[string]any{
						"direction":          direction,
						"ob_high":            ob.High,
						"ob_low":             ob.Low,
						"ob_mid":             obMidPoint,
						"invalidate_idx":     i,
						"close_price":        closePrice,
						"impulsive_end_idx":  ob.ImpulsiveEndIdx,
						"invalidation_start": invalidationStartIdx,
					})
					isInvalidated = true
					break
				}
			}
		}
		if isInvalidated {
			continue
		}

		orderBlockOverlaps := isOrderBlockInZone(ob, poiLow, poiHigh)

		if cfg.OrderBlockRequireLiquidationZoneTouch && !orderBlockOverlaps {
			debug(cfg, "Order Block REJECTED: does not touch liquidation zone", map[string]any{
				"direction": direction,
				"ob_high":   ob.High,
				"ob_low":    ob.Low,
				"poi_low":   poiLow,
				"poi_high":  poiHigh,
			})
			continue
		}

		// Accept order block (either overlaps or overlap not required)
		entryPrice := ob.Low + (ob.High-ob.Low)*cfg.OrderBlockEntryLevelPct

		var slPrice float64
		buffer := cfg.SLBufferPercent

		// Get the timestamp of the OB start candle to find corresponding swing in slCandles
		obStartTime := candles[ob.StartIdx].Timestamp

		// Find the index in slCandles that corresponds to the OB start time
		slBeforeIdx := -1
		for i := len(slCandles) - 1; i >= 0; i-- {
			if slCandles[i].Timestamp.Before(obStartTime) {
				slBeforeIdx = i
				break
			}
		}

		if slBeforeIdx < cfg.CHOCHSwingLookback {
			debug(cfg, "Order Block REJECTED: not enough swing candles before OB for swing detection", map[string]any{
				"direction":     direction,
				"ob_idx":        ob.StartIdx,
				"ob_time":       obStartTime,
				"sl_before_idx": slBeforeIdx,
			})
			continue
		}

		if internalDirection == models.DirectionBullish {
			swing, found := FindLatestValidSwingLowForSL(slCandles, slBeforeIdx, cfg.CHOCHSwingLookback, entryPrice)
			if !found {
				// Fallback: use CHOCH extreme swing if available and valid
				if chochResult != nil && chochResult.ProtectedSwing > 0 && chochResult.ProtectedSwing < entryPrice {
					slPrice = chochResult.ProtectedSwing * (1 - buffer)
					debug(cfg, "Order Block using CHOCH swing for SL (fallback)", map[string]any{
						"direction":   direction,
						"ob_idx":      ob.StartIdx,
						"entry_price": entryPrice,
						"sl_price":    slPrice,
						"swing_price": chochResult.ProtectedSwing,
					})
				} else {
					debug(cfg, "Order Block REJECTED: no valid swing low found before OB", map[string]any{
						"direction":   direction,
						"ob_idx":      ob.StartIdx,
						"entry_price": entryPrice,
					})
					continue
				}
			} else {
				slPrice = swing.Price * (1 - buffer)
			}
		} else {
			swing, found := FindLatestValidSwingHighForSL(slCandles, slBeforeIdx, cfg.CHOCHSwingLookback, entryPrice)
			if !found {
				// Fallback: use CHOCH extreme swing if available and valid
				if chochResult != nil && chochResult.ProtectedSwing > 0 && chochResult.ProtectedSwing > entryPrice {
					slPrice = chochResult.ProtectedSwing * (1 + buffer)
					debug(cfg, "Order Block using CHOCH swing for SL (fallback)", map[string]any{
						"direction":   direction,
						"ob_idx":      ob.StartIdx,
						"entry_price": entryPrice,
						"sl_price":    slPrice,
						"swing_price": chochResult.ProtectedSwing,
					})
				} else {
					debug(cfg, "Order Block REJECTED: no valid swing high found before OB", map[string]any{
						"direction":   direction,
						"ob_idx":      ob.StartIdx,
						"entry_price": entryPrice,
					})
					continue
				}
			} else {
				slPrice = swing.Price * (1 + buffer)
			}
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
// swingCandles: timeframe candles for SL swing detection (e.g., 5m), if nil uses candles
func DetectAllFVGPatterns(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, chochResult *models.CHOCHResult, symbol string, swingCandles CandleSlice) []*models.PatternResult {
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
	fvgConfig := models.FVGConfig{
		MinGapATRPct: cfg.FVGMinGapATRPct,
		ATRPeriod:    20,
	}
	fvgZones := FindFairValueGaps(candles, internalDirection, fvgConfig)
	if len(fvgZones) == 0 {
		return nil
	}

	// Create and run the detection pipeline to get ALL valid FVGs
	pipeline := NewFVGDetectionPipeline(cfg, chochResult, candles, slCandles, direction, poiLow, poiHigh)
	results := pipeline.RunAll(fvgZones, direction, poiLow, poiHigh, cfg, chochResult)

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

func isOrderBlockInZone(ob models.OrderBlock, poiLow, poiHigh float64) bool {
	return ob.Low <= poiHigh && ob.High >= poiLow
}

// DetectHTFCHOCH detects Change of Character on Higher Timeframe (4H) candles.
// This is used by the Direction Service to detect when market structure changes.
//
// For a BEARISH market transitioning to BULLISH:
//   - Find the most recent swing high that was broken (price closed above it)
//   - The liquidation zone should be marked from the LOWEST swing low in the bearish move
//
// For a BULLISH market transitioning to BEARISH:
//   - Find the most recent swing low that was broken (price closed below it)
//   - The liquidation zone should be marked from the HIGHEST swing high in the bullish move
func DetectHTFCHOCH(candles CandleSlice, currentDirection string, cfg models.HTFCHOCHConfig) *models.HTFCHOCHResult {
	if len(candles) < cfg.MinSwings*2+cfg.SwingLookback {
		return nil
	}

	// Find raw swing points (unfiltered)
	swingHighs, swingLows := FindSwingPointsSimple(candles, cfg.SwingLookback)

	if len(swingHighs) < cfg.MinSwings || len(swingLows) < cfg.MinSwings {
		return nil
	}

	switch currentDirection {
	case models.DirectionBearish:
		// In bearish market, look for bullish CHOCH (break above swing high)
		return detectBearishToBullishCHOCH(candles, swingHighs, swingLows)

	case models.DirectionBullish:
		// In bullish market, look for bearish CHOCH (break below swing low)
		return detectBullishToBearishCHOCH(candles, swingHighs, swingLows)
	}

	return nil
}

// detectBearishToBullishCHOCH detects CHOCH from bearish to bullish
// Algorithm:
// 1. Find the LOWEST swing low (extreme point of bearish move)
// 2. Find TWO swing highs that formed BEFORE this lowest low (structure highs)
// 3. Check if ANY candle AFTER the extreme low closed above BOTH swing highs
// 4. If yes → CHOCH detected, direction changes to BULLISH
// Returns: liquidation origin at the LOWEST swing low
func detectBearishToBullishCHOCH(candles CandleSlice, swingHighs, swingLows []SwingPoint) *models.HTFCHOCHResult {
	if len(swingHighs) < 2 || len(swingLows) == 0 {
		return nil
	}

	// Step 1: Find the lowest swing low (extreme point in bearish move)
	lowestLow := swingLows[0]
	for _, sl := range swingLows {
		if sl.Price < lowestLow.Price {
			lowestLow = sl
		}
	}

	// Step 2: Find TWO swing highs that formed BEFORE the lowest low
	// Sort by index to get them in chronological order
	var highsBeforeExtreme []SwingPoint
	for _, sh := range swingHighs {
		if sh.Index < lowestLow.Index {
			highsBeforeExtreme = append(highsBeforeExtreme, sh)
		}
	}

	if len(highsBeforeExtreme) < 2 {
		return nil // Need at least 2 swing highs before the extreme
	}

	// Sort by index (chronological order)
	sort.Slice(highsBeforeExtreme, func(i, j int) bool {
		return highsBeforeExtreme[i].Index < highsBeforeExtreme[j].Index
	})

	// Get the two most recent swing highs before the extreme (last two in sorted order)
	// These are the structure highs that need to be broken
	secondLastHigh := highsBeforeExtreme[len(highsBeforeExtreme)-2]
	lastHigh := highsBeforeExtreme[len(highsBeforeExtreme)-1]

	// The higher of the two swing highs is the level that must be broken
	// (price must close above BOTH, so we check against the higher one)
	higherSwingHigh := lastHigh
	if secondLastHigh.Price > lastHigh.Price {
		higherSwingHigh = secondLastHigh
	}

	// Step 3: Check if ANY candle AFTER the extreme low closed above the higher swing high
	// This means both swing highs have been taken out
	for i := lowestLow.Index + 1; i < len(candles); i++ {
		if candles[i].Close > higherSwingHigh.Price {
			// CHOCH detected! Bearish -> Bullish (both swing highs broken)
			return &models.HTFCHOCHResult{
				HasCHOCH:          true,
				PreviousDirection: models.DirectionBearish,
				NewDirection:      models.DirectionBullish,
				ExtremeSwingPoint: models.SwingPoint{
					Index: lowestLow.Index,
					Price: lowestLow.Price,
					Type:  "low",
				},
				BrokenSwingPoint: models.SwingPoint{
					Index: higherSwingHigh.Index,
					Price: higherSwingHigh.Price,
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

// detectBullishToBearishCHOCH detects CHOCH from bullish to bearish
// Algorithm:
// 1. Find the HIGHEST swing high (extreme point of bullish move)
// 2. Find TWO swing lows that formed BEFORE this highest high (structure lows)
// 3. Check if ANY candle AFTER the extreme high closed below BOTH swing lows
// 4. If yes → CHOCH detected, direction changes to BEARISH
// Returns: liquidation origin at the HIGHEST swing high
func detectBullishToBearishCHOCH(candles CandleSlice, swingHighs, swingLows []SwingPoint) *models.HTFCHOCHResult {
	if len(swingHighs) == 0 || len(swingLows) < 2 {
		return nil
	}

	// Step 1: Find the highest swing high (extreme point in bullish move)
	highestHigh := swingHighs[0]
	for _, sh := range swingHighs {
		if sh.Price > highestHigh.Price {
			highestHigh = sh
		}
	}

	// Step 2: Find TWO swing lows that formed BEFORE the highest high
	// Sort by index to get them in chronological order
	var lowsBeforeExtreme []SwingPoint
	for _, sl := range swingLows {
		if sl.Index < highestHigh.Index {
			lowsBeforeExtreme = append(lowsBeforeExtreme, sl)
		}
	}

	if len(lowsBeforeExtreme) < 2 {
		return nil // Need at least 2 swing lows before the extreme
	}

	// Sort by index (chronological order)
	sort.Slice(lowsBeforeExtreme, func(i, j int) bool {
		return lowsBeforeExtreme[i].Index < lowsBeforeExtreme[j].Index
	})

	// Get the two most recent swing lows before the extreme (last two in sorted order)
	// These are the structure lows that need to be broken
	secondLastLow := lowsBeforeExtreme[len(lowsBeforeExtreme)-2]
	lastLow := lowsBeforeExtreme[len(lowsBeforeExtreme)-1]

	// The lower of the two swing lows is the level that must be broken
	// (price must close below BOTH, so we check against the lower one)
	lowerSwingLow := lastLow
	if secondLastLow.Price < lastLow.Price {
		lowerSwingLow = secondLastLow
	}

	// Step 3: Check if ANY candle AFTER the extreme high closed below the lower swing low
	// This means both swing lows have been taken out
	for i := highestHigh.Index + 1; i < len(candles); i++ {
		if candles[i].Close < lowerSwingLow.Price {
			// CHOCH detected! Bullish -> Bearish (both swing lows broken)
			return &models.HTFCHOCHResult{
				HasCHOCH:          true,
				PreviousDirection: models.DirectionBullish,
				NewDirection:      models.DirectionBearish,
				ExtremeSwingPoint: models.SwingPoint{
					Index: highestHigh.Index,
					Price: highestHigh.Price,
					Type:  "high",
				},
				BrokenSwingPoint: models.SwingPoint{
					Index: lowerSwingLow.Index,
					Price: lowerSwingLow.Price,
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
