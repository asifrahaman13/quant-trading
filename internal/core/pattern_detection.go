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
	PatternCHOCH          = models.PatternCHOCH
	PatternOrderBlock     = models.PatternOrderBlock
	PatternFVG            = models.PatternFVG
	PatternSwingPoint     = models.PatternSwingPoint
	PatternBreakoutCandle = models.PatternBreakoutCandle
	PatternDisplacement   = models.PatternDisplacement
	PatternSMCBlindLimit  = models.PatternSMCBlindLimit
	PatternTouchAndGo     = models.PatternTouchAndGo
)

// Trade direction constants - re-exported from models for backward compatibility
const (
	DirectionLong  = models.DirectionLong
	DirectionShort = models.DirectionShort
)

// DefaultPatternConfig returns the default pattern configuration.
func DefaultPatternConfig() PatternConfig {
	return PatternConfig{
		// CHOCH (Change of Character) - Mandatory confirmation for SMC
		CHOCHEnabled:                     true,
		CHOCHTimeframe:                   "5m",
		CHOCHCandles:                     50,
		CHOCHAnalysisCandles:             25,
		CHOCHSwingLookback:               2,
		CHOCHRequireLiquidationZoneTouch: true,

		// CHOCH Age Validation default
		CHOCHMaxAgeCandles: 5, // Default 5 candles max age - fresh setups only

		// CHOCH Break Confirmation defaults
		CHOCHConfirmationEnabled:       true, // Enable additional confirmation after break candle
		CHOCHConfirmationLookback:      5,    // Check confirmation in next 5 candles after break
		CHOCHConfirmationRequiredCount: 3,    // At least 3 candles must respect the broken level

		// SMC Order Block defaults (Pure SMC - Entry Tool)
		OrderBlockEnabled:                     true,
		OrderBlockRequireLiquidationZoneTouch: false, // Will be overridden from config
		OrderBlockMinCandles:                  3,     // Minimum 3 candles for order block
		OrderBlockMaxAgeCandles:               50,    // Maximum 50 candles age
		OrderBlockValidation:                  true,  // Enable quality validation
		OrderBlockEntryLevelPct:               0.50,  // 50% mitigation level (SMC standard)
		OrderBlockMinStrength:                 0.3,   // Minimum strength requirement

		// SMC FVG defaults (Pure SMC - Alternative Entry Tool)
		FVGEnabled:                     false,  // Disabled by default (choose OB or FVG)
		FVGRequireLiquidationZoneTouch: false,  // Will be overridden from config
		FVGEntryLevelPct:               0.10,   // 10% entry level for higher fill rate (was 50% hardcoded)
		FVGSelectionStrategy:           "last", // Default to newest FVG selection

		// SMC Touch and Go defaults (Pure SMC - Tap Pattern)
		TouchAndGoEnabled:         false, // Disabled by default
		TouchAndGoLookback:        4,     // Look back 4 candles for tap
		TouchAndGoMinWickPct:      0.3,   // Minimum 30% wick for valid tap
		TouchAndGoRespectLookback: 10,    // 10 candles before tap must respect zone

		LiquidityInvalidation: DefaultLiquidityInvalidationConfig(),

		// Risk Management defaults
		SLBufferPercent: 0.002, // 0.2% buffer - will be overridden from config

		DebugLog: nil,
	}
}

func debug(cfg PatternConfig, msg string, fields map[string]any) {
	if cfg.DebugLog == nil {
		return
	}
	cfg.DebugLog(msg, fields)
}

// DetectSwingPointPattern - DISABLED for pure SMC (dead code removed)

// Swing point helper functions - DISABLED for pure SMC (dead code removed)

// DetectBreakoutCandlePattern - DISABLED for pure SMC (dead code removed)

// Breakout candle helper functions - DISABLED for pure SMC (dead code removed)

// DetectDisplacementEntry - DISABLED for pure SMC (dead code removed)

// Displacement pattern structures and helpers - DISABLED for pure SMC (dead code removed)

// DetectSMCBlindLimitPattern - DISABLED for pure SMC (dead code removed)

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

	// Use LatestSwingPrice for entry/SL (tighter risk), fallback to ProtectedSwing if not set
	slPrice := chochResult.LatestSwingPrice
	if slPrice == 0 {
		slPrice = chochResult.ProtectedSwing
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

// validateCHOCHConfirmation checks if subsequent candles after the break respect the broken level
// This provides additional confirmation that the CHOCH is valid and not a false break
func validateCHOCHConfirmation(candles CandleSlice, breakIdx int, brokenLevel float64, htfDirection string, cfg PatternConfig, symbol string) bool {
	// Check if we have enough candles after the break for confirmation
	candlesAfterBreak := len(candles) - breakIdx - 1
	if candlesAfterBreak < 1 {
		debug(cfg, "No candles available after break for confirmation", map[string]any{
			"symbol":              symbol,
			"break_idx":           breakIdx,
			"total_candles":       len(candles),
			"candles_after_break": candlesAfterBreak,
		})
		return true // If no candles to check, pass by default
	}

	// Determine the range of candles to check for confirmation
	maxLookback := min(cfg.CHOCHConfirmationLookback, candlesAfterBreak)
	confirmationStartIdx := breakIdx + 1
	confirmationEndIdx := min(confirmationStartIdx+maxLookback, len(candles))

	var respectingCount = 0
	var violatingCandles []int

	// Check each candle after the break
	for i := confirmationStartIdx; i < confirmationEndIdx; i++ {
		candle := candles[i]
		var respectsLevel bool

		if htfDirection == models.DirectionBullish {
			// For bullish CHOCH (break above), subsequent candles should NOT close below the broken level
			respectsLevel = candle.Close >= brokenLevel
		} else {
			// For bearish CHOCH (break below), subsequent candles should NOT close above the broken level
			respectsLevel = candle.Close <= brokenLevel
		}

		if respectsLevel {
			respectingCount++
		} else {
			violatingCandles = append(violatingCandles, i)
		}
	}

	candlesChecked := confirmationEndIdx - confirmationStartIdx
	confirmationPassed := respectingCount >= cfg.CHOCHConfirmationRequiredCount

	debug(cfg, "CHOCH Confirmation Analysis", map[string]any{
		"symbol":              symbol,
		"htf_direction":       htfDirection,
		"break_idx":           breakIdx,
		"broken_level":        brokenLevel,
		"candles_checked":     candlesChecked,
		"respecting_count":    respectingCount,
		"required_count":      cfg.CHOCHConfirmationRequiredCount,
		"violating_candles":   violatingCandles,
		"confirmation_passed": confirmationPassed,
	})

	return confirmationPassed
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
				// Check confirmation: analyze candles after the break to ensure they respect the broken level
				confirmationPassed = validateCHOCHConfirmation(candles, firstBreakIdx, targetSwingPoint.Price, htfDirection, cfg, symbol)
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
			// For bullish: find latest swing LOW before break (for long entry SL)
			// For bearish: find latest swing HIGH before break (for short entry SL)
			if htfDirection == models.DirectionBullish {
				latestSwing, found := findLatestSwingLowBeforeOrAt(candles, firstBreakIdx, cfg.CHOCHSwingLookback)
				if found {
					result.LatestSwingPrice = latestSwing.Price
					result.LatestSwingIndex = latestSwing.Index
					debug(cfg, "✅ Found LATEST swing LOW before break candle", map[string]any{
						"symbol":              symbol,
						"latest_swing_price":  latestSwing.Price,
						"latest_swing_index":  latestSwing.Index,
						"extreme_swing_price": extremeSwingPoint.Price,
						"break_candle_idx":    firstBreakIdx,
					})
				} else {
					// Fallback to extreme swing if no latest found
					result.LatestSwingPrice = extremeSwingPoint.Price
					result.LatestSwingIndex = extremeSwingPoint.Index
					debug(cfg, "⚠️ No latest swing LOW found, using extreme swing", map[string]any{
						"symbol":              symbol,
						"extreme_swing_price": extremeSwingPoint.Price,
					})
				}
			} else {
				latestSwing, found := findLatestSwingHighBeforeOrAt(candles, firstBreakIdx, cfg.CHOCHSwingLookback)
				if found {
					result.LatestSwingPrice = latestSwing.Price
					result.LatestSwingIndex = latestSwing.Index
					debug(cfg, "✅ Found LATEST swing HIGH before break candle", map[string]any{
						"symbol":              symbol,
						"latest_swing_price":  latestSwing.Price,
						"latest_swing_index":  latestSwing.Index,
						"extreme_swing_price": extremeSwingPoint.Price,
						"break_candle_idx":    firstBreakIdx,
					})
				} else {
					// Fallback to extreme swing if no latest found
					result.LatestSwingPrice = extremeSwingPoint.Price
					result.LatestSwingIndex = extremeSwingPoint.Index
					debug(cfg, "⚠️ No latest swing HIGH found, using extreme swing", map[string]any{
						"symbol":              symbol,
						"extreme_swing_price": extremeSwingPoint.Price,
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

// findLowestSwingPoint finds the LOWEST swing point within the specified range
func findLowestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool) {
	var lowestSwing SwingPoint
	var foundAny bool

	for i := startIdx + lookback; i < endIdx-lookback; i++ {
		current := candles[i]
		isSwingLow := true

		// Check if current candle is lower than surrounding candles
		for j := i - lookback; j <= i+lookback; j++ {
			if j == i || j < 0 || j >= len(candles) {
				continue
			}
			if current.Low > candles[j].Low {
				isSwingLow = false
				break
			}
		}

		if isSwingLow {
			if !foundAny || current.Low < lowestSwing.Price {
				lowestSwing = SwingPoint{Index: i, Price: current.Low}
				foundAny = true
			}
		}
	}

	return lowestSwing, foundAny
}

// findHighestSwingPoint finds the HIGHEST swing point within the specified range
func findHighestSwingPoint(candles CandleSlice, startIdx, endIdx int, lookback int) (SwingPoint, bool) {
	var highestSwing SwingPoint
	var foundAny bool

	for i := startIdx + lookback; i < endIdx-lookback; i++ {
		current := candles[i]
		isSwingHigh := true

		// Check if current candle is higher than surrounding candles
		for j := i - lookback; j <= i+lookback; j++ {
			if j == i || j < 0 || j >= len(candles) {
				continue
			}
			if current.High < candles[j].High {
				isSwingHigh = false
				break
			}
		}

		if isSwingHigh {
			if !foundAny || current.High > highestSwing.Price {
				highestSwing = SwingPoint{Index: i, Price: current.High}
				foundAny = true
			}
		}
	}

	return highestSwing, foundAny
}

// findFirstSwingHighPriorTo finds the FIRST swing high PRIOR to the given index
func findFirstSwingHighPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool) {
	// Look backwards from beforeIdx to find the first swing high
	// We need at least 'lookback' candles on both sides for proper swing validation
	for i := beforeIdx - 1; i >= lookback; i-- {
		// Skip if we don't have enough candles on both sides for validation
		if i-lookback < 0 || i+lookback >= len(candles) {
			continue
		}

		current := candles[i]
		isSwingHigh := true

		// Check if current candle is higher than surrounding candles
		for j := i - lookback; j <= i+lookback; j++ {
			if j == i {
				continue
			}
			if current.High < candles[j].High {
				isSwingHigh = false
				break
			}
		}

		if isSwingHigh {
			return SwingPoint{Index: i, Price: current.High}, true
		}
	}

	return SwingPoint{}, false
}

// findFirstSwingLowPriorTo finds the FIRST swing low PRIOR to the given index
func findFirstSwingLowPriorTo(candles CandleSlice, beforeIdx int, lookback int) (SwingPoint, bool) {
	// Look backwards from beforeIdx to find the first swing low
	// We need at least 'lookback' candles on both sides for proper swing validation
	for i := beforeIdx - 1; i >= lookback; i-- {
		// Skip if we don't have enough candles on both sides for validation
		if i-lookback < 0 || i+lookback >= len(candles) {
			continue
		}

		current := candles[i]
		isSwingLow := true

		// Check if current candle is lower than surrounding candles
		for j := i - lookback; j <= i+lookback; j++ {
			if j == i {
				continue
			}
			if current.Low > candles[j].Low {
				isSwingLow = false
				break
			}
		}

		if isSwingLow {
			return SwingPoint{Index: i, Price: current.Low}, true
		}
	}

	return SwingPoint{}, false
}

// findLatestSwingHighBeforeOrAt finds the most recent swing high at or before the given index
// Used to find the latest swing high for tighter entry/SL in bearish market
func findLatestSwingHighBeforeOrAt(candles CandleSlice, beforeOrAtIdx int, lookback int) (SwingPoint, bool) {
	// Look backwards from beforeOrAtIdx to find the most recent swing high
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i-lookback < 0 || i+lookback >= len(candles) {
			continue
		}

		current := candles[i]
		isSwingHigh := true

		for j := i - lookback; j <= i+lookback; j++ {
			if j == i {
				continue
			}
			if current.High < candles[j].High {
				isSwingHigh = false
				break
			}
		}

		if isSwingHigh {
			return SwingPoint{Index: i, Price: current.High}, true
		}
	}

	return SwingPoint{}, false
}

// findLatestSwingLowBeforeOrAt finds the most recent swing low at or before the given index
// Used to find the latest swing low for tighter entry/SL in bullish market
func findLatestSwingLowBeforeOrAt(candles CandleSlice, beforeOrAtIdx int, lookback int) (SwingPoint, bool) {
	// Look backwards from beforeOrAtIdx to find the most recent swing low
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i-lookback < 0 || i+lookback >= len(candles) {
			continue
		}

		current := candles[i]
		isSwingLow := true

		for j := i - lookback; j <= i+lookback; j++ {
			if j == i {
				continue
			}
			if current.Low > candles[j].Low {
				isSwingLow = false
				break
			}
		}

		if isSwingLow {
			return SwingPoint{Index: i, Price: current.Low}, true
		}
	}

	return SwingPoint{}, false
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

// findSwingPointsForCHOCH finds swing points optimized for CHOCH analysis
func findSwingPointsForCHOCH(candles CandleSlice, isHigh bool, lookback int) []SwingPoint {
	var swings []SwingPoint

	// Use configurable lookback, but ensure it's reasonable for the dataset
	if lookback > len(candles)/8 {
		lookback = maxInt(1, len(candles)/8)
	}

	for i := lookback; i < len(candles)-lookback; i++ {
		current := candles[i]
		isSwing := true

		// Check if current candle is higher/lower than surrounding candles
		for j := i - lookback; j <= i+lookback; j++ {
			if j == i {
				continue
			}

			if isHigh {
				// For swing high: current should be highest
				if current.High < candles[j].High {
					isSwing = false
					break
				}
			} else {
				// For swing low: current should be lowest
				if current.Low > candles[j].Low {
					isSwing = false
					break
				}
			}
		}

		if isSwing {
			price := current.High
			if !isHigh {
				price = current.Low
			}

			swings = append(swings, SwingPoint{
				Index: i,
				Price: price,
			})
		}
	}

	return swings
}

// DetectTouchAndGoPattern detects SMC Tap and Go patterns with confirmation
// First candle: Price taps into liquidation zone with a wick but closes back in trend direction
// Second candle: Must respect the zone (not re-enter it)
// Entry: Middle of the confirmation (second) candle
func DetectTouchAndGoPattern(
	candles CandleSlice,
	direction TradeDirection,
	poiLow, poiHigh float64,
	cfg PatternConfig,
) *PatternResult {
	if !cfg.TouchAndGoEnabled {
		return nil
	}

	debug(cfg, "Touch and Go pattern detection started", map[string]any{
		"direction":        string(direction),
		"zone_low":         poiLow,
		"zone_high":        poiHigh,
		"lookback":         cfg.TouchAndGoLookback,
		"min_wick":         cfg.TouchAndGoMinWickPct,
		"respect_lookback": cfg.TouchAndGoRespectLookback,
	})

	if len(candles) < cfg.TouchAndGoLookback+cfg.TouchAndGoRespectLookback+2 {
		debug(cfg, "Touch and Go rejected: insufficient candles", map[string]any{
			"available": len(candles),
			"required":  cfg.TouchAndGoLookback + cfg.TouchAndGoRespectLookback + 2,
		})
		return nil
	}

	// Look for tap pattern in recent candles (leave room for confirmation candle)
	for i := len(candles) - cfg.TouchAndGoLookback - 1; i < len(candles)-1; i++ {
		tapCandle := &candles[i]
		confirmCandle := &candles[i+1]

		// First validate that N candles before tap respected the zone
		respectStartIdx := i - cfg.TouchAndGoRespectLookback
		if respectStartIdx < 0 {
			continue // Not enough candles for respect validation
		}

		zoneRespected := true
		switch direction {
		case DirectionLong:
			// For bullish: N candles before tap must have lows above liquidation zone
			for j := respectStartIdx; j < i; j++ {
				if candles[j].Low <= poiHigh {
					zoneRespected = false
					debug(cfg, "Zone respect validation failed (bullish)", map[string]any{
						"tap_candle_idx":   i,
						"violating_candle": j,
						"candle_low":       candles[j].Low,
						"zone_high":        poiHigh,
						"respect_lookback": cfg.TouchAndGoRespectLookback,
					})
					break
				}
			}
		case DirectionShort:
			// For bearish: N candles before tap must have highs below liquidation zone
			for j := respectStartIdx; j < i; j++ {
				if candles[j].High >= poiLow {
					zoneRespected = false
					debug(cfg, "Zone respect validation failed (bearish)", map[string]any{
						"tap_candle_idx":   i,
						"violating_candle": j,
						"candle_high":      candles[j].High,
						"zone_low":         poiLow,
						"respect_lookback": cfg.TouchAndGoRespectLookback,
					})
					break
				}
			}
		}

		if !zoneRespected {
			continue // Skip this tap candle, zone wasn't respected
		}
		// Calculate wick percentages for tap candle
		totalRange := tapCandle.High - tapCandle.Low
		if totalRange == 0 {
			continue
		}

		var upperWickPct, lowerWickPct float64
		if tapCandle.Close >= tapCandle.Open {
			// Bullish candle
			upperWickPct = (tapCandle.High - tapCandle.Close) / totalRange
			lowerWickPct = (tapCandle.Open - tapCandle.Low) / totalRange
		} else {
			// Bearish candle
			upperWickPct = (tapCandle.High - tapCandle.Open) / totalRange
			lowerWickPct = (tapCandle.Close - tapCandle.Low) / totalRange
		}

		var validPattern bool
		var entryPrice float64

		switch direction {
		case DirectionLong:
			// Bullish tap and go with confirmation:
			// 1. First candle: Lower wick taps into support zone, but closes above zone
			// 2. Second candle: Low must be above the liquidation zone (respects it)
			if lowerWickPct >= cfg.TouchAndGoMinWickPct &&
				tapCandle.Low <= poiHigh && tapCandle.Low >= poiLow && // Wick touches zone
				tapCandle.Close > poiHigh && // Close above zone (rejection)
				confirmCandle.Low > poiHigh { // Confirmation: next candle respects zone

				validPattern = true
				entryPrice = (confirmCandle.Open + confirmCandle.Close) / 2 // Middle of confirmation candle

				debug(cfg, "Valid bullish Touch and Go with zone respect", map[string]any{
					"tap_candle_idx":     i,
					"tap_candle_low":     tapCandle.Low,
					"tap_candle_close":   tapCandle.Close,
					"confirm_candle_idx": i + 1,
					"confirm_candle_low": confirmCandle.Low,
					"zone_high":          poiHigh,
					"lower_wick_pct":     lowerWickPct * 100,
					"entry_price":        entryPrice,
					"respect_validated":  true,
					"respect_lookback":   cfg.TouchAndGoRespectLookback,
				})
			}

		case DirectionShort:
			// Bearish tap and go with confirmation:
			// 1. First candle: Upper wick taps into resistance zone, but closes below zone
			// 2. Second candle: High must be below the liquidation zone (respects it)
			if upperWickPct >= cfg.TouchAndGoMinWickPct &&
				tapCandle.High >= poiLow && tapCandle.High <= poiHigh && // Wick touches zone
				tapCandle.Close < poiLow && // Close below zone (rejection)
				confirmCandle.High < poiLow { // Confirmation: next candle respects zone

				validPattern = true
				entryPrice = (confirmCandle.Open + confirmCandle.Close) / 2 // Middle of confirmation candle

				debug(cfg, "Valid bearish Touch and Go with zone respect", map[string]any{
					"tap_candle_idx":      i,
					"tap_candle_high":     tapCandle.High,
					"tap_candle_close":    tapCandle.Close,
					"confirm_candle_idx":  i + 1,
					"confirm_candle_high": confirmCandle.High,
					"zone_low":            poiLow,
					"upper_wick_pct":      upperWickPct * 100,
					"entry_price":         entryPrice,
					"respect_validated":   true,
					"respect_lookback":    cfg.TouchAndGoRespectLookback,
				})
			}
		}

		if validPattern {
			// Calculate stop loss behind the tap (opposite side of zone)
			var slPrice float64
			if direction == DirectionLong {
				slPrice = poiLow * 0.999 // SL below support zone
			} else {
				slPrice = poiHigh * 1.001 // SL above resistance zone
			}

			return &PatternResult{
				PatternType:    PatternTouchAndGo,
				Direction:      direction,
				PatternCandle:  confirmCandle, // Use confirmation candle as pattern candle
				SwingCandle:    tapCandle,     // Store tap candle as swing candle for reference
				PatternSLPrice: slPrice,
				EntryPrice:     entryPrice,
				StructureHigh:  poiHigh,
				StructureLow:   poiLow,
			}
		}
	}

	debug(cfg, "No Touch and Go pattern found", map[string]any{
		"scanned_candles":  cfg.TouchAndGoLookback,
		"respect_lookback": cfg.TouchAndGoRespectLookback,
	})
	return nil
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
			// Calculate entry price at 50% of order block
			entryPrice := ob.Low + (ob.High-ob.Low)*cfg.OrderBlockEntryLevelPct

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
			})

			// Calculate stop loss: use CHOCH extreme swing point if available, otherwise Order Block range
			var slPrice float64
			if chochResult != nil && chochResult.HasCHOCH && chochResult.ProtectedSwing > 0 {
				// Use CHOCH extreme swing point for SL (SMC principle)
				buffer := cfg.SLBufferPercent // Use configurable buffer instead of hardcoded
				if direction == models.DirectionBullish {
					slPrice = chochResult.ProtectedSwing * (1 - buffer)
				} else {
					slPrice = chochResult.ProtectedSwing * (1 + buffer)
				}
				debug(cfg, "Order Block SL: using CHOCH extreme swing point", map[string]any{
					"direction":           direction,
					"choch_extreme_swing": chochResult.ProtectedSwing,
					"sl_price":            slPrice,
					"buffer":              buffer,
					"smc_principle":       "SL behind extreme swing, not Order Block range",
				})
			} else {
				// Fallback to Order Block range SL
				slPrice = calculateOrderBlockStopLoss(ob, direction)
				debug(cfg, "Order Block SL: using Order Block range (no CHOCH)", map[string]any{
					"direction": direction,
					"ob_high":   ob.High,
					"ob_low":    ob.Low,
					"sl_price":  slPrice,
				})
			}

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
	debug(cfg, "FVG pattern detection started", map[string]any{
		"direction": direction,
		"candles":   len(candles),
		"enabled":   cfg.FVGEnabled,
	})

	if !cfg.FVGEnabled || len(candles) < 10 {
		debug(cfg, "FVG skipped: disabled or insufficient candles", map[string]any{
			"enabled": cfg.FVGEnabled,
			"candles": len(candles),
		})
		return nil
	}

	// Convert trade direction to internal direction for FVG detection
	internalDirection := direction
	switch direction {
	case models.TradeSideLong:
		internalDirection = models.DirectionBullish
	case models.TradeSideShort:
		internalDirection = models.DirectionBearish
	}

	// Find FVGs in the specified direction
	fvgConfig := DefaultFVGConfig()
	fvgZones := FindFairValueGaps(candles, internalDirection, fvgConfig)

	debug(cfg, "FVG detection summary", map[string]any{
		"direction":      direction,
		"internal_dir":   internalDirection,
		"total_fvgs":     len(fvgZones),
		"atr_multiplier": fvgConfig.ATRMultiplier,
		"poi_low":        poiLow,
		"poi_high":       poiHigh,
	})

	if len(fvgZones) == 0 {
		debug(cfg, "FVG: no valid FVG zones found", map[string]any{
			"direction": direction,
		})
		return nil
	}

	// NEW: Filter FVGs by timing - only consider FVGs formed AFTER extreme swing point but BEFORE CHOCH break
	if chochResult != nil && chochResult.HasCHOCH {
		// Get both the extreme swing point index and CHOCH break index
		extremeSwingIdx := chochResult.SwingIndex
		chochBreakIdx := chochResult.BreakCandleIdx

		// Filter FVGs to only include those formed in the valid window
		var validFVGs []FVGZone
		for _, fvg := range fvgZones {
			// FVG must form: extremeSwingIdx <= fvgCandleIdx <= chochBreakIdx
			if fvg.FVGCandleIdx >= extremeSwingIdx && fvg.FVGCandleIdx <= chochBreakIdx {
				validFVGs = append(validFVGs, fvg)
				debug(cfg, "FVG ACCEPTED: formed in valid window (after extreme swing, before CHOCH)", map[string]any{
					"direction":         direction,
					"fvg_candle_idx":    fvg.FVGCandleIdx,
					"extreme_swing_idx": extremeSwingIdx,
					"choch_break_idx":   chochBreakIdx,
					"fvg_top":           fvg.GapTop,
					"fvg_bottom":        fvg.GapBottom,
					"smc_principle":     "FVG in momentum window - newer FVGs preferred for better entry",
				})
			} else {
				var reason string
				if fvg.FVGCandleIdx < extremeSwingIdx {
					reason = "FVG formed before extreme swing - not part of current move"
				} else {
					reason = "FVG formed after CHOCH break - momentum already lost"
				}

				debug(cfg, "FVG REJECTED: outside valid timing window", map[string]any{
					"direction":         direction,
					"fvg_candle_idx":    fvg.FVGCandleIdx,
					"extreme_swing_idx": extremeSwingIdx,
					"choch_break_idx":   chochBreakIdx,
					"fvg_top":           fvg.GapTop,
					"fvg_bottom":        fvg.GapBottom,
					"reason":            reason,
					"smc_principle":     "FVGs only valid between extreme swing and CHOCH break",
				})
			}
		}

		fvgZones = validFVGs
		if len(fvgZones) == 0 {
			debug(cfg, "FVG: all FVGs rejected - outside valid timing window", map[string]any{
				"direction":         direction,
				"extreme_swing_idx": extremeSwingIdx,
				"choch_break_idx":   chochBreakIdx,
				"smc_rule":          "FVGs must be between extreme swing and CHOCH break (newest preferred)",
			})
			return nil
		}
	}

	// Find FVG based on selection strategy (configurable: "first" for oldest, "last" for newest)
	var iterateDirection string
	var startIdx, endIdx int

	if cfg.FVGSelectionStrategy == "first" {
		// Iterate from oldest to newest (original logic)
		iterateDirection = "first_to_last"
		startIdx = 0
		endIdx = len(fvgZones)
	} else {
		// Default: iterate from newest to oldest (better entry closer to current price)
		iterateDirection = "last_to_first"
		startIdx = len(fvgZones) - 1
		endIdx = -1
	}

	debug(cfg, fmt.Sprintf("FVG selection strategy: %s (%s)", cfg.FVGSelectionStrategy, iterateDirection), map[string]any{
		"total_fvg_zones": len(fvgZones),
		"direction":       direction,
		"symbol":          symbol,
	})

	for i := startIdx; (cfg.FVGSelectionStrategy == "first" && i < endIdx) || (cfg.FVGSelectionStrategy != "first" && i > endIdx); {
		fvg := fvgZones[i]

		// Check if FVG aligns with direction
		if (internalDirection == models.DirectionBullish && fvg.FVGType != models.DirectionBullish) ||
			(internalDirection == models.DirectionBearish && fvg.FVGType != models.DirectionBearish) {
			continue
		}

		// Check if FVG overlaps with liquidation zone (any overlap, not just midpoint)
		fvgOverlaps := (fvg.GapBottom <= poiHigh && fvg.GapTop >= poiLow)

		// NEW: Enforce liquidation zone validation if required
		if cfg.FVGRequireLiquidationZoneTouch && !fvgOverlaps {
			debug(cfg, "FVG REJECTED: does not touch liquidation zone (non-negotiable)", map[string]any{
				"direction":    direction,
				"fvg_top":      fvg.GapTop,
				"fvg_bottom":   fvg.GapBottom,
				"poi_low":      poiLow,
				"poi_high":     poiHigh,
				"fvg_overlaps": fvgOverlaps,
				"selection":    "checking newest FVGs first",
			})
			continue
		}

		if fvgOverlaps {
			// Calculate entry price using configurable level of FVG (default 10% for higher fill rate)
			entryPrice := fvg.GapBottom + (fvg.GapTop-fvg.GapBottom)*cfg.FVGEntryLevelPct

			// Ensure entry price is within liquidation zone for better execution
			if entryPrice < poiLow {
				entryPrice = poiLow
			} else if entryPrice > poiHigh {
				entryPrice = poiHigh
			}

			debug(cfg, "FVG pattern detected (NEWEST/LATEST)", map[string]any{
				"direction":     direction,
				"fvg_type":      fvg.FVGType,
				"fvg_top":       fvg.GapTop,
				"fvg_bottom":    fvg.GapBottom,
				"gap_size":      fvg.GapSize,
				"entry_price":   entryPrice,
				"entry_pct":     cfg.FVGEntryLevelPct,
				"candle_idx":    fvg.FVGCandleIdx,
				"poi_low":       poiLow,
				"poi_high":      poiHigh,
				"fvg_overlaps":  true,
				"swing_low":     fvg.SwingLow,
				"swing_high":    fvg.SwingHigh,
				"smc_principle": "Using NEWEST FVG for better entry closer to current price",
			})

			// Calculate stop loss: use CHOCH extreme swing point if available, otherwise FVG range
			var slPrice float64
			if chochResult != nil && chochResult.HasCHOCH && chochResult.ProtectedSwing > 0 {
				// Use CHOCH extreme swing point for SL (SMC principle)
				buffer := cfg.SLBufferPercent // Use configurable buffer instead of hardcoded
				if direction == models.DirectionBullish {
					slPrice = chochResult.ProtectedSwing * (1 - buffer)
				} else {
					slPrice = chochResult.ProtectedSwing * (1 + buffer)
				}
				debug(cfg, "FVG SL: using CHOCH extreme swing point", map[string]any{
					"direction":           direction,
					"choch_extreme_swing": chochResult.ProtectedSwing,
					"sl_price":            slPrice,
					"buffer":              buffer,
					"smc_principle":       "SL behind extreme swing, not FVG range",
				})
			} else {
				// Fallback to FVG range SL
				slPrice = calculateFVGStopLoss(fvg, direction)
				debug(cfg, "FVG SL: using FVG range (no CHOCH)", map[string]any{
					"direction":  direction,
					"fvg_top":    fvg.GapTop,
					"fvg_bottom": fvg.GapBottom,
					"sl_price":   slPrice,
				})
			}

			return &PatternResult{
				PatternType:    PatternFVG,
				Direction:      TradeDirection(direction),
				PatternSLPrice: slPrice,
				PatternCandle:  fvg.POICandle,
				SwingCandle:    nil,
				// SMC Entry Price - from actual FVG range
				EntryPrice:    entryPrice,
				StructureHigh: fvg.GapTop,
				StructureLow:  fvg.GapBottom,
			}
		}

		// Update loop counter based on selection strategy
		if cfg.FVGSelectionStrategy == "first" {
			i++
		} else {
			i--
		}
	}

	debug(cfg, "FVG: no FVG zones overlap with liquidation zone", map[string]any{
		"direction": direction,
		"fvg_zones": len(fvgZones),
		"poi_low":   poiLow,
		"poi_high":  poiHigh,
	})

	return nil
}

func calculateFVGStopLoss(fvg FVGZone, direction string) float64 {
	// Use swing point for stop loss (SMC principle)
	buffer := 0.001 // Small 0.1% buffer beyond swing point

	if direction == models.DirectionBullish {
		// For bullish FVG, use swing low that initiated the move
		if fvg.SwingLow > 0 {
			return fvg.SwingLow * (1 - buffer)
		}
		// Fallback to gap-based SL if swing not available
		fallbackSL := fvg.GapBottom - (fvg.GapSize * 0.1)
		return fallbackSL
	} else {
		// For bearish FVG, use swing high that initiated the move
		if fvg.SwingHigh > 0 {
			return fvg.SwingHigh * (1 + buffer)
		}
		// Fallback to gap-based SL if swing not available
		fallbackSL := fvg.GapTop + (fvg.GapSize * 0.1)
		return fallbackSL
	}
}

// detectOrderBlocks identifies Order Blocks in the candle data
func detectOrderBlocks(candles CandleSlice, direction string, cfg PatternConfig) []OrderBlock {
	var orderBlocks []OrderBlock

	if len(candles) < 20 {
		return orderBlocks
	}

	// First, identify swing points for institutional context
	swingHighs := findSwingHighs(candles, 5) // 5-candle confirmation
	swingLows := findSwingLows(candles, 5)

	// Calculate ATR for displacement validation
	atr := calculateATR(candles, 14)
	if atr == 0 {
		return orderBlocks
	}

	currentIdx := len(candles) - 1

	// Scan for order blocks near swing points (SMC principle)
	switch direction {
	case models.DirectionBullish:
		// Look for Order Blocks near swing lows (where institutions accumulate)
		for _, swingLow := range swingLows {
			age := currentIdx - swingLow.Index
			if age > cfg.OrderBlockMaxAgeCandles || age < 5 {
				continue
			}

			// Find consolidation zone near swing low
			ob := findBullishOrderBlockNearSwing(candles, swingLow, atr)
			if ob != nil {
				ob.Age = age
				orderBlocks = append(orderBlocks, *ob)
			}
		}

	case models.DirectionBearish:
		// Look for Order Blocks near swing highs (where institutions distribute)
		for _, swingHigh := range swingHighs {
			age := currentIdx - swingHigh.Index
			if age > cfg.OrderBlockMaxAgeCandles || age < 5 {
				continue
			}

			// Find consolidation zone near swing high
			ob := findBearishOrderBlockNearSwing(candles, swingHigh, atr)
			if ob != nil {
				ob.Age = age
				orderBlocks = append(orderBlocks, *ob)
			}
		}
	}

	return orderBlocks
}

// SMC-Based Order Block Detection Functions

func findSwingHighs(candles CandleSlice, lookback int) []SwingPoint {
	var swingHighs []SwingPoint

	for i := lookback; i < len(candles)-lookback; i++ {
		isSwingHigh := true
		currentHigh := candles[i].High

		// Check if this is highest point in the lookback window
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && candles[j].High > currentHigh {
				isSwingHigh = false
				break
			}
		}

		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{
				Index: i,
				Price: currentHigh,
				Type:  "high",
			})
		}
	}

	return swingHighs
}

func findSwingLows(candles CandleSlice, lookback int) []SwingPoint {
	var swingLows []SwingPoint

	for i := lookback; i < len(candles)-lookback; i++ {
		isSwingLow := true
		currentLow := candles[i].Low

		// Check if this is lowest point in the lookback window
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && candles[j].Low < currentLow {
				isSwingLow = false
				break
			}
		}

		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{
				Index: i,
				Price: currentLow,
				Type:  "low",
			})
		}
	}

	return swingLows
}

func calculateATR(candles CandleSlice, period int) float64 {
	if len(candles) < period+1 {
		return 0
	}

	var trValues []float64

	for i := 1; i < len(candles); i++ {
		high := candles[i].High
		low := candles[i].Low
		prevClose := candles[i-1].Close

		tr := math.Max(high-low, math.Max(math.Abs(high-prevClose), math.Abs(low-prevClose)))
		trValues = append(trValues, tr)
	}

	// Simple moving average of TR values
	if len(trValues) < period {
		return 0
	}

	sum := 0.0
	for i := len(trValues) - period; i < len(trValues); i++ {
		sum += trValues[i]
	}

	return sum / float64(period)
}

func findBullishOrderBlockNearSwing(candles CandleSlice, swingLow SwingPoint, atr float64) *OrderBlock {
	swingIdx := swingLow.Index

	// Look for consolidation 1-3 candles around the swing low
	for searchStart := swingIdx - 2; searchStart <= swingIdx+1; searchStart++ {
		if searchStart < 0 || searchStart >= len(candles)-5 {
			continue
		}

		// Try different consolidation sizes (3-6 candles for SMC)
		for consolSize := 3; consolSize <= 6; consolSize++ {
			if searchStart+consolSize >= len(candles) {
				continue
			}

			ob := analyzeConsolidationForBullishOB(candles, searchStart, consolSize, atr)
			if ob != nil {
				return ob
			}
		}
	}

	return nil
}

func findBearishOrderBlockNearSwing(candles CandleSlice, swingHigh SwingPoint, atr float64) *OrderBlock {
	swingIdx := swingHigh.Index

	// Look for consolidation 1-3 candles around the swing high
	for searchStart := swingIdx - 2; searchStart <= swingIdx+1; searchStart++ {
		if searchStart < 0 || searchStart >= len(candles)-5 {
			continue
		}

		// Try different consolidation sizes (3-6 candles for SMC)
		for consolSize := 3; consolSize <= 6; consolSize++ {
			if searchStart+consolSize >= len(candles) {
				continue
			}

			ob := analyzeConsolidationForBearishOB(candles, searchStart, consolSize, atr)
			if ob != nil {
				return ob
			}
		}
	}

	return nil
}

func analyzeConsolidationForBullishOB(candles CandleSlice, startIdx, size int, atr float64) *OrderBlock {
	endIdx := startIdx + size - 1

	// Calculate consolidation range
	high := candles[startIdx].High
	low := candles[startIdx].Low

	for i := startIdx + 1; i <= endIdx; i++ {
		if candles[i].High > high {
			high = candles[i].High
		}
		if candles[i].Low < low {
			low = candles[i].Low
		}
	}

	consolidationRange := high - low

	// SMC Rule 1: Tight consolidation (range < 1.5x ATR)
	if consolidationRange > atr*1.5 {
		return nil
	}

	// SMC Rule 2: Check for displacement after consolidation
	if endIdx+3 >= len(candles) {
		return nil
	}

	// Look for bullish displacement in next 1-3 candles
	displacementFound := false
	for i := endIdx + 1; i <= endIdx+3 && i < len(candles); i++ {
		displacement := candles[i].Close - high
		if displacement > atr*0.8 { // Significant upward move
			displacementFound = true
			break
		}
	}

	if !displacementFound {
		return nil
	}

	// SMC Rule 3: Check for overlapping bodies (accumulation pattern)
	bodyOverlap := checkBodyOverlap(candles, startIdx, endIdx)
	if bodyOverlap < 0.6 { // At least 60% body overlap
		return nil
	}

	// Create SMC Order Block
	strength := calculateSMCOrderBlockStrength(candles, startIdx, endIdx, consolidationRange, atr, bodyOverlap)

	return &OrderBlock{
		StartIdx:  startIdx,
		EndIdx:    endIdx,
		High:      high,
		Low:       low,
		Direction: models.DirectionBullish,
		Strength:  strength,
		IsValid:   true,
	}
}

func analyzeConsolidationForBearishOB(candles CandleSlice, startIdx, size int, atr float64) *OrderBlock {
	endIdx := startIdx + size - 1

	// Calculate consolidation range
	high := candles[startIdx].High
	low := candles[startIdx].Low

	for i := startIdx + 1; i <= endIdx; i++ {
		if candles[i].High > high {
			high = candles[i].High
		}
		if candles[i].Low < low {
			low = candles[i].Low
		}
	}

	consolidationRange := high - low

	// SMC Rule 1: Tight consolidation (range < 1.5x ATR)
	if consolidationRange > atr*1.5 {
		return nil
	}

	// SMC Rule 2: Check for displacement after consolidation
	if endIdx+3 >= len(candles) {
		return nil
	}

	// Look for bearish displacement in next 1-3 candles
	displacementFound := false
	for i := endIdx + 1; i <= endIdx+3 && i < len(candles); i++ {
		displacement := low - candles[i].Close
		if displacement > atr*0.8 { // Significant downward move
			displacementFound = true
			break
		}
	}

	if !displacementFound {
		return nil
	}

	// SMC Rule 3: Check for overlapping bodies (distribution pattern)
	bodyOverlap := checkBodyOverlap(candles, startIdx, endIdx)
	if bodyOverlap < 0.6 { // At least 60% body overlap
		return nil
	}

	// Create SMC Order Block
	strength := calculateSMCOrderBlockStrength(candles, startIdx, endIdx, consolidationRange, atr, bodyOverlap)

	return &OrderBlock{
		StartIdx:  startIdx,
		EndIdx:    endIdx,
		High:      high,
		Low:       low,
		Direction: models.DirectionBearish,
		Strength:  strength,
		IsValid:   true,
	}
}

func checkBodyOverlap(candles CandleSlice, startIdx, endIdx int) float64 {
	if endIdx <= startIdx {
		return 0
	}

	// Find the overall body range
	highestClose := math.Max(candles[startIdx].Open, candles[startIdx].Close)
	lowestClose := math.Min(candles[startIdx].Open, candles[startIdx].Close)

	for i := startIdx + 1; i <= endIdx; i++ {
		candleHigh := math.Max(candles[i].Open, candles[i].Close)
		candleLow := math.Min(candles[i].Open, candles[i].Close)

		if candleHigh > highestClose {
			highestClose = candleHigh
		}
		if candleLow < lowestClose {
			lowestClose = candleLow
		}
	}

	overallBodyRange := highestClose - lowestClose
	if overallBodyRange == 0 {
		return 1.0
	}

	// Calculate actual overlapping area
	totalOverlap := 0.0
	candleCount := endIdx - startIdx + 1

	for i := startIdx; i <= endIdx; i++ {
		candleHigh := math.Max(candles[i].Open, candles[i].Close)
		candleLow := math.Min(candles[i].Open, candles[i].Close)

		// Calculate overlap with overall range
		overlapHigh := math.Min(candleHigh, highestClose)
		overlapLow := math.Max(candleLow, lowestClose)

		if overlapHigh > overlapLow {
			totalOverlap += (overlapHigh - overlapLow) / overallBodyRange
		}
	}

	return totalOverlap / float64(candleCount)
}

func calculateSMCOrderBlockStrength(candles CandleSlice, startIdx, endIdx int, consolidationRange, atr, bodyOverlap float64) float64 {
	// SMC-based strength calculation
	candleCount := float64(endIdx - startIdx + 1)

	// Factor 1: Tightness of consolidation (tighter = stronger)
	tightnessScore := 1.0 - math.Min(consolidationRange/(atr*1.5), 1.0)

	// Factor 2: Body overlap (more overlap = more accumulation/distribution)
	overlapScore := bodyOverlap

	// Factor 3: Optimal candle count (4-5 candles ideal for SMC)
	countScore := 1.0 - math.Abs(candleCount-4.0)/4.0
	if countScore < 0 {
		countScore = 0
	}

	// Factor 4: Volume analysis (if available, use body-to-wick ratio as proxy)
	volumeScore := 0.0
	for i := startIdx; i <= endIdx; i++ {
		bodySize := math.Abs(candles[i].Close - candles[i].Open)
		totalRange := candles[i].High - candles[i].Low
		if totalRange > 0 {
			volumeScore += bodySize / totalRange
		}
	}
	volumeScore = volumeScore / candleCount

	// Weighted combination (SMC emphasis on tightness and overlap)
	strength := (tightnessScore * 0.35) + (overlapScore * 0.35) + (countScore * 0.20) + (volumeScore * 0.10)

	return math.Min(strength, 1.0)
}

func isOrderBlockInZone(ob OrderBlock, poiLow, poiHigh float64) bool {
	// Order Block must have at least SOME part inside the liquidation zone
	// This ensures the Order Block's origin is from within the zone
	return ob.Low <= poiHigh && ob.High >= poiLow
}

func calculateOrderBlockStopLoss(ob OrderBlock, direction string) float64 {
	// Place stop loss behind the order block with small buffer
	buffer := (ob.High - ob.Low) * 0.05 // 5% buffer

	if direction == models.DirectionBullish {
		return ob.Low - buffer
	} else {
		return ob.High + buffer
	}
}

// HTFCHOCHConfig holds configuration for Higher Timeframe CHOCH detection
type HTFCHOCHConfig struct {
	SwingLookback int // Lookback for swing point detection (default: 5 for 4H)
	MinSwings     int // Minimum swings required (default: 3)
}

// DefaultHTFCHOCHConfig returns default configuration for 4H CHOCH detection
func DefaultHTFCHOCHConfig() HTFCHOCHConfig {
	return HTFCHOCHConfig{
		SwingLookback: 5,
		MinSwings:     3,
	}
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

	// Get the current (last) candle for break detection
	currentCandle := candles[len(candles)-1]

	switch currentDirection {
	case models.DirectionBearish:
		// In bearish market, look for bullish CHOCH (break above swing high)
		return detectBearishToBullishCHOCH(candles, swingHighs, swingLows, currentCandle)

	case models.DirectionBullish:
		// In bullish market, look for bearish CHOCH (break below swing low)
		return detectBullishToBearishCHOCH(candles, swingHighs, swingLows, currentCandle)
	}

	return nil
}

// findRawSwingPoints finds all swing points without any filtering
func findRawSwingPoints(candles CandleSlice, lookback int) (swingHighs, swingLows []SwingPoint) {
	n := len(candles)
	if n < lookback*2+1 {
		return nil, nil
	}

	for i := lookback; i < n-lookback; i++ {
		currentHigh := candles[i].High
		currentLow := candles[i].Low

		// Check for swing high
		isSwingHigh := true
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && currentHigh <= candles[j].High {
				isSwingHigh = false
				break
			}
		}
		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{Index: i, Price: currentHigh, Type: "high"})
		}

		// Check for swing low
		isSwingLow := true
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && currentLow >= candles[j].Low {
				isSwingLow = false
				break
			}
		}
		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{Index: i, Price: currentLow, Type: "low"})
		}
	}

	return swingHighs, swingLows
}

// detectBearishToBullishCHOCH detects CHOCH from bearish to bullish
// Algorithm:
// 1. Find the LOWEST swing low (extreme point of bearish move)
// 2. Find the FIRST swing high that formed BEFORE this lowest low (structure high)
// 3. Check if ANY candle AFTER the extreme low closed above this swing high
// 4. If yes → CHOCH detected, direction changes to BULLISH
// Returns: liquidation origin at the LOWEST swing low
func detectBearishToBullishCHOCH(candles CandleSlice, swingHighs, swingLows []SwingPoint, currentCandle Candle) *models.HTFCHOCHResult {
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
func detectBullishToBearishCHOCH(candles CandleSlice, swingHighs, swingLows []SwingPoint, currentCandle Candle) *models.HTFCHOCHResult {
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
