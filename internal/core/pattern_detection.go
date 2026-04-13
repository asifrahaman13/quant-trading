package core

import (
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
// This pattern identifies trend reversals in market structure using either:
// 1. Structure Break algorithm (primary)
// 2. Liquidity Sweep algorithm (fallback if structure break not found)
func DetectCHOCHPattern(
	candles models.CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	htfDirection string,
	chochCandles models.CandleSlice,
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

	// Try Liquidity Sweep algorithm first (higher priority - more specific pattern)
	chochResult := DetectLiquiditySweepCHOCH(closedCandles, htfDirection, cfg, "", 0)

	// If Liquidity Sweep didn't find CHOCH, try Structure Break algorithm
	if !chochResult.HasCHOCH {
		debug(cfg, "Liquidity Sweep: no CHOCH found, trying Structure Break", map[string]any{
			"htf_direction": htfDirection,
		})
		chochResult = DetectCHOCH(closedCandles, htfDirection, cfg, "", 0)
	}

	if !chochResult.HasCHOCH {
		debug(cfg, "CHOCH rejected: no valid structure change from either algorithm", map[string]any{
			"htf_direction": htfDirection,
		})
		return nil
	}

	// Validate max age after BOS: CHOCH break must not be too far from the last BOS
	// Use per-pattern max_age_after_bos based on which algorithm detected the CHOCH
	maxAgeAfterBOS := 0
	switch chochResult.Algorithm {
	case models.CHOCHAlgorithmStructureBreak:
		maxAgeAfterBOS = cfg.Patterns.StructureBreak.MaxAgeAfterBOS
	case models.CHOCHAlgorithmLiquiditySweep:
		maxAgeAfterBOS = cfg.Patterns.LiquiditySweep.MaxAgeAfterBOS
	}
	// Fallback to global config if per-pattern not set
	if maxAgeAfterBOS == 0 {
		maxAgeAfterBOS = cfg.CHOCHMaxAgeAfterBOS
	}

	if maxAgeAfterBOS > 0 && len(chochResult.BOSLevels) > 0 {
		lastBOS := chochResult.BOSLevels[len(chochResult.BOSLevels)-1]
		ageAfterBOS := chochResult.BreakCandleIdx - lastBOS.Index
		if ageAfterBOS > maxAgeAfterBOS {
			debug(cfg, "CHOCH REJECTED: break candle too far from last BOS", map[string]any{
				"break_candle_idx":  chochResult.BreakCandleIdx,
				"last_bos_idx":      lastBOS.Index,
				"age_after_bos":     ageAfterBOS,
				"max_age_after_bos": maxAgeAfterBOS,
				"algorithm":         chochResult.Algorithm,
			})
			return nil
		}
	}

	// CRITICAL: Only trade WITH the HTF bias, never against it
	// If HTF is bullish, we want bullish CHOCH (entry for long)
	// If HTF is bearish, we want bearish CHOCH (entry for short)
	if htfDirection == models.DirectionBullish && chochResult.NewStructure != models.DirectionBullish {
		debug(cfg, "CHOCH REJECTED: bearish CHOCH in bullish HTF - only trade with HTF bias", map[string]any{
			"htf_direction":   htfDirection,
			"choch_direction": chochResult.NewStructure,
			"algorithm":       chochResult.Algorithm,
		})
		return nil
	}
	if htfDirection == models.DirectionBearish && chochResult.NewStructure != models.DirectionBearish {
		debug(cfg, "CHOCH REJECTED: bullish CHOCH in bearish HTF - only trade with HTF bias", map[string]any{
			"htf_direction":   htfDirection,
			"choch_direction": chochResult.NewStructure,
			"algorithm":       chochResult.Algorithm,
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
		"algorithm":        string(chochResult.Algorithm),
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
			"algorithm":      chochResult.Algorithm,
		})
		return nil
	}

	// Determine algorithm string for POI zone
	algorithmStr := "structure_break"
	if chochResult.Algorithm == models.CHOCHAlgorithmLiquiditySweep {
		algorithmStr = "liquidity_sweep"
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
			BreakIndex:       chochResult.BreakCandleIdx,
			BreakPrice:       chochResult.BreakPrice,
			BreakTimestamp:   patternCandle.Timestamp.Format(time.RFC3339),
			CandleCount:      len(chochCandles),
			InternalLevel:    chochResult.InternalLevel,
			InternalLevelIdx: chochResult.InternalLevelIdx,
			BOSLevels:        chochResult.BOSLevels,
			InternalLevels:   chochResult.InternalLevels,
			// Liquidity Sweep specific fields
			SweepCandleIdx: chochResult.SweepCandleIdx,
			SweepCandleTime: func() int64 {
				if chochResult.SweepCandleIdx >= 0 && chochResult.SweepCandleIdx < len(closedCandles) {
					return closedCandles[chochResult.SweepCandleIdx].Timestamp.Unix()
				}
				return 0
			}(),
			SweepHigh: chochResult.SweepHigh,
			SweepLow:  chochResult.SweepLow,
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
				Algorithm:      algorithmStr,
			}
		}(),
	}
}

// DetectAllOrderBlockPatternsWithBOS detects Order Blocks validated by BOS chain structure.
// Instead of requiring CHOCH, this validates OBs based on their price position relative to:
// - For bearish: OB must be in the price range between the internal level (lowest low between last 2 BOS) and the latest BOS high
// - For bullish: OB must be in the price range between the internal level (highest high between last 2 BOS) and the latest BOS low
// bosLevels: BOS levels from structure detection
// internalLevels: Internal levels between consecutive BOS pairs
func DetectAllOrderBlockPatternsWithBOS(candles models.CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, swingCandles models.CandleSlice, bosLevels []models.BOSLevel, internalLevels []models.InternalLevel) []*models.PatternResult {
	debug(cfg, "Order Block (BOS-based) pattern detection started", map[string]any{
		"direction":       direction,
		"candles":         len(candles),
		"swing_candles":   len(swingCandles),
		"enabled":         cfg.OrderBlockEnabled,
		"bos_levels":      len(bosLevels),
		"internal_levels": len(internalLevels),
	})

	if !cfg.OrderBlockEnabled || len(candles) < 10 {
		debug(cfg, "Order Block (BOS-based) skipped: disabled or insufficient candles", map[string]any{
			"enabled": cfg.OrderBlockEnabled,
			"candles": len(candles),
		})
		return nil
	}

	// Need at least 2 BOS levels to define the valid price range
	if len(bosLevels) < 2 {
		debug(cfg, "Order Block (BOS-based) skipped: need at least 2 BOS levels", map[string]any{
			"bos_levels": len(bosLevels),
		})
		return nil
	}

	// Get the last two BOS levels
	priorBOS := bosLevels[len(bosLevels)-2]
	lastBOS := bosLevels[len(bosLevels)-1]

	// Find the internal level between the last two BOS
	var internalLevel float64
	var internalLevelIdx int
	foundInternal := false

	for _, il := range internalLevels {
		if il.FromBOS == len(bosLevels)-2 && il.ToBOS == len(bosLevels)-1 {
			internalLevel = il.Price
			internalLevelIdx = il.Index
			foundInternal = true
			break
		}
	}

	if !foundInternal {
		// Calculate internal level manually if not found in the list
		// For bearish: find lowest low between the two BOS
		// For bullish: find highest high between the two BOS
		startIdx := priorBOS.Index + 1
		endIdx := lastBOS.Index
		if startIdx >= endIdx || startIdx >= len(candles) || endIdx >= len(candles) {
			debug(cfg, "Order Block (BOS-based) skipped: invalid BOS indices for internal level calculation", map[string]any{
				"prior_bos_idx": priorBOS.Index,
				"last_bos_idx":  lastBOS.Index,
			})
			return nil
		}

		internalDirection := direction
		switch direction {
		case models.TradeSideLong:
			internalDirection = models.DirectionBullish
		case models.TradeSideShort:
			internalDirection = models.DirectionBearish
		}

		if internalDirection == models.DirectionBearish {
			// Bearish: internal level is the lowest low between the two BOS
			internalLevel = candles[startIdx].Low
			internalLevelIdx = startIdx
			for j := startIdx; j < endIdx; j++ {
				if candles[j].Low < internalLevel {
					internalLevel = candles[j].Low
					internalLevelIdx = j
				}
			}
		} else {
			// Bullish: internal level is the highest high between the two BOS
			internalLevel = candles[startIdx].High
			internalLevelIdx = startIdx
			for j := startIdx; j < endIdx; j++ {
				if candles[j].High > internalLevel {
					internalLevel = candles[j].High
					internalLevelIdx = j
				}
			}
		}
	}

	// Define the valid price range for Order Blocks
	var validRangeLow, validRangeHigh float64
	internalDirection := direction
	switch direction {
	case models.TradeSideLong:
		internalDirection = models.DirectionBullish
	case models.TradeSideShort:
		internalDirection = models.DirectionBearish
	}

	if internalDirection == models.DirectionBearish {
		// Bearish: OB must be between internal level (low) and latest BOS high
		// The BOS price is the swing high that was broken, so we use the candle's high at lastBOS.Index
		validRangeLow = internalLevel
		validRangeHigh = candles[lastBOS.Index].High
	} else {
		// Bullish: OB must be between latest BOS low and internal level (high)
		validRangeLow = candles[lastBOS.Index].Low
		validRangeHigh = internalLevel
	}

	debug(cfg, "Order Block (BOS-based) valid price range", map[string]any{
		"direction":          direction,
		"internal_level":     internalLevel,
		"internal_level_idx": internalLevelIdx,
		"prior_bos_idx":      priorBOS.Index,
		"last_bos_idx":       lastBOS.Index,
		"valid_range_low":    validRangeLow,
		"valid_range_high":   validRangeHigh,
	})

	// Use the max lookback from the end for Order Block detection
	startIdx := len(candles) - cfg.OrderBlockMaxLookback
	if startIdx < 0 {
		startIdx = 0
	}

	// Slice candles from the starting point to detect Order Blocks
	obCandles := candles[startIdx:]

	// Detect Order Blocks in the sliced candles
	orderBlocks := DetectOrderBlocks(obCandles, internalDirection, cfg)
	if len(orderBlocks) == 0 {
		debug(cfg, "Order Block (BOS-based): no valid order blocks found", map[string]any{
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

	// Absolute max age from current candle
	maxAgeFromCurrent := cfg.OrderBlockMaxAgeCandles
	currentCandleIdx := len(candles) - 1
	maxAgeAfterLastBOS := cfg.OrderBlockMaxAgeAfterLastBOSCandles

	// Collect ALL valid order blocks that are within the BOS-defined price range
	var results []*models.PatternResult
	for _, ob := range orderBlocks {
		if ob.Direction != internalDirection || !ob.IsValid {
			continue
		}

		// Age validation: Absolute max age from current candle
		if maxAgeFromCurrent > 0 {
			candlesAgo := currentCandleIdx - ob.StartIdx
			if candlesAgo > maxAgeFromCurrent {
				debug(cfg, "Order Block (BOS-based) filtered by absolute age", map[string]any{
					"direction":    direction,
					"ob_start_idx": ob.StartIdx,
					"candles_ago":  candlesAgo,
					"max_age":      maxAgeFromCurrent,
					"ob_high":      ob.High,
					"ob_low":       ob.Low,
				})
				continue
			}
		}

		// Age validation: Max candles AFTER the latest BOS
		// If an OB forms long after the latest BOS, it's usually stale/late for entry.
		if maxAgeAfterLastBOS > 0 && ob.StartIdx >= lastBOS.Index {
			after := ob.StartIdx - lastBOS.Index
			if after > maxAgeAfterLastBOS {
				debug(cfg, "Order Block (BOS-based) filtered by age after last BOS", map[string]any{
					"direction":     direction,
					"ob_start_idx":  ob.StartIdx,
					"last_bos_idx":  lastBOS.Index,
					"after_bos":     after,
					"max_after_bos": maxAgeAfterLastBOS,
					"ob_high":       ob.High,
					"ob_low":        ob.Low,
				})
				continue
			}
		}

		// BOS-based price range validation
		// OB must be within the valid price range (between internal level and latest BOS)
		obMidpoint := (ob.High + ob.Low) / 2
		if obMidpoint < validRangeLow || obMidpoint > validRangeHigh {
			debug(cfg, "Order Block (BOS-based) REJECTED: outside valid price range", map[string]any{
				"direction":        direction,
				"ob_high":          ob.High,
				"ob_low":           ob.Low,
				"ob_midpoint":      obMidpoint,
				"valid_range_low":  validRangeLow,
				"valid_range_high": validRangeHigh,
			})
			continue
		}

		// Invalidation check using shared function
		invalidationStartIdx := ob.ImpulsiveEndIdx + 1
		if invalidationStartIdx <= ob.EndIdx {
			invalidationStartIdx = ob.EndIdx + 1
		}
		lastClosedIdx := len(candles) - 2

		if invalidIdx := IsZoneInvalidatedByMidpoint(ob.Low, ob.High, internalDirection, candles, invalidationStartIdx, lastClosedIdx); invalidIdx >= 0 {
			debug(cfg, "Order Block (BOS-based) INVALIDATED: candle closed beyond 50% of OB zone", map[string]any{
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

		// Zone-based SL at exact OB edge (no buffer; execution no longer adds sl_buffer_percent)
		var slPrice float64
		if internalDirection == models.DirectionBullish {
			slPrice = ob.Low
		} else {
			slPrice = ob.High
		}

		debug(cfg, "Order Block (BOS-based) pattern detected", map[string]any{
			"direction":        direction,
			"ob_high":          ob.High,
			"ob_low":           ob.Low,
			"entry_price":      entryPrice,
			"sl_price":         slPrice,
			"valid_range_low":  validRangeLow,
			"valid_range_high": validRangeHigh,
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
		debug(cfg, "Order Block (BOS-based): no aligned patterns found", map[string]any{
			"direction":    direction,
			"order_blocks": len(orderBlocks),
		})
	}

	return results
}

// DetectAllFVGPatternsWithBOS detects FVGs validated by BOS chain structure (NO CHOCH required).
// Instead of requiring CHOCH, this validates FVGs based on their price position relative to:
// - For bearish: FVG must be in the price range between the internal level (lowest low between last 2 BOS) and the latest BOS high
// - For bullish: FVG must be in the price range between the internal level (highest high between last 2 BOS) and the latest BOS low
func DetectAllFVGPatternsWithBOS(candles models.CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, symbol string, swingCandles models.CandleSlice, bosLevels []models.BOSLevel, internalLevels []models.InternalLevel) []*models.PatternResult {
	debugLog := func(msg string, fields map[string]any) {
		if cfg.DebugLog != nil {
			fields["symbol"] = symbol
			cfg.DebugLog(msg, fields)
		}
	}

	if !cfg.FVGEnabled || len(candles) < 10 {
		debugLog("FVG (BOS-based): disabled or insufficient candles", map[string]any{"enabled": cfg.FVGEnabled, "candles": len(candles)})
		return nil
	}

	// Need at least 2 BOS levels to define the valid price range
	if len(bosLevels) < 2 {
		debugLog("FVG (BOS-based): need at least 2 BOS levels", map[string]any{"bos_levels": len(bosLevels)})
		return nil
	}

	// Get the last two BOS levels
	priorBOS := bosLevels[len(bosLevels)-2]
	lastBOS := bosLevels[len(bosLevels)-1]

	// Find the internal level between the last two BOS
	var internalLevel float64
	foundInternal := false

	for _, il := range internalLevels {
		if il.FromBOS == len(bosLevels)-2 && il.ToBOS == len(bosLevels)-1 {
			internalLevel = il.Price
			foundInternal = true
			break
		}
	}

	// Convert trade direction to internal direction
	internalDirection := normalizeDirection(direction)

	if !foundInternal {
		// Calculate internal level manually if not found in the list
		startIdx := priorBOS.Index + 1
		endIdx := lastBOS.Index
		if startIdx >= endIdx || startIdx >= len(candles) || endIdx >= len(candles) {
			debugLog("FVG (BOS-based): invalid BOS indices for internal level calculation", map[string]any{
				"prior_bos_idx": priorBOS.Index,
				"last_bos_idx":  lastBOS.Index,
			})
			return nil
		}

		if internalDirection == models.DirectionBearish {
			internalLevel = candles[startIdx].Low
			for j := startIdx; j < endIdx; j++ {
				if candles[j].Low < internalLevel {
					internalLevel = candles[j].Low
				}
			}
		} else {
			internalLevel = candles[startIdx].High
			for j := startIdx; j < endIdx; j++ {
				if candles[j].High > internalLevel {
					internalLevel = candles[j].High
				}
			}
		}
	}

	// Define the valid price range for FVGs
	var validRangeLow, validRangeHigh float64

	if internalDirection == models.DirectionBearish {
		// Bearish: FVG must be between internal level (low) and latest BOS high
		validRangeLow = internalLevel
		validRangeHigh = candles[lastBOS.Index].High
	} else {
		// Bullish: FVG must be between latest BOS low and internal level (high)
		validRangeLow = candles[lastBOS.Index].Low
		validRangeHigh = internalLevel
	}

	debugLog("FVG (BOS-based): valid price range", map[string]any{
		"direction":        direction,
		"internal_level":   internalLevel,
		"prior_bos_idx":    priorBOS.Index,
		"last_bos_idx":     lastBOS.Index,
		"valid_range_low":  validRangeLow,
		"valid_range_high": validRangeHigh,
	})

	// Use swingCandles for SL detection if provided, otherwise use candles
	slCandles := candles
	if len(swingCandles) > 0 {
		slCandles = swingCandles
	}

	// Build FVG config from pattern config
	swingLookback := cfg.FVGSwingLookback
	if swingLookback == 0 {
		swingLookback = 10
	}
	fvgConfig := models.FVGConfig{
		MinGapATRPct:      cfg.FVGMinGapATRPct,
		ATRPeriod:         20,
		SwingLookback:     swingLookback,
		ImpulseVolumeMult: cfg.FVGImpulseVolumeMult,
		VolumeAvgPeriod:   cfg.FVGVolumeAvgPeriod,
		MaxWickPct:        cfg.FVGMaxWickPct,
	}
	fvgZones := FindFairValueGaps(candles, internalDirection, fvgConfig)
	if len(fvgZones) == 0 {
		debugLog("FVG (BOS-based): no raw FVG zones found", map[string]any{"direction": internalDirection})
		return nil
	}

	debugLog("FVG (BOS-based): raw zones found", map[string]any{"count": len(fvgZones), "direction": internalDirection})

	// Age filter: FVG must be max N candles from CURRENT candle (absolute limit)
	maxAgeFromCurrent := cfg.FVGMaxAgeCandles
	if maxAgeFromCurrent > 0 {
		currentCandleIdx := len(candles) - 1
		var ageFilteredZones []models.FVGZone
		for _, fvg := range fvgZones {
			candlesAgo := currentCandleIdx - fvg.FVGCandleIdx
			if candlesAgo <= maxAgeFromCurrent {
				ageFilteredZones = append(ageFilteredZones, fvg)
			} else {
				debugLog("FVG (BOS-based): filtered by absolute age", map[string]any{
					"fvg_idx":     fvg.FVGCandleIdx,
					"candles_ago": candlesAgo,
					"max_age":     maxAgeFromCurrent,
				})
			}
		}
		fvgZones = ageFilteredZones

		if len(fvgZones) == 0 {
			debugLog("FVG (BOS-based): all zones filtered by absolute age", map[string]any{"max_age": maxAgeFromCurrent})
			return nil
		}
	}

	// Age filter: FVG must not form too long AFTER the latest BOS
	// (FVGs formed very late after BOS tend to be stale for entry.)
	maxAgeAfterLastBOS := cfg.FVGMaxAgeAfterLastBOSCandles
	if maxAgeAfterLastBOS > 0 {
		var bosAgeFiltered []models.FVGZone
		for _, fvg := range fvgZones {
			if fvg.FVGCandleIdx >= lastBOS.Index {
				after := fvg.FVGCandleIdx - lastBOS.Index
				if after > maxAgeAfterLastBOS {
					debugLog("FVG (BOS-based): filtered by age after last BOS", map[string]any{
						"fvg_idx":       fvg.FVGCandleIdx,
						"last_bos_idx":  lastBOS.Index,
						"after_bos":     after,
						"max_after_bos": maxAgeAfterLastBOS,
					})
					continue
				}
			}
			bosAgeFiltered = append(bosAgeFiltered, fvg)
		}
		fvgZones = bosAgeFiltered
		if len(fvgZones) == 0 {
			debugLog("FVG (BOS-based): all zones filtered by age after last BOS", map[string]any{
				"max_after_bos": maxAgeAfterLastBOS,
			})
			return nil
		}
	}

	// BOS-based price range filter: FVG midpoint must be within valid range
	var rangeFilteredZones []models.FVGZone
	for _, fvg := range fvgZones {
		fvgMidpoint := (fvg.GapTop + fvg.GapBottom) / 2
		if fvgMidpoint >= validRangeLow && fvgMidpoint <= validRangeHigh {
			rangeFilteredZones = append(rangeFilteredZones, fvg)
		} else {
			debugLog("FVG (BOS-based): filtered by price range", map[string]any{
				"fvg_idx":          fvg.FVGCandleIdx,
				"fvg_midpoint":     fvgMidpoint,
				"valid_range_low":  validRangeLow,
				"valid_range_high": validRangeHigh,
			})
		}
	}
	fvgZones = rangeFilteredZones

	if len(fvgZones) == 0 {
		debugLog("FVG (BOS-based): all zones filtered by price range", map[string]any{
			"valid_range_low":  validRangeLow,
			"valid_range_high": validRangeHigh,
		})
		return nil
	}

	debugLog("FVG (BOS-based): after price range filter", map[string]any{"remaining": len(fvgZones)})

	// Create and run the detection pipeline to get ALL valid FVGs
	pipeline := NewFVGDetectionPipeline(cfg, candles, slCandles, direction, poiLow, poiHigh, bosLevels)
	pipeline.DebugLog = debugLog
	results := pipeline.RunAll(fvgZones, direction, poiLow, poiHigh, cfg)

	if len(results) == 0 {
		debugLog("FVG (BOS-based): all zones filtered out by pipeline", map[string]any{"raw_count": len(fvgZones)})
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

	debugLog("FVG (BOS-based): patterns detected", map[string]any{"count": len(patterns)})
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
func DetectOrderBlocks(candles models.CandleSlice, direction string, cfg models.PatternConfig) []models.OrderBlock {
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
