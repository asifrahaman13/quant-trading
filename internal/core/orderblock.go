// Package core provides Order Block detection using SMC (Smart Money Concepts).
package core

import (
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog"
)

// OrderBlockDetector detects Order Blocks in candle data.
type OrderBlockDetector struct {
	config models.OrderBlockConfig
	log    zerolog.Logger
}

// Compile-time interface verification
var _ interfaces.OrderBlockDetector = (*OrderBlockDetector)(nil)

// NewOrderBlockDetector creates a new Order Block detector.
func NewOrderBlockDetector(cfg models.OrderBlockConfig, log zerolog.Logger) *OrderBlockDetector {
	return &OrderBlockDetector{
		config: cfg,
		log:    log,
	}
}

// DetectOrderBlocks finds all Order Blocks in the candle data for the given direction.
// Returns a slice of detected Order Blocks, sorted by recency (most recent first).
func (d *OrderBlockDetector) DetectOrderBlocks(candles CandleSlice, direction string) []models.OrderBlockResult {
	if len(candles) < 5 {
		return nil
	}

	impulsiveColor := d.getImpulsiveColor(direction)
	return d.findOrderBlocks(candles, impulsiveColor, direction)
}

// DetectMostRecentOrderBlock finds the most recent (closest to current price) Order Block.
// Returns the FIRST valid OB found when scanning backwards from the most recent candle.
// Returns nil if no valid Order Block is found.
func (d *OrderBlockDetector) DetectMostRecentOrderBlock(candles CandleSlice, direction string) *models.OrderBlockResult {
	results := d.DetectOrderBlocks(candles, direction)
	if len(results) == 0 {
		return nil
	}

	// Return the first OB found (most recent one, closest to current price)
	best := &results[0]

	d.log.Debug().
		Int("total_obs_found", len(results)).
		Int("selected_ob_idx", best.CandleIdx).
		Float64("selected_ob_high", best.High).
		Float64("selected_ob_low", best.Low).
		Str("direction", direction).
		Msg("🎯 Selected most recent OB")

	return best
}

// getImpulsiveColor determines which candle color to look for based on direction.
func (d *OrderBlockDetector) getImpulsiveColor(direction string) string {
	if direction == models.DirectionBullish {
		return models.CandleColorBullish
	}
	return models.CandleColorBearish
}

// findOrderBlocks scans candles for Order Blocks using the algorithm:
// 1. Go backwards from most recent candle
// 2. Track consecutive impulsive candles (allowing up to MaxOppositeInMove opposite candles in between)
// 3. When we hit MaxOppositeInMove+1 consecutive opposite candles, the FIRST opposite candle is the OB
// 4. Validate with displacement check
func (d *OrderBlockDetector) findOrderBlocks(candles CandleSlice, impulsiveColor, direction string) []models.OrderBlockResult {
	var results []models.OrderBlockResult
	foundOBIndices := make(map[int]bool) // Track which candle indices already have OBs

	lastIdx := len(candles) - 1
	earliestIdx := d.calculateEarliestIdx(lastIdx)

	d.log.Debug().
		Int("min_impulsive", d.config.MinImpulsive).
		Int("max_lookback", d.config.MaxLookback).
		Float64("displacement_mult", d.config.DisplacementMult).
		Int("max_opposite_in_move", d.config.MaxOppositeInMove).
		Int("last_idx", lastIdx).
		Int("earliest_idx", earliestIdx).
		Str("impulsive_color", impulsiveColor).
		Str("direction", direction).
		Msg("🔍 Searching for Order Blocks")

	// Start from the most recent candle and go backwards
	i := lastIdx
	for i >= earliestIdx+d.config.MinImpulsive {
		// Skip until we find an impulsive candle to start tracking
		if !d.isImpulsiveCandle(candles[i], impulsiveColor) {
			i--
			continue
		}

		// Found an impulsive candle - now track the impulsive move backwards
		move := d.trackImpulsiveMoveBackwards(candles, i, earliestIdx, impulsiveColor)
		if move == nil {
			d.log.Debug().
				Int("start_idx", i).
				Float64("candle_high", candles[i].High).
				Float64("candle_low", candles[i].Low).
				Msg("⏭️ No valid impulsive move found from this candle - continuing search")
			i--
			continue
		}

		// The OB candle index is stored in the move
		obCandleIdx := move.OBCandleIdx
		if obCandleIdx < 0 || obCandleIdx >= len(candles) {
			i--
			if i < 0 {
				break
			}
			continue
		}

		obCandle := candles[obCandleIdx]

		obRange := d.calculateCandleRange(obCandle)
		if obRange == 0 {
			i = obCandleIdx - 1
			continue
		}

		// Calculate displacement from OB candle to the end of the impulsive move
		displacement := d.calculateDisplacement(obCandle, candles[move.EndIdx], impulsiveColor)
		if !d.isDisplacementSufficient(displacement, obRange) {
			d.log.Debug().
				Int("ob_idx", obCandleIdx).
				Float64("ob_high", obCandle.High).
				Float64("ob_low", obCandle.Low).
				Float64("ob_range", obRange).
				Float64("displacement", displacement).
				Float64("required", obRange*d.config.DisplacementMult).
				Float64("ratio", displacement/obRange).
				Msg("❌ Insufficient displacement - skipping OB candidate")
			i = obCandleIdx - 1
			continue
		}

		// Skip if we already found an OB at this candle index (deduplication)
		if foundOBIndices[obCandleIdx] {
			i = obCandleIdx - 1
			continue
		}
		foundOBIndices[obCandleIdx] = true

		result := d.createOrderBlockResult(candles, obCandle, obCandleIdx, move, direction, displacement, obRange, lastIdx)
		results = append(results, result)

		d.log.Debug().
			Int("ob_idx", obCandleIdx).
			Float64("ob_high", result.High).
			Float64("ob_low", result.Low).
			Float64("displacement_ratio", result.Strength).
			Int("impulsive_count", move.Count).
			Int("opposite_in_move", move.OppositeCount).
			Str("direction", direction).
			Msg("✅ Order Block found")

		// Continue searching from the next candle
		i--
	}

	d.log.Debug().
		Int("total_obs_found", len(results)).
		Int("final_idx", i).
		Int("earliest_idx", earliestIdx).
		Str("direction", direction).
		Msg("🔍 OB search completed")

	return results
}

// trackImpulsiveMoveBackwards tracks an impulsive move backwards from startIdx.
// Algorithm:
// 1. Start from an impulsive candle (startIdx)
// 2. Go backwards, counting impulsive candles
// 3. Allow up to MaxOppositeInMove CONSECUTIVE opposite candles within the move
// 4. When we hit MaxOppositeInMove+1 CONSECUTIVE opposite candles, the move breaks
// 5. Find the OB: from the breaking streak, select the opposite candle with:
//   - For BEARISH market: highest Close (green candle with highest body top)
//   - For BULLISH market: lowest Close (red candle with lowest body bottom)
//     This ensures the OB zone captures the extreme of the retracement.
func (d *OrderBlockDetector) trackImpulsiveMoveBackwards(candles CandleSlice, startIdx, earliestIdx int, impulsiveColor string) *models.ImpulsiveMove {
	move := &models.ImpulsiveMove{
		EndIdx: startIdx, // The end of the move (most recent impulsive candle)
		Count:  1,        // We start with one impulsive candle
	}

	consecutiveOpposite := 0 // Count of consecutive opposite candles
	firstOppositeIdx := -1   // Index of the FIRST opposite candle in current consecutive streak
	totalOppositeInMove := 0 // Total opposite candles within the valid move

	for j := startIdx - 1; j >= earliestIdx; j-- {
		if d.isImpulsiveCandle(candles[j], impulsiveColor) {
			// Found an impulsive candle - continue the move
			move.Count++

			// Reset consecutive opposite counter, but keep the total
			if consecutiveOpposite > 0 {
				totalOppositeInMove += consecutiveOpposite
				consecutiveOpposite = 0
				firstOppositeIdx = -1
			}
		} else {
			// Found an opposite candle
			consecutiveOpposite++

			// Track the FIRST opposite candle in this consecutive streak (closest to impulsive move)
			if consecutiveOpposite == 1 {
				firstOppositeIdx = j
			}

			// Check if we've exceeded the allowed CONSECUTIVE opposite candles
			if consecutiveOpposite > d.config.MaxOppositeInMove {
				// The move breaks here
				if firstOppositeIdx >= 0 && move.Count >= d.config.MinImpulsive {
					// Find the OB candle with the extreme body from the first opposite candle
					// all the way to the end of the impulsive move (startIdx)
					// This ensures we pick the highest retracement point, not just within the breaking streak
					obIdx := d.findExtremeOppositeInRange(candles, firstOppositeIdx, startIdx, impulsiveColor)

					move.OBCandleIdx = obIdx
					move.OppositeCount = totalOppositeInMove

					d.log.Debug().
						Int("ob_candle_idx", obIdx).
						Int("streak_start_idx", firstOppositeIdx).
						Int("streak_end_idx", j).
						Int("move_end_idx", move.EndIdx).
						Int("search_range_start", firstOppositeIdx).
						Int("search_range_end", startIdx).
						Int("impulsive_count", move.Count).
						Int("opposite_in_move", totalOppositeInMove).
						Int("consecutive_at_break", consecutiveOpposite).
						Float64("ob_high", candles[obIdx].High).
						Float64("ob_low", candles[obIdx].Low).
						Float64("ob_close", candles[obIdx].Close).
						Msg("🎯 Found OB candle (extreme in range from first opposite to move end)")

					return move
				}
				return nil
			}
		}
	}

	// Reached the earliest index without exceeding consecutive opposite limit
	// No valid OB found in this move
	return nil
}

// findExtremeOppositeInRange finds the OPPOSITE candle with the extreme body in the range.
// Searches from startIdx to endIdx (inclusive), only considering opposite-colored candles.
// For BEARISH market (opposite = green/bullish): find the candle with HIGHEST Close
// For BULLISH market (opposite = red/bearish): find the candle with LOWEST Close
// This ensures the OB zone is at the extreme of the retracement.
func (d *OrderBlockDetector) findExtremeOppositeInRange(candles CandleSlice, startIdx, endIdx int, impulsiveColor string) int {
	bestIdx := startIdx

	d.log.Debug().
		Int("start_idx", startIdx).
		Int("end_idx", endIdx).
		Str("impulsive_color", impulsiveColor).
		Msg("🔍 Finding extreme opposite in range")

	if impulsiveColor == models.CandleColorBearish {
		// Bearish market: opposite candles are GREEN (bullish)
		// Find the one with HIGHEST Close (highest body top)
		highestClose := candles[startIdx].Close
		for i := startIdx; i <= endIdx; i++ {
			// Only consider opposite (bullish/green) candles
			if candles[i].IsBullish() {
				d.log.Debug().
					Int("idx", i).
					Float64("close", candles[i].Close).
					Float64("current_highest", highestClose).
					Bool("is_opposite", true).
					Msg("  Checking opposite candle")
				if candles[i].Close > highestClose {
					highestClose = candles[i].Close
					bestIdx = i
				}
			}
		}
		d.log.Debug().
			Int("best_idx", bestIdx).
			Float64("best_close", candles[bestIdx].Close).
			Msg("  Selected candle with highest close")
	} else {
		// Bullish market: opposite candles are RED (bearish)
		// Find the one with LOWEST Close (lowest body bottom)
		lowestClose := candles[startIdx].Close
		for i := startIdx; i <= endIdx; i++ {
			// Only consider opposite (bearish/red) candles
			if candles[i].IsBearish() {
				if candles[i].Close < lowestClose {
					lowestClose = candles[i].Close
					bestIdx = i
				}
			}
		}
	}

	return bestIdx
}

// calculateEarliestIdx calculates the earliest index to search.
func (d *OrderBlockDetector) calculateEarliestIdx(lastIdx int) int {
	earliestIdx := lastIdx - d.config.MaxLookback
	if earliestIdx < 0 {
		earliestIdx = 0
	}
	return earliestIdx
}

// isImpulsiveCandle checks if a candle matches the impulsive color.
func (d *OrderBlockDetector) isImpulsiveCandle(c models.Candle, impulsiveColor string) bool {
	if impulsiveColor == models.CandleColorBearish {
		return c.IsBearish()
	}
	return c.IsBullish()
}

// calculateCandleRange calculates the full range of a candle (High - Low).
func (d *OrderBlockDetector) calculateCandleRange(c models.Candle) float64 {
	return c.High - c.Low
}

// calculateDisplacement calculates the displacement from OB candle to the close of the last impulsive candle.
func (d *OrderBlockDetector) calculateDisplacement(obCandle, lastImpulsiveCandle models.Candle, impulsiveColor string) float64 {
	if impulsiveColor == models.CandleColorBearish {
		return obCandle.Low - lastImpulsiveCandle.Close
	}
	return lastImpulsiveCandle.Close - obCandle.High
}

// isDisplacementSufficient checks if displacement meets the minimum requirement.
func (d *OrderBlockDetector) isDisplacementSufficient(displacement, obBody float64) bool {
	return displacement >= obBody*d.config.DisplacementMult
}

// createOrderBlockResult creates an OrderBlockResult from the detected components.
// Zone selection logic:
// - If candle range > ATRMultiplier * ATR(ATRPeriod), use body (Open/Close) to avoid large wicks
// - Otherwise, use full range (High/Low)
func (d *OrderBlockDetector) createOrderBlockResult(
	candles CandleSlice,
	obCandle models.Candle,
	obCandleIdx int,
	move *models.ImpulsiveMove,
	direction string,
	displacement, obRange float64,
	lastIdx int,
) models.OrderBlockResult {
	// Get ATR config with defaults
	atrPeriod := d.config.ATRPeriod
	if atrPeriod <= 0 {
		atrPeriod = 14
	}
	atrMultiplier := d.config.ATRMultiplier
	if atrMultiplier <= 0 {
		atrMultiplier = 0.5
	}

	// Calculate ATR using the existing CalculateATR function
	atrValues := CalculateATR(candles, atrPeriod)
	atr := 0.0
	if obCandleIdx < len(atrValues) {
		atr = atrValues[obCandleIdx]
	}

	// Calculate candle range
	candleRange := obCandle.High - obCandle.Low

	// Determine zone boundaries based on candle range vs ATR
	var zoneLow, zoneHigh float64
	useBody := false

	if atr > 0 && candleRange > atr*atrMultiplier {
		// Large wick candle - use body instead of full range
		useBody = true
		zoneLow = obCandle.BodyLow()
		zoneHigh = obCandle.BodyHigh()
	} else {
		// Normal candle - use full range
		zoneLow = obCandle.Low
		zoneHigh = obCandle.High
	}

	d.log.Debug().
		Int("ob_idx", obCandleIdx).
		Float64("candle_range", candleRange).
		Int("atr_period", atrPeriod).
		Float64("atr", atr).
		Float64("atr_multiplier", atrMultiplier).
		Float64("threshold", atr*atrMultiplier).
		Bool("use_body", useBody).
		Float64("zone_low", zoneLow).
		Float64("zone_high", zoneHigh).
		Msg("OB zone selection")

	return models.OrderBlockResult{
		CandleIdx:         obCandleIdx,
		Candle:            obCandle,
		High:              zoneHigh,
		Low:               zoneLow,
		Direction:         direction,
		Strength:          displacement / obRange,
		ImpulsiveCount:    move.Count,
		OppositeCount:     move.OppositeCount,
		Age:               lastIdx - obCandleIdx,
		ImpulsiveEndIdx:   move.EndIdx,
		ImpulsiveStartIdx: obCandleIdx,
	}
}
