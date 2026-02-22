package order_manager

import (
	"context"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/pkg/logger"
)

// TrailingSLCalculator implements interfaces.TrailingSLCalculator.
type TrailingSLCalculator struct {
	cfg config.TrailingStopLossConfig
	api interfaces.ExchangeAPI
	log *logger.Logger
}

// Compile-time interface verification
var _ interfaces.TrailingSLCalculator = (*TrailingSLCalculator)(nil)

// NewTrailingSLCalculator creates a new trailing SL calculator.
func NewTrailingSLCalculator(
	cfg config.TrailingStopLossConfig,
	api interfaces.ExchangeAPI,
	log *logger.Logger,
) *TrailingSLCalculator {
	return &TrailingSLCalculator{
		cfg: cfg,
		api: api,
		log: log,
	}
}

// CalculateTrailingSL calculates a new trailing stop loss based on swing points.
// Returns: newSL, progressPct, shouldUpdate, error
func (c *TrailingSLCalculator) CalculateTrailingSL(
	ctx context.Context,
	symbol string,
	side string,
	avgPrice float64,
	currentPrice float64,
	currentSL float64,
	currentTP float64,
) (newSL float64, progressPct float64, shouldUpdate bool, err error) {
	// Calculate progress towards TP
	progressPct = c.calculateProgressToTP(side, avgPrice, currentPrice, currentTP)

	// Check activation threshold
	activationPct := c.cfg.ActivationProfitPct
	if activationPct <= 0 {
		activationPct = 0.3
	}

	if progressPct < activationPct {
		c.log.Debug().
			Str("symbol", symbol).
			Float64("progress_pct", progressPct*100).
			Float64("activation_pct", activationPct*100).
			Msg("Position not yet at activation threshold")
		return 0, progressPct, false, nil
	}

	// Fetch candles
	timeframe := c.cfg.Timeframe
	if timeframe == "" {
		timeframe = "5m"
	}
	lookback := c.cfg.CandleLookback
	if lookback <= 0 {
		lookback = 100
	}

	candles, err := c.api.GetKlines(ctx, symbol, timeframe, lookback)
	if err != nil {
		return 0, progressPct, false, err
	}

	if len(candles) < 20 {
		c.log.Debug().
			Str("symbol", symbol).
			Int("candles", len(candles)).
			Msg("Not enough candles for trailing SL calculation")
		return 0, progressPct, false, nil
	}

	// Find swing points
	swingLookback := c.cfg.SwingLookback
	if swingLookback <= 0 {
		swingLookback = 5
	}

	swingCfg := models.SwingConfig{
		Lookback: swingLookback,
	}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	// Calculate new SL based on position side
	slBuffer := c.cfg.SLBufferPct
	if slBuffer <= 0 {
		slBuffer = 0.002
	}

	if side == "short" || side == "sell" {
		newSL = c.calculateShortTrailingSL(swingHighs, slBuffer)
	} else {
		newSL = c.calculateLongTrailingSL(swingLows, slBuffer)
	}

	if newSL == 0 {
		return 0, progressPct, false, nil
	}

	// Check if new SL is better (only_improve)
	if c.cfg.OnlyImprove && currentSL > 0 {
		if side == "short" || side == "sell" {
			if newSL >= currentSL {
				c.log.Debug().
					Str("symbol", symbol).
					Float64("current_sl", currentSL).
					Float64("new_sl", newSL).
					Msg("New SL not better than current for short")
				return 0, progressPct, false, nil
			}
		} else {
			if newSL <= currentSL {
				c.log.Debug().
					Str("symbol", symbol).
					Float64("current_sl", currentSL).
					Float64("new_sl", newSL).
					Msg("New SL not better than current for long")
				return 0, progressPct, false, nil
			}
		}
	}

	return newSL, progressPct, true, nil
}

// calculateProgressToTP calculates the progress towards take profit.
func (c *TrailingSLCalculator) calculateProgressToTP(
	side string,
	avgPrice float64,
	currentPrice float64,
	currentTP float64,
) float64 {
	if currentTP > 0 {
		if side == "buy" || side == "long" {
			totalDistance := currentTP - avgPrice
			if totalDistance > 0 {
				movedDistance := currentPrice - avgPrice
				return movedDistance / totalDistance
			}
		} else {
			totalDistance := avgPrice - currentTP
			if totalDistance > 0 {
				movedDistance := avgPrice - currentPrice
				return movedDistance / totalDistance
			}
		}
	}

	// Fallback to simple profit percentage
	if side == "buy" || side == "long" {
		return (currentPrice - avgPrice) / avgPrice
	}
	return (avgPrice - currentPrice) / avgPrice
}

// calculateShortTrailingSL calculates trailing SL for short positions.
func (c *TrailingSLCalculator) calculateShortTrailingSL(
	swingHighs []models.SwingPoint,
	slBuffer float64,
) float64 {
	if len(swingHighs) == 0 {
		return 0
	}

	// Find the lowest swing high (tightest SL for short)
	lowestSwingHigh := swingHighs[0]
	for _, sh := range swingHighs[1:] {
		if sh.Price < lowestSwingHigh.Price {
			lowestSwingHigh = sh
		}
	}
	newSL := lowestSwingHigh.Price * (1 + slBuffer)

	c.log.Debug().
		Float64("lowest_swing_high", lowestSwingHigh.Price).
		Int("swing_index", lowestSwingHigh.Index).
		Float64("new_sl", newSL).
		Msg("Calculated trailing SL for short position")

	return newSL
}

// calculateLongTrailingSL calculates trailing SL for long positions.
func (c *TrailingSLCalculator) calculateLongTrailingSL(
	swingLows []models.SwingPoint,
	slBuffer float64,
) float64 {
	if len(swingLows) == 0 {
		return 0
	}

	// Find the highest swing low (tightest SL for long)
	highestSwingLow := swingLows[0]
	for _, sl := range swingLows[1:] {
		if sl.Price > highestSwingLow.Price {
			highestSwingLow = sl
		}
	}
	newSL := highestSwingLow.Price * (1 - slBuffer)

	c.log.Debug().
		Float64("highest_swing_low", highestSwingLow.Price).
		Int("swing_index", highestSwingLow.Index).
		Float64("new_sl", newSL).
		Msg("Calculated trailing SL for long position")

	return newSL
}
