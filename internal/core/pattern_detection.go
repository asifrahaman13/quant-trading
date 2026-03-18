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
// This pattern identifies trend reversals in market structure using TWO algorithms:
// 1. Original CHOCH: Extreme swing taken out → break of prior opposite swing
// 2. Liquidity Sweep CHOCH: Price sweeps above/below BOS with wick rejection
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

	var chochResult models.CHOCHResult
	var usedAlgorithm string

	// Try Algorithm 2 FIRST: Liquidity Sweep CHOCH (PRIORITY)
	if cfg.CHOCHExhaustionEnabled {
		liquiditySweepResult := DetectCHOCHLiquiditySweep(closedCandles, htfDirection, cfg, poiLow, poiHigh)

		if liquiditySweepResult.HasConfirmation {
			// For CHOCH, PrevStructure should be OPPOSITE of the new direction
			// (we're changing FROM the opposite direction TO the new direction)
			prevStructure := models.DirectionBearish
			if liquiditySweepResult.Direction == models.DirectionBearish {
				prevStructure = models.DirectionBullish
			}

			// Convert liquidity sweep result to CHOCH result format
			// Zone touch is already validated inside DetectCHOCHLiquiditySweep
			chochResult = models.CHOCHResult{
				HasCHOCH:       true,
				NewStructure:   liquiditySweepResult.Direction,
				PrevStructure:  prevStructure,
				SwingIndex:     liquiditySweepResult.ExtremeSwingIdx,
				ProtectedSwing: liquiditySweepResult.ExtremeSwingPrice,
			}
			chochResult.LatestSwingPrice = liquiditySweepResult.SLPrice
			chochResult.LatestSwingIndex = liquiditySweepResult.ExtremeSwingIdx

			if liquiditySweepResult.Direction == models.DirectionBullish {
				chochResult.SwingType = "higher_low"
			} else {
				chochResult.SwingType = "lower_high"
			}

			chochResult.BreakCandleIdx = liquiditySweepResult.ExhaustedSwing2Idx
			if chochResult.BreakCandleIdx >= 0 && chochResult.BreakCandleIdx < len(closedCandles) {
				chochResult.BreakPrice = closedCandles[chochResult.BreakCandleIdx].Close
			}

			// Copy POI zone from liquidity sweep result
			chochResult.POIZoneHigh = liquiditySweepResult.POIZoneHigh
			chochResult.POIZoneLow = liquiditySweepResult.POIZoneLow
			chochResult.POIZoneStartIdx = liquiditySweepResult.POIZoneStartIdx
			chochResult.POIZoneEndIdx = liquiditySweepResult.POIZoneEndIdx

			// Copy BOS levels from liquidity sweep result
			chochResult.BOSLevels = liquiditySweepResult.BOSLevels

			// For liquidity sweep, the "internal level" is the sweep level (last BOS high/low)
			// This is the level that was swept (wicked beyond but closed back)
			chochResult.InternalLevel = liquiditySweepResult.ExhaustedSwing1
			chochResult.InternalLevelIdx = liquiditySweepResult.ExhaustedSwing1Idx

			usedAlgorithm = "liquidity_sweep"
			debug(cfg, "CHOCH detected via Algorithm 2 (Liquidity Sweep) - PRIORITY", map[string]any{
				"htf_direction":       htfDirection,
				"swing_price":         liquiditySweepResult.ExhaustedSwing1,
				"sweep_price":         liquiditySweepResult.ExhaustedSwing2,
				"extreme_swing_price": liquiditySweepResult.ExtremeSwingPrice,
				"new_direction":       liquiditySweepResult.Direction,
			})
		}
	}

	// Try Algorithm 1: Original CHOCH (extreme swing break) - only if Algorithm 2 didn't find anything
	if chochResult.HasCHOCH == false {
		algo1Result := detectCHOCH(closedCandles, htfDirection, cfg, "")
		if algo1Result.HasCHOCH {
			chochResult = algo1Result
			usedAlgorithm = "structure_break"
			debug(cfg, "CHOCH detected via Algorithm 1 (Structure Break)", map[string]any{
				"new_structure":   chochResult.NewStructure,
				"protected_swing": chochResult.ProtectedSwing,
				"break_price":     chochResult.BreakPrice,
			})
		}
	}

	if !chochResult.HasCHOCH {
		debug(cfg, "CHOCH rejected: no valid structure change from either algorithm", map[string]any{
			"htf_direction":           htfDirection,
			"liquidity_sweep_enabled": cfg.CHOCHExhaustionEnabled,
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
			BreakIndex:       chochResult.BreakCandleIdx,
			BreakPrice:       chochResult.BreakPrice,
			BreakTimestamp:   patternCandle.Timestamp.Format(time.RFC3339),
			CandleCount:      len(chochCandles),
			InternalLevel:    chochResult.InternalLevel,
			InternalLevelIdx: chochResult.InternalLevelIdx,
			BOSLevels:        chochResult.BOSLevels,
			InternalLevels:   chochResult.InternalLevels,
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

// DetectCHOCHRawWithHTFSwing detects CHOCH starting from an HTF swing point.
// htfSwingPrice: The price of the HTF swing point (low for bearish, high for bullish)
// htfSwingTimestamp: Unix timestamp of the HTF swing point
// This finds the LTF candle closest to the HTF swing and starts BOS chain building from there.
func DetectCHOCHRawWithHTFSwing(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string, htfSwingPrice float64, htfSwingTimestamp int64) models.CHOCHResult {
	return detectCHOCHPureSMCWithHTFSwing(candles, htfDirection, cfg, symbol, htfSwingPrice, htfSwingTimestamp)
}

// detectCHOCH implements the pure SMC CHOCH detection algorithm.
// This is a wrapper that calls the new pure SMC implementation in choch_smc.go.
func detectCHOCH(candles CandleSlice, htfDirection string, cfg models.PatternConfig, symbol string) models.CHOCHResult {
	return detectCHOCHPureSMC(candles, htfDirection, cfg, symbol)
}

// DetectAllOrderBlockPatterns detects ALL valid Order Block patterns in the zone.
// candles: timeframe candles for OB detection (e.g., 15m)
// swingCandles: timeframe candles for SL swing detection (e.g., 5m), if nil uses candles
// Order Blocks are detected within the max lookback range. Invalidation logic filters stale OBs.
// DetectAllOrderBlockPatterns detects ALL valid Order Block patterns in the zone.
// chochBreakIdx: index of the CHOCH break candle for age validation (-1 to skip age validation)
func DetectAllOrderBlockPatterns(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, swingCandles CandleSlice, chochBreakIdx int) []*models.PatternResult {
	debug(cfg, "Order Block pattern detection started", map[string]any{
		"direction":       direction,
		"candles":         len(candles),
		"swing_candles":   len(swingCandles),
		"enabled":         cfg.OrderBlockEnabled,
		"choch_break_idx": chochBreakIdx,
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

	// Age filter: OB must be max N candles AFTER the CHOCH break candle
	// OBs BEFORE the break candle are always valid
	maxAgeAfterCHOCH := cfg.OrderBlockMaxAgeAfterCHOCHCandles
	// Absolute max age from current candle
	maxAgeFromCurrent := cfg.OrderBlockMaxAgeCandles
	currentCandleIdx := len(candles) - 1

	// Collect ALL valid order blocks that align with the liquidation zone
	var results []*models.PatternResult
	for _, ob := range orderBlocks {
		if ob.Direction != internalDirection || !ob.IsValid {
			continue
		}

		// Age validation 1: OB start index relative to CHOCH break
		if chochBreakIdx >= 0 {
			candlesAfterCHOCH := ob.StartIdx - chochBreakIdx
			// OBs before or at CHOCH break are always valid
			// OBs after CHOCH break must be within maxAgeAfterCHOCH candles
			if candlesAfterCHOCH > maxAgeAfterCHOCH {
				debug(cfg, "Order Block filtered by age (too far after CHOCH)", map[string]any{
					"direction":       direction,
					"ob_start_idx":    ob.StartIdx,
					"choch_break_idx": chochBreakIdx,
					"candles_after":   candlesAfterCHOCH,
					"max_age_after":   maxAgeAfterCHOCH,
					"ob_high":         ob.High,
					"ob_low":          ob.Low,
				})
				continue
			}
		}

		// Age validation 2: Absolute max age from current candle
		if maxAgeFromCurrent > 0 {
			candlesAgo := currentCandleIdx - ob.StartIdx
			if candlesAgo > maxAgeFromCurrent {
				debug(cfg, "Order Block filtered by absolute age (too old from current)", map[string]any{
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

		// Zone-based SL: SL is placed at the opposite side of the Order Block zone
		buffer := cfg.SLBufferPercent
		var slPrice float64

		if internalDirection == models.DirectionBullish {
			// For long: SL at the bottom of the OB zone (with buffer below)
			slPrice = ob.Low * (1 - buffer)
		} else {
			// For short: SL at the top of the OB zone (with buffer above)
			slPrice = ob.High * (1 + buffer)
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

// DetectAllOrderBlockPatternsWithBOS detects Order Blocks validated by BOS chain structure.
// Instead of requiring CHOCH, this validates OBs based on their price position relative to:
// - For bearish: OB must be in the price range between the internal level (lowest low between last 2 BOS) and the latest BOS high
// - For bullish: OB must be in the price range between the internal level (highest high between last 2 BOS) and the latest BOS low
// bosLevels: BOS levels from structure detection
// internalLevels: Internal levels between consecutive BOS pairs
func DetectAllOrderBlockPatternsWithBOS(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, swingCandles CandleSlice, bosLevels []models.BOSLevel, internalLevels []models.InternalLevel) []*models.PatternResult {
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

		// Zone-based SL: SL is placed at the opposite side of the Order Block zone
		buffer := cfg.SLBufferPercent
		var slPrice float64

		if internalDirection == models.DirectionBullish {
			// For long: SL at the bottom of the OB zone (with buffer below)
			slPrice = ob.Low * (1 - buffer)
		} else {
			// For short: SL at the top of the OB zone (with buffer above)
			slPrice = ob.High * (1 + buffer)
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

// DetectFVGPattern detects Fair Value Gap entry patterns for SMC
// DetectAllFVGPatterns detects ALL valid FVG patterns in the zone.
// DetectAllFVGPatterns detects ALL valid FVG patterns in the zone.
// candles: timeframe candles for FVG detection (e.g., 15m)
// swingCandles: timeframe candles for SL swing detection (e.g., 1m), if nil uses candles
// bosLevels: BOS levels from CHOCH detection for optional range filtering
// chochBreakIdx: index of the CHOCH break candle for age validation (-1 to skip age validation)
func DetectAllFVGPatterns(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, symbol string, swingCandles CandleSlice, bosLevels []models.BOSLevel, chochBreakIdx int) []*models.PatternResult {
	debugLog := func(msg string, fields map[string]any) {
		if cfg.DebugLog != nil {
			fields["symbol"] = symbol
			cfg.DebugLog(msg, fields)
		}
	}

	if !cfg.FVGEnabled || len(candles) < 10 {
		debugLog("FVG: disabled or insufficient candles", map[string]any{"enabled": cfg.FVGEnabled, "candles": len(candles)})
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
		debugLog("FVG: no raw FVG zones found", map[string]any{"direction": internalDirection, "min_gap_atr_pct": cfg.FVGMinGapATRPct})
		return nil
	}

	debugLog("FVG: raw zones found", map[string]any{"count": len(fvgZones), "direction": internalDirection})

	// Age filter 1: FVG must be max N candles AFTER the CHOCH break candle
	// FVGs BEFORE the break candle are always valid
	maxAgeAfterCHOCH := cfg.FVGMaxAgeAfterCHOCHCandles

	if chochBreakIdx >= 0 {
		var ageFilteredZones []models.FVGZone
		for _, fvg := range fvgZones {
			// FVG candle index relative to CHOCH break
			candlesAfterCHOCH := fvg.FVGCandleIdx - chochBreakIdx

			// FVGs before or at CHOCH break are always valid
			// FVGs after CHOCH break must be within maxAgeAfterCHOCH candles
			if candlesAfterCHOCH <= maxAgeAfterCHOCH {
				ageFilteredZones = append(ageFilteredZones, fvg)
			} else {
				debugLog("FVG: filtered by age (too far after CHOCH)", map[string]any{
					"fvg_idx":         fvg.FVGCandleIdx,
					"choch_break_idx": chochBreakIdx,
					"candles_after":   candlesAfterCHOCH,
					"max_age_after":   maxAgeAfterCHOCH,
					"gap_top":         fvg.GapTop,
					"gap_bottom":      fvg.GapBottom,
				})
			}
		}
		fvgZones = ageFilteredZones

		if len(fvgZones) == 0 {
			debugLog("FVG: all zones filtered by age", map[string]any{"choch_break_idx": chochBreakIdx, "max_age_after": maxAgeAfterCHOCH})
			return nil
		}
		debugLog("FVG: after age filter", map[string]any{"remaining": len(fvgZones)})
	}

	// Age filter 2: FVG must be max N candles from CURRENT candle (absolute limit)
	maxAgeFromCurrent := cfg.FVGMaxAgeCandles
	if maxAgeFromCurrent > 0 {
		currentCandleIdx := len(candles) - 1
		var absoluteAgeFilteredZones []models.FVGZone
		for _, fvg := range fvgZones {
			candlesAgo := currentCandleIdx - fvg.FVGCandleIdx
			if candlesAgo <= maxAgeFromCurrent {
				absoluteAgeFilteredZones = append(absoluteAgeFilteredZones, fvg)
			} else {
				debugLog("FVG: filtered by absolute age (too old from current)", map[string]any{
					"fvg_idx":     fvg.FVGCandleIdx,
					"candles_ago": candlesAgo,
					"max_age":     maxAgeFromCurrent,
					"gap_top":     fvg.GapTop,
					"gap_bottom":  fvg.GapBottom,
				})
			}
		}
		fvgZones = absoluteAgeFilteredZones

		if len(fvgZones) == 0 {
			debugLog("FVG: all zones filtered by absolute age", map[string]any{"max_age": maxAgeFromCurrent})
			return nil
		}
		debugLog("FVG: after absolute age filter", map[string]any{"remaining": len(fvgZones)})
	}

	// Create and run the detection pipeline to get ALL valid FVGs
	pipeline := NewFVGDetectionPipeline(cfg, candles, slCandles, direction, poiLow, poiHigh, bosLevels)
	pipeline.DebugLog = debugLog
	results := pipeline.RunAll(fvgZones, direction, poiLow, poiHigh, cfg)

	if len(results) == 0 {
		debugLog("FVG: all zones filtered out by pipeline", map[string]any{"raw_count": len(fvgZones)})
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

// DetectAllFVGPatternsWithBOS detects FVGs validated by BOS chain structure (NO CHOCH required).
// Instead of requiring CHOCH, this validates FVGs based on their price position relative to:
// - For bearish: FVG must be in the price range between the internal level (lowest low between last 2 BOS) and the latest BOS high
// - For bullish: FVG must be in the price range between the internal level (highest high between last 2 BOS) and the latest BOS low
func DetectAllFVGPatternsWithBOS(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg models.PatternConfig, symbol string, swingCandles CandleSlice, bosLevels []models.BOSLevel, internalLevels []models.InternalLevel) []*models.PatternResult {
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
		MinGapATRPct:  cfg.FVGMinGapATRPct,
		ATRPeriod:     20,
		SwingLookback: swingLookback,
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

	// Step 4: Check if ANY candle AFTER the extreme low CLOSES above the external high (close required for CHOCH)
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

	// Step 4: Check if ANY candle AFTER the extreme high CLOSES below the external low (close required for CHOCH)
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
