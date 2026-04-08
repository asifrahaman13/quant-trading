package order_manager

import (
	"context"
	"encoding/json"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// CHOCHExitCalculator implements CHOCH-based exit strategy.
// Instead of trailing SL based on arbitrary swing points, this uses market structure logic:
// - Entry candle = first BOS
// - Find subsequent BOS (candles whose CLOSE goes beyond previous BOS extreme)
// - Calculate internal level between last two BOS (excluding BOS candles)
// - If any candle CLOSES beyond internal level → CHOCH → EXIT immediately
type CHOCHExitCalculator struct {
	cfg   config.CHOCHExitConfig
	api   interfaces.ExchangeAPI
	redis *repository.RedisRepository
	log   *logger.Logger
}

// BOSPoint represents a Break of Structure point in the BOS chain
type BOSPoint struct {
	Index     int       // Candle index
	Price     float64   // BOS price (the extreme that was broken)
	BreakHigh float64   // High of the BOS candle
	BreakLow  float64   // Low of the BOS candle
	Timestamp time.Time // Timestamp of the BOS candle
}

// CHOCHExitResult contains the result of CHOCH exit check
type CHOCHExitResult struct {
	ShouldExit     bool    // Whether to exit the trade
	Reason         string  // Reason for exit
	InternalLevel  float64 // The internal level that was broken
	BreakPrice     float64 // Price at which CHOCH occurred
	BreakCandleIdx int     // Index of the candle that broke the internal level
	BOSCount       int     // Number of BOS found
	LastBOSIdx     int     // Index of the last BOS candle
	LastBOSPrice   float64 // Price of the last BOS
}

// NewCHOCHExitCalculator creates a new CHOCH exit calculator.
func NewCHOCHExitCalculator(
	cfg config.CHOCHExitConfig,
	api interfaces.ExchangeAPI,
	redis *repository.RedisRepository,
	log *logger.Logger,
) *CHOCHExitCalculator {
	return &CHOCHExitCalculator{
		cfg:   cfg,
		api:   api,
		redis: redis,
		log:   log,
	}
}

// CheckCHOCHExit checks if a CHOCH has occurred that warrants exiting the trade.
// Returns whether to exit and the reason.
func (c *CHOCHExitCalculator) CheckCHOCHExit(
	ctx context.Context,
	pair string,
	symbol string,
	side string,
	entryPrice float64,
	entryTime time.Time,
	candles []models.Candle,
) (*CHOCHExitResult, error) {
	result := &CHOCHExitResult{
		ShouldExit:     false,
		BreakCandleIdx: -1,
		LastBOSIdx:     -1,
	}

	if len(candles) < 10 {
		return result, nil
	}

	// Find entry candle index
	entryIdx := c.findEntryCandleIndex(candles, entryTime)
	if entryIdx < 0 {
		c.log.Debug().
			Str("symbol", symbol).
			Time("entry_time", entryTime).
			Float64("entry_price", entryPrice).
			Msg("Could not find entry candle, using first candle as BOS start")
		entryIdx = 0
	}

	c.log.Debug().
		Str("symbol", symbol).
		Str("side", side).
		Int("entry_idx", entryIdx).
		Float64("entry_price", entryPrice).
		Int("total_candles", len(candles)).
		Msg("Starting CHOCH exit check")

	// Check based on position side
	if side == models.TradeSideShort || side == models.OrderSideSell {
		return c.checkShortCHOCHExit(candles, entryIdx, symbol)
	}
	return c.checkLongCHOCHExit(candles, entryIdx, symbol)
}

// checkShortCHOCHExit checks for CHOCH exit on a SHORT position.
// For SHORT position going in our favor: price makes LOWER LOWS (bearish BOS chain)
// BOS = candle whose CLOSE goes below previous BOS low (close required, not wick)
// Internal level = the HIGH between the last two BOS (the pullback high)
// CHOCH = candle CLOSES ABOVE internal high → structure changed to bullish → EXIT
func (c *CHOCHExitCalculator) checkShortCHOCHExit(
	candles []models.Candle,
	entryIdx int,
	symbol string,
) (*CHOCHExitResult, error) {
	result := &CHOCHExitResult{
		ShouldExit:     false,
		BreakCandleIdx: -1,
		LastBOSIdx:     -1,
	}

	// Use len-2 to exclude the developing (current) candle - only check completed candles
	currentIdx := len(candles) - 2
	if currentIdx < 0 {
		return result, nil
	}

	// Build BOS chain starting from entry candle
	// For SHORT position going in our favor: price makes LOWER LOWS (bearish BOS)
	// Entry candle is the first reference point
	bosChain := c.buildBearishBOSChain(candles, entryIdx, currentIdx)

	result.BOSCount = len(bosChain)

	if len(bosChain) < 2 {
		c.log.Debug().
			Str("symbol", symbol).
			Int("bos_count", len(bosChain)).
			Msg("Not enough BOS for CHOCH check (need at least 2)")
		return result, nil
	}

	// Get last two BOS
	priorBOS := bosChain[len(bosChain)-2]
	lastBOS := bosChain[len(bosChain)-1]

	result.LastBOSIdx = lastBOS.Index
	result.LastBOSPrice = lastBOS.Price

	c.log.Debug().
		Str("symbol", symbol).
		Int("prior_bos_idx", priorBOS.Index).
		Float64("prior_bos_price", priorBOS.Price).
		Int("last_bos_idx", lastBOS.Index).
		Float64("last_bos_price", lastBOS.Price).
		Msg("Found BOS pair for CHOCH check")

	// Find internal HIGH between the two BOS (excluding BOS candles)
	// For bearish structure, internal level is the HIGH between BOS
	if lastBOS.Index-priorBOS.Index < 2 {
		c.log.Debug().
			Str("symbol", symbol).
			Msg("No candles between BOS - cannot find internal level")
		return result, nil
	}

	internalHigh := candles[priorBOS.Index+1].High
	internalHighIdx := priorBOS.Index + 1
	for i := priorBOS.Index + 1; i < lastBOS.Index; i++ {
		if candles[i].High > internalHigh {
			internalHigh = candles[i].High
			internalHighIdx = i
		}
	}

	result.InternalLevel = internalHigh

	c.log.Debug().
		Str("symbol", symbol).
		Float64("internal_high", internalHigh).
		Int("internal_high_idx", internalHighIdx).
		Msg("Found internal HIGH between BOS")

	// Check if any candle AFTER last BOS CLOSES above internal high (close required for CHOCH) → EXIT
	for i := lastBOS.Index + 1; i <= currentIdx; i++ {
		if candles[i].Close > internalHigh {
			result.ShouldExit = true
			result.Reason = "CHOCH: Candle closed above internal high"
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i

			c.log.Info().
				Str("symbol", symbol).
				Float64("internal_high", internalHigh).
				Float64("break_close", candles[i].Close).
				Int("break_idx", i).
				Msg("🚨 CHOCH EXIT SIGNAL: Short position - candle closed above internal high")

			return result, nil
		}
	}

	c.log.Debug().
		Str("symbol", symbol).
		Float64("internal_high", internalHigh).
		Msg("No CHOCH detected - internal high not broken")

	return result, nil
}

// checkLongCHOCHExit checks for CHOCH exit on a LONG position.
// For LONG position going in our favor: price makes HIGHER HIGHS (bullish BOS chain)
// BOS = candle whose CLOSE goes above previous BOS high (close required, not wick)
// Internal level = the LOW between the last two BOS (the pullback low)
// CHOCH = candle CLOSES BELOW internal low → structure changed to bearish → EXIT
func (c *CHOCHExitCalculator) checkLongCHOCHExit(
	candles []models.Candle,
	entryIdx int,
	symbol string,
) (*CHOCHExitResult, error) {
	result := &CHOCHExitResult{
		ShouldExit:     false,
		BreakCandleIdx: -1,
		LastBOSIdx:     -1,
	}

	// Use len-2 to exclude the developing (current) candle - only check completed candles
	currentIdx := len(candles) - 2
	if currentIdx < 0 {
		return result, nil
	}

	// Build BOS chain starting from entry candle
	// For LONG position going in our favor: price makes HIGHER HIGHS (bullish BOS)
	// Entry candle is the first reference point
	bosChain := c.buildBullishBOSChain(candles, entryIdx, currentIdx)

	result.BOSCount = len(bosChain)

	if len(bosChain) < 2 {
		c.log.Debug().
			Str("symbol", symbol).
			Int("bos_count", len(bosChain)).
			Msg("Not enough BOS for CHOCH check (need at least 2)")
		return result, nil
	}

	// Get last two BOS
	priorBOS := bosChain[len(bosChain)-2]
	lastBOS := bosChain[len(bosChain)-1]

	result.LastBOSIdx = lastBOS.Index
	result.LastBOSPrice = lastBOS.Price

	c.log.Debug().
		Str("symbol", symbol).
		Int("prior_bos_idx", priorBOS.Index).
		Float64("prior_bos_price", priorBOS.Price).
		Int("last_bos_idx", lastBOS.Index).
		Float64("last_bos_price", lastBOS.Price).
		Msg("Found BOS pair for CHOCH check")

	// Find internal LOW between the two BOS (excluding BOS candles)
	// For bullish structure, internal level is the LOW between BOS
	if lastBOS.Index-priorBOS.Index < 2 {
		c.log.Debug().
			Str("symbol", symbol).
			Msg("No candles between BOS - cannot find internal level")
		return result, nil
	}

	internalLow := candles[priorBOS.Index+1].Low
	internalLowIdx := priorBOS.Index + 1
	for i := priorBOS.Index + 1; i < lastBOS.Index; i++ {
		if candles[i].Low < internalLow {
			internalLow = candles[i].Low
			internalLowIdx = i
		}
	}

	result.InternalLevel = internalLow

	c.log.Debug().
		Str("symbol", symbol).
		Float64("internal_low", internalLow).
		Int("internal_low_idx", internalLowIdx).
		Msg("Found internal LOW between BOS")

	// Check if any candle AFTER last BOS CLOSES below internal low (close required for CHOCH) → EXIT
	for i := lastBOS.Index + 1; i <= currentIdx; i++ {
		if candles[i].Close < internalLow {
			result.ShouldExit = true
			result.Reason = "CHOCH: Candle closed below internal low"
			result.BreakPrice = candles[i].Close
			result.BreakCandleIdx = i

			c.log.Info().
				Str("symbol", symbol).
				Float64("internal_low", internalLow).
				Float64("break_close", candles[i].Close).
				Int("break_idx", i).
				Msg("🚨 CHOCH EXIT SIGNAL: Long position - candle closed below internal low")

			return result, nil
		}
	}

	c.log.Debug().
		Str("symbol", symbol).
		Float64("internal_low", internalLow).
		Msg("No CHOCH detected - internal low not broken")

	return result, nil
}

// buildBearishBOSChain builds a chain of BOS for a SHORT position (bearish structure).
// BOS = candle whose CLOSE goes below the previous BOS low, extending to lower lows.
func (c *CHOCHExitCalculator) buildBearishBOSChain(
	candles []models.Candle,
	startIdx int,
	endIdx int,
) []BOSPoint {
	if startIdx >= endIdx || startIdx < 0 {
		return nil
	}

	var bosChain []BOSPoint

	// First BOS is the entry candle
	firstBOS := BOSPoint{
		Index:     startIdx,
		Price:     candles[startIdx].Low, // For bearish, track the low
		BreakHigh: candles[startIdx].High,
		BreakLow:  candles[startIdx].Low,
		Timestamp: candles[startIdx].Timestamp,
	}
	bosChain = append(bosChain, firstBOS)

	currentBOSLow := candles[startIdx].Low

	// Convert to CandleSlice for swing validation
	candleSlice := models.CandleSlice(candles)

	// Find subsequent BOS - candles whose CLOSE goes below current BOS low (close required, not wick)
	for i := startIdx + 1; i <= endIdx; i++ {
		// BOS = candle's CLOSE goes below current BOS low (close required for valid BOS)
		if candles[i].Close < currentBOSLow {
			// Extend to the lowest low (same logic as watchlist CHOCH)
			extendedIdx := i
			extendedLow := candles[i].Low

			for j := i + 1; j <= endIdx; j++ {
				if candles[j].Low < extendedLow {
					extendedLow = candles[j].Low
					extendedIdx = j
				} else {
					break
				}
			}

			// BOS Swing Validation: The extended BOS candle must be a valid swing low
			if c.cfg.SwingLookback > 0 {
				if !core.IsValidSwingLow(candleSlice, extendedIdx, c.cfg.SwingLookback) {
					// Skip this BOS but continue searching
					i = extendedIdx
					continue
				}
			}

			bos := BOSPoint{
				Index:     extendedIdx,
				Price:     extendedLow,
				BreakHigh: candles[extendedIdx].High,
				BreakLow:  candles[extendedIdx].Low,
				Timestamp: candles[extendedIdx].Timestamp,
			}
			bosChain = append(bosChain, bos)

			currentBOSLow = extendedLow
			i = extendedIdx // Skip to extended position
		}
	}

	return bosChain
}

// buildBullishBOSChain builds a chain of BOS for a LONG position (bullish structure).
// BOS = candle whose CLOSE goes above the previous BOS high, extending to higher highs.
func (c *CHOCHExitCalculator) buildBullishBOSChain(
	candles []models.Candle,
	startIdx int,
	endIdx int,
) []BOSPoint {
	if startIdx >= endIdx || startIdx < 0 {
		return nil
	}

	var bosChain []BOSPoint

	// First BOS is the entry candle
	firstBOS := BOSPoint{
		Index:     startIdx,
		Price:     candles[startIdx].High, // For bullish, track the high
		BreakHigh: candles[startIdx].High,
		BreakLow:  candles[startIdx].Low,
		Timestamp: candles[startIdx].Timestamp,
	}
	bosChain = append(bosChain, firstBOS)

	currentBOSHigh := candles[startIdx].High

	// Convert to CandleSlice for swing validation
	candleSlice := models.CandleSlice(candles)

	// Find subsequent BOS - candles whose CLOSE goes above current BOS high (close required, not wick)
	for i := startIdx + 1; i <= endIdx; i++ {
		// BOS = candle's CLOSE goes above current BOS high (close required for valid BOS)
		if candles[i].Close > currentBOSHigh {
			// Extend to the highest high (same logic as watchlist CHOCH)
			extendedIdx := i
			extendedHigh := candles[i].High

			for j := i + 1; j <= endIdx; j++ {
				if candles[j].High > extendedHigh {
					extendedHigh = candles[j].High
					extendedIdx = j
				} else {
					break
				}
			}

			// BOS Swing Validation: The extended BOS candle must be a valid swing high
			if c.cfg.SwingLookback > 0 {
				isValidSwing := core.IsValidSwingHigh(candleSlice, extendedIdx, c.cfg.SwingLookback)
				c.log.Debug().
					Int("candidate_idx", extendedIdx).
					Float64("candidate_high", extendedHigh).
					Int("swing_lookback", c.cfg.SwingLookback).
					Bool("is_valid_swing", isValidSwing).
					Msg("BOS swing validation check")

				if !isValidSwing {
					// Skip this BOS but continue searching
					i = extendedIdx
					continue
				}
			}

			bos := BOSPoint{
				Index:     extendedIdx,
				Price:     extendedHigh,
				BreakHigh: candles[extendedIdx].High,
				BreakLow:  candles[extendedIdx].Low,
				Timestamp: candles[extendedIdx].Timestamp,
			}
			bosChain = append(bosChain, bos)

			currentBOSHigh = extendedHigh
			i = extendedIdx // Skip to extended position
		}
	}

	return bosChain
}

// findEntryCandleIndex finds the candle index closest to the entry time.
func (c *CHOCHExitCalculator) findEntryCandleIndex(
	candles []models.Candle,
	entryTime time.Time,
) int {
	if len(candles) == 0 {
		return -1
	}

	// Convert entry time to UTC for comparison
	entryTimeUTC := entryTime.UTC()

	c.log.Debug().
		Time("entry_time_utc", entryTimeUTC).
		Time("first_candle", candles[0].Timestamp).
		Time("last_candle", candles[len(candles)-1].Timestamp).
		Msg("Finding entry candle index")

	// Find candle that contains the entry time
	for i, candle := range candles {
		candleTimeUTC := candle.Timestamp.UTC()
		candleEnd := candleTimeUTC.Add(5 * time.Minute)
		if !entryTimeUTC.Before(candleTimeUTC) && entryTimeUTC.Before(candleEnd) {
			c.log.Debug().
				Int("found_idx", i).
				Time("candle_time", candleTimeUTC).
				Msg("Found exact entry candle")
			return i
		}
	}

	// Fallback: find candle closest to entry time
	minDiff := time.Duration(1<<63 - 1)
	closestIdx := -1
	for i, candle := range candles {
		candleTimeUTC := candle.Timestamp.UTC()
		diff := entryTimeUTC.Sub(candleTimeUTC)
		if diff < 0 {
			diff = -diff
		}
		if diff < minDiff {
			minDiff = diff
			closestIdx = i
		}
	}

	c.log.Debug().
		Int("closest_idx", closestIdx).
		Dur("min_diff", minDiff).
		Msg("Using closest candle as entry")

	return closestIdx
}

// GetTradeEntryInfo retrieves the entry information for a trade from Redis.
func (c *CHOCHExitCalculator) GetTradeEntryInfo(ctx context.Context, pair string) (time.Time, float64, bool) {
	if c.redis == nil {
		return time.Time{}, 0, false
	}

	key := c.redis.BuildKey(models.RedisNSTrade, pair)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return time.Time{}, 0, false
	}

	var trade models.Trade
	if err := json.Unmarshal([]byte(data), &trade); err != nil {
		c.log.Debug().
			Err(err).
			Str("pair", pair).
			Msg("Failed to decode trade from Redis")
		return time.Time{}, 0, false
	}

	return trade.CreatedAt, trade.Entry, true
}
