package order_manager

import (
	"context"
	"encoding/json"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// TrailingSLCalculator implements interfaces.TrailingSLCalculator.
type TrailingSLCalculator struct {
	cfg   config.TrailingStopLossConfig
	api   interfaces.ExchangeAPI
	redis *repository.RedisRepository
	log   *logger.Logger
}

// Compile-time interface verification
var _ interfaces.TrailingSLCalculator = (*TrailingSLCalculator)(nil)

// NewTrailingSLCalculator creates a new trailing SL calculator.
func NewTrailingSLCalculator(
	cfg config.TrailingStopLossConfig,
	api interfaces.ExchangeAPI,
	redis *repository.RedisRepository,
	log *logger.Logger,
) *TrailingSLCalculator {
	return &TrailingSLCalculator{
		cfg:   cfg,
		api:   api,
		redis: redis,
		log:   log,
	}
}

// CalculateTrailingSL calculates a new trailing stop loss based on swing points.
// Returns: newSL, profitMultiple, shouldUpdate, updateType, error
// updateType: "breakeven" or "trailing"
func (c *TrailingSLCalculator) CalculateTrailingSL(
	ctx context.Context,
	pair string,
	symbol string,
	side string,
	avgPrice float64,
	currentPrice float64,
	currentSL float64,
	currentTP float64,
) (newSL float64, profitMultiple float64, shouldUpdate bool, updateType string, err error) {
	// Try to get original SL distance from Redis by pair
	var slDistancePct float64
	var originalSL float64

	trade := c.getOriginalTrade(ctx, pair)
	if trade != nil && trade.OriginalSLDistancePct > 0 {
		// Use original SL distance from when trade was placed
		slDistancePct = trade.OriginalSLDistancePct
		originalSL = trade.OriginalSL
		c.log.Debug().
			Str("symbol", symbol).
			Str("pair", pair).
			Float64("original_sl", originalSL).
			Float64("original_sl_distance_pct", slDistancePct).
			Float64("current_sl", currentSL).
			Msg("Using original SL from Redis")
	} else {
		// Fallback: calculate from current SL (only works if SL hasn't been moved)
		slDistance := c.calculateSLDistance(side, avgPrice, currentSL)
		if slDistance <= 0 {
			c.log.Debug().
				Str("symbol", symbol).
				Float64("avg_price", avgPrice).
				Float64("current_sl", currentSL).
				Msg("Invalid SL distance and no original SL in Redis, cannot calculate activation")
			return 0, 0, false, "", nil
		}
		slDistancePct = slDistance * 100
		originalSL = currentSL
	}

	// Get the appropriate tier based on original SL distance
	tier := c.cfg.GetTierForSLDistance(slDistancePct)
	if tier == nil {
		c.log.Debug().
			Str("symbol", symbol).
			Float64("sl_distance_pct", slDistancePct).
			Msg("No matching SL tier found, skipping trailing SL")
		return 0, 0, false, "", nil
	}

	// Calculate original SL distance as ratio for profit multiple calculation
	originalSLDistanceRatio := slDistancePct / 100

	// Calculate current profit distance (as a ratio of entry price)
	profitDistance := c.calculateProfitDistance(side, avgPrice, currentPrice)

	// Calculate how many times the ORIGINAL SL distance we've moved in profit
	profitMultiple = profitDistance / originalSLDistanceRatio

	// Use tier-specific multiples
	breakevenMultiple := tier.BreakevenSLMultiple
	activationMultiple := tier.ActivationSLMultiple
	maxTPPayout := tier.MaxTPPayout

	c.log.Debug().
		Str("symbol", symbol).
		Float64("original_sl_distance_pct", slDistancePct).
		Float64("tier_max_sl", tier.MaxSLDistancePct).
		Float64("breakeven_multiple", breakevenMultiple).
		Float64("activation_multiple", activationMultiple).
		Float64("max_tp_payout", maxTPPayout).
		Float64("profit_multiple", profitMultiple).
		Msg("Using dynamic SL tier")

	// Check if we should close position to book profit (max_tp_payout)
	if maxTPPayout > 0 && profitMultiple >= maxTPPayout {
		c.log.Info().
			Str("symbol", symbol).
			Float64("profit_multiple", profitMultiple).
			Float64("max_tp_payout", maxTPPayout).
			Float64("entry_price", avgPrice).
			Float64("current_price", currentPrice).
			Float64("sl_distance_pct", slDistancePct).
			Msg("💰 Max TP payout reached - closing position to book profit")
		return 0, profitMultiple, true, models.TSLUpdateTypeClosePosition, nil
	}

	// Check if we should move to break-even first
	if breakevenMultiple > 0 && profitMultiple >= breakevenMultiple {
		// Check if SL is not already at or better than break-even
		isAlreadyBreakeven := false
		if side == models.TradeSideLong || side == models.OrderSideBuy {
			// For long: break-even means SL >= entry
			isAlreadyBreakeven = currentSL >= avgPrice
		} else {
			// For short: break-even means SL <= entry
			isAlreadyBreakeven = currentSL <= avgPrice
		}

		if !isAlreadyBreakeven {
			// Move to break-even (entry price)
			c.log.Info().
				Str("symbol", symbol).
				Float64("profit_multiple", profitMultiple).
				Float64("breakeven_multiple", breakevenMultiple).
				Float64("entry_price", avgPrice).
				Float64("current_sl", currentSL).
				Msg("🔒 Moving SL to break-even")
			return avgPrice, profitMultiple, true, models.TSLUpdateTypeBreakeven, nil
		}
	}

	// Check trailing activation threshold
	if profitMultiple < activationMultiple {
		c.log.Debug().
			Str("symbol", symbol).
			Float64("profit_multiple", profitMultiple).
			Float64("activation_multiple", activationMultiple).
			Float64("sl_distance_pct", slDistancePct).
			Float64("profit_distance_pct", profitDistance*100).
			Msg("Position not yet at trailing activation threshold")
		return 0, profitMultiple, false, "", nil
	}

	// Fetch candles - NO defaults, must be set in config
	timeframe := c.cfg.Timeframe
	lookback := c.cfg.CandleLookback

	candles, err := c.api.GetKlines(ctx, symbol, timeframe, lookback)
	if err != nil {
		return 0, profitMultiple, false, "", err
	}

	if len(candles) < 20 {
		c.log.Debug().
			Str("symbol", symbol).
			Int("candles", len(candles)).
			Msg("Not enough candles for trailing SL calculation")
		return 0, profitMultiple, false, "", nil
	}

	// Find swing points - NO defaults, must be set in config
	swingLookback := c.cfg.SwingLookback

	swingCfg := models.SwingConfig{
		Lookback: swingLookback,
	}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	// Calculate new SL based on position side - NO defaults, must be set in config
	slBuffer := c.cfg.SLBufferPct

	if side == models.TradeSideShort || side == models.OrderSideSell {
		newSL = c.calculateShortTrailingSL(swingHighs, slBuffer, currentPrice)
	} else {
		newSL = c.calculateLongTrailingSL(swingLows, slBuffer, currentPrice)
	}

	if newSL == 0 {
		return 0, profitMultiple, false, "", nil
	}

	// Check if new SL is better (only_improve)
	if c.cfg.OnlyImprove && currentSL > 0 {
		if side == models.TradeSideShort || side == models.OrderSideSell {
			if newSL >= currentSL {
				c.log.Debug().
					Str("symbol", symbol).
					Float64("current_sl", currentSL).
					Float64("new_sl", newSL).
					Msg("New SL not better than current for short")
				return 0, profitMultiple, false, "", nil
			}
		} else {
			if newSL <= currentSL {
				c.log.Debug().
					Str("symbol", symbol).
					Float64("current_sl", currentSL).
					Float64("new_sl", newSL).
					Msg("New SL not better than current for long")
				return 0, profitMultiple, false, "", nil
			}
		}
	}

	return newSL, profitMultiple, true, models.TSLUpdateTypeTrailing, nil
}

// calculateSLDistance calculates the SL distance as a ratio of entry price.
func (c *TrailingSLCalculator) calculateSLDistance(
	side string,
	avgPrice float64,
	currentSL float64,
) float64 {
	if currentSL <= 0 || avgPrice <= 0 {
		return 0
	}

	if side == models.OrderSideBuy || side == models.TradeSideLong {
		// For long: SL is below entry, distance = (entry - SL) / entry
		if currentSL < avgPrice {
			return (avgPrice - currentSL) / avgPrice
		}
	} else {
		// For short: SL is above entry, distance = (SL - entry) / entry
		if currentSL > avgPrice {
			return (currentSL - avgPrice) / avgPrice
		}
	}
	return 0
}

// calculateProfitDistance calculates the profit distance as a ratio of entry price.
func (c *TrailingSLCalculator) calculateProfitDistance(
	side string,
	avgPrice float64,
	currentPrice float64,
) float64 {
	if avgPrice <= 0 {
		return 0
	}

	if side == models.OrderSideBuy || side == models.TradeSideLong {
		// For long: profit when price > entry
		return (currentPrice - avgPrice) / avgPrice
	}
	// For short: profit when price < entry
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

// getOriginalTrade fetches the original trade data from Redis by pair.
func (c *TrailingSLCalculator) getOriginalTrade(ctx context.Context, pair string) *models.Trade {
	if c.redis == nil {
		return nil
	}

	key := c.redis.BuildKey("trade", pair)
	data, err := c.redis.Get(ctx, key)
	if err != nil || data == "" {
		return nil
	}

	var trade models.Trade
	if err := json.Unmarshal([]byte(data), &trade); err != nil {
		c.log.Debug().
			Err(err).
			Str("pair", pair).
			Msg("Failed to decode trade from Redis")
		return nil
	}

	return &trade
}
