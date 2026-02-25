// Package core provides Order Block detection using SMC (Smart Money Concepts).
package core

import (
	"math"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog"
)

// OrderBlockDetector detects Order Blocks in candle data.
type OrderBlockDetector struct {
	config models.OrderBlockConfig
	log    zerolog.Logger
}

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
			i--
			continue
		}

		// The OB candle index is stored in the move
		obCandleIdx := move.OBCandleIdx
		if obCandleIdx < 0 || obCandleIdx >= len(candles) {
			i = obCandleIdx - 1
			if i < 0 {
				break
			}
			continue
		}

		obCandle := candles[obCandleIdx]

		obBody := d.calculateBodySize(obCandle)
		if obBody == 0 {
			i = obCandleIdx - 1
			continue
		}

		// Calculate displacement from OB candle to the end of the impulsive move
		displacement := d.calculateDisplacement(obCandle, candles[move.EndIdx], impulsiveColor)
		if !d.isDisplacementSufficient(displacement, obBody) {
			d.log.Debug().
				Int("ob_idx", obCandleIdx).
				Float64("ob_high", obCandle.High).
				Float64("ob_low", obCandle.Low).
				Float64("ob_body", obBody).
				Float64("displacement", displacement).
				Float64("required", obBody*d.config.DisplacementMult).
				Float64("ratio", displacement/obBody).
				Msg("❌ Insufficient displacement - skipping OB candidate")
			i = obCandleIdx - 1
			continue
		}

		result := d.createOrderBlockResult(obCandle, obCandleIdx, move, direction, displacement, obBody, lastIdx)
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

		// Continue searching from before the OB candle
		i = obCandleIdx - 1
	}

	return results
}

// trackImpulsiveMoveBackwards tracks an impulsive move backwards from startIdx.
// Algorithm:
// 1. Start from an impulsive candle (startIdx)
// 2. Go backwards, counting impulsive candles
// 3. Allow up to MaxOppositeInMove CONSECUTIVE opposite candles within the move
// 4. When we hit MaxOppositeInMove+1 CONSECUTIVE opposite candles, the FIRST one in that streak is the OB
// 5. The OB is the most recent opposite candle in the consecutive streak that broke the threshold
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

			// Track the FIRST opposite candle in this consecutive streak
			if consecutiveOpposite == 1 {
				firstOppositeIdx = j
			}

			// Check if we've exceeded the allowed CONSECUTIVE opposite candles
			if consecutiveOpposite > d.config.MaxOppositeInMove {
				// The move breaks here - the FIRST opposite candle in this streak is the OB
				if firstOppositeIdx >= 0 && move.Count >= d.config.MinImpulsive {
					move.OBCandleIdx = firstOppositeIdx
					move.OppositeCount = totalOppositeInMove

					d.log.Debug().
						Int("ob_candle_idx", firstOppositeIdx).
						Int("move_end_idx", move.EndIdx).
						Int("impulsive_count", move.Count).
						Int("opposite_in_move", totalOppositeInMove).
						Int("consecutive_at_break", consecutiveOpposite).
						Float64("ob_high", candles[firstOppositeIdx].High).
						Float64("ob_low", candles[firstOppositeIdx].Low).
						Msg("🎯 Found OB candle (first in consecutive streak that exceeded threshold)")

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

// calculateBodySize calculates the body size of a candle.
func (d *OrderBlockDetector) calculateBodySize(c models.Candle) float64 {
	return math.Abs(c.Close - c.Open)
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
func (d *OrderBlockDetector) createOrderBlockResult(
	obCandle models.Candle,
	obCandleIdx int,
	move *models.ImpulsiveMove,
	direction string,
	displacement, obBody float64,
	lastIdx int,
) models.OrderBlockResult {
	zoneLow := math.Min(obCandle.Open, obCandle.Close)
	zoneHigh := math.Max(obCandle.Open, obCandle.Close)

	return models.OrderBlockResult{
		CandleIdx:         obCandleIdx,
		Candle:            obCandle,
		High:              zoneHigh,
		Low:               zoneLow,
		Direction:         direction,
		Strength:          displacement / obBody,
		ImpulsiveCount:    move.Count,
		OppositeCount:     move.OppositeCount,
		Age:               lastIdx - obCandleIdx,
		ImpulsiveEndIdx:   move.EndIdx,
		ImpulsiveStartIdx: obCandleIdx,
	}
}
