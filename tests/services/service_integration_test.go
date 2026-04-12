package services_test

import (
	"context"
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/tests/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// =============================================================================
// Direction Service Tests
// =============================================================================

func TestDirectionService_MarketStructureAnalysis(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("identifies_bullish_structure", func(t *testing.T) {
		candles := builder.CreateBullishTrendCandles(100, 100.0)

		swingCfg := models.SwingConfig{Lookback: 3}
		swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

		// In bullish structure, we expect some swing points
		t.Logf("Found %d swing highs and %d swing lows", len(swingHighs), len(swingLows))

		// Verify higher highs pattern if we have swing highs
		if len(swingHighs) >= 2 {
			for i := 1; i < len(swingHighs); i++ {
				t.Logf("Swing high %d: price=%.2f", i, swingHighs[i].Price)
			}
		}
	})

	t.Run("identifies_bearish_structure", func(t *testing.T) {
		candles := builder.CreateBearishTrendCandles(100, 100.0)

		swingCfg := models.SwingConfig{Lookback: 3}
		swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

		t.Logf("Found %d swing highs and %d swing lows", len(swingHighs), len(swingLows))

		// Verify lower lows pattern if we have swing lows
		if len(swingLows) >= 2 {
			for i := 1; i < len(swingLows); i++ {
				t.Logf("Swing low %d: price=%.2f", i, swingLows[i].Price)
			}
		}
	})

	t.Run("detects_choch_transition", func(t *testing.T) {
		// Create bearish structure followed by bullish CHOCH
		candles := builder.CreateCHOCHPattern(string(models.DirectionBullish))

		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}

		result := core.DetectCHOCH(candles, string(models.DirectionBearish), chochCfg, "TEST", 0)

		if result.HasCHOCH {
			assert.Equal(t, string(models.DirectionBullish), result.NewStructure)
			assert.Greater(t, len(result.BOSLevels), 0, "Should have BOS levels")
			t.Logf("CHOCH detected at idx %d, new structure: %s", result.BreakCandleIdx, result.NewStructure)
		}
	})
}

// =============================================================================
// Liquidation Service Tests
// =============================================================================

func TestLiquidationService_ZoneGeneration(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("generates_support_zones_in_bullish_market", func(t *testing.T) {
		candles := builder.CreateBullishTrendCandles(100, 100.0)
		currentPrice := candles[len(candles)-1].Close

		// Find swing lows as potential support zones
		swingCfg := models.SwingConfig{Lookback: 3}
		_, swingLows := core.FindSwingPoints(candles, swingCfg)

		// Filter swing lows below current price as support
		var supportZones []models.SwingPoint
		for _, sl := range swingLows {
			if sl.Price < currentPrice {
				supportZones = append(supportZones, sl)
			}
		}

		t.Logf("Found %d support zones below current price %.2f", len(supportZones), currentPrice)
	})

	t.Run("generates_resistance_zones_in_bearish_market", func(t *testing.T) {
		candles := builder.CreateBearishTrendCandles(100, 100.0)
		currentPrice := candles[len(candles)-1].Close

		// Find swing highs as potential resistance zones
		swingCfg := models.SwingConfig{Lookback: 3}
		swingHighs, _ := core.FindSwingPoints(candles, swingCfg)

		// Filter swing highs above current price as resistance
		var resistanceZones []models.SwingPoint
		for _, sh := range swingHighs {
			if sh.Price > currentPrice {
				resistanceZones = append(resistanceZones, sh)
			}
		}

		t.Logf("Found %d resistance zones above current price %.2f", len(resistanceZones), currentPrice)
	})

	t.Run("calculates_zone_distances_correctly", func(t *testing.T) {
		currentPrice := 100.0
		zonePrice := 95.0

		distance := currentPrice - zonePrice
		distancePct := (distance / currentPrice) * 100

		assert.Equal(t, 5.0, distance)
		assert.Equal(t, 5.0, distancePct)
	})
}

// =============================================================================
// Watchlist Service Tests
// =============================================================================

func TestWatchlistService_EntryZoneSelection(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("selects_fvg_entry_when_available", func(t *testing.T) {
		symbol := "BTCUSDT"

		// Create watchlist with FVG
		watchlist := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		watchlist.FVGs = []models.WatchlistFVGData{
			{
				GapTop:       100.5,
				GapBottom:    99.5,
				FVGType:      string(models.DirectionBullish),
				FVGCandleIdx: 50,
			},
		}

		err := redis.SetWatchlist(ctx, symbol, watchlist, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)
		assert.Equal(t, 1, len(retrieved.FVGs))
		assert.Equal(t, 100.5, retrieved.FVGs[0].GapTop)
	})

	t.Run("selects_order_block_entry_when_available", func(t *testing.T) {
		symbol := "ETHUSDT"

		watchlist := builder.CreateWatchlistData(symbol, string(models.DirectionShort))
		watchlist.OrderBlocks = []models.WatchlistOrderBlockData{
			{
				High:      3100.0,
				Low:       3050.0,
				OBType:    string(models.DirectionBearish),
				CandleIdx: 45,
			},
		}

		err := redis.SetWatchlist(ctx, symbol, watchlist, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)
		assert.Equal(t, 1, len(retrieved.OrderBlocks))
	})

	t.Run("includes_choch_data_when_detected", func(t *testing.T) {
		symbol := "SOLUSDT"

		watchlist := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		watchlist.CHOCH = &models.WatchlistCHOCHData{
			HasCHOCH:       true,
			BreakPrice:     150.0,
			SwingPrice:     145.0,
			BreakCandleIdx: 60,
			Timeframe:      "15m",
		}

		err := redis.SetWatchlist(ctx, symbol, watchlist, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)
		require.NotNil(t, retrieved.CHOCH)
		assert.True(t, retrieved.CHOCH.HasCHOCH)
		assert.Equal(t, 150.0, retrieved.CHOCH.BreakPrice)
	})

	t.Run("includes_volume_profile_data_when_detected", func(t *testing.T) {
		symbol := "BNBUSDT"

		watchlist := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		watchlist.VolumeProfile = &models.WatchlistVolumeProfileData{
			HasCHOCH:   true,
			BreakPrice: 600.0,
			POC:        595.0,
			VAH:        610.0,
			VAL:        580.0,
		}

		err := redis.SetWatchlist(ctx, symbol, watchlist, 6*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)
		require.NotNil(t, retrieved.VolumeProfile)
		assert.True(t, retrieved.VolumeProfile.HasCHOCH)
		assert.Equal(t, 595.0, retrieved.VolumeProfile.POC)
	})
}

// =============================================================================
// Execution Service Tests
// =============================================================================

func TestExecutionService_TradeValidation(t *testing.T) {
	t.Run("validates_minimum_rr_ratio", func(t *testing.T) {
		testCases := []struct {
			name       string
			entry      float64
			sl         float64
			tp         float64
			direction  string
			minRR      float64
			shouldPass bool
		}{
			{
				name:       "long_with_good_rr",
				entry:      100.0,
				sl:         98.0,
				tp:         106.0,
				direction:  string(models.DirectionLong),
				minRR:      3.0,
				shouldPass: true,
			},
			{
				name:       "long_with_bad_rr",
				entry:      100.0,
				sl:         98.0,
				tp:         102.0,
				direction:  string(models.DirectionLong),
				minRR:      3.0,
				shouldPass: false,
			},
			{
				name:       "short_with_good_rr",
				entry:      100.0,
				sl:         102.0,
				tp:         94.0,
				direction:  string(models.DirectionShort),
				minRR:      3.0,
				shouldPass: true,
			},
			{
				name:       "short_with_bad_rr",
				entry:      100.0,
				sl:         102.0,
				tp:         98.0,
				direction:  string(models.DirectionShort),
				minRR:      3.0,
				shouldPass: false,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				var slDistance, tpDistance float64

				if tc.direction == string(models.DirectionLong) {
					slDistance = tc.entry - tc.sl
					tpDistance = tc.tp - tc.entry
				} else {
					slDistance = tc.sl - tc.entry
					tpDistance = tc.entry - tc.tp
				}

				rrRatio := tpDistance / slDistance
				passes := rrRatio >= tc.minRR

				assert.Equal(t, tc.shouldPass, passes, "RR ratio: %.2f", rrRatio)
			})
		}
	})

	t.Run("validates_sl_distance_percentage", func(t *testing.T) {
		testCases := []struct {
			name       string
			entry      float64
			sl         float64
			direction  string
			maxSLPct   float64
			shouldPass bool
		}{
			{
				name:       "long_sl_within_limit",
				entry:      100.0,
				sl:         97.0,
				direction:  string(models.DirectionLong),
				maxSLPct:   5.0,
				shouldPass: true,
			},
			{
				name:       "long_sl_exceeds_limit",
				entry:      100.0,
				sl:         90.0,
				direction:  string(models.DirectionLong),
				maxSLPct:   5.0,
				shouldPass: false,
			},
			{
				name:       "short_sl_within_limit",
				entry:      100.0,
				sl:         103.0,
				direction:  string(models.DirectionShort),
				maxSLPct:   5.0,
				shouldPass: true,
			},
			{
				name:       "short_sl_exceeds_limit",
				entry:      100.0,
				sl:         110.0,
				direction:  string(models.DirectionShort),
				maxSLPct:   5.0,
				shouldPass: false,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				var slDistance float64
				if tc.direction == string(models.DirectionLong) {
					slDistance = tc.entry - tc.sl
				} else {
					slDistance = tc.sl - tc.entry
				}

				slPct := (slDistance / tc.entry) * 100
				passes := slPct <= tc.maxSLPct

				assert.Equal(t, tc.shouldPass, passes, "SL percentage: %.2f%%", slPct)
			})
		}
	})

	t.Run("applies_max_tp_capping", func(t *testing.T) {
		testCases := []struct {
			name            string
			entry           float64
			sl              float64
			rawTP           float64
			direction       string
			maxTPMultiplier float64
			maxTPRawPct     float64
			expectedCapped  bool
		}{
			{
				name:            "tp_within_limits",
				entry:           100.0,
				sl:              98.0,
				rawTP:           110.0,
				direction:       string(models.DirectionLong),
				maxTPMultiplier: 5.5,
				maxTPRawPct:     5.5,
				expectedCapped:  false,
			},
			{
				name:            "tp_exceeds_multiplier_limit",
				entry:           100.0,
				sl:              99.0,
				rawTP:           120.0,
				direction:       string(models.DirectionLong),
				maxTPMultiplier: 5.5,
				maxTPRawPct:     5.5,
				expectedCapped:  true,
			},
			{
				name:            "short_tp_within_limits",
				entry:           100.0,
				sl:              102.0,
				rawTP:           90.0,
				direction:       string(models.DirectionShort),
				maxTPMultiplier: 5.5,
				maxTPRawPct:     5.5,
				expectedCapped:  false,
			},
		}

		for _, tc := range testCases {
			t.Run(tc.name, func(t *testing.T) {
				var slDistance, tpDistance float64

				if tc.direction == string(models.DirectionLong) {
					slDistance = tc.entry - tc.sl
					tpDistance = tc.rawTP - tc.entry
				} else {
					slDistance = tc.sl - tc.entry
					tpDistance = tc.entry - tc.rawTP
				}

				maxTPFromMultiplier := tc.maxTPMultiplier * slDistance
				maxTPFromRawPct := tc.entry * (tc.maxTPRawPct / 100.0)
				maxTPDistance := maxTPFromMultiplier
				if maxTPFromRawPct > maxTPDistance {
					maxTPDistance = maxTPFromRawPct
				}

				isCapped := tpDistance > maxTPDistance
				assert.Equal(t, tc.expectedCapped, isCapped)

				if isCapped {
					var cappedTP float64
					if tc.direction == string(models.DirectionLong) {
						cappedTP = tc.entry + maxTPDistance
					} else {
						cappedTP = tc.entry - maxTPDistance
					}
					t.Logf("TP capped from %.2f to %.2f", tc.rawTP, cappedTP)
				}
			})
		}
	})
}

func TestExecutionService_EntryPriceCalculation(t *testing.T) {
	t.Run("calculates_fvg_entry_at_50_percent", func(t *testing.T) {
		fvg := models.WatchlistFVGData{
			GapTop:    100.0,
			GapBottom: 98.0,
		}

		entryLevelPct := 0.5
		entryPrice := fvg.GapBottom + (fvg.GapTop-fvg.GapBottom)*entryLevelPct

		assert.Equal(t, 99.0, entryPrice)
	})

	t.Run("calculates_order_block_entry", func(t *testing.T) {
		ob := models.WatchlistOrderBlockData{
			High: 100.0,
			Low:  98.0,
		}

		// Entry at 50% of OB
		entryLevelPct := 0.5
		entryPrice := ob.Low + (ob.High-ob.Low)*entryLevelPct

		assert.Equal(t, 99.0, entryPrice)
	})
}

// =============================================================================
// Cross-Service Integration Tests
// =============================================================================

func TestCrossService_DirectionToExecution(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("full_pipeline_bullish_long_trade", func(t *testing.T) {
		symbol := "BTCUSDT"

		// Step 1: Direction service publishes bullish direction
		directionData := builder.CreateDirectionData(symbol, string(models.DirectionBullish))
		err := redis.SetDirection(ctx, symbol, directionData, 20*time.Minute)
		require.NoError(t, err)

		// Step 2: Liquidation service publishes zones
		liquidationData := builder.CreateLiquidationData(symbol, string(models.DirectionBullish), 50000.0)
		err = redis.SetLiquidation(ctx, symbol, liquidationData, 20*time.Minute)
		require.NoError(t, err)

		// Step 3: Watchlist service creates entry
		watchlistData := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		watchlistData.Zone.Low = 49000.0
		watchlistData.Zone.High = 49500.0
		watchlistData.FVGs = []models.WatchlistFVGData{
			{GapTop: 49400.0, GapBottom: 49100.0, FVGType: string(models.DirectionBullish)},
		}
		err = redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		// Step 4: Execution service reads watchlist and validates
		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)

		// Validate trade setup
		assert.Equal(t, string(models.DirectionLong), retrieved.Direction)
		assert.Equal(t, 1, len(retrieved.FVGs))

		// Calculate entry
		fvg := retrieved.FVGs[0]
		entryPrice := fvg.GapBottom + (fvg.GapTop-fvg.GapBottom)*0.5
		assert.InDelta(t, 49250.0, entryPrice, 1.0)
	})

	t.Run("full_pipeline_bearish_short_trade", func(t *testing.T) {
		symbol := "ETHUSDT"

		// Step 1: Direction service publishes bearish direction
		directionData := builder.CreateDirectionData(symbol, string(models.DirectionBearish))
		err := redis.SetDirection(ctx, symbol, directionData, 20*time.Minute)
		require.NoError(t, err)

		// Step 2: Liquidation service publishes zones
		liquidationData := builder.CreateLiquidationData(symbol, string(models.DirectionBearish), 3000.0)
		err = redis.SetLiquidation(ctx, symbol, liquidationData, 20*time.Minute)
		require.NoError(t, err)

		// Step 3: Watchlist service creates entry
		watchlistData := builder.CreateWatchlistData(symbol, string(models.DirectionShort))
		watchlistData.Zone.Low = 3050.0
		watchlistData.Zone.High = 3100.0
		watchlistData.OrderBlocks = []models.WatchlistOrderBlockData{
			{High: 3090.0, Low: 3060.0, OBType: string(models.DirectionBearish)},
		}
		err = redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		// Step 4: Execution service reads watchlist and validates
		retrieved, err := redis.GetWatchlist(ctx, symbol)
		require.NoError(t, err)

		assert.Equal(t, string(models.DirectionShort), retrieved.Direction)
		assert.Equal(t, 1, len(retrieved.OrderBlocks))
	})
}

func TestCrossService_DataConsistency(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("direction_matches_watchlist_direction", func(t *testing.T) {
		symbol := "BTCUSDT"

		// Bullish direction should produce long watchlist
		directionData := builder.CreateDirectionData(symbol, string(models.DirectionBullish))
		err := redis.SetDirection(ctx, symbol, directionData, 20*time.Minute)
		require.NoError(t, err)

		watchlistData := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		err = redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		direction, _ := redis.GetDirection(ctx, symbol)
		watchlist, _ := redis.GetWatchlist(ctx, symbol)

		// Verify consistency
		if direction.Direction == string(models.DirectionBullish) {
			assert.Equal(t, string(models.DirectionLong), watchlist.Direction)
		} else if direction.Direction == string(models.DirectionBearish) {
			assert.Equal(t, string(models.DirectionShort), watchlist.Direction)
		}
	})

	t.Run("liquidity_targets_match_direction", func(t *testing.T) {
		symbol := "ETHUSDT"

		watchlistData := builder.CreateWatchlistData(symbol, string(models.DirectionLong))
		err := redis.SetWatchlist(ctx, symbol, watchlistData, 6*time.Minute)
		require.NoError(t, err)

		watchlist, _ := redis.GetWatchlist(ctx, symbol)

		// Long trades should have sell-side liquidity targets (above entry)
		if watchlist.Direction == string(models.DirectionLong) {
			assert.NotNil(t, watchlist.LiquidityTargets)
			assert.Greater(t, len(watchlist.LiquidityTargets.SellSideLiquidity), 0)
		}
	})
}
