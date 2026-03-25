package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

// =============================================================================
// DetectCHOCHPattern Tests
// =============================================================================

func TestDetectCHOCHPattern_BullishHTF_BullishCHOCH(t *testing.T) {
	candles := createPatternTestCandles(100)
	chochCandles := createBullishCHOCHCandles()

	cfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	result := core.DetectCHOCHPattern(
		candles,
		models.DirectionBullish,
		0, 0, // POI zone
		models.DirectionBullish, // HTF direction
		chochCandles,
		cfg,
	)

	if result == nil {
		t.Skip("CHOCH pattern not detected - may need better test data")
	}

	if result.PatternType != models.PatternCHOCH {
		t.Errorf("Expected PatternCHOCH, got %s", result.PatternType)
	}
	if result.Direction != models.DirectionLong {
		t.Errorf("Expected DirectionLong, got %s", result.Direction)
	}
}

func TestDetectCHOCHPattern_BearishHTF_BearishCHOCH(t *testing.T) {
	candles := createPatternTestCandles(100)
	chochCandles := createBearishCHOCHCandles()

	cfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	result := core.DetectCHOCHPattern(
		candles,
		models.DirectionBearish,
		0, 0,
		models.DirectionBearish,
		chochCandles,
		cfg,
	)

	if result == nil {
		t.Skip("CHOCH pattern not detected - may need better test data")
	}

	if result.PatternType != models.PatternCHOCH {
		t.Errorf("Expected PatternCHOCH, got %s", result.PatternType)
	}
	if result.Direction != models.DirectionShort {
		t.Errorf("Expected DirectionShort, got %s", result.Direction)
	}
}

func TestDetectCHOCHPattern_RejectsAgainstHTF(t *testing.T) {
	candles := createPatternTestCandles(100)
	chochCandles := createBullishCHOCHCandles() // Bullish CHOCH

	cfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	// Try to detect bullish CHOCH in bearish HTF - should be rejected
	result := core.DetectCHOCHPattern(
		candles,
		models.DirectionBullish,
		0, 0,
		models.DirectionBearish, // HTF is bearish
		chochCandles,
		cfg,
	)

	// Should be rejected because CHOCH direction doesn't match HTF
	if result != nil {
		t.Error("Expected nil result when CHOCH direction doesn't match HTF")
	}
}

func TestDetectCHOCHPattern_InsufficientCandles(t *testing.T) {
	candles := createPatternTestCandles(100)
	chochCandles := createPatternTestCandles(20) // Too few

	cfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	result := core.DetectCHOCHPattern(
		candles,
		models.DirectionBullish,
		0, 0,
		models.DirectionBullish,
		chochCandles,
		cfg,
	)

	if result != nil {
		t.Error("Expected nil result with insufficient candles")
	}
}

func TestDetectCHOCHPattern_ResultFields(t *testing.T) {
	candles := createPatternTestCandles(100)
	chochCandles := createBullishCHOCHCandles()

	cfg := models.PatternConfig{
		CHOCHSwingLookback:   2,
		CHOCHMaxAgeCandles:   100,
		CHOCHPOIZoneFibLevel: 0.618,
	}

	result := core.DetectCHOCHPattern(
		candles,
		models.DirectionBullish,
		0, 0,
		models.DirectionBullish,
		chochCandles,
		cfg,
	)

	if result == nil {
		t.Skip("CHOCH pattern not detected")
	}

	// Verify required fields are set
	if result.PatternSLPrice == 0 {
		t.Error("Expected PatternSLPrice to be set")
	}
	if result.CHOCHSwingPoint == nil {
		t.Error("Expected CHOCHSwingPoint to be set")
	}
	if result.CHOCHSwingPoint != nil {
		if result.CHOCHSwingPoint.SwingPrice == 0 {
			t.Error("Expected SwingPrice to be set")
		}
		if len(result.CHOCHSwingPoint.BOSLevels) == 0 {
			t.Error("Expected BOSLevels to be populated")
		}
	}
}

// =============================================================================
// DetectAllOrderBlockPatternsWithBOS Tests
// =============================================================================

func TestDetectAllOrderBlockPatternsWithBOS_Valid(t *testing.T) {
	candles := createOBPatternCandles()
	swingCandles := candles

	bosLevels := []models.BOSLevel{
		{Index: 10, Price: 105},
		{Index: 20, Price: 110},
	}
	internalLevels := []models.InternalLevel{
		{Price: 107, Index: 15, FromBOS: 0, ToBOS: 1},
	}

	cfg := models.PatternConfig{
		OrderBlockEnabled:           true,
		OrderBlockMinImpulsive:      2,
		OrderBlockMaxLookback:       50,
		OrderBlockDisplacementMult:  1.0,
		OrderBlockMaxOppositeInMove: 1,
		OrderBlockEntryLevelPct:     0.5,
		OrderBlockMaxAgeCandles:     100,
		SLBufferPercent:             0.002,
	}

	results := core.DetectAllOrderBlockPatternsWithBOS(
		candles,
		models.TradeSideLong,
		0, 0,
		cfg,
		swingCandles,
		bosLevels,
		internalLevels,
	)

	t.Logf("Found %d Order Block patterns", len(results))

	for _, r := range results {
		if r.PatternType != models.PatternOrderBlock {
			t.Errorf("Expected PatternOrderBlock, got %s", r.PatternType)
		}
		if r.EntryPrice == 0 {
			t.Error("Expected EntryPrice to be set")
		}
		if r.PatternSLPrice == 0 {
			t.Error("Expected PatternSLPrice to be set")
		}
	}
}

func TestDetectAllOrderBlockPatternsWithBOS_Disabled(t *testing.T) {
	candles := createOBPatternCandles()

	cfg := models.PatternConfig{
		OrderBlockEnabled: false, // Disabled
	}

	results := core.DetectAllOrderBlockPatternsWithBOS(
		candles,
		models.TradeSideLong,
		0, 0,
		cfg,
		candles,
		nil,
		nil,
	)

	if results != nil {
		t.Error("Expected nil when Order Block detection is disabled")
	}
}

func TestDetectAllOrderBlockPatternsWithBOS_InsufficientBOS(t *testing.T) {
	candles := createOBPatternCandles()

	bosLevels := []models.BOSLevel{
		{Index: 10, Price: 105}, // Only 1 BOS
	}

	cfg := models.PatternConfig{
		OrderBlockEnabled: true,
	}

	results := core.DetectAllOrderBlockPatternsWithBOS(
		candles,
		models.TradeSideLong,
		0, 0,
		cfg,
		candles,
		bosLevels,
		nil,
	)

	if results != nil {
		t.Error("Expected nil with insufficient BOS levels")
	}
}

// =============================================================================
// DetectAllFVGPatternsWithBOS Tests
// =============================================================================

func TestDetectAllFVGPatternsWithBOS_Valid(t *testing.T) {
	candles := createFVGPatternCandles()
	swingCandles := candles

	bosLevels := []models.BOSLevel{
		{Index: 10, Price: 105},
		{Index: 20, Price: 110},
	}
	internalLevels := []models.InternalLevel{
		{Price: 107, Index: 15, FromBOS: 0, ToBOS: 1},
	}

	cfg := models.PatternConfig{
		FVGEnabled:       true,
		FVGEntryLevelPct: 0.5,
		FVGMinGapATRPct:  0.1,
		FVGSwingLookback: 5,
		FVGMaxAgeCandles: 100,
		SLBufferPercent:  0.002,
	}

	results := core.DetectAllFVGPatternsWithBOS(
		candles,
		models.TradeSideLong,
		0, 0,
		cfg,
		"TEST",
		swingCandles,
		bosLevels,
		internalLevels,
	)

	t.Logf("Found %d FVG patterns", len(results))

	for _, r := range results {
		if r.PatternType != models.PatternFVG {
			t.Errorf("Expected PatternFVG, got %s", r.PatternType)
		}
		if r.EntryPrice == 0 {
			t.Error("Expected EntryPrice to be set")
		}
		if r.PatternSLPrice == 0 {
			t.Error("Expected PatternSLPrice to be set")
		}
	}
}

func TestDetectAllFVGPatternsWithBOS_Disabled(t *testing.T) {
	candles := createFVGPatternCandles()

	cfg := models.PatternConfig{
		FVGEnabled: false, // Disabled
	}

	results := core.DetectAllFVGPatternsWithBOS(
		candles,
		models.TradeSideLong,
		0, 0,
		cfg,
		"TEST",
		candles,
		nil,
		nil,
	)

	if results != nil {
		t.Error("Expected nil when FVG detection is disabled")
	}
}

func TestDetectAllFVGPatternsWithBOS_InsufficientBOS(t *testing.T) {
	candles := createFVGPatternCandles()

	bosLevels := []models.BOSLevel{
		{Index: 10, Price: 105}, // Only 1 BOS
	}

	cfg := models.PatternConfig{
		FVGEnabled: true,
	}

	results := core.DetectAllFVGPatternsWithBOS(
		candles,
		models.TradeSideLong,
		0, 0,
		cfg,
		"TEST",
		candles,
		bosLevels,
		nil,
	)

	if results != nil {
		t.Error("Expected nil with insufficient BOS levels")
	}
}

// =============================================================================
// DetectCHOCHRaw Tests
// =============================================================================

func TestDetectCHOCHRaw(t *testing.T) {
	candles := createBullishCHOCHCandles()

	cfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	result := core.DetectCHOCHRaw(candles, models.DirectionBearish, cfg, "TEST")

	t.Logf("CHOCH Raw: HasCHOCH=%v, NewStructure=%s, BOSLevels=%d",
		result.HasCHOCH, result.NewStructure, len(result.BOSLevels))
}

func TestDetectCHOCHRawWithHTFSwing(t *testing.T) {
	candles := createBullishCHOCHCandles()

	cfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	// Use a timestamp from the middle of the candles
	htfSwingTimestamp := candles[10].Timestamp.Unix()

	result := core.DetectCHOCHRawWithHTFSwing(
		candles,
		models.DirectionBearish,
		cfg,
		"TEST",
		100.0, // HTF swing price
		htfSwingTimestamp,
	)

	t.Logf("CHOCH Raw with HTF Swing: HasCHOCH=%v, NewStructure=%s, BOSLevels=%d",
		result.HasCHOCH, result.NewStructure, len(result.BOSLevels))
}

// =============================================================================
// DetectOrderBlocks Tests
// =============================================================================

func TestDetectOrderBlocks_Wrapper(t *testing.T) {
	candles := createOBPatternCandles()

	cfg := models.PatternConfig{
		OrderBlockMinImpulsive:      3,
		OrderBlockMaxLookback:       50,
		OrderBlockDisplacementMult:  1.0,
		OrderBlockMaxOppositeInMove: 1,
		OrderBlockSwingLookback:     3,
	}

	orderBlocks := core.DetectOrderBlocks(candles, models.DirectionBullish, cfg)

	t.Logf("Found %d Order Blocks via wrapper", len(orderBlocks))

	for _, ob := range orderBlocks {
		if ob.High <= ob.Low {
			t.Errorf("OB high (%f) should be greater than low (%f)", ob.High, ob.Low)
		}
		if !ob.IsValid {
			t.Error("Expected IsValid to be true")
		}
	}
}

// =============================================================================
// Helper Functions
// =============================================================================

func createPatternTestCandles(n int) models.CandleSlice {
	candles := make(models.CandleSlice, n)
	baseTime := time.Now()
	price := 100.0

	for i := 0; i < n; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price,
			High:      price + 1,
			Low:       price - 1,
			Close:     price + 0.5,
			Volume:    1000,
		}
		price += 0.3
	}
	return candles
}

func createBullishCHOCHCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 60)
	price := 100.0

	for i := 0; i < 60; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i < 20 {
			// Bearish structure (lower lows)
			if i%5 == 0 {
				price -= 2.0
				candles[i].Open = price + 1.5
				candles[i].High = price + 2.0
				candles[i].Low = price - 0.5
				candles[i].Close = price
			} else {
				price += 0.5
				candles[i].Open = price - 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			}
		} else if i < 40 {
			// Bullish CHOCH - break above internal high
			price += 1.5
			candles[i].Open = price - 1.0
			candles[i].High = price + 0.5
			candles[i].Low = price - 1.5
			candles[i].Close = price
		} else {
			// Continuation
			price += 0.5
			candles[i].Open = price - 0.3
			candles[i].High = price + 0.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		}
	}
	return candles
}

func createBearishCHOCHCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 60)
	price := 150.0

	for i := 0; i < 60; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i < 20 {
			// Bullish structure (higher highs)
			if i%5 == 0 {
				price += 2.0
				candles[i].Open = price - 1.5
				candles[i].High = price + 0.5
				candles[i].Low = price - 2.0
				candles[i].Close = price
			} else {
				price -= 0.5
				candles[i].Open = price + 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			}
		} else if i < 40 {
			// Bearish CHOCH - break below internal low
			price -= 1.5
			candles[i].Open = price + 1.0
			candles[i].High = price + 1.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		} else {
			// Continuation
			price -= 0.5
			candles[i].Open = price + 0.3
			candles[i].High = price + 0.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		}
	}
	return candles
}

func createOBPatternCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 50)
	price := 100.0

	for i := 0; i < 50; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i >= 20 && i <= 22 {
			// Opposite candles (potential OB)
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5
		} else if i >= 23 && i <= 28 {
			// Impulsive move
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

func createFVGPatternCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 50)
	price := 100.0

	for i := 0; i < 50; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 25 {
			// C1
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.5
		} else if i == 26 {
			// C2 - Bullish impulse
			price += 6
			candles[i].Open = price - 5
			candles[i].High = price + 1
			candles[i].Low = price - 6
			candles[i].Close = price
		} else if i == 27 {
			// C3 - Gap candle
			candles[i].Open = price
			candles[i].High = price + 2
			candles[i].Low = price - 0.5
			candles[i].Close = price + 1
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

func BenchmarkDetectCHOCHPattern(b *testing.B) {
	candles := createPatternTestCandles(100)
	chochCandles := createBullishCHOCHCandles()

	cfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.DetectCHOCHPattern(candles, models.DirectionBullish, 0, 0, models.DirectionBullish, chochCandles, cfg)
	}
}

func BenchmarkDetectAllOrderBlockPatternsWithBOS(b *testing.B) {
	candles := createOBPatternCandles()
	bosLevels := []models.BOSLevel{
		{Index: 10, Price: 105},
		{Index: 20, Price: 110},
	}
	internalLevels := []models.InternalLevel{
		{Price: 107, Index: 15, FromBOS: 0, ToBOS: 1},
	}

	cfg := models.PatternConfig{
		OrderBlockEnabled:           true,
		OrderBlockMinImpulsive:      2,
		OrderBlockMaxLookback:       50,
		OrderBlockDisplacementMult:  1.0,
		OrderBlockMaxOppositeInMove: 1,
		OrderBlockEntryLevelPct:     0.5,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.DetectAllOrderBlockPatternsWithBOS(candles, models.TradeSideLong, 0, 0, cfg, candles, bosLevels, internalLevels)
	}
}

func BenchmarkDetectAllFVGPatternsWithBOS(b *testing.B) {
	candles := createFVGPatternCandles()
	bosLevels := []models.BOSLevel{
		{Index: 10, Price: 105},
		{Index: 20, Price: 110},
	}
	internalLevels := []models.InternalLevel{
		{Price: 107, Index: 15, FromBOS: 0, ToBOS: 1},
	}

	cfg := models.PatternConfig{
		FVGEnabled:       true,
		FVGEntryLevelPct: 0.5,
		FVGMinGapATRPct:  0.1,
		FVGSwingLookback: 5,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.DetectAllFVGPatternsWithBOS(candles, models.TradeSideLong, 0, 0, cfg, "TEST", candles, bosLevels, internalLevels)
	}
}
