package order_manager

import (
	"context"
	"encoding/json"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
)

// TrailingSLCalculator handles max TP payout and breakeven logic.
// Note: Swing-based trailing SL has been replaced by CHOCH exit strategy.
type TrailingSLCalculator struct {
	cfg   config.TrailingStopLossConfig
	api   interfaces.ExchangeAPI
	redis *repository.RedisRepository
	log   *logger.Logger
}

// MaxTPBreakevenResult contains the result of max TP payout and breakeven check.
type MaxTPBreakevenResult struct {
	UpdateType string
	NewSL      float64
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

// CheckMaxTPAndBreakeven checks for max TP payout and breakeven conditions.
// Returns: profitMultiple, result (nil if no action needed)
func (c *TrailingSLCalculator) CheckMaxTPAndBreakeven(
	ctx context.Context,
	pair string,
	symbol string,
	side string,
	avgPrice float64,
	currentPrice float64,
	currentSL float64,
) (profitMultiple float64, result *MaxTPBreakevenResult) {
	// Try to get original SL distance from Redis by pair
	var slDistancePct float64

	trade := c.getOriginalTrade(ctx, pair)
	if trade != nil && trade.OriginalSLDistancePct > 0 {
		slDistancePct = trade.OriginalSLDistancePct
		c.log.Debug().
			Str("symbol", symbol).
			Str("pair", pair).
			Float64("original_sl_distance_pct", slDistancePct).
			Msg("Using original SL distance from Redis")
	} else {
		// Fallback: calculate from current SL
		slDistance := c.calculateSLDistance(side, avgPrice, currentSL)
		if slDistance <= 0 {
			c.log.Debug().
				Str("symbol", symbol).
				Float64("avg_price", avgPrice).
				Float64("current_sl", currentSL).
				Msg("Invalid SL distance, cannot calculate profit multiple")
			return 0, nil
		}
		slDistancePct = slDistance * 100
	}

	// Get the appropriate tier based on original SL distance
	tier := c.cfg.GetTierForSLDistance(slDistancePct)
	if tier == nil {
		c.log.Debug().
			Str("symbol", symbol).
			Float64("sl_distance_pct", slDistancePct).
			Msg("No matching SL tier found")
		return 0, nil
	}

	// Calculate profit multiple
	originalSLDistanceRatio := slDistancePct / 100
	profitDistance := c.calculateProfitDistance(side, avgPrice, currentPrice)
	profitMultiple = profitDistance / originalSLDistanceRatio

	// Use tier-specific multiples
	breakevenMultiple := tier.BreakevenSLMultiple
	maxTPPayout := tier.MaxTPPayout

	c.log.Debug().
		Str("symbol", symbol).
		Float64("sl_distance_pct", slDistancePct).
		Float64("tier_max_sl", tier.MaxSLDistancePct).
		Float64("breakeven_multiple", breakevenMultiple).
		Float64("max_tp_payout", maxTPPayout).
		Float64("profit_multiple", profitMultiple).
		Msg("Checking max TP and breakeven")

	// Check if we should close position to book profit (max_tp_payout)
	if maxTPPayout > 0 && profitMultiple >= maxTPPayout {
		c.log.Info().
			Str("symbol", symbol).
			Float64("profit_multiple", profitMultiple).
			Float64("max_tp_payout", maxTPPayout).
			Float64("entry_price", avgPrice).
			Float64("current_price", currentPrice).
			Msg("💰 Max TP payout reached - closing position to book profit")
		return profitMultiple, &MaxTPBreakevenResult{
			UpdateType: models.TSLUpdateTypeClosePosition,
			NewSL:      0,
		}
	}

	// Check if we should move to break-even
	if breakevenMultiple > 0 && profitMultiple >= breakevenMultiple {
		isAlreadyBreakeven := false
		if side == models.TradeSideLong || side == models.OrderSideBuy {
			isAlreadyBreakeven = currentSL >= avgPrice
		} else {
			isAlreadyBreakeven = currentSL <= avgPrice
		}

		if !isAlreadyBreakeven {
			c.log.Info().
				Str("symbol", symbol).
				Float64("profit_multiple", profitMultiple).
				Float64("breakeven_multiple", breakevenMultiple).
				Float64("entry_price", avgPrice).
				Float64("current_sl", currentSL).
				Msg("🔒 Moving SL to break-even")
			return profitMultiple, &MaxTPBreakevenResult{
				UpdateType: models.TSLUpdateTypeBreakeven,
				NewSL:      avgPrice,
			}
		}
	}

	return profitMultiple, nil
}

// CalculateTrailingSL is kept for interface compatibility but now only handles max TP and breakeven.
// The actual trailing is done by CHOCH exit strategy.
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
	profitMultiple, result := c.CheckMaxTPAndBreakeven(ctx, pair, symbol, side, avgPrice, currentPrice, currentSL)
	if result != nil {
		return result.NewSL, profitMultiple, true, result.UpdateType, nil
	}
	return 0, profitMultiple, false, "", nil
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
		if currentSL < avgPrice {
			return (avgPrice - currentSL) / avgPrice
		}
	} else {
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
		return (currentPrice - avgPrice) / avgPrice
	}
	return (avgPrice - currentPrice) / avgPrice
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
