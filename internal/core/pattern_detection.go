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
	PatternCHOCH      PatternType = "choch"       // MANDATORY: Change of Character (Confirmation)
	PatternOrderBlock PatternType = "order_block" // OPTIONAL: Order Block Entry Tool
	PatternFVG        PatternType = "fvg"         // OPTIONAL: Fair Value Gap Entry Tool (Alternative to Order Block)

	// Legacy patterns - ALL DISABLED for pure SMC
	PatternSwingPoint     PatternType = "swing_point"     // DISABLED
	PatternBreakoutCandle PatternType = "breakout_candle" // DISABLED
	PatternDisplacement   PatternType = "displacement"    // DISABLED
	PatternSMCBlindLimit  PatternType = "smc_blind_limit" // DISABLED
	PatternTouchAndGo     PatternType = "touch_and_go"    // SMC Tap and Go
)

// TradeDirection represents trade direction.
type TradeDirection string

const (
	DirectionLong  TradeDirection = "long"
	DirectionShort TradeDirection = "short"
)

// PatternResult holds the result of pattern detection.
type PatternResult struct {
	Direction      TradeDirection
	PatternType    PatternType
	PatternSLPrice float64
	PatternCandle  *Candle
	SwingCandle    *Candle
	// SMC Entry Price - calculated from actual structure (Order Block or FVG range)
	EntryPrice    float64
	StructureHigh float64 // High of the detected structure (Order Block or FVG)
	StructureLow  float64 // Low of the detected structure (Order Block or FVG)
	
	// CHOCH Swing Point Information (for database analytics)
	CHOCHSwingPoint *CHOCHSwingPointInfo
}

// CHOCHSwingPointInfo contains information about the swing point that caused CHOCH
type CHOCHSwingPointInfo struct {
	SwingPrice     float64 `json:"swing_price"`     // Price level of the protected swing
	SwingIndex     int     `json:"swing_index"`     // Candle index where swing was formed
	SwingType      string  `json:"swing_type"`      // "higher_low" or "lower_high" 
	SwingTimestamp string  `json:"swing_timestamp"` // When the swing point was formed
	BreakIndex     int     `json:"break_index"`     // Candle index where CHOCH break occurred
	BreakPrice     float64 `json:"break_price"`     // Price at which structure was broken
	BreakTimestamp string  `json:"break_timestamp"` // When the structure break occurred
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

	// **CHOCH Validation - Respect of Extremes**
	CHOCHRespectValidationEnabled bool // Enable validation that price respected structure before break
	CHOCHRespectLookbackCandles   int  // N candles before break must respect the extreme
	CHOCHMaxAgeCandles            int  // Maximum age of CHOCH break in candles (default: 5)
	// If enabled, use CHOCH break candle as direct entry (no need for OB/FVG)
	CHOCHAsDirectEntry bool

	// SMC Order Block Entry - ENABLED
	OrderBlockEnabled                     bool
	OrderBlockRequireLiquidationZoneTouch bool    // Order Block MUST be within liquidation zone
	OrderBlockMinCandles                  int     // Minimum candles for valid order block (3+ candles)
	OrderBlockMaxAgeCandles               int     // Maximum age of order block in candles
	OrderBlockValidation                  bool    // Enable order block quality validation
	OrderBlockEntryLevelPct               float64 // Entry level within order block (0.5 = 50% mitigation)
	OrderBlockMinStrength                 float64 // Minimum strength score for valid order block

	// SMC Fair Value Gap Entry - ALTERNATIVE
	FVGEnabled                     bool    // Enable FVG pattern detection
	FVGRequireLiquidationZoneTouch bool    // FVG MUST be within liquidation zone - non negotiable
	FVGEntryLevelPct               float64 // Entry level within FVG (0.1 = 10% from gap bottom for higher fill rate)

	// SMC Touch and Go Entry - TAP PATTERN
	TouchAndGoEnabled         bool    // Enable Touch and Go pattern detection
	TouchAndGoLookback        int     // Number of candles to look back for tap pattern
	TouchAndGoMinWickPct      float64 // Minimum wick percentage for valid tap
	TouchAndGoRespectLookback int     // N candles before tap must respect zone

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
		CHOCHEnabled:                     true,
		CHOCHTimeframe:                   "5m",
		CHOCHCandles:                     50,
		CHOCHAnalysisCandles:             25,
		CHOCHSwingLookback:               2,
		CHOCHRequireLiquidationZoneTouch: true,

		// CHOCH Respect Validation defaults
		CHOCHRespectValidationEnabled: false, // Disabled by default - will be overridden from config
		CHOCHRespectLookbackCandles:   10,    // Default 10 candles lookback - will be overridden from config
		CHOCHMaxAgeCandles:            5,     // Default 5 candles max age - fresh setups only

		// SMC Order Block defaults (Pure SMC - Entry Tool)
		OrderBlockEnabled:                     true,
		OrderBlockRequireLiquidationZoneTouch: false, // Will be overridden from config
		OrderBlockMinCandles:                  3,     // Minimum 3 candles for order block
		OrderBlockMaxAgeCandles:               50,    // Maximum 50 candles age
		OrderBlockValidation:                  true,  // Enable quality validation
		OrderBlockEntryLevelPct:               0.50,  // 50% mitigation level (SMC standard)
		OrderBlockMinStrength:                 0.3,   // Minimum strength requirement

		// SMC FVG defaults (Pure SMC - Alternative Entry Tool)
		FVGEnabled:                     false, // Disabled by default (choose OB or FVG)
		FVGRequireLiquidationZoneTouch: false, // Will be overridden from config
		FVGEntryLevelPct:               0.10,  // 10% entry level for higher fill rate (was 50% hardcoded)

		// SMC Touch and Go defaults (Pure SMC - Tap Pattern)
		TouchAndGoEnabled:         false, // Disabled by default
		TouchAndGoLookback:        4,     // Look back 4 candles for tap
		TouchAndGoMinWickPct:      0.3,   // Minimum 30% wick for valid tap
		TouchAndGoRespectLookback: 10,    // 10 candles before tap must respect zone

		LiquidityInvalidation: DefaultLiquidityInvalidationConfig(),
		DebugLog:              nil,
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

// validateAnyBreakCandleInZone checks if any of the CHOCH break candles overlap with the liquidation zone
func validateAnyBreakCandleInZone(breakCandleIdxs []int, candles CandleSlice, zoneLow, zoneHigh float64) (bool, int, *Candle) {
	for _, candleIdx := range breakCandleIdxs {
		if candleIdx >= len(candles) {
			continue // Skip invalid indices
		}
		candle := &candles[candleIdx]
		// Check if candle overlaps with zone: candle.Low <= zone.High AND candle.High >= zone.Low
		if candle.Low <= zoneHigh && candle.High >= zoneLow {
			return true, candleIdx, candle // Return first valid candle found
		}
	}
	return false, -1, nil // No break candles overlap with zone
}

// MarketStructure represents current market structure state for CHOCH analysis
type MarketStructure struct {
	Direction      string  // "bullish", "bearish", "ranged"
	ProtectedSwing float64 // The swing that needs to be broken for CHOCH
	SwingIndex     int     // Index of the protected swing candle
}

// CHOCHResult represents the result of CHOCH detection
type CHOCHResult struct {
	HasCHOCH        bool
	PrevStructure   string
	NewStructure    string
	ProtectedSwing  float64
	SwingIndex      int     // Index of the protected swing candle
	SwingType       string  // "higher_low" or "lower_high"
	BreakPrice      float64
	BreakCandleIdx  int
	BreakCandleIdxs []int // All break candle indices for zone validation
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

	// Validate that at least one break candle is within the liquidation zone (if enabled)
	var patternCandle *Candle
	if cfg.CHOCHRequireLiquidationZoneTouch && poiHigh > poiLow {
		// Check if ANY of the break candles overlap with the liquidation zone
		isValid, validCandleIdx, validBreakCandle := validateAnyBreakCandleInZone(
			chochResult.BreakCandleIdxs, closedCandles, poiLow, poiHigh)

		// For already aligned structures, allow continuation trades even without zone overlap
		// This is identified by checking if the previous structure was already aligned with HTF
		isAlreadyAligned := chochResult.HasCHOCH && chochResult.PrevStructure == htfDirection

		if !isValid && !isAlreadyAligned {
			debug(cfg, "CHOCH rejected: no break candles within liquidation zone", map[string]any{
				"break_candle_count": len(chochResult.BreakCandleIdxs),
				"break_candle_idxs":  chochResult.BreakCandleIdxs,
				"zone_low":           poiLow,
				"zone_high":          poiHigh,
				"is_continuation":    isAlreadyAligned,
				"prev_structure":     chochResult.PrevStructure,
				"htf_direction":      htfDirection,
			})
			return nil
		}

		if isValid {
			// Use the valid break candle that overlaps with zone
			debug(cfg, "CHOCH validated: break candle within liquidation zone", map[string]any{
				"valid_break_candle_idx":  validCandleIdx,
				"valid_break_candle_low":  validBreakCandle.Low,
				"valid_break_candle_high": validBreakCandle.High,
				"zone_low":                poiLow,
				"zone_high":               poiHigh,
				"break_ts":                validBreakCandle.Timestamp.Format(time.RFC3339),
			})
			// Update the pattern candle to use the valid break candle
			patternCandle = validBreakCandle
		} else if isAlreadyAligned {
			// For continuation trades, use first break candle even without zone overlap
			debug(cfg, "CHOCH validated: continuation trade allowed without zone touch", map[string]any{
				"continuation_trade": true,
				"break_candle_idx":   chochResult.BreakCandleIdx,
				"prev_structure":     chochResult.PrevStructure,
				"htf_direction":      htfDirection,
				"zone_low":           poiLow,
				"zone_high":          poiHigh,
			})
			patternCandle = &closedCandles[chochResult.BreakCandleIdx]
		}
	} else {
		// Use the original break candle as pattern candle
		patternCandle = &closedCandles[chochResult.BreakCandleIdx]
	}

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
		SwingCandle:    nil, // Keep as nil for compatibility, swing info in CHOCHSwingPoint
		PatternSLPrice: chochResult.ProtectedSwing, // Use protected swing for behind_candle SL
		// SMC Entry Price - 50% between protected swing and break candle close
		EntryPrice:    (chochResult.ProtectedSwing + patternCandle.Close) / 2,
		StructureHigh: math.Max(patternCandle.Open, patternCandle.Close),
		StructureLow:  math.Min(patternCandle.Open, patternCandle.Close),
		
		// CHOCH Swing Point Information for database analytics
		CHOCHSwingPoint: &CHOCHSwingPointInfo{
			SwingPrice:     chochResult.ProtectedSwing,
			SwingIndex:     chochResult.SwingIndex,
			SwingType:      chochResult.SwingType,
			SwingTimestamp: candles[chochResult.SwingIndex].Timestamp.Format(time.RFC3339),
			BreakIndex:     chochResult.BreakCandleIdx,
			BreakPrice:     chochResult.BreakPrice,
			BreakTimestamp: patternCandle.Timestamp.Format(time.RFC3339),
		},
	}
}

// determineSwingType determines if the protected swing is a Higher Low or Lower High
func determineSwingType(structureDirection string) string {
	switch structureDirection {
	case "bullish":
		return "higher_low" // In bullish structure, protected swing is Higher Low
	case "bearish":
		return "lower_high" // In bearish structure, protected swing is Lower High
	default:
		return "unknown"
	}
}

// DetectCHOCHRaw exposes the raw CHOCH detection algorithm for timing validation
func DetectCHOCHRaw(candles CandleSlice, htfDirection string, cfg PatternConfig) CHOCHResult {
	return detectCHOCH(candles, htfDirection, cfg, "")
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

	// Step 2: Look for CHOCH - scan from AFTER protected swing formation (true SMC logic)
	// No arbitrary candle limits - scan entire relevant period for first structure break
	startIdx := structure.SwingIndex + 1
	
	// Ensure we have candles to scan
	if startIdx >= len(candles) {
		debug(cfg, "CHOCH rejected: protected swing too recent", map[string]any{
			"symbol":        symbol,
			"swing_index":   structure.SwingIndex,
			"total_candles": len(candles),
		})
		return result
	}

	var chochCandles []int

	debug(cfg, "Scanning for CHOCH breaks from protected swing", map[string]any{
		"symbol":              symbol,
		"scan_range":          fmt.Sprintf("candles %d to %d", startIdx, len(candles)-1),
		"protected_swing":     structure.ProtectedSwing,
		"structure_direction": structure.Direction,
		"swing_formed_at":     structure.SwingIndex,
		"smc_principle":       "Scan ALL candles after protected swing for TRUE first break",
	})

	// Step 3: Check for CLOSE-based break of protected swing WITH respect validation
	for i := startIdx; i < len(candles); i++ {
		candle := candles[i]

		switch structure.Direction {
		case "bullish":
			// Bearish CHOCH: CLOSE below last Higher Low
			if candle.Close < structure.ProtectedSwing {
				// RESPECT VALIDATION: Check if N candles before respected the extreme
				respectValidated := true
				if cfg.CHOCHRespectValidationEnabled {
					respectValidated = validateCHOCHRespect(candles, i, structure, cfg, symbol)
				}

				if respectValidated {
					chochCandles = append(chochCandles, i)
					debug(cfg, "Valid bearish CHOCH break (respect confirmed)", map[string]any{
						"symbol":          symbol,
						"candle_index":    i,
						"candle_time":     candle.Timestamp.Format("15:04:05"),
						"close_price":     candle.Close,
						"protected_swing": structure.ProtectedSwing,
						"break_amount":    structure.ProtectedSwing - candle.Close,
					})
				} else {
					debug(cfg, "CHOCH break rejected: failed respect validation", map[string]any{
						"symbol":          symbol,
						"candle_index":    i,
						"candle_time":     candle.Timestamp.Format("15:04:05"),
						"close_price":     candle.Close,
						"protected_swing": structure.ProtectedSwing,
						"reason":          "N candles before did not respect the extreme",
					})
				}
			}
		case "bearish":
			// Bullish CHOCH: CLOSE above last Lower High
			if candle.Close > structure.ProtectedSwing {
				// RESPECT VALIDATION: Check if N candles before respected the extreme
				respectValidated := true
				if cfg.CHOCHRespectValidationEnabled {
					respectValidated = validateCHOCHRespect(candles, i, structure, cfg, symbol)
				}

				if respectValidated {
					chochCandles = append(chochCandles, i)
					debug(cfg, "Valid bullish CHOCH break (respect confirmed)", map[string]any{
						"symbol":          symbol,
						"candle_index":    i,
						"candle_time":     candle.Timestamp.Format("15:04:05"),
						"close_price":     candle.Close,
						"protected_swing": structure.ProtectedSwing,
						"break_amount":    candle.Close - structure.ProtectedSwing,
					})
				} else {
					debug(cfg, "CHOCH break rejected: failed respect validation", map[string]any{
						"symbol":          symbol,
						"candle_index":    i,
						"candle_time":     candle.Timestamp.Format("15:04:05"),
						"close_price":     candle.Close,
						"protected_swing": structure.ProtectedSwing,
						"reason":          "N candles before did not respect the extreme",
					})
				}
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

	// NEW: Check CHOCH age - must be recent enough to be tradeable
	currentIdx := len(candles) - 1
	chochAge := currentIdx - validCHOCHIdx
	maxCHOCHAge := 5 // Default: CHOCH must be within 5 candles (configurable)
	if cfg.CHOCHMaxAgeCandles > 0 {
		maxCHOCHAge = cfg.CHOCHMaxAgeCandles
	}

	if chochAge > maxCHOCHAge {
		debug(cfg, "CHOCH rejected: too old (setup stale)", map[string]any{
			"symbol":            symbol,
			"valid_choch_idx":   validCHOCHIdx,
			"current_idx":       currentIdx,
			"choch_age":         chochAge,
			"max_allowed_age":   maxCHOCHAge,
			"break_candle_time": candles[validCHOCHIdx].Timestamp.Format("15:04:05"),
			"reason":            "CHOCH too old - market dynamics likely changed",
			"smc_principle":     "Only fresh structure breaks are tradeable",
		})
		return result
	}

	debug(cfg, "Using first break as valid CHOCH (age validated)", map[string]any{
		"symbol":            symbol,
		"valid_choch_idx":   validCHOCHIdx,
		"choch_age":         chochAge,
		"max_allowed_age":   maxCHOCHAge,
		"break_candle_time": candles[validCHOCHIdx].Timestamp.Format("15:04:05"),
		"break_price":       candles[validCHOCHIdx].Close,
		"protected_swing":   structure.ProtectedSwing,
		"smc_principle":     "Fresh CHOCH within acceptable age limit",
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
		result.SwingIndex = structure.SwingIndex
		result.SwingType = determineSwingType(structure.Direction)
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
		result.BreakCandleIdxs = chochCandles // Store all break candles for zone validation
		debug(cfg, "✅ HTF-ALIGNED CHOCH SIGNAL (Structure Change)", map[string]any{
			"symbol":      symbol,
			"signal_type": "CHOCH_TRADING_SIGNAL",
			"direction":   fmt.Sprintf("%s -> %s", structure.Direction, newDirection),
		})
	} else if isCurrentlyAligned {
		// Structure already aligned with HTF - allow Order Block/FVG entry without CHOCH
		result.HasCHOCH = true                    // Enable pattern detection
		result.NewStructure = structure.Direction // Keep current aligned direction
		result.SwingIndex = structure.SwingIndex
		result.SwingType = determineSwingType(structure.Direction)
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
		result.BreakCandleIdxs = chochCandles // Store all break candles for zone validation
		debug(cfg, "✅ ALREADY ALIGNED STRUCTURE (Continuation Trade)", map[string]any{
			"symbol":      symbol,
			"signal_type": "CONTINUATION_TRADING_SIGNAL",
			"direction":   fmt.Sprintf("%s (already aligned with HTF %s)", structure.Direction, htfDirection),
		})
	} else if isHTFCounter {
		// Counter-trend CHOCH detected but not signaled for trading
		result.NewStructure = newDirection
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
		result.BreakCandleIdxs = chochCandles // Store all break candles for zone validation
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

// OrderBlock represents an Order Block structure for SMC
type OrderBlock struct {
	StartIdx  int     // Start index of the order block
	EndIdx    int     // End index of the order block
	High      float64 // High of the order block
	Low       float64 // Low of the order block
	Direction string  // "bullish" or "bearish"
	Age       int     // Age in candles
	Strength  float64 // Strength score (0.0 to 1.0)
	IsValid   bool    // Is the order block still valid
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
					"direction":           direction,
					"ob_end_idx":          ob.EndIdx,
					"first_choch_idx":     firstBreakIdx,
					"ob_high":            ob.High,
					"ob_low":             ob.Low,
					"smc_principle":      "Only first CHOCH matters - momentum intact",
				})
			} else {
				debug(cfg, "Order Block REJECTED: formed after FIRST CHOCH break (momentum lost)", map[string]any{
					"direction":           direction,
					"ob_end_idx":          ob.EndIdx,
					"first_choch_idx":     firstBreakIdx,
					"ob_high":            ob.High,
					"ob_low":             ob.Low,
					"reason":             "Order Block formed after first structure break - momentum already lost",
					"smc_principle":      "Only first CHOCH break is valid signal",
				})
			}
		}

		orderBlocks = validOrderBlocks
		if len(orderBlocks) == 0 {
			debug(cfg, "Order Block: all order blocks rejected - formed after FIRST CHOCH break", map[string]any{
				"direction":       direction,
				"first_choch_idx": firstBreakIdx,
				"smc_rule":       "Only first structure break matters",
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

			return &PatternResult{
				PatternType:    PatternOrderBlock,
				Direction:      TradeDirection(direction),
				PatternSLPrice: calculateOrderBlockStopLoss(ob, direction),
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
func DetectFVGPattern(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg PatternConfig, chochResult *CHOCHResult) *PatternResult {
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

	// NEW: Filter FVGs by CHOCH timing - only consider FVGs formed BEFORE structure break
	if chochResult != nil && chochResult.HasCHOCH {
		// Use ONLY the first valid CHOCH break (SMC principle: first break = valid signal)
		firstBreakIdx := chochResult.BreakCandleIdx

		// Filter out FVGs formed after FIRST CHOCH break
		var validFVGs []FVGZone
		for _, fvg := range fvgZones {
			// FVG must form before FIRST CHOCH break (fvg.FVGCandleIdx < firstBreakIdx)
			if fvg.FVGCandleIdx < firstBreakIdx {
				validFVGs = append(validFVGs, fvg)
				debug(cfg, "FVG ACCEPTED: formed before FIRST CHOCH break", map[string]any{
					"direction":           direction,
					"fvg_candle_idx":      fvg.FVGCandleIdx,
					"first_choch_idx":     firstBreakIdx,
					"fvg_top":            fvg.GapTop,
					"fvg_bottom":         fvg.GapBottom,
					"smc_principle":      "Only first CHOCH matters - momentum intact",
				})
			} else {
				debug(cfg, "FVG REJECTED: formed after FIRST CHOCH break (momentum lost)", map[string]any{
					"direction":           direction,
					"fvg_candle_idx":      fvg.FVGCandleIdx,
					"first_choch_idx":     firstBreakIdx,
					"fvg_top":            fvg.GapTop,
					"fvg_bottom":         fvg.GapBottom,
					"reason":             "FVG formed after first structure break - momentum already lost",
					"smc_principle":      "Only first CHOCH break is valid signal",
				})
			}
		}

		fvgZones = validFVGs
		if len(fvgZones) == 0 {
			debug(cfg, "FVG: all FVGs rejected - formed after FIRST CHOCH break", map[string]any{
				"direction":       direction,
				"first_choch_idx": firstBreakIdx,
				"smc_rule":       "Only first structure break matters",
			})
			return nil
		}
	}

	// Find the most recent FVG that overlaps with liquidation zone
	for i := len(fvgZones) - 1; i >= 0; i-- {
		fvg := fvgZones[i]

		// Check if FVG aligns with direction
		if (internalDirection == "bullish" && fvg.FVGType != "bullish") ||
			(internalDirection == "bearish" && fvg.FVGType != "bearish") {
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

			debug(cfg, "FVG pattern detected", map[string]any{
				"direction":    direction,
				"fvg_type":     fvg.FVGType,
				"fvg_top":      fvg.GapTop,
				"fvg_bottom":   fvg.GapBottom,
				"gap_size":     fvg.GapSize,
				"entry_price":  entryPrice,
				"entry_pct":    cfg.FVGEntryLevelPct,
				"candle_idx":   fvg.FVGCandleIdx,
				"poi_low":      poiLow,
				"poi_high":     poiHigh,
				"fvg_overlaps": true,
				"swing_low":    fvg.SwingLow,
				"swing_high":   fvg.SwingHigh,
			})

			return &PatternResult{
				PatternType:    PatternFVG,
				Direction:      TradeDirection(direction),
				PatternSLPrice: calculateFVGStopLoss(fvg, direction),
				PatternCandle:  fvg.POICandle,
				SwingCandle:    nil,
				// SMC Entry Price - from actual FVG range
				EntryPrice:    entryPrice,
				StructureHigh: fvg.GapTop,
				StructureLow:  fvg.GapBottom,
			}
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
	
	if direction == "bullish" {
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
	case "bullish":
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

	case "bearish":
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
			if j != i && candles[j].High >= currentHigh {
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
			if j != i && candles[j].Low <= currentLow {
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
		Direction: "bullish",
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
		Direction: "bearish",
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

	if direction == "bullish" {
		return ob.Low - buffer
	} else {
		return ob.High + buffer
	}
}

// validateCHOCHRespect validates that N candles before the break respected the structure extreme
// This prevents late entries on already broken structures
func validateCHOCHRespect(candles CandleSlice, breakIndex int, structure MarketStructure, cfg PatternConfig, symbol string) bool {
	// Get the swing candle that created the protected swing
	swingIndex := structure.SwingIndex
	if swingIndex < 0 || swingIndex >= len(candles) {
		debug(cfg, "CHOCH respect validation skipped: invalid swing index", map[string]any{
			"symbol":      symbol,
			"swing_index": swingIndex,
			"candles_len": len(candles),
		})
		return false // Invalid swing index
	}

	swingCandle := candles[swingIndex]
	lookbackCandles := cfg.CHOCHRespectLookbackCandles

	// Calculate the validation range: N candles before the break
	validateStartIdx := breakIndex - lookbackCandles
	validateEndIdx := breakIndex - 1 // Don't include the break candle itself

	if validateStartIdx < 0 {
		validateStartIdx = 0
	}
	if validateEndIdx < validateStartIdx {
		debug(cfg, "CHOCH respect validation skipped: insufficient lookback candles", map[string]any{
			"symbol":            symbol,
			"break_index":       breakIndex,
			"lookback_required": lookbackCandles,
			"available_candles": breakIndex,
		})
		return false // Not enough candles to validate
	}

	debug(cfg, "CHOCH respect validation starting", map[string]any{
		"symbol":           symbol,
		"structure":        structure.Direction,
		"swing_index":      swingIndex,
		"protected_swing":  structure.ProtectedSwing,
		"break_index":      breakIndex,
		"validation_range": fmt.Sprintf("candles %d to %d", validateStartIdx, validateEndIdx),
		"lookback_candles": lookbackCandles,
	})

	// Check each candle in the validation range
	for i := validateStartIdx; i <= validateEndIdx; i++ {
		candle := candles[i]

		switch structure.Direction {
		case "bullish":
			// For bearish CHOCH: N candles before must have LOW above the swing low's LOW
			swingLowPrice := swingCandle.Low
			if candle.Low <= swingLowPrice {
				debug(cfg, "CHOCH respect validation FAILED (bullish structure)", map[string]any{
					"symbol":              symbol,
					"failed_candle_index": i,
					"failed_candle_time":  candle.Timestamp.Format("15:04:05"),
					"candle_low":          candle.Low,
					"swing_low_price":     swingLowPrice,
					"violation":           "candle low below swing low",
					"reason":              "Price did not respect the Higher Low before break",
				})
				return false
			}

		case "bearish":
			// For bullish CHOCH: N candles before must have HIGH below the swing high's HIGH
			swingHighPrice := swingCandle.High
			if candle.High >= swingHighPrice {
				debug(cfg, "CHOCH respect validation FAILED (bearish structure)", map[string]any{
					"symbol":              symbol,
					"failed_candle_index": i,
					"failed_candle_time":  candle.Timestamp.Format("15:04:05"),
					"candle_high":         candle.High,
					"swing_high_price":    swingHighPrice,
					"violation":           "candle high above swing high",
					"reason":              "Price did not respect the Lower High before break",
				})
				return false
			}
		}
	}

	// All candles respected the extreme
	debug(cfg, "CHOCH respect validation PASSED", map[string]any{
		"symbol":            symbol,
		"structure":         structure.Direction,
		"validated_candles": validateEndIdx - validateStartIdx + 1,
		"swing_extreme":     structure.ProtectedSwing,
		"reason":            "All N candles before break properly respected the structure extreme",
	})

	return true
}
