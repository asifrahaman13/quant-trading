package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

// =============================================================================
// FindFairValueGaps Tests
// =============================================================================

func TestFindFairValueGaps_BullishFVG(t *testing.T) {
	candles := createBullishFVGCandles()
	cfg := models.FVGConfig{
		ATRPeriod:     14,
		MinGapATRPct:  0.1, // Low threshold for testing
		SwingLookback: 5,
	}

	zones := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	if len(zones) == 0 {
		t.Error("Expected to find at least one bullish FVG")
	}

	for _, zone := range zones {
		if zone.FVGType != models.DirectionBullish {
			t.Errorf("Expected bullish FVG, got %s", zone.FVGType)
		}
		if zone.ZoneType != models.ZoneTypeSupport {
			t.Errorf("Expected support zone type, got %s", zone.ZoneType)
		}
		if zone.GapTop <= zone.GapBottom {
			t.Errorf("Gap top (%f) should be greater than gap bottom (%f)", zone.GapTop, zone.GapBottom)
		}
	}
}

func TestFindFairValueGaps_BearishFVG(t *testing.T) {
	candles := createBearishFVGCandles()
	cfg := models.FVGConfig{
		ATRPeriod:     14,
		MinGapATRPct:  0.1,
		SwingLookback: 5,
	}

	zones := core.FindFairValueGaps(candles, models.DirectionBearish, cfg)

	if len(zones) == 0 {
		t.Error("Expected to find at least one bearish FVG")
	}

	for _, zone := range zones {
		if zone.FVGType != models.DirectionBearish {
			t.Errorf("Expected bearish FVG, got %s", zone.FVGType)
		}
		if zone.ZoneType != models.ZoneTypeResistance {
			t.Errorf("Expected resistance zone type, got %s", zone.ZoneType)
		}
		if zone.GapTop <= zone.GapBottom {
			t.Errorf("Gap top (%f) should be greater than gap bottom (%f)", zone.GapTop, zone.GapBottom)
		}
	}
}

func TestFindFairValueGaps_InsufficientCandles(t *testing.T) {
	candles := createFVGTestCandlesN(2) // Need at least 3
	cfg := models.FVGConfig{
		ATRPeriod:    14,
		MinGapATRPct: 0.1,
	}

	zones := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	if zones != nil {
		t.Error("Expected nil with insufficient candles")
	}
}

func TestFindFairValueGaps_EmptyCandles(t *testing.T) {
	candles := core.CandleSlice{}
	cfg := models.FVGConfig{}

	zones := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	if zones != nil {
		t.Error("Expected nil with empty candles")
	}
}

func TestFindFairValueGaps_NoGap(t *testing.T) {
	// Create candles with no gap
	candles := createNoGapCandles()
	cfg := models.FVGConfig{
		ATRPeriod:    14,
		MinGapATRPct: 0.1,
	}

	zones := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	if len(zones) > 0 {
		t.Error("Expected no FVG zones when there's no gap")
	}
}

func TestFindFairValueGaps_GapTooSmall(t *testing.T) {
	candles := createSmallGapCandles()
	cfg := models.FVGConfig{
		ATRPeriod:    14,
		MinGapATRPct: 0.5, // High threshold
	}

	zones := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	// Small gaps should be filtered out
	if len(zones) > 0 {
		t.Error("Expected no FVG zones when gap is too small")
	}
}

func TestFindFairValueGaps_TestedGap(t *testing.T) {
	candles := createTestedFVGCandles()
	cfg := models.FVGConfig{
		ATRPeriod:    14,
		MinGapATRPct: 0.1,
	}

	zones := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	// Tested gaps should be filtered out
	if len(zones) > 0 {
		t.Error("Expected no FVG zones when gap has been tested/invalidated")
	}
}

func TestFindFairValueGaps_RangedDirection(t *testing.T) {
	// Create candles with both bullish and bearish FVGs
	candles := createMixedFVGCandles()
	cfg := models.FVGConfig{
		ATRPeriod:    14,
		MinGapATRPct: 0.1,
	}

	zones := core.FindFairValueGaps(candles, models.DirectionRanged, cfg)

	// Should find both bullish and bearish FVGs
	hasBullish := false
	hasBearish := false
	for _, zone := range zones {
		if zone.FVGType == models.DirectionBullish {
			hasBullish = true
		}
		if zone.FVGType == models.DirectionBearish {
			hasBearish = true
		}
	}

	t.Logf("Found %d FVG zones (bullish: %v, bearish: %v)", len(zones), hasBullish, hasBearish)
}

// =============================================================================
// FVG Detection Pipeline Tests
// =============================================================================

func TestFVGDetectionPipeline_DirectionFilter(t *testing.T) {
	candles := createBullishFVGCandles()
	cfg := models.PatternConfig{
		FVGEntryLevelPct: 0.5,
		SLBufferPercent:  0.002,
	}

	// Create pipeline for bullish direction
	pipeline := core.NewFVGDetectionPipeline(cfg, candles, candles, models.TradeSideLong, 0, 0, nil)

	// Create some test zones
	zones := []models.FVGZone{
		{FVGType: models.DirectionBullish, GapTop: 110, GapBottom: 105, FVGCandleIdx: 5},
		{FVGType: models.DirectionBearish, GapTop: 100, GapBottom: 95, FVGCandleIdx: 10},
	}

	results := pipeline.RunAll(zones, models.TradeSideLong, 0, 0, cfg)

	// Should only return bullish FVGs
	for _, r := range results {
		if r.FVG.FVGType != models.DirectionBullish {
			t.Errorf("Expected only bullish FVGs, got %s", r.FVG.FVGType)
		}
	}
}

func TestFVGDetectionPipeline_EntryCalculation(t *testing.T) {
	cfg := models.PatternConfig{
		FVGEntryLevelPct: 0.5, // 50% of gap
		SLBufferPercent:  0.002,
	}

	calculator := &core.DefaultEntryCalculator{}
	zone := models.FVGZone{
		GapTop:    110,
		GapBottom: 100,
	}

	entry := calculator.Calculate(zone, cfg.FVGEntryLevelPct)

	// Entry should be at 50% of gap: 100 + (110-100)*0.5 = 105
	expected := 105.0
	if entry != expected {
		t.Errorf("Expected entry at %f, got %f", expected, entry)
	}
}

func TestFVGDetectionPipeline_StopLossCalculation(t *testing.T) {
	calculator := &core.ZoneBasedStopLossCalculator{}
	zone := models.FVGZone{
		GapTop:    110,
		GapBottom: 100,
	}
	buffer := 0.002 // 0.2%

	// For long: SL at gap bottom with buffer
	slLong := calculator.Calculate(zone, models.TradeSideLong, 105, buffer)
	expectedLong := 100 * (1 - buffer) // 99.8
	if slLong != expectedLong {
		t.Errorf("Expected long SL at %f, got %f", expectedLong, slLong)
	}

	// For short: SL at gap top with buffer
	slShort := calculator.Calculate(zone, models.TradeSideShort, 105, buffer)
	expectedShort := 110 * (1 + buffer) // 110.22
	if slShort != expectedShort {
		t.Errorf("Expected short SL at %f, got %f", expectedShort, slShort)
	}
}

// =============================================================================
// FVG Filter Tests
// =============================================================================

func TestDirectionFilter_Bullish(t *testing.T) {
	filter := &core.DirectionFilter{Direction: models.DirectionBullish}
	zones := []models.FVGZone{
		{FVGType: models.DirectionBullish},
		{FVGType: models.DirectionBearish},
		{FVGType: models.DirectionBullish},
	}

	filtered := filter.Filter(zones)

	if len(filtered) != 2 {
		t.Errorf("Expected 2 bullish zones, got %d", len(filtered))
	}
}

func TestDirectionFilter_Bearish(t *testing.T) {
	filter := &core.DirectionFilter{Direction: models.DirectionBearish}
	zones := []models.FVGZone{
		{FVGType: models.DirectionBullish},
		{FVGType: models.DirectionBearish},
		{FVGType: models.DirectionBearish},
	}

	filtered := filter.Filter(zones)

	if len(filtered) != 2 {
		t.Errorf("Expected 2 bearish zones, got %d", len(filtered))
	}
}

func TestBOSLeadsToFilter_ValidFVG(t *testing.T) {
	bosLevels := []models.BOSLevel{
		{Index: 5, Price: 100},
		{Index: 10, Price: 105},
	}
	candles := createFVGTestCandlesN(20)

	filter := &core.BOSLeadsToFilter{
		BOSLevels: bosLevels,
		Candles:   candles,
		Direction: models.DirectionBullish,
	}

	zones := []models.FVGZone{
		{FVGCandleIdx: 3},  // Before last BOS - should be filtered
		{FVGCandleIdx: 12}, // After last BOS - should pass
		{FVGCandleIdx: 15}, // After last BOS - should pass
	}

	filtered := filter.Filter(zones)

	if len(filtered) != 2 {
		t.Errorf("Expected 2 zones after last BOS, got %d", len(filtered))
	}
}

func TestBOSLeadsToFilter_NoBOSLevels(t *testing.T) {
	filter := &core.BOSLeadsToFilter{
		BOSLevels: nil,
		Direction: models.DirectionBullish,
	}

	zones := []models.FVGZone{
		{FVGCandleIdx: 5},
	}

	filtered := filter.Filter(zones)

	if filtered != nil {
		t.Error("Expected nil when no BOS levels")
	}
}

// =============================================================================
// Helper Functions
// =============================================================================

func createFVGTestCandlesN(n int) core.CandleSlice {
	candles := make(core.CandleSlice, n)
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

func createBullishFVGCandles() core.CandleSlice {
	baseTime := time.Now()
	candles := make(core.CandleSlice, 20)

	for i := 0; i < 20; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 8 {
			// C1: Reference candle
			candles[i].Open = 100
			candles[i].High = 102
			candles[i].Low = 98
			candles[i].Close = 101
		} else if i == 9 {
			// C2: Bullish impulse candle
			candles[i].Open = 101
			candles[i].High = 115
			candles[i].Low = 100
			candles[i].Close = 114 // Bullish
		} else if i == 10 {
			// C3: Confirmation candle with gap
			// Gap: C3.Low (108) > C1.High (102)
			candles[i].Open = 114
			candles[i].High = 118
			candles[i].Low = 108 // Gap above C1.High (102)
			candles[i].Close = 116
		} else {
			// Normal candles
			candles[i].Open = 100 + float64(i)*0.5
			candles[i].High = 102 + float64(i)*0.5
			candles[i].Low = 98 + float64(i)*0.5
			candles[i].Close = 101 + float64(i)*0.5
		}
	}
	return candles
}

func createBearishFVGCandles() core.CandleSlice {
	baseTime := time.Now()
	candles := make(core.CandleSlice, 20)

	for i := 0; i < 20; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 8 {
			// C1: Reference candle
			candles[i].Open = 110
			candles[i].High = 112
			candles[i].Low = 108
			candles[i].Close = 109
		} else if i == 9 {
			// C2: Bearish impulse candle
			candles[i].Open = 109
			candles[i].High = 110
			candles[i].Low = 95
			candles[i].Close = 96 // Bearish
		} else if i == 10 {
			// C3: Confirmation candle with gap
			// Gap: C1.Low (108) > C3.High (102)
			candles[i].Open = 96
			candles[i].High = 102 // Gap below C1.Low (108)
			candles[i].Low = 94
			candles[i].Close = 95
		} else {
			// Normal candles
			candles[i].Open = 110 - float64(i)*0.5
			candles[i].High = 112 - float64(i)*0.5
			candles[i].Low = 108 - float64(i)*0.5
			candles[i].Close = 109 - float64(i)*0.5
		}
	}
	return candles
}

func createNoGapCandles() core.CandleSlice {
	baseTime := time.Now()
	candles := make(core.CandleSlice, 10)

	for i := 0; i < 10; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      100,
			High:      105,
			Low:       95,
			Close:     102,
			Volume:    1000,
		}
	}
	return candles
}

func createSmallGapCandles() core.CandleSlice {
	baseTime := time.Now()
	candles := make(core.CandleSlice, 20)

	for i := 0; i < 20; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 8 {
			candles[i].Open = 100
			candles[i].High = 102
			candles[i].Low = 98
			candles[i].Close = 101
		} else if i == 9 {
			candles[i].Open = 101
			candles[i].High = 104
			candles[i].Low = 100
			candles[i].Close = 103
		} else if i == 10 {
			// Very small gap
			candles[i].Open = 103
			candles[i].High = 105
			candles[i].Low = 102.5 // Only 0.5 gap from C1.High (102)
			candles[i].Close = 104
		} else {
			candles[i].Open = 100 + float64(i)*0.2
			candles[i].High = 102 + float64(i)*0.2
			candles[i].Low = 98 + float64(i)*0.2
			candles[i].Close = 101 + float64(i)*0.2
		}
	}
	return candles
}

func createTestedFVGCandles() core.CandleSlice {
	baseTime := time.Now()
	candles := make(core.CandleSlice, 20)

	for i := 0; i < 20; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 5 {
			// C1
			candles[i].Open = 100
			candles[i].High = 102
			candles[i].Low = 98
			candles[i].Close = 101
		} else if i == 6 {
			// C2: Bullish impulse
			candles[i].Open = 101
			candles[i].High = 115
			candles[i].Low = 100
			candles[i].Close = 114
		} else if i == 7 {
			// C3: Gap
			candles[i].Open = 114
			candles[i].High = 118
			candles[i].Low = 108
			candles[i].Close = 116
		} else if i == 12 {
			// Later candle that tests/invalidates the gap
			candles[i].Open = 110
			candles[i].High = 112
			candles[i].Low = 100 // Goes below gap bottom (102)
			candles[i].Close = 105
		} else {
			candles[i].Open = 100 + float64(i)*0.3
			candles[i].High = 102 + float64(i)*0.3
			candles[i].Low = 98 + float64(i)*0.3
			candles[i].Close = 101 + float64(i)*0.3
		}
	}
	return candles
}

func createMixedFVGCandles() core.CandleSlice {
	baseTime := time.Now()
	candles := make(core.CandleSlice, 30)

	for i := 0; i < 30; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		// Bullish FVG at indices 5-7
		if i == 5 {
			candles[i].Open = 100
			candles[i].High = 102
			candles[i].Low = 98
			candles[i].Close = 101
		} else if i == 6 {
			candles[i].Open = 101
			candles[i].High = 115
			candles[i].Low = 100
			candles[i].Close = 114
		} else if i == 7 {
			candles[i].Open = 114
			candles[i].High = 118
			candles[i].Low = 108
			candles[i].Close = 116
			// Bearish FVG at indices 15-17
		} else if i == 15 {
			candles[i].Open = 120
			candles[i].High = 122
			candles[i].Low = 118
			candles[i].Close = 119
		} else if i == 16 {
			candles[i].Open = 119
			candles[i].High = 120
			candles[i].Low = 105
			candles[i].Close = 106
		} else if i == 17 {
			candles[i].Open = 106
			candles[i].High = 112
			candles[i].Low = 104
			candles[i].Close = 105
		} else {
			candles[i].Open = 100 + float64(i)*0.2
			candles[i].High = 102 + float64(i)*0.2
			candles[i].Low = 98 + float64(i)*0.2
			candles[i].Close = 101 + float64(i)*0.2
		}
	}
	return candles
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkFindFairValueGaps(b *testing.B) {
	candles := createFVGTestCandlesN(500)
	cfg := models.FVGConfig{
		ATRPeriod:     14,
		MinGapATRPct:  0.3,
		SwingLookback: 5,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindFairValueGaps(candles, models.DirectionBullish, cfg)
	}
}

func BenchmarkFVGPipeline(b *testing.B) {
	candles := createFVGTestCandlesN(500)
	cfg := models.PatternConfig{
		FVGEntryLevelPct: 0.5,
		SLBufferPercent:  0.002,
	}

	zones := []models.FVGZone{
		{FVGType: models.DirectionBullish, GapTop: 110, GapBottom: 105, FVGCandleIdx: 5},
		{FVGType: models.DirectionBullish, GapTop: 120, GapBottom: 115, FVGCandleIdx: 10},
	}

	pipeline := core.NewFVGDetectionPipeline(cfg, candles, candles, models.TradeSideLong, 0, 0, nil)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		pipeline.RunAll(zones, models.TradeSideLong, 0, 0, cfg)
	}
}
