// Package core provides Order Block detection using SMC (Smart Money Concepts).
package core

import (
	"math"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog"
)

// Type aliases for backward compatibility
type OrderBlockConfig = models.OrderBlockConfig
type OrderBlockResult = models.OrderBlockResult

// OrderBlockDetector detects Order Blocks in candle data.
type OrderBlockDetector struct {
	config OrderBlockConfig
	log    zerolog.Logger
}

// NewOrderBlockDetector creates a new Order Block detector.
func NewOrderBlockDetector(cfg OrderBlockConfig, log zerolog.Logger) *OrderBlockDetector {
	return &OrderBlockDetector{
		config: cfg,
		log:    log,
	}
}

// DetectOrderBlocks finds all Order Blocks in the candle data for the given direction.
// Returns a slice of detected Order Blocks, sorted by recency (most recent first).
func (d *OrderBlockDetector) DetectOrderBlocks(candles CandleSlice, direction string) []OrderBlockResult {
	if len(candles) < 5 {
		return nil
	}

	impulsiveColor := d.getImpulsiveColor(direction)
	return d.findOrderBlocks(candles, impulsiveColor, direction)
}

// DetectMostRecentOrderBlock finds the most recent (closest to current price) Order Block.
// Returns nil if no valid Order Block is found.
func (d *OrderBlockDetector) DetectMostRecentOrderBlock(candles CandleSlice, direction string) *OrderBlockResult {
	results := d.DetectOrderBlocks(candles, direction)
	if len(results) == 0 {
		return nil
	}
	return &results[0]
}

// getImpulsiveColor determines which candle color to look for based on direction.
func (d *OrderBlockDetector) getImpulsiveColor(direction string) string {
	if direction == models.DirectionBullish {
		return models.CandleColorBullish
	}
	return models.CandleColorBearish
}

// findOrderBlocks scans candles for Order Blocks.
func (d *OrderBlockDetector) findOrderBlocks(candles CandleSlice, impulsiveColor, direction string) []OrderBlockResult {
	var results []OrderBlockResult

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

	for i := lastIdx; i >= earliestIdx+d.config.MinImpulsive; i-- {
		if !d.isImpulsiveCandle(candles[i], impulsiveColor) {
			continue
		}

		impulsiveMove := d.findImpulsiveMove(candles, i, earliestIdx, impulsiveColor)
		if impulsiveMove == nil {
			continue
		}

		obCandle, obCandleIdx := d.findOBCandle(candles, impulsiveMove.startIdx, impulsiveColor)
		if obCandle == nil {
			continue
		}

		obBody := d.calculateBodySize(*obCandle)
		if obBody == 0 {
			continue
		}

		displacement := d.calculateDisplacement(*obCandle, candles[impulsiveMove.endIdx], impulsiveColor)
		if !d.isDisplacementSufficient(displacement, obBody) {
			d.log.Debug().
				Float64("ob_body", obBody).
				Float64("displacement", displacement).
				Float64("required", obBody*d.config.DisplacementMult).
				Float64("ratio", displacement/obBody).
				Msg("❌ Insufficient displacement - skipping OB candidate")
			continue
		}

		result := d.createOrderBlockResult(*obCandle, obCandleIdx, impulsiveMove, direction, displacement, obBody, lastIdx)
		results = append(results, result)

		d.log.Debug().
			Int("ob_idx", obCandleIdx).
			Float64("ob_high", result.High).
			Float64("ob_low", result.Low).
			Float64("displacement_ratio", result.Strength).
			Int("impulsive_count", impulsiveMove.count).
			Int("opposite_in_move", impulsiveMove.oppositeCount).
			Str("direction", direction).
			Msg("✅ Order Block found")

		i = obCandleIdx
	}

	return results
}

// impulsiveMove holds information about a detected impulsive move.
type impulsiveMove struct {
	startIdx      int
	endIdx        int
	count         int
	oppositeCount int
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

// isOppositeCandle checks if a candle is the opposite color (potential OB candle).
func (d *OrderBlockDetector) isOppositeCandle(c models.Candle, impulsiveColor string) bool {
	if impulsiveColor == models.CandleColorBearish {
		return c.IsBullish()
	}
	return c.IsBearish()
}

// findImpulsiveMove scans backwards from startIdx to find an impulsive move sequence.
func (d *OrderBlockDetector) findImpulsiveMove(candles CandleSlice, startIdx, earliestIdx int, impulsiveColor string) *impulsiveMove {
	move := &impulsiveMove{
		endIdx:   startIdx,
		startIdx: startIdx,
		count:    1,
	}

	for j := startIdx - 1; j >= earliestIdx; j-- {
		if d.isImpulsiveCandle(candles[j], impulsiveColor) {
			move.count++
			move.startIdx = j
		} else {
			if move.oppositeCount < d.config.MaxOppositeInMove {
				move.oppositeCount++
				move.startIdx = j
			} else {
				break
			}
		}
	}

	if move.count < d.config.MinImpulsive {
		return nil
	}

	return move
}

// findOBCandle finds the Order Block candle (opposite candle before impulsive move).
func (d *OrderBlockDetector) findOBCandle(candles CandleSlice, impulsiveStartIdx int, impulsiveColor string) (*models.Candle, int) {
	obCandleIdx := impulsiveStartIdx - 1
	if obCandleIdx < 0 {
		return nil, -1
	}

	obCandle := candles[obCandleIdx]
	if !d.isOppositeCandle(obCandle, impulsiveColor) {
		return nil, -1
	}

	return &obCandle, obCandleIdx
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
	move *impulsiveMove,
	direction string,
	displacement, obBody float64,
	lastIdx int,
) OrderBlockResult {
	zoneLow := math.Min(obCandle.Open, obCandle.Close)
	zoneHigh := math.Max(obCandle.Open, obCandle.Close)

	return OrderBlockResult{
		CandleIdx:         obCandleIdx,
		Candle:            obCandle,
		High:              zoneHigh,
		Low:               zoneLow,
		Direction:         direction,
		Strength:          displacement / obBody,
		ImpulsiveCount:    move.count,
		OppositeCount:     move.oppositeCount,
		Age:               lastIdx - obCandleIdx,
		ImpulsiveEndIdx:   move.endIdx,
		ImpulsiveStartIdx: move.startIdx,
	}
}
