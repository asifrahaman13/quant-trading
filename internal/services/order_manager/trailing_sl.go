package order_manager

import (
	"context"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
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

	// Check activation threshold - NO defaults, must be set in config
	activationPct := c.cfg.ActivationProfitPct

	if progressPct < activationPct {
		c.log.Debug().
			Str("symbol", symbol).
			Float64("progress_pct", progressPct*100).
			Float64("activation_pct", activationPct*100).
			Msg("Position not yet at activation threshold")
		return 0, progressPct, false, nil
	}

	// Fetch candles - NO defaults, must be set in config
	timeframe := c.cfg.Timeframe
	lookback := c.cfg.CandleLookback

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

	// Find swing points - NO defaults, must be set in config
	swingLookback := c.cfg.SwingLookback

	swingCfg := models.SwingConfig{
		Lookback: swingLookback,
	}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	// Calculate new SL based on position side - NO defaults, must be set in config
	slBuffer := c.cfg.SLBufferPct

	if side == "short" || side == "sell" {
		newSL = c.calculateShortTrailingSL(swingHighs, slBuffer, currentPrice)
	} else {
		newSL = c.calculateLongTrailingSL(swingLows, slBuffer, currentPrice)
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
// For short: SL must be ABOVE current price, find the LATEST swing high that is above current price
func (c *TrailingSLCalculator) calculateShortTrailingSL(
	swingHighs []models.SwingPoint,
	slBuffer float64,
	currentPrice float64,
) float64 {
	if len(swingHighs) == 0 {
		return 0
	}

	// Filter swing highs that are ABOVE current price (valid for short SL)
	var validSwingHighs []models.SwingPoint
	for _, sh := range swingHighs {
		if sh.Price > currentPrice {
			validSwingHighs = append(validSwingHighs, sh)
		}
	}

	if len(validSwingHighs) == 0 {
		c.log.Debug().
			Float64("current_price", currentPrice).
			Int("total_swing_highs", len(swingHighs)).
			Msg("No swing highs above current price for short trailing SL")
		return 0
	}

	// Find the LATEST swing high (most recent by index) among valid ones
	latestSwingHigh := validSwingHighs[0]
	for _, sh := range validSwingHighs[1:] {
		if sh.Index > latestSwingHigh.Index {
			latestSwingHigh = sh
		}
	}
	newSL := latestSwingHigh.Price * (1 + slBuffer)

	c.log.Debug().
		Float64("latest_swing_high", latestSwingHigh.Price).
		Int("swing_index", latestSwingHigh.Index).
		Float64("current_price", currentPrice).
		Float64("new_sl", newSL).
		Int("valid_swing_highs", len(validSwingHighs)).
		Msg("Calculated trailing SL for short position (latest swing)")

	return newSL
}

// calculateLongTrailingSL calculates trailing SL for long positions.
// For long: SL must be BELOW current price, find the LATEST swing low that is below current price
func (c *TrailingSLCalculator) calculateLongTrailingSL(
	swingLows []models.SwingPoint,
	slBuffer float64,
	currentPrice float64,
) float64 {
	if len(swingLows) == 0 {
		return 0
	}

	// Filter swing lows that are BELOW current price (valid for long SL)
	var validSwingLows []models.SwingPoint
	for _, sl := range swingLows {
		if sl.Price < currentPrice {
			validSwingLows = append(validSwingLows, sl)
		}
	}

	if len(validSwingLows) == 0 {
		c.log.Debug().
			Float64("current_price", currentPrice).
			Int("total_swing_lows", len(swingLows)).
			Msg("No swing lows below current price for long trailing SL")
		return 0
	}

	// Find the LATEST swing low (most recent by index) among valid ones
	latestSwingLow := validSwingLows[0]
	for _, sl := range validSwingLows[1:] {
		if sl.Index > latestSwingLow.Index {
			latestSwingLow = sl
		}
	}
	newSL := latestSwingLow.Price * (1 - slBuffer)

	c.log.Debug().
		Float64("latest_swing_low", latestSwingLow.Price).
		Int("swing_index", latestSwingLow.Index).
		Float64("current_price", currentPrice).
		Float64("new_sl", newSL).
		Int("valid_swing_lows", len(validSwingLows)).
		Msg("Calculated trailing SL for long position (latest swing)")

	return newSL
}
