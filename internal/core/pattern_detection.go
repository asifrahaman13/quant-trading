package core

import (
	"fmt"
	"math"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// Type aliases for backward compatibility - structs are now in models package
type PatternType = models.PatternType
type TradeDirection = models.TradeDirection
type PatternResult = models.PatternResult
type CHOCHSwingPointInfo = models.CHOCHSwingPointInfo
type PatternConfig = models.PatternConfig
type MarketStructure = models.MarketStructure
type CHOCHResult = models.CHOCHResult
type OrderBlock = models.OrderBlock

// Pattern type constants - re-exported from models for backward compatibility
const (
	PatternCHOCH         = models.PatternCHOCH
	PatternOrderBlock    = models.PatternOrderBlock
	PatternFVG           = models.PatternFVG
	PatternAggressiveFVG = models.PatternAggressiveFVG
)

// Trade direction constants - re-exported from models for backward compatibility
const (
	DirectionLong  = models.DirectionLong
	DirectionShort = models.DirectionShort
)

func debug(cfg PatternConfig, msg string, fields map[string]any) {
	if cfg.DebugLog == nil {
		return
	}
	cfg.DebugLog(msg, fields)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// DetectCHOCHPattern detects Change of Character (CHOCH) pattern.
// This pattern identifies trend reversals in market structure:
// - Bullish → Bearish: When price closes below the last protected low (before highest high)
// - Bearish → Bullish: When price closes above the last protected high (before lowest low)
// This indicates a shift in market sentiment and potential trend reversal.
func DetectCHOCHPattern(
	candles CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	htfDirection string,
	chochCandles CandleSlice,
	cfg PatternConfig,
) *PatternResult {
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

	// Proceed with CHOCH (structure change) detection - no shortcuts
	chochResult := detectCHOCH(closedCandles, htfDirection, cfg, "") // Remove symbol param from debug

	if !chochResult.HasCHOCH {
		debug(cfg, "CHOCH rejected: no valid structure change", map[string]any{
			"prev_structure":  chochResult.PrevStructure,
			"curr_structure":  chochResult.NewStructure,
			"htf_direction":   htfDirection,
			"protected_swing": chochResult.ProtectedSwing,
		})
		return nil
	}

	// ENABLED: Extreme swing zone validation - require extreme swing to at least touch the zone
	// Validate that the extreme swing point (highest/lowest) touches or penetrates the liquidation zone (if enabled)
	var patternCandle *Candle
	if cfg.CHOCHRequireLiquidationZoneTouch && poiHigh > poiLow {
		// Get the extreme swing candle (highest/lowest swing point)
		extremeSwingCandle := &closedCandles[chochResult.SwingIndex]

		// Check if extreme swing candle overlaps with the liquidation zone
		// For resistance: swing high must at least touch the zone (high >= zoneLow)
		// For support: swing low must at least touch the zone (low <= zoneHigh)
		extremeSwingOverlaps := extremeSwingCandle.Low <= poiHigh && extremeSwingCandle.High >= poiLow

		// For already aligned structures, allow continuation trades even without zone overlap
		// This is identified by checking if the previous structure was already aligned with HTF
		isAlreadyAligned := chochResult.HasCHOCH && chochResult.PrevStructure == htfDirection

		if !extremeSwingOverlaps && !isAlreadyAligned {
			debug(cfg, "CHOCH rejected: extreme swing point does not touch liquidation zone", map[string]any{
				"swing_type":      chochResult.SwingType,
				"swing_index":     chochResult.SwingIndex,
				"swing_price":     chochResult.ProtectedSwing,
				"swing_low":       extremeSwingCandle.Low,
				"swing_high":      extremeSwingCandle.High,
				"zone_low":        poiLow,
				"zone_high":       poiHigh,
				"swing_overlaps":  extremeSwingOverlaps,
				"is_continuation": isAlreadyAligned,
				"prev_structure":  chochResult.PrevStructure,
				"htf_direction":   htfDirection,
			})
			return nil
		}

		if extremeSwingOverlaps {
			debug(cfg, "CHOCH validated: extreme swing point touches liquidation zone", map[string]any{
				"swing_type":  chochResult.SwingType,
				"swing_index": chochResult.SwingIndex,
				"swing_price": chochResult.ProtectedSwing,
				"swing_low":   extremeSwingCandle.Low,
				"swing_high":  extremeSwingCandle.High,
				"zone_low":    poiLow,
				"zone_high":   poiHigh,
			})
		} else if isAlreadyAligned {
			debug(cfg, "CHOCH validated: continuation trade allowed without swing zone touch", map[string]any{
				"continuation_trade": true,
				"swing_index":        chochResult.SwingIndex,
				"prev_structure":     chochResult.PrevStructure,
				"htf_direction":      htfDirection,
				"zone_low":           poiLow,
				"zone_high":          poiHigh,
			})
		}

		// Use the original break candle as pattern candle (for entry timing)
		patternCandle = &closedCandles[chochResult.BreakCandleIdx]
	} else {
		// Use the original break candle as pattern candle
		patternCandle = &closedCandles[chochResult.BreakCandleIdx]
	}

	// Convert string direction to TradeDirection
	var tradeDir TradeDirection
	if chochResult.NewStructure == models.DirectionBullish {
		tradeDir = DirectionLong
	} else {
		tradeDir = DirectionShort
	}

	debug(cfg, "CHOCH accepted", map[string]any{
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

	return &PatternResult{
		PatternType:    PatternCHOCH,
		Direction:      tradeDir,
		PatternCandle:  patternCandle,
		SwingCandle:    nil,     // Keep as nil for compatibility, swing info in CHOCHSwingPoint
		PatternSLPrice: slPrice, // Use LATEST swing point for tighter SL
		// Entry price will be calculated dynamically in execution service based on current market price
		EntryPrice:    0, // Will be calculated as: currentPrice + (swingPoint - currentPrice) / 2
		StructureHigh: math.Max(patternCandle.Open, patternCandle.Close),
		StructureLow:  math.Min(patternCandle.Open, patternCandle.Close),

		// CHOCH Swing Point Information for database analytics
		CHOCHSwingPoint: &CHOCHSwingPointInfo{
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
func DetectCHOCHRaw(candles CandleSlice, htfDirection string, cfg PatternConfig, symbol string) CHOCHResult {
	return detectCHOCH(candles, htfDirection, cfg, symbol)
}

// validateCHOCHConfirmation checks if the CHOCH is confirmed by a failed attempt to exceed the extreme swing.
// The confirming swing (LH/HL) can be BEFORE or AFTER the CHOCH break - it just needs to exist in the structure.
// For bearish: There must be a swing high that FAILS to exceed the extreme swing high (Lower High)
// For bullish: There must be a swing low that FAILS to go below the extreme swing low (Higher Low)
// This confirms that buyers/sellers are losing power and the reversal is real.
func validateCHOCHConfirmation(candles CandleSlice, breakIdx int, extremeSwingPrice float64, htfDirection string, cfg PatternConfig, symbol string) bool {
	// Need minimum candles for swing detection
	minRequired := cfg.CHOCHSwingLookback*2 + 1
	if len(candles) < minRequired {
		debug(cfg, "Not enough candles for swing confirmation", map[string]any{
			"symbol":        symbol,
			"total_candles": len(candles),
			"required":      minRequired,
		})
		return false
	}

	// Search for a confirming swing point ANYWHERE in the candle range (before or after break)
	// We look from the first valid swing position to the last valid swing position
	searchStart := cfg.CHOCHSwingLookback
	searchEnd := len(candles) - cfg.CHOCHSwingLookback

	if htfDirection == models.DirectionBearish {
		// For bearish CHOCH: Look for ANY swing HIGH that is LOWER than the extreme swing high
		// This confirms buyers failed to push price higher (lower high = bearish confirmation)
		for i := searchStart; i < searchEnd; i++ {
			isSwingHigh := true
			currentHigh := candles[i].High

			// Check if this is a valid swing high
			for j := i - cfg.CHOCHSwingLookback; j <= i+cfg.CHOCHSwingLookback; j++ {
				if j == i {
					continue
				}
				if candles[j].High >= currentHigh {
					isSwingHigh = false
					break
				}
			}

			if isSwingHigh {
				// Found a swing high - check if it's lower than the extreme
				if currentHigh < extremeSwingPrice {
					position := "before"
					if i > breakIdx {
						position = "after"
					}
					debug(cfg, "CHOCH Confirmation: Lower High found", map[string]any{
						"symbol":             symbol,
						"htf_direction":      htfDirection,
						"break_idx":          breakIdx,
						"swing_high_idx":     i,
						"swing_high":         currentHigh,
						"extreme_swing_high": extremeSwingPrice,
						"confirmation":       "LOWER_HIGH",
						"position":           position,
					})
					return true
				}
			}
		}

		// No lower high found anywhere
		debug(cfg, "CHOCH Confirmation Failed: No Lower High found in structure", map[string]any{
			"symbol":             symbol,
			"htf_direction":      htfDirection,
			"break_idx":          breakIdx,
			"extreme_swing_high": extremeSwingPrice,
			"search_start":       searchStart,
			"search_end":         searchEnd,
		})
		return false

	} else {
		// For bullish CHOCH: Look for ANY swing LOW that is HIGHER than the extreme swing low
		// This confirms sellers failed to push price lower (higher low = bullish confirmation)
		for i := searchStart; i < searchEnd; i++ {
			isSwingLow := true
			currentLow := candles[i].Low

			// Check if this is a valid swing low
			for j := i - cfg.CHOCHSwingLookback; j <= i+cfg.CHOCHSwingLookback; j++ {
				if j == i {
					continue
				}
				if candles[j].Low <= currentLow {
					isSwingLow = false
					break
				}
			}

			if isSwingLow {
				// Found a swing low - check if it's higher than the extreme
				if currentLow > extremeSwingPrice {
					position := "before"
					if i > breakIdx {
						position = "after"
					}
					debug(cfg, "CHOCH Confirmation: Higher Low found", map[string]any{
						"symbol":            symbol,
						"htf_direction":     htfDirection,
						"break_idx":         breakIdx,
						"swing_low_idx":     i,
						"swing_low":         currentLow,
						"extreme_swing_low": extremeSwingPrice,
						"confirmation":      "HIGHER_LOW",
						"position":          position,
					})
					return true
				}
			}
		}

		// No higher low found anywhere
		debug(cfg, "CHOCH Confirmation Failed: No Higher Low found in structure", map[string]any{
			"symbol":            symbol,
			"htf_direction":     htfDirection,
			"break_idx":         breakIdx,
			"extreme_swing_low": extremeSwingPrice,
			"search_start":      searchStart,
			"search_end":        searchEnd,
		})
		return false
	}
}

// detectCHOCH implements the CORRECT CHOCH detection algorithm as specified
func detectCHOCH(candles CandleSlice, htfDirection string, cfg PatternConfig, symbol string) CHOCHResult {
	result := CHOCHResult{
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
		extremeSwingPoint, found = findLowestSwingPoint(candles, startIdx, len(candles), cfg.CHOCHSwingLookback)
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
		targetSwingPoint, found = findFirstSwingHighPriorTo(candles, extremeSwingPoint.Index, cfg.CHOCHSwingLookback)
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
		extremeSwingPoint, found = findHighestSwingPoint(candles, startIdx, len(candles), cfg.CHOCHSwingLookback)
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
		targetSwingPoint, found = findFirstSwingLowPriorTo(candles, extremeSwingPoint.Index, cfg.CHOCHSwingLookback)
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
			// The FIRST break is recent enough - now check for confirmation if enabled
			var confirmationPassed = true

			if cfg.CHOCHConfirmationEnabled {
				// Check confirmation: look for a swing point after the break that confirms reversal
				// For bearish: new swing high must be LOWER than extreme (lower high = buyers losing)
				// For bullish: new swing low must be HIGHER than extreme (higher low = sellers losing)
				confirmationPassed = validateCHOCHConfirmation(candles, firstBreakIdx, extremeSwingPoint.Price, htfDirection, cfg, symbol)
			}

			if !confirmationPassed {
				debug(cfg, "⏰ FIRST BREAK confirmed but failed confirmation validation", map[string]any{
					"symbol":             symbol,
					"htf_direction":      htfDirection,
					"first_break_idx":    firstBreakIdx,
					"first_break_time":   candle.Timestamp.Format("15:04:05"),
					"first_break_price":  candle.Close,
					"target_swing_price": targetSwingPoint.Price,
					"candles_ago":        candlesAgo,
					"max_age":            cfg.CHOCHMaxAgeCandles,
				})
				// Return without CHOCH - no confirmation
				return result
			}

			// The FIRST break is recent enough AND confirmed - CHOCH valid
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
				"confirmation":       cfg.CHOCHConfirmationEnabled,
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
				latestSwing, found := findLatestValidSwingLowForSL(candles, firstBreakIdx, cfg.CHOCHSwingLookback, candle.Close)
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
				latestSwing, found := findLatestValidSwingHighForSL(candles, firstBreakIdx, cfg.CHOCHSwingLookback, candle.Close)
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

// Helper functions for the corrected CHOCH algorithm

// findLowestSwingPoint is deprecated - use FindLowestSwingLow instead.
// Kept for backward compatibility.
func findLowestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool) {
	return FindLowestSwingLow(candles, startIdx, endIdx, lookback)
}

// findHighestSwingPoint is deprecated - use FindHighestSwingHigh instead.
// Kept for backward compatibility.
func findHighestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool) {
	return FindHighestSwingHigh(candles, startIdx, endIdx, lookback)
}

// findFirstSwingHighPriorTo is deprecated - use FindFirstSwingHighBefore instead.
// Kept for backward compatibility.
func findFirstSwingHighPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool) {
	return FindFirstSwingHighBefore(candles, beforeIdx, lookback)
}

// findFirstSwingLowPriorTo is deprecated - use FindFirstSwingLowBefore instead.
// Kept for backward compatibility.
func findFirstSwingLowPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool) {
	return FindFirstSwingLowBefore(candles, beforeIdx, lookback)
}

// findLatestSwingHighBeforeOrAt is deprecated - use FindLatestSwingHighBeforeOrAt instead.
// Kept for backward compatibility.
func findLatestSwingHighBeforeOrAt(candles CandleSlice, beforeOrAtIdx int, lookback int) (SwingPoint, bool) {
	return FindLatestSwingHighBeforeOrAt(candles, beforeOrAtIdx, lookback)
}

// findLatestSwingLowBeforeOrAt is deprecated - use FindLatestSwingLowBeforeOrAt instead.
// Kept for backward compatibility.
func findLatestSwingLowBeforeOrAt(candles CandleSlice, beforeOrAtIdx int, lookback int) (SwingPoint, bool) {
	return FindLatestSwingLowBeforeOrAt(candles, beforeOrAtIdx, lookback)
}

// DetermineCurrentStructureDetailed provides detailed structure analysis for CHOCH
func DetermineCurrentStructureDetailed(candles CandleSlice, swingLookback int) MarketStructure {
	// Find swing highs and lows using the configured lookback
	swingHighs := findSwingPointsForCHOCH(candles, true, swingLookback)
	swingLows := findSwingPointsForCHOCH(candles, false, swingLookback)

	// Create a simple debug function for this analysis
	debugLog := func(msg string) {
		fmt.Printf("    %s\n", msg)
	}

	// Debug: Show all detected swing points
	debugLog("🔍 SWING ANALYSIS:")
	debugLog(fmt.Sprintf("  • Found %d swing highs, %d swing lows", len(swingHighs), len(swingLows)))

	if len(swingHighs) > 0 {
		recentHighsStr := "  • Recent swing highs: "
		for i, sh := range swingHighs {
			if i >= len(swingHighs)-3 { // Show last 3
				recentHighsStr += fmt.Sprintf("[%d: %.6f@%s] ", sh.Index, sh.Price, candles[sh.Index].Timestamp.Format("15:04"))
			}
		}
		debugLog(recentHighsStr)
	}

	if len(swingLows) > 0 {
		recentLowsStr := "  • Recent swing lows:  "
		for i, sl := range swingLows {
			if i >= len(swingLows)-3 { // Show last 3
				recentLowsStr += fmt.Sprintf("[%d: %.6f@%s] ", sl.Index, sl.Price, candles[sl.Index].Timestamp.Format("15:04"))
			}
		}
		debugLog(recentLowsStr)
	}

	if len(swingHighs) < 3 || len(swingLows) < 3 {
		debugLog("  ❌ Insufficient swings for structure (need 3+ of each type)")
		return MarketStructure{Direction: models.DirectionRanged}
	}

	// Get the most recent swings (focus on last 4 swings of each type)
	recentHighs := swingHighs
	recentLows := swingLows

	if len(swingHighs) > 4 {
		recentHighs = swingHighs[len(swingHighs)-4:]
	}
	if len(swingLows) > 4 {
		recentLows = swingLows[len(swingLows)-4:]
	}

	// Check for bullish structure: HH → HL → HH pattern
	if len(recentHighs) >= 2 && len(recentLows) >= 2 {
		lastTwoHighs := recentHighs[len(recentHighs)-2:]
		lastTwoLows := recentLows[len(recentLows)-2:]

		// Ensure we have proper sequence timing
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			higherHighs := lastTwoHighs[1].Price > lastTwoHighs[0].Price
			higherLows := lastTwoLows[1].Price > lastTwoLows[0].Price

			debugLog(fmt.Sprintf("  📊 BULLISH CHECK: HH=%.6f>%.6f(%v), HL=%.6f>%.6f(%v)",
				lastTwoHighs[1].Price, lastTwoHighs[0].Price, higherHighs,
				lastTwoLows[1].Price, lastTwoLows[0].Price, higherLows))

			// Additional validation: make sure the swing timing makes sense
			lastHL := lastTwoLows[len(lastTwoLows)-1]

			if higherHighs && higherLows && lastHL.Index < len(candles)-1 {
				debugLog(fmt.Sprintf("  ✅ BULLISH STRUCTURE DETECTED! Protected HL=%.6f @candle[%d]",
					lastHL.Price, lastHL.Index))
				return MarketStructure{
					Direction:      models.DirectionBullish,
					ProtectedSwing: lastHL.Price,
					SwingIndex:     lastHL.Index,
				}
			}
		}

		// Check for bearish structure: LL → LH → LL pattern
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			lowerHighs := lastTwoHighs[1].Price < lastTwoHighs[0].Price
			lowerLows := lastTwoLows[1].Price < lastTwoLows[0].Price

			debugLog(fmt.Sprintf("  📊 BEARISH CHECK: LH=%.6f<%.6f(%v), LL=%.6f<%.6f(%v)",
				lastTwoHighs[1].Price, lastTwoHighs[0].Price, lowerHighs,
				lastTwoLows[1].Price, lastTwoLows[0].Price, lowerLows))

			lastLH := lastTwoHighs[len(lastTwoHighs)-1]

			if lowerHighs && lowerLows && lastLH.Index < len(candles)-1 {
				debugLog(fmt.Sprintf("  ✅ BEARISH STRUCTURE DETECTED! Protected LH=%.6f @candle[%d]",
					lastLH.Price, lastLH.Index))
				return MarketStructure{
					Direction:      models.DirectionBearish,
					ProtectedSwing: lastLH.Price,
					SwingIndex:     lastLH.Index,
				}
			}
		}
	}

	debugLog("  ⚪ RANGED STRUCTURE (no clear HH/HL or LL/LH pattern)")
	return MarketStructure{Direction: models.DirectionRanged}
}

// findSwingPointsForCHOCH is deprecated - use FindSwingPointsAdaptive instead.
// Kept for backward compatibility.
func findSwingPointsForCHOCH(candles CandleSlice, isHigh bool, lookback int) []SwingPoint {
	return FindSwingPointsAdaptive(candles, lookback, isHigh)
}

// DetectOrderBlockPattern detects pure SMC Order Block entry patterns
func DetectOrderBlockPattern(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg PatternConfig, chochResult *CHOCHResult) *PatternResult {
	debug(cfg, "Order Block pattern detection started", map[string]any{
		"direction": direction,
		"candles":   len(candles),
		"enabled":   cfg.OrderBlockEnabled,
	})

	if !cfg.OrderBlockEnabled || len(candles) < 10 {
		debug(cfg, "Order Block skipped: disabled or insufficient candles", map[string]any{
			"enabled": cfg.OrderBlockEnabled,
			"candles": len(candles),
		})
		return nil
	}

	// Convert trade direction to internal direction for order block detection
	internalDirection := direction
	switch direction {
	case models.TradeSideLong:
		internalDirection = models.DirectionBullish
	case models.TradeSideShort:
		internalDirection = models.DirectionBearish
	}

	// Detect Order Blocks in the specified direction
	orderBlocks := detectOrderBlocks(candles, internalDirection, cfg)
	if len(orderBlocks) == 0 {
		debug(cfg, "Order Block: no valid order blocks found", map[string]any{
			"direction": direction,
		})
		return nil
	}

	// NEW: Filter Order Blocks by CHOCH timing - only consider OBs formed BEFORE structure break
	if chochResult != nil && chochResult.HasCHOCH {
		// Use ONLY the first valid CHOCH break (SMC principle: first break = valid signal)
		firstBreakIdx := chochResult.BreakCandleIdx

		// Filter out Order Blocks formed after FIRST CHOCH break
		var validOrderBlocks []OrderBlock
		for _, ob := range orderBlocks {
			// Order Block must END before FIRST CHOCH break (ob.EndIdx < firstBreakIdx)
			if ob.EndIdx < firstBreakIdx {
				validOrderBlocks = append(validOrderBlocks, ob)
				debug(cfg, "Order Block ACCEPTED: formed before FIRST CHOCH break", map[string]any{
					"direction":       direction,
					"ob_end_idx":      ob.EndIdx,
					"first_choch_idx": firstBreakIdx,
					"ob_high":         ob.High,
					"ob_low":          ob.Low,
					"smc_principle":   "Only first CHOCH matters - momentum intact",
				})
			} else {
				debug(cfg, "Order Block REJECTED: formed after FIRST CHOCH break (momentum lost)", map[string]any{
					"direction":       direction,
					"ob_end_idx":      ob.EndIdx,
					"first_choch_idx": firstBreakIdx,
					"ob_high":         ob.High,
					"ob_low":          ob.Low,
					"reason":          "Order Block formed after first structure break - momentum already lost",
					"smc_principle":   "Only first CHOCH break is valid signal",
				})
			}
		}

		orderBlocks = validOrderBlocks
		if len(orderBlocks) == 0 {
			debug(cfg, "Order Block: all order blocks rejected - formed after FIRST CHOCH break", map[string]any{
				"direction":       direction,
				"first_choch_idx": firstBreakIdx,
				"smc_rule":        "Only first structure break matters",
			})
			return nil
		}
	}

	// Find the best order block that aligns with the liquidation zone
	for _, ob := range orderBlocks {
		if ob.Direction != internalDirection || !ob.IsValid {
			continue
		}

		// Check if order block overlaps with liquidation zone
		orderBlockOverlaps := isOrderBlockInZone(ob, poiLow, poiHigh)

		// NEW: Enforce liquidation zone validation if required
		if cfg.OrderBlockRequireLiquidationZoneTouch && !orderBlockOverlaps {
			debug(cfg, "Order Block REJECTED: does not touch liquidation zone (non-negotiable)", map[string]any{
				"direction":   direction,
				"ob_high":     ob.High,
				"ob_low":      ob.Low,
				"poi_low":     poiLow,
				"poi_high":    poiHigh,
				"ob_overlaps": orderBlockOverlaps,
			})
			continue
		}

		if orderBlockOverlaps {
			// Calculate entry price at configured % of order block
			entryPrice := ob.Low + (ob.High-ob.Low)*cfg.OrderBlockEntryLevelPct

			// Calculate stop loss: find latest VALID swing point BEFORE the Order Block candle
			// For Long: swing LOW must be BELOW entry price
			// For Short: swing HIGH must be ABOVE entry price
			// No fallbacks - if no valid swing point exists, reject the pattern
			var slPrice float64
			beforeIdx := ob.StartIdx - 1
			if beforeIdx < cfg.CHOCHSwingLookback {
				debug(cfg, "Order Block REJECTED: not enough candles before OB for swing detection", map[string]any{
					"direction":  direction,
					"ob_idx":     ob.StartIdx,
					"before_idx": beforeIdx,
					"lookback":   cfg.CHOCHSwingLookback,
				})
				continue
			}

			buffer := cfg.SLBufferPercent
			if direction == models.DirectionBullish {
				// For long: find latest swing LOW that is BELOW entry price
				swing, found := findLatestValidSwingLowForSL(candles, beforeIdx, cfg.CHOCHSwingLookback, entryPrice)
				if !found {
					debug(cfg, "Order Block REJECTED: no valid swing low found before OB (must be below entry)", map[string]any{
						"direction":   direction,
						"ob_idx":      ob.StartIdx,
						"before_idx":  beforeIdx,
						"entry_price": entryPrice,
					})
					continue
				}
				slPrice = swing.Price * (1 - buffer)
				debug(cfg, "Order Block SL: using latest valid swing low before OB", map[string]any{
					"direction":   direction,
					"swing_price": swing.Price,
					"swing_idx":   swing.Index,
					"entry_price": entryPrice,
					"sl_price":    slPrice,
					"buffer":      buffer,
				})
			} else {
				// For short: find latest swing HIGH that is ABOVE entry price
				swing, found := findLatestValidSwingHighForSL(candles, beforeIdx, cfg.CHOCHSwingLookback, entryPrice)
				if !found {
					debug(cfg, "Order Block REJECTED: no valid swing high found before OB (must be above entry)", map[string]any{
						"direction":   direction,
						"ob_idx":      ob.StartIdx,
						"before_idx":  beforeIdx,
						"entry_price": entryPrice,
					})
					continue
				}
				slPrice = swing.Price * (1 + buffer)
				debug(cfg, "Order Block SL: using latest valid swing high before OB", map[string]any{
					"direction":   direction,
					"swing_price": swing.Price,
					"swing_idx":   swing.Index,
					"entry_price": entryPrice,
					"sl_price":    slPrice,
					"buffer":      buffer,
				})
			}

			debug(cfg, "Order Block pattern detected", map[string]any{
				"direction":     direction,
				"ob_high":       ob.High,
				"ob_low":        ob.Low,
				"ob_strength":   ob.Strength,
				"entry_price":   entryPrice,
				"entry_pct":     cfg.OrderBlockEntryLevelPct,
				"age":           ob.Age,
				"zone_low":      poiLow,
				"zone_high":     poiHigh,
				"overlap_valid": true,
				"sl_price":      slPrice,
			})

			return &PatternResult{
				PatternType:    PatternOrderBlock,
				Direction:      TradeDirection(direction),
				PatternSLPrice: slPrice,
				PatternCandle:  nil, // Will be set by caller if needed
				SwingCandle:    nil, // Will be set by caller if needed
				// SMC Entry Price - from actual Order Block range
				EntryPrice:    entryPrice,
				StructureHigh: ob.High,
				StructureLow:  ob.Low,
			}
		} else {
			debug(cfg, "Order Block rejected: not overlapping with liquidation zone", map[string]any{
				"direction":     direction,
				"ob_high":       ob.High,
				"ob_low":        ob.Low,
				"ob_strength":   ob.Strength,
				"age":           ob.Age,
				"zone_low":      poiLow,
				"zone_high":     poiHigh,
				"overlap_valid": false,
			})
		}
	}

	debug(cfg, "Order Block: no aligned patterns found", map[string]any{
		"direction":    direction,
		"order_blocks": len(orderBlocks),
	})

	return nil
}

// DetectFVGPattern detects Fair Value Gap entry patterns for SMC
func DetectFVGPattern(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg PatternConfig, chochResult *CHOCHResult, symbol string) *PatternResult {
	if !cfg.FVGEnabled || len(candles) < 10 {
		return nil
	}

	// Convert trade direction to internal direction
	internalDirection := normalizeDirection(direction)

	// Build FVG config from pattern config - NO defaults, must be set in config
	fvgConfig := FVGConfig{
		MinGapATRPct: cfg.FVGMinGapATRPct,
		ATRPeriod:    20,
	}
	fvgZones := FindFairValueGaps(candles, internalDirection, fvgConfig)
	if len(fvgZones) == 0 {
		return nil
	}

	// Create and run the detection pipeline
	pipeline := NewFVGDetectionPipeline(cfg, chochResult, candles, direction, poiLow, poiHigh)
	result := pipeline.Run(fvgZones, direction, poiLow, poiHigh, cfg, chochResult)

	if result == nil {
		return nil
	}

	return &PatternResult{
		PatternType:    PatternFVG,
		Direction:      TradeDirection(direction),
		PatternSLPrice: result.StopLoss,
		PatternCandle:  result.FVG.POICandle,
		SwingCandle:    nil,
		EntryPrice:     result.EntryPrice,
		StructureHigh:  result.FVG.GapTop,
		StructureLow:   result.FVG.GapBottom,
	}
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

// findLatestValidSwingLowForSL finds the most recent swing low that is BELOW the entry price.
// This ensures the SL is valid for a long position (SL must be below entry).
func findLatestValidSwingLowForSL(candles CandleSlice, beforeOrAtIdx, lookback int, entryPrice float64) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingLow(candles, i, lookback) {
			swingPrice := candles[i].Low
			// Validate: swing low must be BELOW entry price for a valid long SL
			if swingPrice < entryPrice {
				return SwingPoint{Index: i, Price: swingPrice, Type: "low"}, true
			}
		}
	}
	return SwingPoint{}, false
}

// findLatestValidSwingHighForSL finds the most recent swing high that is ABOVE the entry price.
// This ensures the SL is valid for a short position (SL must be above entry).
func findLatestValidSwingHighForSL(candles CandleSlice, beforeOrAtIdx, lookback int, entryPrice float64) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingHigh(candles, i, lookback) {
			swingPrice := candles[i].High
			// Validate: swing high must be ABOVE entry price for a valid short SL
			if swingPrice > entryPrice {
				return SwingPoint{Index: i, Price: swingPrice, Type: "high"}, true
			}
		}
	}
	return SwingPoint{}, false
}

// DetectOrderBlocks identifies Order Blocks in the candle data (exported for liquidation service)
func DetectOrderBlocks(candles CandleSlice, direction string, cfg PatternConfig) []OrderBlock {
	return detectOrderBlocks(candles, direction, cfg)
}

// detectOrderBlocks finds Order Blocks using the simple SMC definition:
// Order Block = Last opposite candle before violent move (displacement)
// For bullish direction: look for bearish OB (red candle before green impulsive move)
// For bearish direction: look for bullish OB (green candle before red impulsive move)
func detectOrderBlocks(candles CandleSlice, direction string, cfg PatternConfig) []OrderBlock {
	var orderBlocks []OrderBlock

	if len(candles) < 5 {
		return orderBlocks
	}

	// Get config values - NO defaults, must be set in config
	minImpulsive := cfg.OrderBlockMinImpulsive
	maxLookback := cfg.OrderBlockMaxLookback
	displacementMult := cfg.OrderBlockDisplacementMult
	maxOppositeInMove := cfg.OrderBlockMaxOppositeInMove

	// Determine which color impulsive move to look for based on direction
	// Bullish direction = looking for bullish OB = bearish candle before bullish impulsive move
	// Bearish direction = looking for bearish OB = bullish candle before bearish impulsive move
	var impulsiveColor string
	if direction == models.DirectionBullish {
		impulsiveColor = models.CandleColorBullish // Looking for bullish impulsive move
	} else {
		impulsiveColor = models.CandleColorBearish // Looking for bearish impulsive move
	}

	// Helper to check if candle matches the impulsive color
	isImpulsiveCandle := func(c models.Candle) bool {
		if impulsiveColor == models.CandleColorBearish {
			return c.IsBearish()
		}
		return c.IsBullish()
	}

	// Helper to check if candle is opposite color (the OB candle)
	isOppositeCandle := func(c models.Candle) bool {
		if impulsiveColor == models.CandleColorBearish {
			return c.IsBullish() // Bullish candle before bearish impulsive move
		}
		return c.IsBearish() // Bearish candle before bullish impulsive move
	}

	lastIdx := len(candles) - 1
	earliestIdx := lastIdx - maxLookback
	if earliestIdx < 0 {
		earliestIdx = 0
	}

	// Find impulsive sequences allowing for some opposite candles within the move
	// We scan backwards looking for impulsive moves
	for i := lastIdx; i >= earliestIdx+minImpulsive; i-- {
		// Try to find an impulsive sequence ending at or near index i
		if !isImpulsiveCandle(candles[i]) {
			continue
		}

		// Found an impulsive candle, now scan backwards to find the full sequence
		impulsiveEndIdx := i
		impulsiveStartIdx := i
		impulsiveCount := 1
		oppositeCount := 0

		for j := i - 1; j >= earliestIdx; j-- {
			if isImpulsiveCandle(candles[j]) {
				impulsiveCount++
				impulsiveStartIdx = j
			} else {
				// Opposite candle within the move
				if oppositeCount < maxOppositeInMove {
					oppositeCount++
					impulsiveStartIdx = j // Include this candle in the sequence range
				} else {
					// Too many opposite candles, sequence ends here
					break
				}
			}
		}

		// Check if we have enough impulsive candles
		if impulsiveCount < minImpulsive {
			continue
		}

		// The OB candle is the one before the impulsive sequence starts
		obCandleIdx := impulsiveStartIdx - 1
		if obCandleIdx < 0 {
			continue
		}

		obCandle := candles[obCandleIdx]

		// Verify it's the opposite color
		if !isOppositeCandle(obCandle) {
			continue
		}

		// Calculate OB candle body size
		obBody := math.Abs(obCandle.Close - obCandle.Open)
		if obBody == 0 {
			continue // Skip doji candles
		}

		// Calculate actual directional displacement from OB candle
		// For bearish: measure from OB Low to lowest point of impulsive move
		// For bullish: measure from OB High to highest point of impulsive move
		var displacementSize float64
		if impulsiveColor == models.CandleColorBearish {
			// Bearish displacement: from OB candle's Low to lowest Low of impulsive candles
			lowestPoint := candles[impulsiveStartIdx].Low
			for j := impulsiveStartIdx; j <= impulsiveEndIdx; j++ {
				if candles[j].Low < lowestPoint {
					lowestPoint = candles[j].Low
				}
			}
			displacementSize = obCandle.Low - lowestPoint
		} else {
			// Bullish displacement: from OB candle's High to highest High of impulsive candles
			highestPoint := candles[impulsiveStartIdx].High
			for j := impulsiveStartIdx; j <= impulsiveEndIdx; j++ {
				if candles[j].High > highestPoint {
					highestPoint = candles[j].High
				}
			}
			displacementSize = highestPoint - obCandle.High
		}

		// Check if displacement is sufficient (movement >= multiplier * OB body)
		requiredDisplacement := obBody * displacementMult
		if displacementSize < requiredDisplacement {
			continue
		}

		// Order Block zone is the candle body
		zoneLow := math.Min(obCandle.Open, obCandle.Close)
		zoneHigh := math.Max(obCandle.Open, obCandle.Close)

		ob := OrderBlock{
			StartIdx:  obCandleIdx,
			EndIdx:    obCandleIdx,
			High:      zoneHigh,
			Low:       zoneLow,
			Direction: direction,
			Strength:  displacementSize / obBody,
			IsValid:   true,
			Age:       lastIdx - obCandleIdx,
		}
		orderBlocks = append(orderBlocks, ob)

		debug(cfg, "Order Block found", map[string]any{
			"direction":          direction,
			"ob_idx":             obCandleIdx,
			"ob_high":            zoneHigh,
			"ob_low":             zoneLow,
			"displacement_ratio": displacementSize / obBody,
			"impulsive_count":    impulsiveCount,
			"opposite_in_move":   oppositeCount,
		})

		// Skip past this sequence to avoid duplicate detections
		i = obCandleIdx
	}

	return orderBlocks
}

func isOrderBlockInZone(ob OrderBlock, poiLow, poiHigh float64) bool {
	return ob.Low <= poiHigh && ob.High >= poiLow
}

// HTFCHOCHConfig holds configuration for Higher Timeframe CHOCH detection
type HTFCHOCHConfig struct {
	SwingLookback int // Lookback for swing point detection (default: 5 for 4H)
	MinSwings     int // Minimum swings required (default: 3)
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
func DetectHTFCHOCH(candles CandleSlice, currentDirection string, cfg HTFCHOCHConfig) *models.HTFCHOCHResult {
	if len(candles) < cfg.MinSwings*2+cfg.SwingLookback {
		return nil
	}

	// Find raw swing points (unfiltered)
	swingHighs, swingLows := findRawSwingPoints(candles, cfg.SwingLookback)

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

// findRawSwingPoints is deprecated - use FindSwingPointsSimple instead.
// Kept for backward compatibility.
func findRawSwingPoints(candles CandleSlice, lookback int) (swingHighs, swingLows []SwingPoint) {
	return FindSwingPointsSimple(candles, lookback)
}

// detectBearishToBullishCHOCH detects CHOCH from bearish to bullish
// Algorithm:
// 1. Find the LOWEST swing low (extreme point of bearish move)
// 2. Find the FIRST swing high that formed BEFORE this lowest low (structure high)
// 3. Check if ANY candle AFTER the extreme low closed above this swing high
// 4. If yes → CHOCH detected, direction changes to BULLISH
// Returns: liquidation origin at the LOWEST swing low
func detectBearishToBullishCHOCH(candles CandleSlice, swingHighs, swingLows []SwingPoint) *models.HTFCHOCHResult {
	if len(swingHighs) == 0 || len(swingLows) == 0 {
		return nil
	}

	// Step 1: Find the lowest swing low (extreme point in bearish move)
	lowestLow := swingLows[0]
	for _, sl := range swingLows {
		if sl.Price < lowestLow.Price {
			lowestLow = sl
		}
	}

	// Step 2: Find the FIRST swing high that formed BEFORE the lowest low
	// This is the structure high that defines the bearish trend
	var firstHighBeforeExtreme *SwingPoint
	for _, sh := range swingHighs {
		if sh.Index < lowestLow.Index {
			if firstHighBeforeExtreme == nil || sh.Index < firstHighBeforeExtreme.Index {
				shCopy := sh
				firstHighBeforeExtreme = &shCopy
			}
		}
	}

	if firstHighBeforeExtreme == nil {
		return nil
	}

	// Step 3: Check if ANY candle AFTER the extreme low closed above this swing high
	for i := lowestLow.Index + 1; i < len(candles); i++ {
		if candles[i].Close > firstHighBeforeExtreme.Price {
			// CHOCH detected! Bearish -> Bullish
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
					Index: firstHighBeforeExtreme.Index,
					Price: firstHighBeforeExtreme.Price,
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
// 2. Find the FIRST swing low that formed BEFORE this highest high (structure low)
// 3. Check if ANY candle AFTER the extreme high closed below this swing low
// 4. If yes → CHOCH detected, direction changes to BEARISH
// Returns: liquidation origin at the HIGHEST swing high
func detectBullishToBearishCHOCH(candles CandleSlice, swingHighs, swingLows []SwingPoint) *models.HTFCHOCHResult {
	if len(swingHighs) == 0 || len(swingLows) == 0 {
		return nil
	}

	// Step 1: Find the highest swing high (extreme point in bullish move)
	highestHigh := swingHighs[0]
	for _, sh := range swingHighs {
		if sh.Price > highestHigh.Price {
			highestHigh = sh
		}
	}

	// Step 2: Find the FIRST swing low that formed BEFORE the highest high
	// This is the structure low that defines the bullish trend
	var firstLowBeforeExtreme *SwingPoint
	for _, sl := range swingLows {
		if sl.Index < highestHigh.Index {
			if firstLowBeforeExtreme == nil || sl.Index < firstLowBeforeExtreme.Index {
				slCopy := sl
				firstLowBeforeExtreme = &slCopy
			}
		}
	}

	if firstLowBeforeExtreme == nil {
		return nil
	}

	// Step 3: Check if ANY candle AFTER the extreme high closed below this swing low
	for i := highestHigh.Index + 1; i < len(candles); i++ {
		if candles[i].Close < firstLowBeforeExtreme.Price {
			// CHOCH detected! Bullish -> Bearish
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
					Index: firstLowBeforeExtreme.Index,
					Price: firstLowBeforeExtreme.Price,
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

// DetectAggressiveFVGPattern detects FVG patterns after price crosses a liquidation zone.
// This is an "aggressive" entry that does NOT require CHOCH confirmation.
// Algorithm:
// 1. Check if price has crossed the liquidation zone (entered and exited)
// 2. Look for FVG formation after the zone cross
// 3. Entry at configurable % of the FVG gap
// 4. SL at the latest valid swing point before the FVG
//
// Parameters:
// - candles: price data
// - direction: trade direction based on HTF bias (long/short)
// - zoneLow, zoneHigh: liquidation zone boundaries
// - cfg: pattern configuration
// - symbol: for debug logging
func DetectAggressiveFVGPattern(
	candles CandleSlice,
	direction string,
	zoneLow, zoneHigh float64,
	cfg PatternConfig,
	symbol string,
) *PatternResult {
	if !cfg.AggressiveEntryEnabled {
		return nil
	}

	if len(candles) < 10 {
		debug(cfg, "Aggressive FVG rejected: insufficient candles", map[string]any{
			"symbol":   symbol,
			"candles":  len(candles),
			"required": 10,
		})
		return nil
	}

	// Convert direction to internal format
	var internalDir string
	var tradeDirection models.TradeDirection
	switch direction {
	case models.TradeSideLong:
		internalDir = models.DirectionBullish
		tradeDirection = models.DirectionLong
	case models.TradeSideShort:
		internalDir = models.DirectionBearish
		tradeDirection = models.DirectionShort
	default:
		internalDir = direction
		if direction == models.DirectionBullish {
			tradeDirection = models.DirectionLong
		} else {
			tradeDirection = models.DirectionShort
		}
	}

	// Step 1: Find where price crossed the liquidation zone
	// For bearish (short): price should have gone UP into resistance zone and then dropped
	// For bullish (long): price should have gone DOWN into support zone and then bounced
	zoneCrossIdx := findZoneCrossIndex(candles, zoneLow, zoneHigh, internalDir, cfg)
	if zoneCrossIdx < 0 {
		debug(cfg, "Aggressive FVG rejected: no zone cross found", map[string]any{
			"symbol":    symbol,
			"direction": internalDir,
			"zone_low":  zoneLow,
			"zone_high": zoneHigh,
		})
		return nil
	}

	debug(cfg, "Aggressive FVG: zone cross detected", map[string]any{
		"symbol":         symbol,
		"zone_cross_idx": zoneCrossIdx,
		"direction":      internalDir,
		"zone_low":       zoneLow,
		"zone_high":      zoneHigh,
	})

	// Step 2: Look for FVG formation AFTER the zone cross
	// Use the aggressive-specific FVG config
	fvgConfig := FVGConfig{
		MinGapATRPct: cfg.AggressiveMinGapATRPct,
		ATRPeriod:    20,
	}

	// Only search for FVGs after the zone cross, within the lookback limit
	searchStart := zoneCrossIdx
	searchEnd := len(candles)
	if cfg.AggressiveMaxLookback > 0 && searchEnd-searchStart > cfg.AggressiveMaxLookback {
		searchEnd = searchStart + cfg.AggressiveMaxLookback
	}

	if searchEnd > len(candles) {
		searchEnd = len(candles)
	}

	// Get candles from zone cross onwards
	if searchStart >= len(candles)-3 {
		debug(cfg, "Aggressive FVG rejected: not enough candles after zone cross", map[string]any{
			"symbol":       symbol,
			"zone_cross":   zoneCrossIdx,
			"total":        len(candles),
			"search_start": searchStart,
		})
		return nil
	}

	searchCandles := candles[searchStart:searchEnd]
	if len(searchCandles) < 3 {
		return nil
	}

	// Find FVGs in the search range
	fvgZones := FindFairValueGaps(searchCandles, internalDir, fvgConfig)
	if len(fvgZones) == 0 {
		debug(cfg, "Aggressive FVG rejected: no FVG found after zone cross", map[string]any{
			"symbol":       symbol,
			"search_start": searchStart,
			"search_end":   searchEnd,
			"direction":    internalDir,
		})
		return nil
	}

	// Filter FVGs by direction
	fvgZones = FilterFVGByDirection(fvgZones, internalDir)
	if len(fvgZones) == 0 {
		debug(cfg, "Aggressive FVG rejected: no FVG matching direction", map[string]any{
			"symbol":    symbol,
			"direction": internalDir,
		})
		return nil
	}

	// Select FVG based on strategy
	var selectedFVG *FVGZone
	if cfg.AggressiveSelectionStrategy == "first" {
		selectedFVG = &fvgZones[0]
	} else {
		selectedFVG = &fvgZones[len(fvgZones)-1]
	}

	// Step 3: Calculate entry price at configured % of FVG gap
	entryLevelPct := cfg.AggressiveEntryLevelPct
	entryPrice := selectedFVG.GapBottom + (selectedFVG.GapTop-selectedFVG.GapBottom)*entryLevelPct

	// Step 4: Calculate SL using the latest valid swing point before the FVG
	// Adjust FVG index to be relative to original candles array
	fvgIdxInOriginal := searchStart + selectedFVG.FVGCandleIdx
	beforeIdx := fvgIdxInOriginal - 1
	if beforeIdx < cfg.CHOCHSwingLookback {
		beforeIdx = cfg.CHOCHSwingLookback
	}

	var slPrice float64
	buffer := cfg.SLBufferPercent

	switch tradeDirection {
	case models.DirectionLong:
		// For long: find latest swing LOW that is BELOW entry price
		swing, found := findLatestValidSwingLowForSL(candles, beforeIdx, cfg.CHOCHSwingLookback, entryPrice)
		if !found {
			debug(cfg, "Aggressive FVG rejected: no valid swing low for SL", map[string]any{
				"symbol":      symbol,
				"entry_price": entryPrice,
				"before_idx":  beforeIdx,
			})
			return nil
		}
		slPrice = swing.Price * (1 - buffer)
	case models.DirectionShort:
		// For short: find latest swing HIGH that is ABOVE entry price
		swing, found := findLatestValidSwingHighForSL(candles, beforeIdx, cfg.CHOCHSwingLookback, entryPrice)
		if !found {
			debug(cfg, "Aggressive FVG rejected: no valid swing high for SL", map[string]any{
				"symbol":      symbol,
				"entry_price": entryPrice,
				"before_idx":  beforeIdx,
			})
			return nil
		}
		slPrice = swing.Price * (1 + buffer)
	}

	// Get the FVG candle (in original array)
	fvgCandle := &candles[fvgIdxInOriginal]

	debug(cfg, "✅ Aggressive FVG pattern detected", map[string]any{
		"symbol":      symbol,
		"direction":   tradeDirection,
		"entry_price": entryPrice,
		"sl_price":    slPrice,
		"gap_top":     selectedFVG.GapTop,
		"gap_bottom":  selectedFVG.GapBottom,
		"fvg_idx":     fvgIdxInOriginal,
		"zone_cross":  zoneCrossIdx,
	})

	return &PatternResult{
		Direction:      tradeDirection,
		PatternType:    PatternAggressiveFVG,
		PatternSLPrice: slPrice,
		PatternCandle:  fvgCandle,
		EntryPrice:     entryPrice,
		StructureHigh:  selectedFVG.GapTop,
		StructureLow:   selectedFVG.GapBottom,
	}
}

// findZoneCrossIndex finds the candle index where price crossed the liquidation zone.
// For bearish: price went UP into resistance and then dropped (looking for short entry)
// For bullish: price went DOWN into support and then bounced (looking for long entry)
func findZoneCrossIndex(candles CandleSlice, zoneLow, zoneHigh float64, direction string, cfg PatternConfig) int {
	if len(candles) < 5 {
		return -1
	}

	// Look for zone cross in recent candles (not too old)
	maxLookback := cfg.AggressiveMaxLookback
	if maxLookback <= 0 {
		maxLookback = 50
	}

	startIdx := len(candles) - maxLookback
	if startIdx < 0 {
		startIdx = 0
	}

	switch direction {
	case models.DirectionBearish:
		// For bearish/short: look for price that touched/crossed resistance zone from below
		// and then started moving down
		for i := startIdx; i < len(candles)-2; i++ {
			candle := &candles[i]
			// Check if candle touched or crossed into the resistance zone
			if candle.High >= zoneLow {
				// Check if subsequent candles show rejection (price moving down)
				nextCandle := &candles[i+1]
				if nextCandle.Close < candle.Close && nextCandle.Close < zoneHigh {
					return i
				}
			}
		}

	case models.DirectionBullish:
		// For bullish/long: look for price that touched/crossed support zone from above
		// and then started moving up
		for i := startIdx; i < len(candles)-2; i++ {
			candle := &candles[i]
			// Check if candle touched or crossed into the support zone
			if candle.Low <= zoneHigh {
				// Check if subsequent candles show rejection (price moving up)
				nextCandle := &candles[i+1]
				if nextCandle.Close > candle.Close && nextCandle.Close > zoneLow {
					return i
				}
			}
		}
	}

	return -1
}
