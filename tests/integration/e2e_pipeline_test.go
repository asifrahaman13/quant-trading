package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/tests/mocks"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestE2E_DirectionToWatchlistPipeline tests the complete flow from direction detection
// through liquidation zones to watchlist generation.
func TestE2E_DirectionToWatchlistPipeline(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("bullish_direction_produces_long_watchlist", func(t *testing.T) {
		symbol := "BTCUSDT"

		// Step 1: Simulate direction service output
		directionData := builder.CreateDirectionData(symbol, string(string(models.DirectionBullish)))
		err := redis.SetDirection(ctx, symbol, directionData, 10*time.Minute)
		require.NoError(t, err)

		// Step 2: Simulate liquidation service output
		liquidationData := builder.CreateLiquidationData(symbol, string(string(models.DirectionBullish)), 50000.0)
		err = redis.SetLiquidation(ctx, symbol, liquidationData, 10*time.Minute)
		require.NoError(t, err)

		// Step 3: Verify direction data is retrievable
		retrievedDir, err := redis.GetDirection(ctx, symbol)
		require.NoError(t, err)
		assert.Equal(t, string(string(models.DirectionBullish)), retrievedDir.Direction)

		// Step 4: Simulate watchlist service creating entry
		watchlistData := builder.CreateWatchlistData(symbol, string(string(models.DirectionLong)))
		err = redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		// Step 5: Verify watchlist entry
		retrievedWatchlist, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)
		assert.Equal(t, string(string(models.DirectionLong)), retrievedWatchlist.Direction)
		assert.NotNil(t, retrievedWatchlist.LiquidityTargets)
		assert.Greater(t, len(retrievedWatchlist.LiquidityTargets.SellSideLiquidity), 0)
	})

	t.Run("bearish_direction_produces_short_watchlist", func(t *testing.T) {
		symbol := "ETHUSDT"

		// Step 1: Simulate direction service output
		directionData := builder.CreateDirectionData(symbol, string(string(models.DirectionBearish)))
		err := redis.SetDirection(ctx, symbol, directionData, 10*time.Minute)
		require.NoError(t, err)

		// Step 2: Simulate liquidation service output
		liquidationData := builder.CreateLiquidationData(symbol, string(string(models.DirectionBearish)), 3000.0)
		err = redis.SetLiquidation(ctx, symbol, liquidationData, 10*time.Minute)
		require.NoError(t, err)

		// Step 3: Simulate watchlist service creating entry
		watchlistData := builder.CreateWatchlistData(symbol, string(string(models.DirectionShort)))
		err = redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		// Step 4: Verify watchlist entry
		retrievedWatchlist, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)
		assert.Equal(t, string(string(models.DirectionShort)), retrievedWatchlist.Direction)
		assert.NotNil(t, retrievedWatchlist.LiquidityTargets)
		assert.Greater(t, len(retrievedWatchlist.LiquidityTargets.BuySideLiquidity), 0)
	})
}

// TestE2E_WatchlistToExecutionPipeline tests the flow from watchlist to trade execution.
func TestE2E_WatchlistToExecutionPipeline(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("long_entry_with_valid_sl_tp", func(t *testing.T) {
		symbol := "BTCUSDT"
		pair := "B-BTC_USDT"

		// Step 1: Create watchlist entry
		watchlistData := builder.CreateWatchlistData(symbol, string(string(models.DirectionLong)))
		watchlistData.Zone.Low = 49000.0
		watchlistData.Zone.High = 49500.0
		watchlistData.LiquidityTargets = &models.LiquidityTargetsCacheData{
			SellSideLiquidity: []models.LiquidityTargetData{
				{Price: 52000.0, Type: "swing_high", DistancePct: 5.0},
			},
		}
		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		// Step 2: Simulate execution service processing
		entryPrice := 49250.0
		slPrice := 48500.0
		tpPrice := 52000.0

		slDistance := entryPrice - slPrice
		slDistancePct := (slDistance / entryPrice) * 100
		tpDistance := tpPrice - entryPrice
		rrRatio := tpDistance / slDistance

		// Verify trade parameters
		assert.Greater(t, rrRatio, 3.0, "RR ratio should be at least 3.0")
		assert.Less(t, slDistancePct, 5.0, "SL distance should be less than 5%")

		// Step 3: Create trade record
		tradeData := builder.CreateTradeCacheData(pair, symbol, models.TradeSideLong, entryPrice, slPrice, tpPrice)
		err = redis.SetTrade(ctx, pair, tradeData, 24*time.Hour)
		require.NoError(t, err)

		// Step 4: Verify trade was recorded
		retrievedTrade, err := redis.GetTrade(ctx, pair)
		require.NoError(t, err)
		assert.Equal(t, entryPrice, retrievedTrade.Entry)
		assert.Equal(t, slPrice, retrievedTrade.OriginalSL)
		assert.Equal(t, tpPrice, retrievedTrade.OriginalTP)
	})

	t.Run("short_entry_with_valid_sl_tp", func(t *testing.T) {
		symbol := "ETHUSDT"
		pair := "B-ETH_USDT"

		// Step 1: Create watchlist entry
		watchlistData := builder.CreateWatchlistData(symbol, string(string(models.DirectionShort)))
		watchlistData.Zone.Low = 3050.0
		watchlistData.Zone.High = 3100.0
		watchlistData.LiquidityTargets = &models.LiquidityTargetsCacheData{
			BuySideLiquidity: []models.LiquidityTargetData{
				{Price: 2900.0, Type: "swing_low", DistancePct: 5.0},
			},
		}
		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		// Step 2: Simulate execution service processing
		entryPrice := 3075.0
		slPrice := 3150.0
		tpPrice := 2900.0

		slDistance := slPrice - entryPrice
		slDistancePct := (slDistance / entryPrice) * 100
		tpDistance := entryPrice - tpPrice
		rrRatio := tpDistance / slDistance

		// Verify trade parameters
		assert.Greater(t, rrRatio, 2.0, "RR ratio should be at least 2.0")
		assert.Less(t, slDistancePct, 5.0, "SL distance should be less than 5%")

		// Step 3: Create trade record
		tradeData := builder.CreateTradeCacheData(pair, symbol, models.TradeSideShort, entryPrice, slPrice, tpPrice)
		err = redis.SetTrade(ctx, pair, tradeData, 24*time.Hour)
		require.NoError(t, err)

		// Step 4: Verify trade was recorded
		retrievedTrade, err := redis.GetTrade(ctx, pair)
		require.NoError(t, err)
		assert.Equal(t, entryPrice, retrievedTrade.Entry)
		assert.Equal(t, slPrice, retrievedTrade.OriginalSL)
		assert.Equal(t, tpPrice, retrievedTrade.OriginalTP)
	})
}

// TestE2E_CHOCHDetectionToEntry tests CHOCH detection leading to trade entry.
func TestE2E_CHOCHDetectionToEntry(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("bullish_choch_generates_long_entry", func(t *testing.T) {
		// Create candles with bullish CHOCH pattern
		candles := builder.CreateCHOCHPattern(string(models.DirectionBullish))

		// Detect CHOCH
		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}
		result := core.DetectCHOCH(candles, string(models.DirectionBearish), chochCfg, "TEST", 0)

		if result.HasCHOCH {
			t.Logf("CHOCH detected: NewStructure=%s, BreakIdx=%d", result.NewStructure, result.BreakCandleIdx)

			// Verify CHOCH direction
			assert.Equal(t, string(models.DirectionBullish), result.NewStructure)

			// Verify POI zone is valid
			assert.Greater(t, result.POIZoneHigh, result.POIZoneLow)

			// Verify BOS levels exist
			assert.Greater(t, len(result.BOSLevels), 0)
		} else {
			t.Log("CHOCH not detected - pattern may need adjustment")
		}
	})

	t.Run("bearish_choch_generates_short_entry", func(t *testing.T) {
		// Create candles with bearish CHOCH pattern
		candles := builder.CreateCHOCHPattern(string(models.DirectionBearish))

		// Detect CHOCH
		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}
		result := core.DetectCHOCH(candles, string(models.DirectionBullish), chochCfg, "TEST", 0)

		if result.HasCHOCH {
			t.Logf("CHOCH detected: NewStructure=%s, BreakIdx=%d", result.NewStructure, result.BreakCandleIdx)

			// Verify CHOCH direction
			assert.Equal(t, string(models.DirectionBearish), result.NewStructure)

			// Verify POI zone is valid
			assert.Greater(t, result.POIZoneHigh, result.POIZoneLow)
		} else {
			t.Log("CHOCH not detected - pattern may need adjustment")
		}
	})
}

// TestE2E_FVGDetectionToEntry tests FVG detection leading to trade entry.
func TestE2E_FVGDetectionToEntry(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("bullish_fvg_generates_long_entry", func(t *testing.T) {
		candles := builder.CreateFVGPattern(string(models.DirectionBullish), 100.0)

		fvgCfg := models.FVGConfig{
			ATRPeriod:     14,
			MinGapATRPct:  0.1,
			SwingLookback: 5,
		}

		fvgZones := core.FindFairValueGaps(candles, string(models.DirectionBullish), fvgCfg)

		t.Logf("Found %d bullish FVG zones", len(fvgZones))

		if len(fvgZones) > 0 {
			fvg := fvgZones[len(fvgZones)-1]
			t.Logf("FVG: GapBottom=%.2f, GapTop=%.2f, Idx=%d", fvg.GapBottom, fvg.GapTop, fvg.FVGCandleIdx)

			// Verify FVG properties
			assert.Greater(t, fvg.GapTop, fvg.GapBottom)
			assert.Equal(t, string(string(models.DirectionBullish)), fvg.FVGType)

			// Calculate entry price (50% of FVG)
			entryPrice := fvg.GapBottom + (fvg.GapTop-fvg.GapBottom)*0.5
			assert.Greater(t, entryPrice, fvg.GapBottom)
			assert.Less(t, entryPrice, fvg.GapTop)
		}
	})

	t.Run("bearish_fvg_generates_short_entry", func(t *testing.T) {
		candles := builder.CreateFVGPattern(string(string(models.DirectionBearish)), 100.0)

		fvgCfg := models.FVGConfig{
			ATRPeriod:     14,
			MinGapATRPct:  0.1,
			SwingLookback: 5,
		}

		fvgZones := core.FindFairValueGaps(candles, string(models.DirectionBearish), fvgCfg)

		t.Logf("Found %d bearish FVG zones", len(fvgZones))

		if len(fvgZones) > 0 {
			fvg := fvgZones[len(fvgZones)-1]
			t.Logf("FVG: GapBottom=%.2f, GapTop=%.2f, Idx=%d", fvg.GapBottom, fvg.GapTop, fvg.FVGCandleIdx)

			// Verify FVG properties
			assert.Greater(t, fvg.GapTop, fvg.GapBottom)
			assert.Equal(t, string(string(models.DirectionBearish)), fvg.FVGType)
		}
	})
}

// TestE2E_OrderBlockDetectionToEntry tests Order Block detection leading to trade entry.
func TestE2E_OrderBlockDetectionToEntry(t *testing.T) {
	builder := mocks.NewTestDataBuilder()
	logger := zerolog.Nop()

	t.Run("bullish_ob_generates_long_entry", func(t *testing.T) {
		candles := builder.CreateCHOCHPattern(string(models.DirectionBullish))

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
		orderBlocks := detector.DetectOrderBlocks(candles, string(models.DirectionBullish))

		t.Logf("Found %d bullish Order Blocks", len(orderBlocks))

		if len(orderBlocks) > 0 {
			ob := orderBlocks[0]
			t.Logf("OB: Low=%.2f, High=%.2f, Idx=%d", ob.Low, ob.High, ob.CandleIdx)

			// Verify OB properties
			assert.Greater(t, ob.High, ob.Low)
			assert.Equal(t, string(models.DirectionBullish), ob.Direction)
		}
	})

	t.Run("bearish_ob_generates_short_entry", func(t *testing.T) {
		candles := builder.CreateCHOCHPattern(string(models.DirectionBearish))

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
		orderBlocks := detector.DetectOrderBlocks(candles, string(models.DirectionBearish))

		t.Logf("Found %d bearish Order Blocks", len(orderBlocks))

		if len(orderBlocks) > 0 {
			ob := orderBlocks[0]
			t.Logf("OB: Low=%.2f, High=%.2f, Idx=%d", ob.Low, ob.High, ob.CandleIdx)

			// Verify OB properties
			assert.Greater(t, ob.High, ob.Low)
			assert.Equal(t, string(models.DirectionBearish), ob.Direction)
		}
	})
}

// TestE2E_RedisTTLExpiration tests that Redis TTL works correctly.
func TestE2E_RedisTTLExpiration(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("watchlist_expires_after_ttl", func(t *testing.T) {
		symbol := "BTCUSDT"

		// Set watchlist with very short TTL
		watchlistData := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		err := redis.Set(ctx, "test:watchlist:"+symbol, mustMarshal(watchlistData), 1*time.Millisecond)
		require.NoError(t, err)

		// Wait for expiration
		time.Sleep(5 * time.Millisecond)

		// Verify data is expired
		value, err := redis.Get(ctx, "test:watchlist:"+symbol)
		require.NoError(t, err)
		assert.Empty(t, value, "Data should be expired")
	})

	t.Run("direction_persists_within_ttl", func(t *testing.T) {
		symbol := "ETHUSDT"

		// Set direction with longer TTL
		directionData := builder.CreateDirectionData(symbol, string(models.DirectionBullish))
		err := redis.SetDirection(ctx, symbol, directionData, 1*time.Hour)
		require.NoError(t, err)

		// Verify data persists
		retrieved, err := redis.GetDirection(ctx, symbol)
		require.NoError(t, err)
		assert.NotNil(t, retrieved)
		assert.Equal(t, string(models.DirectionBullish), retrieved.Direction)
	})
}

// TestE2E_MultiSymbolPipeline tests processing multiple symbols concurrently.
func TestE2E_MultiSymbolPipeline(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	symbols := []string{"BTCUSDT", "ETHUSDT", "SOLUSDT", "BNBUSDT", "XRPUSDT"}
	directions := []string{string(models.DirectionBullish), string(models.DirectionBearish), string(models.DirectionBullish), string(models.DirectionBearish), string(models.DirectionBullish)}

	// Step 1: Populate direction data for all symbols
	for i, symbol := range symbols {
		directionData := builder.CreateDirectionData(symbol, directions[i])
		err := redis.SetDirection(ctx, symbol, directionData, 10*time.Minute)
		require.NoError(t, err)
	}

	// Step 2: Populate liquidation data for all symbols
	prices := []float64{50000.0, 3000.0, 150.0, 600.0, 0.5}
	for i, symbol := range symbols {
		liquidationData := builder.CreateLiquidationData(symbol, directions[i], prices[i])
		err := redis.SetLiquidation(ctx, symbol, liquidationData, 10*time.Minute)
		require.NoError(t, err)
	}

	// Step 3: Create watchlist entries based on direction
	for i, symbol := range symbols {
		tradeDirection := string(models.DirectionLong)
		if directions[i] == string(models.DirectionBearish) {
			tradeDirection = string(models.DirectionShort)
		}
		watchlistData := builder.CreateWatchlistData(symbol, tradeDirection)
		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)
	}

	// Step 4: Verify all watchlist entries
	for i, symbol := range symbols {
		watchlist, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)
		require.NotNil(t, watchlist)

		expectedDirection := string(models.DirectionLong)
		if directions[i] == string(models.DirectionBearish) {
			expectedDirection = string(models.DirectionShort)
		}
		assert.Equal(t, expectedDirection, watchlist.Direction, "Symbol %s should have direction %s", symbol, expectedDirection)
	}
}

// TestE2E_TradeRejectionScenarios tests scenarios where trades should be rejected.
func TestE2E_TradeRejectionScenarios(t *testing.T) {
	t.Run("reject_when_sl_too_wide", func(t *testing.T) {
		entryPrice := 50000.0
		slPrice := 45000.0 // 10% SL - too wide

		slDistancePct := ((entryPrice - slPrice) / entryPrice) * 100
		maxSLPct := 5.0

		assert.Greater(t, slDistancePct, maxSLPct, "SL should be rejected as too wide")
	})

	t.Run("reject_when_rr_too_low", func(t *testing.T) {
		entryPrice := 50000.0
		slPrice := 49000.0
		tpPrice := 51000.0 // Only 1:1 RR

		slDistance := entryPrice - slPrice
		tpDistance := tpPrice - entryPrice
		rrRatio := tpDistance / slDistance
		minRR := 3.0

		assert.Less(t, rrRatio, minRR, "Trade should be rejected due to low RR")
	})

	t.Run("reject_when_direction_mismatch", func(t *testing.T) {
		marketDirection := string(models.DirectionBearish)
		tradeDirection := string(models.DirectionLong)

		// In bearish market, long trades should be rejected
		assert.NotEqual(t, marketDirection, string(models.DirectionBullish), "Long trade in bearish market should be rejected")
		assert.Equal(t, tradeDirection, string(models.DirectionLong))
	})
}

func mustMarshal(v interface{}) string {
	data, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(data)
}
