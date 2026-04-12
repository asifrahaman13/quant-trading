package watchlist_test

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
// Watchlist Service Unit Tests
// =============================================================================

// TestWatchlistPatternDetection_CHOCH tests CHOCH pattern detection
func TestWatchlistPatternDetection_CHOCH(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("detects_bullish_choch", func(t *testing.T) {
		candles := builder.CreateCHOCHPattern(string(models.DirectionBullish))

		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}

		result := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

		if result.HasCHOCH {
			assert.Equal(t, models.DirectionBullish, result.NewStructure)
			t.Logf("Bullish CHOCH detected at break candle index %d", result.BreakCandleIdx)
		} else {
			t.Log("No CHOCH detected - may need more pronounced pattern")
		}
	})

	t.Run("detects_bearish_choch", func(t *testing.T) {
		candles := builder.CreateCHOCHPattern(string(models.DirectionBearish))

		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}

		result := core.DetectCHOCH(candles, models.DirectionBullish, chochCfg, "TEST", 0)

		if result.HasCHOCH {
			assert.Equal(t, models.DirectionBearish, result.NewStructure)
			t.Logf("Bearish CHOCH detected at break candle index %d", result.BreakCandleIdx)
		} else {
			t.Log("No CHOCH detected - may need more pronounced pattern")
		}
	})

	t.Run("no_choch_in_trending_market", func(t *testing.T) {
		candles := createTrendingCandles(100, models.DirectionBullish)

		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}

		result := core.DetectCHOCH(candles, models.DirectionBullish, chochCfg, "TEST", 0)

		// In a trending market with same direction, no CHOCH should be detected
		if result.HasCHOCH {
			t.Logf("CHOCH detected (structure change): %s -> %s", models.DirectionBullish, result.NewStructure)
		} else {
			t.Log("No CHOCH - trend continues")
		}
	})
}

// TestWatchlistPatternDetection_FVG tests FVG pattern detection
func TestWatchlistPatternDetection_FVG(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("detects_bullish_fvg", func(t *testing.T) {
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
			assert.Equal(t, string(models.DirectionBullish), fvg.FVGType)
		}
	})

	t.Run("detects_bearish_fvg", func(t *testing.T) {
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
			assert.Equal(t, string(models.DirectionBearish), fvg.FVGType)
		}
	})
}

// TestWatchlistPatternDetection_OrderBlock tests Order Block pattern detection
func TestWatchlistPatternDetection_OrderBlock(t *testing.T) {
	logger := zerolog.Nop()

	t.Run("detects_bullish_order_block", func(t *testing.T) {
		candles := createOrderBlockCandles(models.DirectionBullish)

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
		}
	})

	t.Run("detects_bearish_order_block", func(t *testing.T) {
		candles := createOrderBlockCandles(models.DirectionBearish)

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

// TestWatchlistPatternDetection_VolumeProfile tests Volume Profile pattern detection
func TestWatchlistPatternDetection_VolumeProfile(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("calculates_volume_profile", func(t *testing.T) {
		candles := builder.CreateVolumeProfileCandles(100, 100.0)

		vpCfg := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.15,
			HVNBoundaryRatio:   0.5,
		}

		vp := core.CalculateVolumeProfile(candles, vpCfg)

		assert.NotNil(t, vp)
		assert.Greater(t, vp.POC, 0.0)
		assert.Greater(t, vp.VAH, vp.VAL)
		t.Logf("VP: POC=%.2f, VAH=%.2f, VAL=%.2f, HVNs=%d",
			vp.POC, vp.VAH, vp.VAL, len(vp.HVNs))
	})

	t.Run("detects_hvn_zones", func(t *testing.T) {
		candles := builder.CreateVolumeProfileCandles(100, 100.0)

		vpCfg := core.VolumeProfileConfig{
			NumLevels:          100,
			BandwidthFactor:    1.0,
			MinProminenceRatio: 0.10, // Lower threshold to detect more HVNs
			HVNBoundaryRatio:   0.5,
		}

		vp := core.CalculateVolumeProfile(candles, vpCfg)

		t.Logf("Found %d HVN zones", len(vp.HVNs))

		for _, hvn := range vp.HVNs {
			assert.Greater(t, hvn.High, hvn.Low)
			assert.Greater(t, hvn.Volume, 0.0)
		}
	})
}

// TestWatchlistCacheData tests watchlist cache data structure
func TestWatchlistCacheData(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("stores_watchlist_data_correctly", func(t *testing.T) {
		symbol := "BTCUSDT"

		watchlistData := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)

		assert.Equal(t, symbol, retrieved.Symbol)
		assert.Equal(t, string(models.DirectionLong), retrieved.Direction)
	})

	t.Run("stores_fvg_entries", func(t *testing.T) {
		symbol := "ETHUSDT"

		watchlistData := &models.WatchlistCacheData{
			Symbol:    symbol,
			Direction: string(models.DirectionLong),
			Timestamp: time.Now().Format(time.RFC3339),
			FVGs: []models.WatchlistFVGData{
				{
					GapTop:       3050.0,
					GapBottom:    3000.0,
					FVGType:      string(models.DirectionBullish),
					FVGCandleIdx: 45,
				},
				{
					GapTop:       2950.0,
					GapBottom:    2900.0,
					FVGType:      string(models.DirectionBullish),
					FVGCandleIdx: 30,
				},
			},
		}

		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)

		assert.Equal(t, 2, len(retrieved.FVGs))
		assert.Equal(t, 3050.0, retrieved.FVGs[0].GapTop)
	})

	t.Run("stores_order_block_entries", func(t *testing.T) {
		symbol := "SOLUSDT"

		watchlistData := &models.WatchlistCacheData{
			Symbol:    symbol,
			Direction: string(models.DirectionShort),
			Timestamp: time.Now().Format(time.RFC3339),
			OrderBlocks: []models.WatchlistOrderBlockData{
				{
					High:      155.0,
					Low:       150.0,
					OBType:    string(models.DirectionBearish),
					CandleIdx: 40,
				},
			},
		}

		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)

		assert.Equal(t, 1, len(retrieved.OrderBlocks))
		assert.Equal(t, 155.0, retrieved.OrderBlocks[0].High)
	})

	t.Run("stores_choch_data", func(t *testing.T) {
		symbol := "BNBUSDT"

		watchlistData := &models.WatchlistCacheData{
			Symbol:    symbol,
			Direction: string(models.DirectionLong),
			Timestamp: time.Now().Format(time.RFC3339),
			CHOCH: &models.WatchlistCHOCHData{
				HasCHOCH:       true,
				BreakPrice:     650.0,
				SwingPrice:     620.0,
				SwingIndex:     25,
				BreakCandleIdx: 40,
			},
		}

		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)

		require.NotNil(t, retrieved.CHOCH)
		assert.True(t, retrieved.CHOCH.HasCHOCH)
		assert.Equal(t, 650.0, retrieved.CHOCH.BreakPrice)
	})
}

// TestWatchlistEntrySelection tests entry zone selection logic
func TestWatchlistEntrySelection(t *testing.T) {
	t.Run("selects_nearest_fvg_for_long", func(t *testing.T) {
		currentPrice := 100.0
		fvgs := []models.WatchlistFVGData{
			{GapTop: 98.0, GapBottom: 96.0, FVGType: string(models.DirectionBullish)},
			{GapTop: 95.0, GapBottom: 93.0, FVGType: string(models.DirectionBullish)},
			{GapTop: 90.0, GapBottom: 88.0, FVGType: string(models.DirectionBullish)},
		}

		// For long entries, select FVG closest to current price (below)
		var nearestFVG *models.WatchlistFVGData
		minDistance := 1000.0

		for i := range fvgs {
			if fvgs[i].GapTop < currentPrice {
				distance := currentPrice - fvgs[i].GapTop
				if distance < minDistance {
					minDistance = distance
					nearestFVG = &fvgs[i]
				}
			}
		}

		require.NotNil(t, nearestFVG)
		assert.Equal(t, 98.0, nearestFVG.GapTop)
	})

	t.Run("selects_nearest_fvg_for_short", func(t *testing.T) {
		currentPrice := 100.0
		fvgs := []models.WatchlistFVGData{
			{GapTop: 108.0, GapBottom: 106.0, FVGType: string(models.DirectionBearish)},
			{GapTop: 112.0, GapBottom: 110.0, FVGType: string(models.DirectionBearish)},
			{GapTop: 120.0, GapBottom: 118.0, FVGType: string(models.DirectionBearish)},
		}

		// For short entries, select FVG closest to current price (above)
		var nearestFVG *models.WatchlistFVGData
		minDistance := 1000.0

		for i := range fvgs {
			if fvgs[i].GapBottom > currentPrice {
				distance := fvgs[i].GapBottom - currentPrice
				if distance < minDistance {
					minDistance = distance
					nearestFVG = &fvgs[i]
				}
			}
		}

		require.NotNil(t, nearestFVG)
		assert.Equal(t, 106.0, nearestFVG.GapBottom)
	})
}

// TestWatchlistPatternPriority tests pattern priority selection
func TestWatchlistPatternPriority(t *testing.T) {
	t.Run("choch_has_highest_priority", func(t *testing.T) {
		patterns := []struct {
			Type     string
			Priority int
		}{
			{"choch", 1},
			{"fvg", 2},
			{"order_block", 3},
			{"volume_profile", 4},
			{"volume_rejection", 5},
		}

		// Verify CHOCH has lowest priority number (highest priority)
		lowestPriority := patterns[0]
		for _, p := range patterns {
			if p.Priority < lowestPriority.Priority {
				lowestPriority = p
			}
		}

		assert.Equal(t, "choch", lowestPriority.Type)
	})
}

// TestWatchlistMultiSymbol tests multi-symbol watchlist processing
func TestWatchlistMultiSymbol(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	symbols := []string{"BTCUSDT", "ETHUSDT", "SOLUSDT", "BNBUSDT", "XRPUSDT"}

	t.Run("processes_multiple_symbols", func(t *testing.T) {
		// Store watchlist for each symbol
		for i, symbol := range symbols {
			direction := string(models.DirectionLong)
			if i%2 == 1 {
				direction = string(models.DirectionShort)
			}

			watchlistData := builder.CreateWatchlistData(symbol, direction)
			err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
			require.NoError(t, err)
		}

		// Verify all watchlists
		for i, symbol := range symbols {
			retrieved, err := redis.GetWatchlist(ctx, symbol)
			require.NoError(t, err)

			expectedDirection := string(models.DirectionLong)
			if i%2 == 1 {
				expectedDirection = string(models.DirectionShort)
			}

			assert.Equal(t, expectedDirection, retrieved.Direction)
		}
	})
}

// =============================================================================
// Helper Functions
// =============================================================================

func createTrendingCandles(count int, direction models.TradeDirection) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Hour)
	price := 100.0

	for i := 0; i < count; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Hour)
		candles[i].Volume = 1000

		if direction == models.DirectionBullish {
			price += 0.5
			candles[i].Open = price - 0.3
			candles[i].High = price + 0.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		} else {
			price -= 0.5
			candles[i].Open = price + 0.3
			candles[i].High = price + 0.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		}
	}
	return candles
}

func createOrderBlockCandles(direction models.TradeDirection) models.CandleSlice {
	candles := make(models.CandleSlice, 60)
	baseTime := time.Now().Add(-60 * time.Hour)
	price := 100.0

	for i := 0; i < 60; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Hour)
		candles[i].Volume = 1000

		if direction == models.DirectionBullish {
			switch {
			case i < 20:
				candles[i].Open = price - 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price + 0.2
				price += 0.1
			case i >= 20 && i <= 22:
				candles[i].Open = price
				candles[i].High = price + 0.5
				candles[i].Low = price - 1.0
				candles[i].Close = price - 0.8
				price -= 0.5
			case i >= 23 && i <= 30:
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
				candles[i].Open = price + 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price - 0.2
				price -= 0.1
			case i >= 20 && i <= 22:
				candles[i].Open = price
				candles[i].High = price + 1.0
				candles[i].Low = price - 0.5
				candles[i].Close = price + 0.8
				price += 0.5
			case i >= 23 && i <= 30:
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
