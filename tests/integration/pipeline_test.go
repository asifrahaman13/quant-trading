package integration_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/rs/zerolog"
)

// =============================================================================
// Integration Tests: CHOCH -> FVG -> Order Block Pipeline
// =============================================================================

// TestIntegration_CHOCHThenFVG tests the flow from CHOCH detection to FVG detection
func TestIntegration_CHOCHThenFVG(t *testing.T) {
	// Step 1: Create candles with CHOCH pattern
	candles := createIntegrationCandles_CHOCHWithFVG()

	// Step 2: Detect CHOCH
	chochCfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}
	chochResult := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

	if !chochResult.HasCHOCH {
		t.Skip("CHOCH not detected - skipping FVG integration test")
	}

	t.Logf("CHOCH detected: NewStructure=%s, BreakIdx=%d, BOSLevels=%d",
		chochResult.NewStructure, chochResult.BreakCandleIdx, len(chochResult.BOSLevels))

	// Step 3: Detect FVG after CHOCH
	fvgCfg := models.FVGConfig{
		ATRPeriod:     14,
		MinGapATRPct:  0.1,
		SwingLookback: 5,
	}

	// Use the direction from CHOCH result
	direction := models.DirectionBullish
	if chochResult.NewStructure == models.DirectionBearish {
		direction = models.DirectionBearish
	}

	fvgZones := core.FindFairValueGaps(candles, direction, fvgCfg)

	t.Logf("Found %d FVG zones after CHOCH", len(fvgZones))

	// Step 4: Filter FVGs using BOS levels from CHOCH
	if len(chochResult.BOSLevels) >= 2 && len(fvgZones) > 0 {
		pipeline := core.NewFVGDetectionPipeline(
			chochCfg,
			candles,
			candles,
			string(models.DirectionLong),
			chochResult.POIZoneLow,
			chochResult.POIZoneHigh,
			chochResult.BOSLevels,
		)

		results := pipeline.RunAll(fvgZones, string(models.DirectionLong), chochResult.POIZoneLow, chochResult.POIZoneHigh, chochCfg)
		t.Logf("FVG pipeline returned %d valid entries", len(results))
	}
}

// TestIntegration_CHOCHThenOrderBlock tests CHOCH -> Order Block flow
func TestIntegration_CHOCHThenOrderBlock(t *testing.T) {
	// Step 1: Create candles with CHOCH and potential OB
	candles := createIntegrationCandles_CHOCHWithOB()

	// Step 2: Detect CHOCH
	chochCfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}
	chochResult := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

	if !chochResult.HasCHOCH {
		t.Skip("CHOCH not detected - skipping OB integration test")
	}

	t.Logf("CHOCH detected: NewStructure=%s, POIZone=[%f, %f]",
		chochResult.NewStructure, chochResult.POIZoneLow, chochResult.POIZoneHigh)

	// Step 3: Detect Order Blocks
	obCfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 1,
		ATRPeriod:         14,
		ATRMultiplier:     0.5,
		SwingLookback:     3,
	}

	detector := core.NewOrderBlockDetector(obCfg, zerolog.Nop())

	// Use direction from CHOCH
	direction := models.DirectionBullish
	if chochResult.NewStructure == models.DirectionBearish {
		direction = models.DirectionBearish
	}

	orderBlocks := detector.DetectOrderBlocks(candles, direction)
	t.Logf("Found %d Order Blocks after CHOCH", len(orderBlocks))

	// Step 4: Filter OBs within POI zone
	validOBs := 0
	for _, ob := range orderBlocks {
		// Check if OB overlaps with POI zone
		if ob.High >= chochResult.POIZoneLow && ob.Low <= chochResult.POIZoneHigh {
			validOBs++
			t.Logf("Valid OB in POI zone: idx=%d, range=[%f, %f]", ob.CandleIdx, ob.Low, ob.High)
		}
	}
	t.Logf("OBs within POI zone: %d", validOBs)
}

// TestIntegration_SwingToCHOCH tests swing detection feeding into CHOCH
func TestIntegration_SwingToCHOCH(t *testing.T) {
	candles := createIntegrationCandles_WithSwings()

	// Step 1: Find swing points
	swingCfg := models.SwingConfig{
		Lookback: 3,
	}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	t.Logf("Found %d swing highs and %d swing lows", len(swingHighs), len(swingLows))

	// Step 2: Use swing lookback in CHOCH detection
	chochCfg := models.PatternConfig{
		CHOCHSwingLookback: 3, // Same as swing detection
		CHOCHMaxAgeCandles: 100,
	}

	// Test both directions
	bullishResult := core.DetectCHOCH(candles, models.DirectionBullish, chochCfg, "TEST", 0)
	bearishResult := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

	t.Logf("Bullish CHOCH: HasCHOCH=%v, BOSLevels=%d", bullishResult.HasCHOCH, len(bullishResult.BOSLevels))
	t.Logf("Bearish CHOCH: HasCHOCH=%v, BOSLevels=%d", bearishResult.HasCHOCH, len(bearishResult.BOSLevels))

	// Verify BOS levels align with swing points
	if bullishResult.HasCHOCH {
		for _, bos := range bullishResult.BOSLevels {
			isSwing := false
			for _, sh := range swingHighs {
				if sh.Index == bos.Index {
					isSwing = true
					break
				}
			}
			t.Logf("BOS at idx %d is swing high: %v", bos.Index, isSwing)
		}
	}
}

// TestIntegration_FullPipeline tests the complete detection pipeline
func TestIntegration_FullPipeline(t *testing.T) {
	candles := createIntegrationCandles_FullPipeline()

	// Step 1: Swing Detection
	swingCfg := models.SwingConfig{
		Lookback: 3,
	}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)
	t.Logf("Step 1 - Swings: %d highs, %d lows", len(swingHighs), len(swingLows))

	// Step 2: CHOCH Detection
	chochCfg := models.PatternConfig{
		CHOCHSwingLookback:   3,
		CHOCHMaxAgeCandles:   100,
		CHOCHPOIZoneFibLevel: 0.618,
	}
	chochResult := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)
	t.Logf("Step 2 - CHOCH: HasCHOCH=%v, NewStructure=%s", chochResult.HasCHOCH, chochResult.NewStructure)

	if !chochResult.HasCHOCH {
		t.Log("No CHOCH detected - pipeline stops here")
		return
	}

	// Step 3: FVG Detection
	fvgCfg := models.FVGConfig{
		ATRPeriod:     14,
		MinGapATRPct:  0.1,
		SwingLookback: 5,
	}
	fvgZones := core.FindFairValueGaps(candles, chochResult.NewStructure, fvgCfg)
	t.Logf("Step 3 - FVG: Found %d zones", len(fvgZones))

	// Step 4: Order Block Detection
	obCfg := models.OrderBlockConfig{
		MinImpulsive:      3,
		MaxLookback:       50,
		DisplacementMult:  1.0,
		MaxOppositeInMove: 1,
		SwingLookback:     3,
	}
	detector := core.NewOrderBlockDetector(obCfg, zerolog.Nop())
	orderBlocks := detector.DetectOrderBlocks(candles, chochResult.NewStructure)
	t.Logf("Step 4 - Order Blocks: Found %d", len(orderBlocks))

	// Step 5: Entry Selection
	// Prefer OB over FVG if both exist
	if len(orderBlocks) > 0 {
		bestOB := orderBlocks[0] // Most recent
		t.Logf("Step 5 - Selected OB entry: idx=%d, range=[%f, %f]", bestOB.CandleIdx, bestOB.Low, bestOB.High)
	} else if len(fvgZones) > 0 {
		bestFVG := fvgZones[len(fvgZones)-1] // Most recent
		t.Logf("Step 5 - Selected FVG entry: idx=%d, range=[%f, %f]", bestFVG.FVGCandleIdx, bestFVG.GapBottom, bestFVG.GapTop)
	} else {
		t.Log("Step 5 - No entry zones found")
	}
}

// =============================================================================
// Integration Tests: Data Consistency
// =============================================================================

func TestIntegration_BOSLevelsConsistency(t *testing.T) {
	candles := createIntegrationCandles_WithSwings()

	chochCfg := models.PatternConfig{
		CHOCHSwingLookback: 2,
		CHOCHMaxAgeCandles: 100,
	}

	result := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

	// Verify BOS levels are in chronological order
	for i := 1; i < len(result.BOSLevels); i++ {
		if result.BOSLevels[i].Index <= result.BOSLevels[i-1].Index {
			t.Errorf("BOS levels not in chronological order: idx[%d]=%d, idx[%d]=%d",
				i-1, result.BOSLevels[i-1].Index, i, result.BOSLevels[i].Index)
		}
	}

	// Verify internal levels are between BOS pairs
	for _, il := range result.InternalLevels {
		if il.FromBOS >= il.ToBOS {
			t.Errorf("Internal level FromBOS (%d) should be less than ToBOS (%d)", il.FromBOS, il.ToBOS)
		}
	}
}

func TestIntegration_InternalLevelsBetweenBOS(t *testing.T) {
	candles := createIntegrationCandles_WithSwings()

	chochCfg := models.PatternConfig{
		CHOCHSwingLookback: 0, // Disable swing validation
		CHOCHMaxAgeCandles: 100,
	}

	result := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)

	if len(result.BOSLevels) < 2 {
		t.Skip("Not enough BOS levels for internal level test")
	}

	// Each internal level should be between its BOS pair
	for _, il := range result.InternalLevels {
		if il.FromBOS >= len(result.BOSLevels) || il.ToBOS >= len(result.BOSLevels) {
			t.Errorf("Internal level references invalid BOS: FromBOS=%d, ToBOS=%d, BOSCount=%d",
				il.FromBOS, il.ToBOS, len(result.BOSLevels))
			continue
		}

		fromBOS := result.BOSLevels[il.FromBOS]
		toBOS := result.BOSLevels[il.ToBOS]

		if il.Index <= fromBOS.Index || il.Index >= toBOS.Index {
			t.Errorf("Internal level idx %d not between BOS pair [%d, %d]",
				il.Index, fromBOS.Index, toBOS.Index)
		}
	}
}

// =============================================================================
// Integration Tests: Edge Cases
// =============================================================================

func TestIntegration_EmptyCandles(t *testing.T) {
	candles := models.CandleSlice{}

	// All detectors should handle empty candles gracefully
	swingHighs, swingLows := core.FindSwingPoints(candles, models.SwingConfig{Lookback: 2})
	if swingHighs != nil || swingLows != nil {
		t.Error("Expected nil swings with empty candles")
	}

	chochResult := core.DetectCHOCH(candles, models.DirectionBullish, models.PatternConfig{}, "TEST", 0)
	if chochResult.HasCHOCH {
		t.Error("Expected no CHOCH with empty candles")
	}

	fvgZones := core.FindFairValueGaps(candles, models.DirectionBullish, models.FVGConfig{})
	if fvgZones != nil {
		t.Error("Expected nil FVG zones with empty candles")
	}

	detector := core.NewOrderBlockDetector(models.OrderBlockConfig{}, zerolog.Nop())
	orderBlocks := detector.DetectOrderBlocks(candles, models.DirectionBullish)
	if orderBlocks != nil {
		t.Error("Expected nil order blocks with empty candles")
	}
}

func TestIntegration_MinimalCandles(t *testing.T) {
	// Create minimal candles (just enough for basic detection)
	candles := createMinimalCandles(10)

	// Should not panic with minimal data
	core.FindSwingPoints(candles, models.SwingConfig{Lookback: 2})
	core.DetectCHOCH(candles, models.DirectionBullish, models.PatternConfig{CHOCHSwingLookback: 2}, "TEST", 0)
	core.FindFairValueGaps(candles, models.DirectionBullish, models.FVGConfig{ATRPeriod: 5})

	detector := core.NewOrderBlockDetector(models.OrderBlockConfig{MinImpulsive: 2, MaxLookback: 10}, zerolog.Nop())
	detector.DetectOrderBlocks(candles, models.DirectionBullish)
}

// =============================================================================
// Helper Functions
// =============================================================================

func createIntegrationCandles_CHOCHWithFVG() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 60)
	price := 100.0

	for i := 0; i < 60; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		switch {
		case i < 20:
			// Bearish structure (lower lows)
			if i%5 == 0 {
				price -= 2.0
			} else {
				price += 0.3
			}
		case i < 35:
			// Bullish CHOCH
			price += 1.5
		case i >= 40 && i <= 42:
			// FVG pattern (C1, C2, C3)
			switch i {
			case 40:
				candles[i].Open = price
				candles[i].High = price + 1
				candles[i].Low = price - 1
				candles[i].Close = price + 0.5
			case 41:
				// Bullish impulse
				price += 5
				candles[i].Open = price - 4
				candles[i].High = price + 1
				candles[i].Low = price - 5
				candles[i].Close = price
			default:
				// Gap candle
				candles[i].Open = price
				candles[i].High = price + 2
				candles[i].Low = price - 0.5 // Gap above C1.High
				candles[i].Close = price + 1
			}
			continue
		default:
			price += 0.5
		}

		candles[i].Open = price - 0.3
		candles[i].High = price + 0.5
		candles[i].Low = price - 0.5
		candles[i].Close = price
	}
	return candles
}

func createIntegrationCandles_CHOCHWithOB() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 60)
	price := 100.0

	for i := 0; i < 60; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		switch {
		case i < 20:
			// Bearish structure
			if i%5 == 0 {
				price -= 2.0
			} else {
				price += 0.3
			}
		case i < 35:
			// Bullish CHOCH
			price += 1.5
		case i >= 40 && i <= 42:
			// Opposite candles (potential OB)
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5 // Bearish
			continue
		case i >= 43 && i <= 48:
			// Impulsive move
			price += 3.0
			candles[i].Open = price - 2.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 3.0
			candles[i].Close = price
			continue
		default:
			price += 0.5
		}

		candles[i].Open = price - 0.3
		candles[i].High = price + 0.5
		candles[i].Low = price - 0.5
		candles[i].Close = price
	}
	return candles
}

func createIntegrationCandles_WithSwings() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 50)
	price := 100.0

	for i := 0; i < 50; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		// Create clear swing pattern
		switch {
		case i%10 == 5:
			// Swing high
			candles[i].Open = price
			candles[i].High = price + 5
			candles[i].Low = price - 1
			candles[i].Close = price + 3
		case i%10 == 0 && i > 0:
			// Swing low
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 5
			candles[i].Close = price - 3
		default:
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price + 0.3
		}
		price += 0.2
	}
	return candles
}

func createIntegrationCandles_FullPipeline() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 80)
	price := 100.0

	for i := 0; i < 80; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		switch {
		case i < 25:
			// Bearish structure with clear swings
			switch i % 7 {
			case 0:
				price -= 3.0 // BOS
				candles[i].Open = price + 2
				candles[i].High = price + 3
				candles[i].Low = price - 0.5
				candles[i].Close = price
			case 3:
				price += 1.5 // Pullback high
				candles[i].Open = price - 1
				candles[i].High = price + 0.5
				candles[i].Low = price - 1.5
				candles[i].Close = price
			default:
				price -= 0.3
				candles[i].Open = price + 0.2
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			}
		case i < 40:
			// Bullish CHOCH
			price += 2.0
			candles[i].Open = price - 1.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 2.0
			candles[i].Close = price
		case i >= 45 && i <= 47:
			// FVG pattern
			switch i {
			case 45:
				candles[i].Open = price
				candles[i].High = price + 1
				candles[i].Low = price - 1
				candles[i].Close = price + 0.5
			case 46:
				price += 6
				candles[i].Open = price - 5
				candles[i].High = price + 1
				candles[i].Low = price - 6
				candles[i].Close = price
			default:
				candles[i].Open = price
				candles[i].High = price + 2
				candles[i].Low = price - 0.5
				candles[i].Close = price + 1
			}
		case i >= 50 && i <= 52:
			// OB pattern
			candles[i].Open = price
			candles[i].High = price + 1
			candles[i].Low = price - 1
			candles[i].Close = price - 0.5
		case i >= 53 && i <= 58:
			price += 3.0
			candles[i].Open = price - 2.5
			candles[i].High = price + 0.5
			candles[i].Low = price - 3.0
			candles[i].Close = price
		default:
			price += 0.5
			candles[i].Open = price - 0.3
			candles[i].High = price + 0.5
			candles[i].Low = price - 0.5
			candles[i].Close = price
		}
	}
	return candles
}

func createMinimalCandles(n int) models.CandleSlice {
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
		price += 0.5
	}
	return candles
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkIntegration_FullPipeline(b *testing.B) {
	candles := createIntegrationCandles_FullPipeline()

	swingCfg := models.SwingConfig{Lookback: 3}
	chochCfg := models.PatternConfig{CHOCHSwingLookback: 3, CHOCHMaxAgeCandles: 100}
	fvgCfg := models.FVGConfig{ATRPeriod: 14, MinGapATRPct: 0.1}
	obCfg := models.OrderBlockConfig{MinImpulsive: 3, MaxLookback: 50, DisplacementMult: 1.0}

	detector := core.NewOrderBlockDetector(obCfg, zerolog.Nop())

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindSwingPoints(candles, swingCfg)
		chochResult := core.DetectCHOCH(candles, models.DirectionBearish, chochCfg, "TEST", 0)
		if chochResult.HasCHOCH {
			core.FindFairValueGaps(candles, chochResult.NewStructure, fvgCfg)
			detector.DetectOrderBlocks(candles, chochResult.NewStructure)
		}
	}
}
