package core

import (
	"fmt"
	"math"
	"time"
)

// PatternType represents the type of trading pattern.
type PatternType string

const (
	// Pure SMC Patterns Only
	PatternCHOCH          PatternType = "choch"           // MANDATORY: Change of Character (Confirmation)
	PatternOrderBlock     PatternType = "order_block"     // OPTIONAL: Order Block Entry Tool
	PatternFVG            PatternType = "fvg"             // OPTIONAL: Fair Value Gap Entry Tool (Alternative to Order Block)
	
	// Legacy patterns - ALL DISABLED for pure SMC
	PatternSwingPoint     PatternType = "swing_point"     // DISABLED
	PatternBreakoutCandle PatternType = "breakout_candle" // DISABLED
	PatternDisplacement   PatternType = "displacement"    // DISABLED
	PatternSMCBlindLimit  PatternType = "smc_blind_limit" // DISABLED
	PatternTouchAndGo     PatternType = "touch_and_go"    // DISABLED
)

// TradeDirection represents trade direction.
type TradeDirection string

const (
	DirectionLong  TradeDirection = "long"
	DirectionShort TradeDirection = "short"
)

// PatternResult holds the result of pattern detection.
type PatternResult struct {
	Direction       TradeDirection
	PatternType     PatternType
	PatternSLPrice  float64
	PatternCandle   *Candle
	SwingCandle     *Candle
	// SMC Entry Price - calculated from actual structure (Order Block or FVG range)
	EntryPrice      float64
	StructureHigh   float64  // High of the detected structure (Order Block or FVG)
	StructureLow    float64  // Low of the detected structure (Order Block or FVG)
}

// PatternConfig holds configuration for pattern detection.
type PatternConfig struct {
	// CHOCH (Change of Character) Entry - ENABLED
	CHOCHEnabled         bool
	CHOCHTimeframe       string
	CHOCHCandles         int
	CHOCHAnalysisCandles int
	CHOCHSwingLookback   int
	// If enabled, require the break candle to touch (overlap) the liquidation zone
	CHOCHRequireLiquidationZoneTouch bool
	// If enabled, use CHOCH break candle as direct entry (no need for OB/FVG)
	CHOCHAsDirectEntry               bool

	// SMC Order Block Entry - ENABLED
	OrderBlockEnabled        bool
	OrderBlockMinCandles     int     // Minimum candles for valid order block (3+ candles)
	OrderBlockMaxAgeCandles  int     // Maximum age of order block in candles
	OrderBlockValidation     bool    // Enable order block quality validation
	OrderBlockEntryLevelPct  float64 // Entry level within order block (0.5 = 50% mitigation)
	OrderBlockMinStrength    float64 // Minimum strength score for valid order block

	// SMC Fair Value Gap Entry - ALTERNATIVE
	FVGEnabled               bool    // Enable FVG pattern detection

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidation LiquidityInvalidationConfig

	// Optional debug hook (for detailed Service C logs).
	// When set, core pattern detection can emit reason-level debug info
	// (e.g., why a breakout candle was invalidated).
	DebugLog func(msg string, fields map[string]any)
}

// DefaultPatternConfig returns the default pattern configuration.
func DefaultPatternConfig() PatternConfig {
	return PatternConfig{
		// CHOCH (Change of Character) - Mandatory confirmation for SMC
		CHOCHEnabled:                            true,
		CHOCHTimeframe:                          "5m",
		CHOCHCandles:                            50,
		CHOCHAnalysisCandles:                    25,
		CHOCHSwingLookback:                      2,
		CHOCHRequireLiquidationZoneTouch:        true,

		// SMC Order Block defaults (Pure SMC - Entry Tool)
		OrderBlockEnabled:        true,
		OrderBlockMinCandles:     3,      // Minimum 3 candles for order block
		OrderBlockMaxAgeCandles:  50,     // Maximum 50 candles age
		OrderBlockValidation:     true,   // Enable quality validation
		OrderBlockEntryLevelPct:  0.50,   // 50% mitigation level (SMC standard)
		OrderBlockMinStrength:    0.3,    // Minimum strength requirement

		// SMC FVG defaults (Pure SMC - Alternative Entry Tool)
		FVGEnabled:               false,   // Disabled by default (choose OB or FVG)

		LiquidityInvalidation:                   DefaultLiquidityInvalidationConfig(),
		DebugLog:                                nil,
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

// MarketStructure represents current market structure state for CHOCH analysis
type MarketStructure struct {
	Direction      string  // "bullish", "bearish", "ranged"
	ProtectedSwing float64 // The swing that needs to be broken for CHOCH
	SwingIndex     int     // Index of the protected swing candle
}

// CHOCHResult represents the result of CHOCH detection
type CHOCHResult struct {
	HasCHOCH       bool
	PrevStructure  string
	NewStructure   string
	ProtectedSwing float64
	BreakPrice     float64
	BreakCandleIdx int
}

// DetectCHOCHPattern detects Change of Character (CHOCH) pattern.
// This pattern identifies when market structure shifts on lower timeframe and aligns with HTF direction.
// It uses precise market structure analysis with protected swing levels.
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

	// First detect current market structure
	structure := DetermineCurrentStructureDetailed(closedCandles, cfg.CHOCHSwingLookback)

	// Check for NORMAL ALIGNMENT first (structure already aligned with HTF)
	if structure.Direction != "ranged" && structure.Direction == htfDirection {
		// For normal alignment, use the most recent candle as the "pattern candle"
		latestCandle := &closedCandles[len(closedCandles)-1]
		
		// ✅ ZONE VALIDATION: Latest candle must overlap with liquidation zone
		if !(latestCandle.Low <= poiHigh && latestCandle.High >= poiLow) {
			debug(cfg, "Normal Alignment rejected: latest candle not in liquidation zone", map[string]any{
				"structure_direction": structure.Direction,
				"htf_direction":       htfDirection,
				"candle_low":          latestCandle.Low,
				"candle_high":         latestCandle.High,
				"zone_low":            poiLow,
				"zone_high":           poiHigh,
				"candle_time":         latestCandle.Timestamp.Format(time.RFC3339),
			})
			return nil
		}

		debug(cfg, "NORMAL ALIGNMENT detected", map[string]any{
			"structure_direction": structure.Direction,
			"htf_direction":       htfDirection,
			"protected_swing":     structure.ProtectedSwing,
			"candle_in_zone":      true,
		})

		// Convert string direction to TradeDirection
		var tradeDir TradeDirection
		if structure.Direction == "bullish" {
			tradeDir = DirectionLong
		} else {
			tradeDir = DirectionShort
		}

		debug(cfg, "✅ NORMAL ALIGNMENT SIGNAL", map[string]any{
			"signal_type": "ALIGNMENT_TRADING_SIGNAL",
			"direction":   structure.Direction,
		})

		return &PatternResult{
			PatternType:    PatternCHOCH,
			Direction:      tradeDir,
			PatternCandle:  latestCandle,
			SwingCandle:    nil,                      // Normal alignment doesn't use swing candle reference
			PatternSLPrice: structure.ProtectedSwing, // Use protected swing for behind_candle SL
			// SMC Entry Price - from CHOCH candle body midpoint
			EntryPrice:     (latestCandle.Open + latestCandle.Close) / 2,
			StructureHigh:  math.Max(latestCandle.Open, latestCandle.Close),
			StructureLow:   math.Min(latestCandle.Open, latestCandle.Close),
		}
	}

	// If not already aligned, proceed with CHOCH (structure change) detection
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

	// Validate that the break candle is within the liquidation zone (if enabled)
	if cfg.CHOCHRequireLiquidationZoneTouch && poiHigh > poiLow {
		breakCandle := &closedCandles[chochResult.BreakCandleIdx]
		if !(breakCandle.Low <= poiHigh && breakCandle.High >= poiLow) {
			debug(cfg, "CHOCH rejected: break candle not within liquidation zone", map[string]any{
				"break_candle_low":  breakCandle.Low,
				"break_candle_high": breakCandle.High,
				"zone_low":          poiLow,
				"zone_high":         poiHigh,
				"break_candle_idx":  chochResult.BreakCandleIdx,
				"break_ts":          breakCandle.Timestamp.Format(time.RFC3339),
			})
			return nil
		}
	}

	// Use the break candle as pattern candle
	patternCandle := &closedCandles[chochResult.BreakCandleIdx]

	// Convert string direction to TradeDirection
	var tradeDir TradeDirection
	if chochResult.NewStructure == "bullish" {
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

	return &PatternResult{
		PatternType:    PatternCHOCH,
		Direction:      tradeDir,
		PatternCandle:  patternCandle,
		SwingCandle:    nil,                        // CHOCH doesn't use swing candle reference
		PatternSLPrice: chochResult.ProtectedSwing, // Use protected swing for behind_candle SL
		// SMC Entry Price - from CHOCH break candle body midpoint
		EntryPrice:     (patternCandle.Open + patternCandle.Close) / 2,
		StructureHigh:  math.Max(patternCandle.Open, patternCandle.Close),
		StructureLow:   math.Min(patternCandle.Open, patternCandle.Close),
	}
}

// detectCHOCH implements the precise CHOCH detection algorithm
func detectCHOCH(candles CandleSlice, htfDirection string, cfg PatternConfig, symbol string) CHOCHResult {
	result := CHOCHResult{
		HasCHOCH:      false,
		PrevStructure: "ranged",
		NewStructure:  "ranged",
	}

	if len(candles) < 15 {
		debug(cfg, "CHOCH rejected: insufficient candles", map[string]any{
			"symbol":           symbol,
			"candles_count":    len(candles),
			"minimum_required": 15,
		})
		return result
	}

	// Step 1: Determine current market structure and protected swing
	structure := DetermineCurrentStructureDetailed(candles, cfg.CHOCHSwingLookback)
	result.PrevStructure = structure.Direction
	result.ProtectedSwing = structure.ProtectedSwing

	// Debug: Show detailed structure analysis
	debug(cfg, "Market structure analysis", map[string]any{
		"symbol":          symbol,
		"direction":       structure.Direction,
		"protected_swing": structure.ProtectedSwing,
		"swing_index":     structure.SwingIndex,
		"swing_timestamp": func() string {
			if structure.SwingIndex >= 0 && structure.SwingIndex < len(candles) {
				return candles[structure.SwingIndex].Timestamp.Format("15:04:05")
			}
			return "N/A"
		}(),
	})

	if structure.Direction == "ranged" {
		debug(cfg, "CHOCH rejected: ranged market structure", map[string]any{
			"symbol":        symbol,
			"htf_direction": htfDirection,
		})
		return result
	}

	// Step 2: Look for CHOCH in recent candles (check last 5 candles for break)
	startIdx := len(candles) - 5
	if startIdx < structure.SwingIndex+1 {
		startIdx = structure.SwingIndex + 1
	}

	var chochCandles []int

	debug(cfg, "Scanning for CHOCH breaks", map[string]any{
		"symbol":              symbol,
		"scan_range":          fmt.Sprintf("candles %d to %d", startIdx, len(candles)-1),
		"protected_swing":     structure.ProtectedSwing,
		"structure_direction": structure.Direction,
	})

	// Step 3: Check for CLOSE-based break of protected swing
	for i := startIdx; i < len(candles); i++ {
		candle := candles[i]

		switch structure.Direction {
		case "bullish":
			// Bearish CHOCH: CLOSE below last Higher Low
			if candle.Close < structure.ProtectedSwing {
				chochCandles = append(chochCandles, i)
				debug(cfg, "Potential bearish CHOCH break", map[string]any{
					"symbol":          symbol,
					"candle_index":    i,
					"candle_time":     candle.Timestamp.Format("15:04:05"),
					"close_price":     candle.Close,
					"protected_swing": structure.ProtectedSwing,
					"break_amount":    structure.ProtectedSwing - candle.Close,
				})
			}
		case "bearish":
			// Bullish CHOCH: CLOSE above last Lower High
			if candle.Close > structure.ProtectedSwing {
				chochCandles = append(chochCandles, i)
				debug(cfg, "Potential bullish CHOCH break", map[string]any{
					"symbol":          symbol,
					"candle_index":    i,
					"candle_time":     candle.Timestamp.Format("15:04:05"),
					"close_price":     candle.Close,
					"protected_swing": structure.ProtectedSwing,
					"break_amount":    candle.Close - structure.ProtectedSwing,
				})
			}
		}
	}

	// Step 4: Validate CHOCH timing - SIMPLIFIED for immediate structure change detection
	if len(chochCandles) == 0 {
		debug(cfg, "CHOCH rejected: no break candles found", map[string]any{
			"symbol":          symbol,
			"scanned_candles": len(candles) - startIdx,
			"protected_swing": structure.ProtectedSwing,
		})
		return result
	}

	debug(cfg, "Found potential CHOCH breaks", map[string]any{
		"symbol":              symbol,
		"break_candles_count": len(chochCandles),
		"break_indices":       chochCandles,
	})

	// SIMPLIFIED: Take the FIRST break as valid CHOCH (structure invalidation = immediate change)
	// This aligns with SMC principle: "first swing invalidation means change of structure"
	validCHOCHIdx := chochCandles[0]

	debug(cfg, "Using first break as valid CHOCH", map[string]any{
		"symbol":            symbol,
		"valid_choch_idx":   validCHOCHIdx,
		"break_candle_time": candles[validCHOCHIdx].Timestamp.Format("15:04:05"),
		"break_price":       candles[validCHOCHIdx].Close,
		"protected_swing":   structure.ProtectedSwing,
	})

	// Step 5: Check for invalidation (reclaim of protected swing)
	invalidated := false
	for i := validCHOCHIdx + 1; i < len(candles); i++ {
		candle := candles[i]

		if structure.Direction == "bullish" {
			// Invalidation: price closes back above HL after bearish CHOCH
			if candle.Close >= structure.ProtectedSwing {
				invalidated = true
				debug(cfg, "CHOCH invalidated", map[string]any{
					"symbol":                   symbol,
					"invalidation_candle_idx":  i,
					"invalidation_candle_time": candle.Timestamp.Format("15:04:05"),
					"close_price":              candle.Close,
					"protected_swing":          structure.ProtectedSwing,
					"reason":                   "price closed back above HL",
				})
				break
			}
		} else {
			// Invalidation: price closes back below LH after bullish CHOCH
			if candle.Close <= structure.ProtectedSwing {
				invalidated = true
				debug(cfg, "CHOCH invalidated", map[string]any{
					"symbol":                   symbol,
					"invalidation_candle_idx":  i,
					"invalidation_candle_time": candle.Timestamp.Format("15:04:05"),
					"close_price":              candle.Close,
					"protected_swing":          structure.ProtectedSwing,
					"reason":                   "price closed back below LH",
				})
				break
			}
		}
	}

	if invalidated {
		return result
	}

	// Step 6: Determine CHOCH direction and check HTF alignment
	var newDirection string
	if structure.Direction == "bullish" {
		newDirection = "bearish" // Bullish structure → bearish CHOCH
	} else {
		newDirection = "bullish" // Bearish structure → bullish CHOCH
	}

	// Check for different types of alignment
	isHTFAligned := newDirection == htfDirection
	isHTFCounter := (htfDirection == "bearish" && newDirection == "bullish") ||
		(htfDirection == "bullish" && newDirection == "bearish")
	isCurrentlyAligned := structure.Direction == htfDirection // ALREADY aligned with HTF

	debug(cfg, "CHOCH pattern analysis", map[string]any{
		"symbol":            symbol,
		"prev_structure":    structure.Direction,
		"new_direction":     newDirection,
		"htf_direction":     htfDirection,
		"htf_aligned_choch": isHTFAligned,
		"htf_counter_choch": isHTFCounter,
		"currently_aligned": isCurrentlyAligned,
		"break_price":       candles[validCHOCHIdx].Close,
		"protected_swing":   structure.ProtectedSwing,
		"break_candle_idx":  validCHOCHIdx,
		"break_candle_time": candles[validCHOCHIdx].Timestamp.Format("15:04:05"),
	})

	// Signal CHOCH when it aligns with HTF direction (structure change TO HTF direction)
	if isHTFAligned {
		result.HasCHOCH = true
		result.NewStructure = newDirection
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
		debug(cfg, "✅ HTF-ALIGNED CHOCH SIGNAL (Structure Change)", map[string]any{
			"symbol":      symbol,
			"signal_type": "CHOCH_TRADING_SIGNAL",
			"direction":   fmt.Sprintf("%s -> %s", structure.Direction, newDirection),
		})
	} else if isHTFCounter {
		// Counter-trend CHOCH detected but not signaled for trading
		result.NewStructure = newDirection
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
		debug(cfg, "📊 COUNTER-TREND CHOCH (No trading signal)", map[string]any{
			"symbol":      symbol,
			"signal_type": "ANALYSIS_ONLY",
			"direction":   fmt.Sprintf("%s -> %s", structure.Direction, newDirection),
		})
		// HasCHOCH remains false - no trading signal
	}

	return result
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
		return MarketStructure{Direction: "ranged"}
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
					Direction:      "bullish",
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
					Direction:      "bearish",
					ProtectedSwing: lastLH.Price,
					SwingIndex:     lastLH.Index,
				}
			}
		}
	}

	debugLog("  ⚪ RANGED STRUCTURE (no clear HH/HL or LL/LH pattern)")
	return MarketStructure{Direction: "ranged"}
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
				if current.High <= candles[j].High {
					isSwing = false
					break
				}
			} else {
				// For swing low: current should be lowest
				if current.Low >= candles[j].Low {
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

// DetectTouchAndGoPattern - DISABLED for pure SMC (dead code removed)

// OrderBlock represents an Order Block structure for SMC
type OrderBlock struct {
	StartIdx   int     // Start index of the order block
	EndIdx     int     // End index of the order block
	High       float64 // High of the order block
	Low        float64 // Low of the order block
	Direction  string  // "bullish" or "bearish"
	Age        int     // Age in candles
	Strength   float64 // Strength score (0.0 to 1.0)
	IsValid    bool    // Is the order block still valid
}

// DetectOrderBlockPattern detects pure SMC Order Block entry patterns
func DetectOrderBlockPattern(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg PatternConfig) *PatternResult {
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
	case "long":
		internalDirection = "bullish"
	case "short":
		internalDirection = "bearish"
	}

	// Detect Order Blocks in the specified direction
	orderBlocks := detectOrderBlocks(candles, internalDirection, cfg)
	if len(orderBlocks) == 0 {
		debug(cfg, "Order Block: no valid order blocks found", map[string]any{
			"direction": direction,
		})
		return nil
	}

	// Find the best order block that aligns with the liquidation zone
	for _, ob := range orderBlocks {
		if ob.Direction != internalDirection || !ob.IsValid {
			continue
		}

		// Check if order block overlaps with liquidation zone
		if isOrderBlockInZone(ob, poiLow, poiHigh) {
			// Calculate entry price at 50% of order block
			entryPrice := ob.Low + (ob.High-ob.Low)*cfg.OrderBlockEntryLevelPct

			debug(cfg, "Order Block pattern detected", map[string]any{
				"direction":     direction,
				"ob_high":       ob.High,
				"ob_low":        ob.Low,
				"ob_strength":   ob.Strength,
				"entry_price":   entryPrice,
				"entry_pct":     cfg.OrderBlockEntryLevelPct,
				"age":          ob.Age,
				"zone_low":     poiLow,
				"zone_high":    poiHigh,
				"overlap_valid": true,
			})

			return &PatternResult{
				PatternType:    PatternOrderBlock,
				Direction:      TradeDirection(direction),
				PatternSLPrice: calculateOrderBlockStopLoss(ob, direction),
				PatternCandle:  nil, // Will be set by caller if needed
				SwingCandle:    nil, // Will be set by caller if needed
				// SMC Entry Price - from actual Order Block range
				EntryPrice:     entryPrice,
				StructureHigh:  ob.High,
				StructureLow:   ob.Low,
			}
		} else {
			debug(cfg, "Order Block rejected: not overlapping with liquidation zone", map[string]any{
				"direction":     direction,
				"ob_high":       ob.High,
				"ob_low":        ob.Low,
				"ob_strength":   ob.Strength,
				"age":          ob.Age,
				"zone_low":     poiLow,
				"zone_high":    poiHigh,
				"overlap_valid": false,
			})
		}
	}

	debug(cfg, "Order Block: no aligned patterns found", map[string]any{
		"direction":     direction,
		"order_blocks":  len(orderBlocks),
	})

	return nil
}

// DetectFVGPattern detects Fair Value Gap entry patterns for SMC
func DetectFVGPattern(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg PatternConfig) *PatternResult {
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
	case "long":
		internalDirection = "bullish"
	case "short":
		internalDirection = "bearish"
	}

	// Find FVGs in the specified direction
	fvgConfig := DefaultFVGConfig()
	fvgZones := FindFairValueGaps(candles, internalDirection, fvgConfig)
	
	if len(fvgZones) == 0 {
		debug(cfg, "FVG: no valid FVG zones found", map[string]any{
			"direction": direction,
		})
		return nil
	}

	// Find the most recent FVG that overlaps with liquidation zone
	for i := len(fvgZones) - 1; i >= 0; i-- {
		fvg := fvgZones[i]
		
		// Check if FVG aligns with direction
		if (internalDirection == "bullish" && fvg.FVGType != "bullish") ||
		   (internalDirection == "bearish" && fvg.FVGType != "bearish") {
			continue
		}

		// Check if FVG overlaps with liquidation zone
		fvgMidpoint := (fvg.GapTop + fvg.GapBottom) / 2
		if fvgMidpoint >= poiLow && fvgMidpoint <= poiHigh {
			// Calculate entry price at 50% of FVG
			entryPrice := fvg.GapBottom + (fvg.GapTop-fvg.GapBottom)*0.5

			debug(cfg, "FVG pattern detected", map[string]any{
				"direction":      direction,
				"fvg_type":       fvg.FVGType,
				"fvg_top":        fvg.GapTop,
				"fvg_bottom":     fvg.GapBottom,
				"gap_size":       fvg.GapSize,
				"entry_price":    entryPrice,
				"candle_idx":     fvg.FVGCandleIdx,
			})

			return &PatternResult{
				PatternType:    PatternFVG,
				Direction:      TradeDirection(direction),
				PatternSLPrice: calculateFVGStopLoss(fvg, direction),
				PatternCandle:  fvg.POICandle,
				SwingCandle:    nil,
				// SMC Entry Price - from actual FVG range
				EntryPrice:     entryPrice,
				StructureHigh:  fvg.GapTop,
				StructureLow:   fvg.GapBottom,
			}
		}
	}

	debug(cfg, "FVG: no FVG zones overlap with liquidation zone", map[string]any{
		"direction":      direction,
		"fvg_zones":      len(fvgZones),
		"poi_low":        poiLow,
		"poi_high":       poiHigh,
	})

	return nil
}

func calculateFVGStopLoss(fvg FVGZone, direction string) float64 {
	// Place stop loss beyond the FVG with small buffer
	buffer := fvg.GapSize * 0.1 // 10% buffer

	if direction == "bullish" {
		return fvg.GapBottom - buffer
	}
	return fvg.GapTop + buffer
}

// detectOrderBlocks identifies Order Blocks in the candle data
func detectOrderBlocks(candles CandleSlice, direction string, cfg PatternConfig) []OrderBlock {
	var orderBlocks []OrderBlock

	if len(candles) < cfg.OrderBlockMinCandles+2 {
		return orderBlocks
	}

	currentIdx := len(candles) - 1

	// Scan for order blocks (skip forming candle)
	for i := cfg.OrderBlockMinCandles; i < len(candles)-1; i++ {
		age := currentIdx - i

		// Skip if order block is too old
		if age > cfg.OrderBlockMaxAgeCandles {
			continue
		}

		// Look for consecutive candles in same direction followed by displacement
		switch direction {
		case "bullish":
			if isBullishOrderBlock(candles, i, cfg) {
				ob := createOrderBlock(candles, i-cfg.OrderBlockMinCandles+1, i, "bullish", age)
				if !cfg.OrderBlockValidation || validateOrderBlock(ob, candles, cfg) {
					orderBlocks = append(orderBlocks, ob)
				}
			}
		case "bearish":
			if isBearishOrderBlock(candles, i, cfg) {
				ob := createOrderBlock(candles, i-cfg.OrderBlockMinCandles+1, i, "bearish", age)
				if !cfg.OrderBlockValidation || validateOrderBlock(ob, candles, cfg) {
					orderBlocks = append(orderBlocks, ob)
				}
			}
		}
	}

	return orderBlocks
}

// Helper functions for Order Block detection
func isBullishOrderBlock(candles CandleSlice, endIdx int, cfg PatternConfig) bool {
	startIdx := endIdx - cfg.OrderBlockMinCandles + 1
	if startIdx < 0 {
		return false
	}

	// Check for consecutive bullish candles
	for i := startIdx; i <= endIdx; i++ {
		if candles[i].Close <= candles[i].Open {
			return false
		}
	}

	// Check for displacement after order block
	if endIdx+1 < len(candles) {
		nextCandle := candles[endIdx+1]
		lastCandle := candles[endIdx]
		// Strong displacement: next candle breaks above order block high significantly
		if nextCandle.Close > lastCandle.High && (nextCandle.Close-lastCandle.High)/lastCandle.High > 0.001 {
			return true
		}
	}

	return false
}

func isBearishOrderBlock(candles CandleSlice, endIdx int, cfg PatternConfig) bool {
	startIdx := endIdx - cfg.OrderBlockMinCandles + 1
	if startIdx < 0 {
		return false
	}

	// Check for consecutive bearish candles
	for i := startIdx; i <= endIdx; i++ {
		if candles[i].Close >= candles[i].Open {
			return false
		}
	}

	// Check for displacement after order block
	if endIdx+1 < len(candles) {
		nextCandle := candles[endIdx+1]
		lastCandle := candles[endIdx]
		// Strong displacement: next candle breaks below order block low significantly
		if nextCandle.Close < lastCandle.Low && (lastCandle.Low-nextCandle.Close)/lastCandle.Low > 0.001 {
			return true
		}
	}

	return false
}

func createOrderBlock(candles CandleSlice, startIdx, endIdx int, direction string, age int) OrderBlock {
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

	strength := calculateOrderBlockStrength(candles, startIdx, endIdx)

	return OrderBlock{
		StartIdx:  startIdx,
		EndIdx:    endIdx,
		High:      high,
		Low:       low,
		Direction: direction,
		Age:       age,
		Strength:  strength,
		IsValid:   true,
	}
}

func calculateOrderBlockStrength(candles CandleSlice, startIdx, endIdx int) float64 {
	// Calculate strength based on:
	// 1. Number of candles in the order block
	// 2. Total body size vs wicks (more body = stronger)
	// 3. Consistency of direction

	candleCount := endIdx - startIdx + 1
	totalBodySize := 0.0
	totalRange := 0.0

	for i := startIdx; i <= endIdx; i++ {
		bodySize := math.Abs(candles[i].Close - candles[i].Open)
		candleRange := candles[i].High - candles[i].Low
		
		totalBodySize += bodySize
		totalRange += candleRange
	}

	// Body to range ratio (higher = stronger)
	bodyRatio := 0.0
	if totalRange > 0 {
		bodyRatio = totalBodySize / totalRange
	}

	// Normalize strength (0.0 to 1.0)
	strength := (float64(candleCount)*0.2 + bodyRatio*0.8)
	
	if strength > 1.0 {
		strength = 1.0
	}

	return strength
}

func validateOrderBlock(ob OrderBlock, candles CandleSlice, cfg PatternConfig) bool {
	// Validation for order block quality
	
	// 1. Minimum strength requirement
	if ob.Strength < cfg.OrderBlockMinStrength {
		return false
	}

	// 2. Check if order block has been invalidated by later price action
	// Order block is invalid if price has significantly broken through it
	for i := ob.EndIdx + 1; i < len(candles); i++ {
		if ob.Direction == "bullish" && candles[i].Close < ob.Low*0.999 {
			return false
		}
		if ob.Direction == "bearish" && candles[i].Close > ob.High*1.001 {
			return false
		}
	}

	return true
}

func isOrderBlockInZone(ob OrderBlock, poiLow, poiHigh float64) bool {
	// Order Block must have at least SOME part inside the liquidation zone
	// This ensures the Order Block's origin is from within the zone
	return ob.Low <= poiHigh && ob.High >= poiLow
}

func calculateOrderBlockStopLoss(ob OrderBlock, direction string) float64 {
	// Place stop loss behind the order block with small buffer
	buffer := (ob.High - ob.Low) * 0.05 // 5% buffer

	if direction == "bullish" {
		return ob.Low - buffer
	} else {
		return ob.High + buffer
	}
}
