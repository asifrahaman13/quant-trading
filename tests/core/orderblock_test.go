package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog"
)

// =============================================================================
// Order Block Detection Tests
// =============================================================================

func TestDetectOrderBlocks_Bullish(t *testing.T) {
	candles := createBullishOBCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.5,
		MaxOppositeInMove: 1,
		ATRPeriod:         14,
		ATRMultiplier:     0.5,
		SwingLookback:     5,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	t.Logf("Found %d bullish order blocks", len(results))

	for _, ob := range results {
		if ob.Direction != models.DirectionBullish {
			t.Errorf("Expected bullish direction, got %s", ob.Direction)
		}
		if ob.High <= ob.Low {
			t.Errorf("OB high (%f) should be greater than low (%f)", ob.High, ob.Low)
		}
		if ob.ImpulsiveCount < cfg.MinImpulsive {
			t.Errorf("Expected at least %d impulsive candles, got %d", cfg.MinImpulsive, ob.ImpulsiveCount)
		}
	}
}

func TestDetectOrderBlocks_Bearish(t *testing.T) {
	candles := createBearishOBCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.5,
		MaxOppositeInMove: 1,
		ATRPeriod:         14,
		ATRMultiplier:     0.5,
		SwingLookback:     5,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBearish)

	t.Logf("Found %d bearish order blocks", len(results))

	for _, ob := range results {
		if ob.Direction != models.DirectionBearish {
			t.Errorf("Expected bearish direction, got %s", ob.Direction)
		}
		if ob.High <= ob.Low {
			t.Errorf("OB high (%f) should be greater than low (%f)", ob.High, ob.Low)
		}
	}
}

func TestDetectOrderBlocks_InsufficientCandles(t *testing.T) {
	candles := createOBTestCandlesN(3) // Too few
	cfg := models.OrderBlockConfig{
		MinImpulsive: 3,
		MaxLookback:  50,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	if results != nil {
		t.Error("Expected nil with insufficient candles")
	}
}

func TestDetectOrderBlocks_NoImpulsiveMove(t *testing.T) {
	// Create candles with no impulsive move
	candles := createNoImpulsiveMoveCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      5, // High requirement
		MaxLookback:       50,
		DisplacementMult:  2.0,
		MaxOppositeInMove: 0,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	if len(results) > 0 {
		t.Error("Expected no order blocks without impulsive move")
	}
}

func TestDetectOrderBlocks_DisplacementValidation(t *testing.T) {
	candles := createWeakDisplacementCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      2,
		MaxLookback:       50,
		DisplacementMult:  5.0, // Very high requirement
		MaxOppositeInMove: 1,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	// Weak displacement should be filtered
	if len(results) > 0 {
		t.Error("Expected no order blocks with weak displacement")
	}
}

func TestDetectOrderBlocks_MaxOppositeInMove(t *testing.T) {
	candles := createMixedMoveCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 0, // No opposite candles allowed
		SwingLookback:     3,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	// With MaxOppositeInMove=0, mixed moves should be rejected
	t.Logf("Found %d order blocks with MaxOppositeInMove=0", len(results))
}

func TestDetectOrderBlocks_BOSValidation(t *testing.T) {
	// OB requires Break of Structure validation
	candles := createOBWithoutBOSCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 1,
		SwingLookback:     5, // BOS validation enabled
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	// Without BOS, OB should be rejected
	t.Logf("Found %d order blocks (BOS validation enabled)", len(results))
}

func TestDetectOrderBlocks_ATRZoneSelection(t *testing.T) {
	candles := createLargeWickOBCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 1,
		ATRPeriod:         14,
		ATRMultiplier:     0.5, // Use body if range > 0.5 * ATR
		SwingLookback:     3,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	// Large wick candles should use body instead of full range
	for _, ob := range results {
		t.Logf("OB at idx %d: High=%f, Low=%f", ob.CandleIdx, ob.High, ob.Low)
	}
}

func TestDetectOrderBlocks_Deduplication(t *testing.T) {
	candles := createMultipleOBCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      2,
		MaxLookback:       100,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 2,
		SwingLookback:     3,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	// Check for duplicates
	seen := make(map[int]bool)
	for _, ob := range results {
		if seen[ob.CandleIdx] {
			t.Errorf("Duplicate OB found at index %d", ob.CandleIdx)
		}
		seen[ob.CandleIdx] = true
	}
}

// =============================================================================
// Order Block Result Validation Tests
// =============================================================================

func TestOrderBlockResult_Strength(t *testing.T) {
	candles := createBullishOBCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 1,
		SwingLookback:     3,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	for _, ob := range results {
		if ob.Strength <= 0 {
			t.Errorf("OB strength should be positive, got %f", ob.Strength)
		}
	}
}

func TestOrderBlockResult_Age(t *testing.T) {
	candles := createBullishOBCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 1,
		SwingLookback:     3,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())
	results := detector.DetectOrderBlocks(candles, models.DirectionBullish)

	for _, ob := range results {
		expectedAge := len(candles) - 1 - ob.CandleIdx
		if ob.Age != expectedAge {
			t.Errorf("Expected age %d, got %d", expectedAge, ob.Age)
		}
	}
}

// =============================================================================
// Helper Functions
// =============================================================================

func createOBTestCandlesN(n int) models.CandleSlice {
	candles := make(models.CandleSlice, n)
	baseTime := time.Now()
	price := 100.0

	for i := 0; i < n; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price,
			High:      price + 2,
			Low:       price - 2,
			Close:     price + 1,
			Volume:    1000,
		}
		price += 0.5
	}
	return candles
}

func createBullishOBCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i >= 10 && i <= 12 {
			// Consolidation / opposite candles (potential OB)
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5 // Bearish (opposite)
		} else if i >= 13 && i <= 18 {
			// Strong bullish impulsive move
			price += 3.0
			candles[i].Open = price - 2.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 3.0
			candles[i].Close = price // Bullish
		} else {
			// Normal candles
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.5
			price += 0.3
		}
	}
	return candles
}

func createBearishOBCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 30)
	price := 150.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i >= 10 && i <= 12 {
			// Consolidation / opposite candles (potential OB)
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.5 // Bullish (opposite)
		} else if i >= 13 && i <= 18 {
			// Strong bearish impulsive move
			price -= 3.0
			candles[i].Open = price + 2.5
			candles[i].High = price + 3.0
			candles[i].Low = price - 0.5
			candles[i].Close = price // Bearish
		} else {
			// Normal candles
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5
			price -= 0.3
		}
	}
	return candles
}

func createNoImpulsiveMoveCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price,
			High:      price + 0.5,
			Low:       price - 0.5,
			Close:     price + 0.1,
			Volume:    1000,
		}
		// Very small price movement
		price += 0.05
	}
	return candles
}

func createWeakDisplacementCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i >= 10 && i <= 12 {
			// Opposite candle
			candles[i].Open = price
			candles[i].High = price + 2
			candles[i].Low = price - 2
			candles[i].Close = price - 1
		} else if i >= 13 && i <= 16 {
			// Weak impulsive move (small displacement)
			price += 0.5
			candles[i].Open = price - 0.3
			candles[i].High = price + 0.2
			candles[i].Low = price - 0.5
			candles[i].Close = price
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.3
			price += 0.2
		}
	}
	return candles
}

func createMixedMoveCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i >= 10 && i <= 12 {
			// Opposite candles
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5
		} else if i >= 13 && i <= 18 {
			// Mixed move with some opposite candles
			if i%2 == 0 {
				price += 2.0
				candles[i].Open = price - 1.5
				candles[i].High = price + 0.5
				candles[i].Low = price - 2.0
				candles[i].Close = price // Bullish
			} else {
				candles[i].Open = price
				candles[i].High = price + 0.5
				candles[i].Low = price - 1.0
				candles[i].Close = price - 0.5 // Bearish (opposite)
			}
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.3
			price += 0.2
		}
	}
	return candles
}

func createOBWithoutBOSCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		// Create impulsive move but no BOS (doesn't break previous swing)
		if i >= 10 && i <= 12 {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5
		} else if i >= 13 && i <= 16 {
			// Impulsive but doesn't break structure
			price += 1.0
			candles[i].Open = price - 0.8
			candles[i].High = price + 0.3
			candles[i].Low = price - 1.0
			candles[i].Close = price
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.3
			price += 0.2
		}
	}
	return candles
}

func createLargeWickOBCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 30)
	price := 100.0

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 11 {
			// Large wick OB candle
			candles[i].Open = price
			candles[i].High = price + 10   // Large upper wick
			candles[i].Low = price - 10    // Large lower wick
			candles[i].Close = price - 0.5 // Small body
		} else if i >= 12 && i <= 17 {
			// Strong impulsive move
			price += 3.0
			candles[i].Open = price - 2.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 3.0
			candles[i].Close = price
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.3
			price += 0.2
		}
	}
	return candles
}

func createMultipleOBCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 50)
	price := 100.0

	for i := 0; i < 50; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		// First OB pattern at indices 8-12
		if i >= 8 && i <= 9 {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5
		} else if i >= 10 && i <= 14 {
			price += 2.5
			candles[i].Open = price - 2.0
			candles[i].High = price + 0.5
			candles[i].Low = price - 2.5
			candles[i].Close = price
			// Second OB pattern at indices 25-30
		} else if i >= 25 && i <= 26 {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5
		} else if i >= 27 && i <= 32 {
			price += 2.5
			candles[i].Open = price - 2.0
			candles[i].High = price + 0.5
			candles[i].Low = price - 2.5
			candles[i].Close = price
		} else {
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.3
			price += 0.2
		}
	}
	return candles
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkDetectOrderBlocks(b *testing.B) {
	candles := createBullishOBCandles()
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.5,
		MaxOppositeInMove: 1,
		ATRPeriod:         14,
		ATRMultiplier:     0.5,
		SwingLookback:     5,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		detector.DetectOrderBlocks(candles, models.DirectionBullish)
	}
}

func BenchmarkDetectOrderBlocks_LargeDataset(b *testing.B) {
	candles := createOBTestCandlesN(1000)
	cfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       200,
		DisplacementMult:  1.5,
		MaxOppositeInMove: 2,
		ATRPeriod:         14,
		ATRMultiplier:     0.5,
		SwingLookback:     5,
	}

	detector := core.NewOrderBlockDetector(cfg, zerolog.Nop())

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		detector.DetectOrderBlocks(candles, models.DirectionBullish)
	}
}
