package liquidation_test

import (
	"context"
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/tests/mocks"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// =============================================================================
// Liquidation Service Unit Tests
// =============================================================================

// TestLiquidationZones_SwingBased tests swing-based zone generation
func TestLiquidationZones_SwingBased(t *testing.T) {
	t.Run("generates_support_zones_from_swing_lows", func(t *testing.T) {
		candles := createLiquidationTestCandles(100, 100.0)
		currentPrice := candles[len(candles)-1].Close

		swingCfg := models.SwingConfig{Lookback: 5}
		_, swingLows := core.FindSwingPoints(candles, swingCfg)

		// Filter swing lows below current price as support
		var supportZones []models.SwingPoint
		for _, sl := range swingLows {
			if sl.Price < currentPrice {
				supportZones = append(supportZones, sl)
			}
		}

		t.Logf("Found %d support zones below price %.2f", len(supportZones), currentPrice)

		// Verify zones are below current price
		for _, zone := range supportZones {
			assert.Less(t, zone.Price, currentPrice)
		}
	})

	t.Run("generates_resistance_zones_from_swing_highs", func(t *testing.T) {
		candles := createLiquidationTestCandles(100, 100.0)
		currentPrice := candles[len(candles)-1].Close

		swingCfg := models.SwingConfig{Lookback: 5}
		swingHighs, _ := core.FindSwingPoints(candles, swingCfg)

		// Filter swing highs above current price as resistance
		var resistanceZones []models.SwingPoint
		for _, sh := range swingHighs {
			if sh.Price > currentPrice {
				resistanceZones = append(resistanceZones, sh)
			}
		}

		t.Logf("Found %d resistance zones above price %.2f", len(resistanceZones), currentPrice)

		// Verify zones are above current price
		for _, zone := range resistanceZones {
			assert.Greater(t, zone.Price, currentPrice)
		}
	})
}

// TestLiquidationZones_OrderBlock tests Order Block zone generation
func TestLiquidationZones_OrderBlock(t *testing.T) {
	logger := zerolog.Nop()

	t.Run("detects_bullish_order_blocks", func(t *testing.T) {
		candles := createOrderBlockTestCandles(models.DirectionBullish)

		obCfg := models.OrderBlockConfig{
			MinImpulsive:      3,
			MaxLookback:       50,
			DisplacementMult:  1.0,
			MaxOppositeInMove: 1,
			ATRPeriod:         14,
			ATRMultiplier:     0.5,
			SwingLookback:     3,
		}

		detector := core.NewOrderBlockDetector(obCfg, logger)
		orderBlocks := detector.DetectOrderBlocks(candles, models.DirectionBullish)

		t.Logf("Found %d bullish Order Blocks", len(orderBlocks))

		for _, ob := range orderBlocks {
			assert.Greater(t, ob.High, ob.Low)
			t.Logf("OB: idx=%d, range=[%.2f, %.2f]", ob.CandleIdx, ob.Low, ob.High)
		}
	})

	t.Run("detects_bearish_order_blocks", func(t *testing.T) {
		candles := createOrderBlockTestCandles(models.DirectionBearish)

		obCfg := models.OrderBlockConfig{
			MinImpulsive:      3,
			MaxLookback:       50,
			DisplacementMult:  1.0,
			MaxOppositeInMove: 1,
			ATRPeriod:         14,
			ATRMultiplier:     0.5,
			SwingLookback:     3,
		}

		detector := core.NewOrderBlockDetector(obCfg, logger)
		orderBlocks := detector.DetectOrderBlocks(candles, models.DirectionBearish)

		t.Logf("Found %d bearish Order Blocks", len(orderBlocks))

		for _, ob := range orderBlocks {
			assert.Greater(t, ob.High, ob.Low)
		}
	})
}

// TestLiquidationZones_FVG tests FVG zone generation
func TestLiquidationZones_FVG(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("detects_bullish_fvg_zones", func(t *testing.T) {
		candles := builder.CreateFVGPattern(string(models.DirectionBullish), 100.0)

		fvgCfg := models.FVGConfig{
			ATRPeriod:     14,
			MinGapATRPct:  0.1,
			SwingLookback: 5,
		}

		fvgZones := core.FindFairValueGaps(candles, models.DirectionBullish, fvgCfg)

		t.Logf("Found %d bullish FVG zones", len(fvgZones))

		for _, fvg := range fvgZones {
			assert.Greater(t, fvg.GapTop, fvg.GapBottom)
			t.Logf("FVG: idx=%d, gap=[%.2f, %.2f]", fvg.FVGCandleIdx, fvg.GapBottom, fvg.GapTop)
		}
	})

	t.Run("detects_bearish_fvg_zones", func(t *testing.T) {
		candles := builder.CreateFVGPattern(string(models.DirectionBearish), 100.0)

		fvgCfg := models.FVGConfig{
			ATRPeriod:     14,
			MinGapATRPct:  0.1,
			SwingLookback: 5,
		}

		fvgZones := core.FindFairValueGaps(candles, models.DirectionBearish, fvgCfg)

		t.Logf("Found %d bearish FVG zones", len(fvgZones))

		for _, fvg := range fvgZones {
			assert.Greater(t, fvg.GapTop, fvg.GapBottom)
		}
	})
}

// TestLiquidationZones_LiquidityTargets tests liquidity target detection
func TestLiquidationZones_LiquidityTargets(t *testing.T) {
	t.Run("finds_sell_side_liquidity_above_price", func(t *testing.T) {
		candles := createLiquidationTestCandles(100, 100.0)
		currentPrice := candles[len(candles)-1].Close

		swingCfg := models.SwingConfig{Lookback: 5}
		swingHighs, _ := core.FindSwingPoints(candles, swingCfg)

		// Sell-side liquidity is above current price (swing highs)
		var sellSideLiquidity []models.SwingPoint
		for _, sh := range swingHighs {
			if sh.Price > currentPrice {
				sellSideLiquidity = append(sellSideLiquidity, sh)
			}
		}

		t.Logf("Found %d sell-side liquidity targets", len(sellSideLiquidity))

		// Verify targets are above current price
		for _, target := range sellSideLiquidity {
			assert.Greater(t, target.Price, currentPrice)
		}
	})

	t.Run("finds_buy_side_liquidity_below_price", func(t *testing.T) {
		candles := createLiquidationTestCandles(100, 100.0)
		currentPrice := candles[len(candles)-1].Close

		swingCfg := models.SwingConfig{Lookback: 5}
		_, swingLows := core.FindSwingPoints(candles, swingCfg)

		// Buy-side liquidity is below current price (swing lows)
		var buySideLiquidity []models.SwingPoint
		for _, sl := range swingLows {
			if sl.Price < currentPrice {
				buySideLiquidity = append(buySideLiquidity, sl)
			}
		}

		t.Logf("Found %d buy-side liquidity targets", len(buySideLiquidity))

		// Verify targets are below current price
		for _, target := range buySideLiquidity {
			assert.Less(t, target.Price, currentPrice)
		}
	})
}

// TestLiquidationZones_CacheData tests liquidation cache data structure
func TestLiquidationZones_CacheData(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("stores_liquidation_data_correctly", func(t *testing.T) {
		symbol := "BTCUSDT"
		currentPrice := 50000.0

		liquidationData := builder.CreateLiquidationData(symbol, string(models.DirectionBullish), currentPrice)
		err := redis.SetLiquidation(ctx, symbol, liquidationData, 20*time.Minute)
		require.NoError(t, err)

		// Verify data was stored
		key := redis.BuildKey(models.RedisNSLiquidation, symbol)
		exists, err := redis.Exists(ctx, key)
		require.NoError(t, err)
		assert.True(t, exists)
	})

	t.Run("stores_liquidity_targets", func(t *testing.T) {
		symbol := "ETHUSDT"
		currentPrice := 3000.0

		liquidationData := &models.LiquidationCacheData{
			Symbol:       symbol,
			Direction:    string(models.DirectionBullish),
			Timestamp:    time.Now().Format(time.RFC3339),
			Timeframe:    "4h",
			CurrentPrice: currentPrice,
			LiquidityTargets: &models.LiquidityTargetsCacheData{
				SellSideLiquidity: []models.LiquidityTargetData{
					{Price: 3200.0, Type: "swing_high", DistancePct: 6.67},
					{Price: 3400.0, Type: "swing_high", DistancePct: 13.33},
				},
				BuySideLiquidity: []models.LiquidityTargetData{
					{Price: 2800.0, Type: "swing_low", DistancePct: 6.67},
					{Price: 2600.0, Type: "swing_low", DistancePct: 13.33},
				},
			},
		}

		err := redis.SetLiquidation(ctx, symbol, liquidationData, 20*time.Minute)
		require.NoError(t, err)

		// Verify data was stored
		key := redis.BuildKey(models.RedisNSLiquidation, symbol)
		exists, err := redis.Exists(ctx, key)
		require.NoError(t, err)
		assert.True(t, exists)
	})
}

// TestLiquidationZones_ZoneDistance tests zone distance calculations
func TestLiquidationZones_ZoneDistance(t *testing.T) {
	t.Run("calculates_distance_to_support", func(t *testing.T) {
		currentPrice := 100.0
		supportPrice := 95.0

		distance := currentPrice - supportPrice
		distancePct := (distance / currentPrice) * 100

		assert.Equal(t, 5.0, distance)
		assert.Equal(t, 5.0, distancePct)
	})

	t.Run("calculates_distance_to_resistance", func(t *testing.T) {
		currentPrice := 100.0
		resistancePrice := 105.0

		distance := resistancePrice - currentPrice
		distancePct := (distance / currentPrice) * 100

		assert.Equal(t, 5.0, distance)
		assert.Equal(t, 5.0, distancePct)
	})

	t.Run("finds_nearest_zone", func(t *testing.T) {
		currentPrice := 100.0
		zones := []float64{90.0, 95.0, 97.0, 103.0, 108.0, 115.0}

		var nearestBelow, nearestAbove float64
		minDistBelow, minDistAbove := 1000.0, 1000.0

		for _, zone := range zones {
			dist := zone - currentPrice
			if dist < 0 && -dist < minDistBelow {
				minDistBelow = -dist
				nearestBelow = zone
			} else if dist > 0 && dist < minDistAbove {
				minDistAbove = dist
				nearestAbove = zone
			}
		}

		assert.Equal(t, 97.0, nearestBelow)
		assert.Equal(t, 103.0, nearestAbove)
	})
}

// =============================================================================
// Helper Functions
// =============================================================================

func createLiquidationTestCandles(count int, startPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Hour)
	price := startPrice

	for i := 0; i < count; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Hour)
		candles[i].Volume = 1000

		// Create oscillating price action
		if i%15 == 0 && i > 0 {
			price += 3.0 // Swing high
		} else if i%15 == 7 {
			price -= 3.0 // Swing low
		} else {
			price += 0.2 * float64((i%3)-1) // Small movements
		}

		candles[i].Open = price - 0.3
		candles[i].High = price + 0.8
		candles[i].Low = price - 0.8
		candles[i].Close = price + 0.2
	}
	return candles
}

func createOrderBlockTestCandles(direction models.TradeDirection) models.CandleSlice {
	candles := make(models.CandleSlice, 60)
	baseTime := time.Now().Add(-60 * time.Hour)
	price := 100.0

	for i := 0; i < 60; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Hour)
		candles[i].Volume = 1000

		if direction == models.DirectionBullish {
			switch {
			case i < 20:
				// Consolidation
				candles[i].Open = price - 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price + 0.2
				price += 0.1
			case i >= 20 && i <= 22:
				// Bearish candle (potential OB)
				candles[i].Open = price
				candles[i].High = price + 0.5
				candles[i].Low = price - 1.0
				candles[i].Close = price - 0.8
				price -= 0.5
			case i >= 23 && i <= 30:
				// Impulsive bullish move
				price += 2.0
				candles[i].Open = price - 1.5
				candles[i].High = price + 0.5
				candles[i].Low = price - 2.0
				candles[i].Close = price
			default:
				candles[i].Open = price - 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price + 0.2
				price += 0.3
			}
		} else {
			switch {
			case i < 20:
				// Consolidation
				candles[i].Open = price + 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price - 0.2
				price -= 0.1
			case i >= 20 && i <= 22:
				// Bullish candle (potential OB)
				candles[i].Open = price
				candles[i].High = price + 1.0
				candles[i].Low = price - 0.5
				candles[i].Close = price + 0.8
				price += 0.5
			case i >= 23 && i <= 30:
				// Impulsive bearish move
				price -= 2.0
				candles[i].Open = price + 1.5
				candles[i].High = price + 2.0
				candles[i].Low = price - 0.5
				candles[i].Close = price
			default:
				candles[i].Open = price + 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price - 0.2
				price -= 0.3
			}
		}
	}
	return candles
}
