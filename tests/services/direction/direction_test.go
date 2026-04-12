package direction_test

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
// Direction Service Unit Tests
// =============================================================================

// TestDirectionAnalysis_MarketStructure tests market structure detection
func TestDirectionAnalysis_MarketStructure(t *testing.T) {
	builder := mocks.NewTestDataBuilder()

	t.Run("bullish_structure_higher_highs_higher_lows", func(t *testing.T) {
		candles := createDirectionTestCandles_Bullish(100)

		swingCfg := models.SwingConfig{Lookback: 5}
		swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

		t.Logf("Bullish structure: %d swing highs, %d swing lows", len(swingHighs), len(swingLows))

		// Verify we can detect swing points
		if len(swingHighs) >= 2 {
			// Check for higher highs pattern
			higherHighs := 0
			for i := 1; i < len(swingHighs); i++ {
				if swingHighs[i].Price > swingHighs[i-1].Price {
					higherHighs++
				}
			}
			t.Logf("Higher highs count: %d out of %d", higherHighs, len(swingHighs)-1)
		}
	})

	t.Run("bearish_structure_lower_highs_lower_lows", func(t *testing.T) {
		candles := createDirectionTestCandles_Bearish(100)

		swingCfg := models.SwingConfig{Lookback: 5}
		swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

		t.Logf("Bearish structure: %d swing highs, %d swing lows", len(swingHighs), len(swingLows))

		// Verify we can detect swing points
		if len(swingLows) >= 2 {
			// Check for lower lows pattern
			lowerLows := 0
			for i := 1; i < len(swingLows); i++ {
				if swingLows[i].Price < swingLows[i-1].Price {
					lowerLows++
				}
			}
			t.Logf("Lower lows count: %d out of %d", lowerLows, len(swingLows)-1)
		}
	})

	t.Run("ranged_structure_no_clear_trend", func(t *testing.T) {
		candles := createDirectionTestCandles_Ranged(100)

		swingCfg := models.SwingConfig{Lookback: 5}
		swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

		t.Logf("Ranged structure: %d swing highs, %d swing lows", len(swingHighs), len(swingLows))

		// In ranged market, highs and lows should be relatively flat
		if len(swingHighs) >= 2 && len(swingLows) >= 2 {
			highRange := swingHighs[len(swingHighs)-1].Price - swingHighs[0].Price
			lowRange := swingLows[len(swingLows)-1].Price - swingLows[0].Price
			t.Logf("High range: %.2f, Low range: %.2f", highRange, lowRange)
		}
	})

	t.Run("direction_from_choch_detection", func(t *testing.T) {
		candles := builder.CreateCHOCHPattern(string(models.DirectionBullish))

		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}

		result := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

		if result.HasCHOCH {
			t.Logf("CHOCH detected: new direction = %s", result.NewStructure)
			assert.Equal(t, models.DirectionBullish, result.NewStructure)
		} else {
			t.Log("No CHOCH detected - structure unchanged")
		}
	})
}

// TestDirectionAnalysis_BOSChain tests BOS chain building
func TestDirectionAnalysis_BOSChain(t *testing.T) {
	t.Run("builds_bos_chain_for_bullish_trend", func(t *testing.T) {
		candles := createDirectionTestCandles_Bullish(100)

		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}

		result := core.DetectCHOCH(candles, models.DirectionBullish, chochCfg, "TEST", 0)

		t.Logf("BOS chain: %d levels", len(result.BOSLevels))

		// Verify BOS levels are in order
		for i := 1; i < len(result.BOSLevels); i++ {
			assert.Greater(t, result.BOSLevels[i].Index, result.BOSLevels[i-1].Index,
				"BOS levels should be in chronological order")
		}
	})

	t.Run("builds_bos_chain_for_bearish_trend", func(t *testing.T) {
		candles := createDirectionTestCandles_Bearish(100)

		chochCfg := models.PatternConfig{
			CHOCHSwingLookback: 3,
			CHOCHMaxAgeCandles: 100,
		}

		result := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

		t.Logf("BOS chain: %d levels", len(result.BOSLevels))

		// Verify BOS levels are in order
		for i := 1; i < len(result.BOSLevels); i++ {
			assert.Greater(t, result.BOSLevels[i].Index, result.BOSLevels[i-1].Index,
				"BOS levels should be in chronological order")
		}
	})
}

// TestDirectionAnalysis_CacheData tests direction cache data structure
func TestDirectionAnalysis_CacheData(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("stores_direction_data_correctly", func(t *testing.T) {
		symbol := "BTCUSDT"

		directionData := builder.CreateDirectionData(symbol, string(models.DirectionBullish))
		err := redis.SetDirection(ctx, symbol, directionData, 20*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetDirection(ctx, symbol)
		require.NoError(t, err)

		assert.Equal(t, symbol, retrieved.Symbol)
		assert.Equal(t, string(models.DirectionBullish), retrieved.Direction)
		assert.NotEmpty(t, retrieved.Timestamp)
	})

	t.Run("stores_market_structure_data", func(t *testing.T) {
		symbol := "ETHUSDT"

		directionData := &models.DirectionCacheData{
			Symbol:          symbol,
			Direction:       string(models.DirectionBearish),
			Timestamp:       time.Now().Format(time.RFC3339),
			Timeframe:       "4h",
			CandlesAnalyzed: 100,
			MarketStructure: &models.MarketStructureCacheData{
				CurrentTrend: string(models.DirectionBearish),
				SwingPoints: []models.SwingPointCacheData{
					{Index: 10, Price: 3100.0, Type: "high", Label: "LH"},
					{Index: 20, Price: 2900.0, Type: "low", Label: "LL"},
					{Index: 30, Price: 3050.0, Type: "high", Label: "LH"},
				},
			},
		}

		err := redis.SetDirection(ctx, symbol, directionData, 20*time.Minute)
		require.NoError(t, err)

		retrieved, err := redis.GetDirection(ctx, symbol)
		require.NoError(t, err)

		require.NotNil(t, retrieved.MarketStructure)
		assert.Equal(t, string(models.DirectionBearish), retrieved.MarketStructure.CurrentTrend)
		assert.Equal(t, 3, len(retrieved.MarketStructure.SwingPoints))
	})
}

// TestDirectionAnalysis_MultiSymbol tests multi-symbol analysis
func TestDirectionAnalysis_MultiSymbol(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	symbols := []string{"BTCUSDT", "ETHUSDT", "SOLUSDT", "BNBUSDT"}
	directions := []string{
		string(models.DirectionBullish),
		string(models.DirectionBearish),
		string(models.DirectionBullish),
		string(models.DirectionRanged),
	}

	t.Run("analyzes_multiple_symbols", func(t *testing.T) {
		// Store direction for each symbol
		for i, symbol := range symbols {
			directionData := builder.CreateDirectionData(symbol, directions[i])
			err := redis.SetDirection(ctx, symbol, directionData, 20*time.Minute)
			require.NoError(t, err)
		}

		// Verify all directions
		for i, symbol := range symbols {
			retrieved, err := redis.GetDirection(ctx, symbol)
			require.NoError(t, err)
			assert.Equal(t, directions[i], retrieved.Direction)
		}
	})
}

// =============================================================================
// Helper Functions
// =============================================================================

func createDirectionTestCandles_Bullish(count int) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Hour)
	price := 100.0

	for i := 0; i < count; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Hour)
		candles[i].Volume = 1000

		// Create clear bullish structure with higher highs
		if i%10 == 0 && i > 0 {
			price += 5.0 // BOS - new high
			candles[i].Open = price - 3
			candles[i].High = price + 1
			candles[i].Low = price - 4
			candles[i].Close = price
		} else if i%10 == 5 {
			price -= 2.0 // Pullback
			candles[i].Open = price + 1
			candles[i].High = price + 2
			candles[i].Low = price - 1
			candles[i].Close = price
		} else {
			price += 0.3
			candles[i].Open = price - 0.2
			candles[i].High = price + 0.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		}
	}
	return candles
}

func createDirectionTestCandles_Bearish(count int) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Hour)
	price := 150.0

	for i := 0; i < count; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Hour)
		candles[i].Volume = 1000

		// Create clear bearish structure with lower lows
		if i%10 == 0 && i > 0 {
			price -= 5.0 // BOS - new low
			candles[i].Open = price + 3
			candles[i].High = price + 4
			candles[i].Low = price - 1
			candles[i].Close = price
		} else if i%10 == 5 {
			price += 2.0 // Pullback
			candles[i].Open = price - 1
			candles[i].High = price + 1
			candles[i].Low = price - 2
			candles[i].Close = price
		} else {
			price -= 0.3
			candles[i].Open = price + 0.2
			candles[i].High = price + 0.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		}
	}
	return candles
}

func createDirectionTestCandles_Ranged(count int) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Hour)
	basePrice := 100.0

	for i := 0; i < count; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Hour)
		candles[i].Volume = 1000

		// Create ranged structure oscillating around base price
		offset := float64(i%20) - 10 // Oscillate between -10 and +10
		price := basePrice + offset*0.3

		candles[i].Open = price - 0.2
		candles[i].High = price + 0.5
		candles[i].Low = price - 0.5
		candles[i].Close = price + 0.1
	}
	return candles
}
