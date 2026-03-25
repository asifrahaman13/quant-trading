package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

// =============================================================================
// FindSwingPoints Tests
// =============================================================================

func TestFindSwingPoints_BasicSwings(t *testing.T) {
	candles := createSwingTestCandles()
	cfg := models.SwingConfig{
		Lookback: 2,
	}

	highs, lows := core.FindSwingPoints(candles, cfg)

	if len(highs) == 0 {
		t.Error("Expected to find at least one swing high")
	}
	if len(lows) == 0 {
		t.Error("Expected to find at least one swing low")
	}
}

func TestFindSwingPoints_InsufficientCandles(t *testing.T) {
	candles := createSwingTestCandlesN(3) // Too few candles
	cfg := models.SwingConfig{
		Lookback: 2, // Need at least 2*2+1 = 5 candles
	}

	highs, lows := core.FindSwingPoints(candles, cfg)

	if highs != nil || lows != nil {
		t.Error("Expected nil results with insufficient candles")
	}
}

func TestFindSwingPoints_EmptyCandles(t *testing.T) {
	candles := models.CandleSlice{}
	cfg := models.SwingConfig{
		Lookback: 2,
	}

	highs, lows := core.FindSwingPoints(candles, cfg)

	if highs != nil || lows != nil {
		t.Error("Expected nil results with empty candles")
	}
}

func TestFindSwingPoints_ClearSwingHigh(t *testing.T) {
	// Create candles with a clear swing high at index 5
	candles := createClearSwingHighCandles()
	cfg := models.SwingConfig{
		Lookback: 2,
	}

	highs, _ := core.FindSwingPoints(candles, cfg)

	found := false
	for _, h := range highs {
		if h.Index == 5 {
			found = true
			break
		}
	}

	if !found {
		t.Error("Expected to find swing high at index 5")
	}
}

func TestFindSwingPoints_ClearSwingLow(t *testing.T) {
	// Create candles with a clear swing low at index 5
	candles := createClearSwingLowCandles()
	cfg := models.SwingConfig{
		Lookback: 2,
	}

	_, lows := core.FindSwingPoints(candles, cfg)

	found := false
	for _, l := range lows {
		if l.Index == 5 {
			found = true
			break
		}
	}

	if !found {
		t.Error("Expected to find swing low at index 5")
	}
}

func TestFindSwingPoints_EqualHighs_FirstWins(t *testing.T) {
	// When equal highs exist, the FIRST one should be the swing high
	candles := createEqualHighsCandles()
	cfg := models.SwingConfig{
		Lookback: 2,
	}

	highs, _ := core.FindSwingPoints(candles, cfg)

	// The first equal high should be selected
	for _, h := range highs {
		if h.Price == 110.0 && h.Index != 4 {
			t.Errorf("Expected first equal high at index 4, got index %d", h.Index)
		}
	}
}

func TestFindSwingPoints_EqualLows_FirstWins(t *testing.T) {
	// When equal lows exist, the FIRST one should be the swing low
	candles := createEqualLowsCandles()
	cfg := models.SwingConfig{
		Lookback: 2,
	}

	_, lows := core.FindSwingPoints(candles, cfg)

	// The first equal low should be selected
	for _, l := range lows {
		if l.Price == 90.0 && l.Index != 4 {
			t.Errorf("Expected first equal low at index 4, got index %d", l.Index)
		}
	}
}

func TestFindSwingPoints_WithManipulationFilter(t *testing.T) {
	candles := createManipulationCandles()
	cfg := models.SwingConfig{
		Lookback:                  2,
		FilterManipulation:        true,
		ManipulationWickThreshold: 0.65,
		ManipulationATRMultiplier: 3.0,
		ATRSwingPeriod:            14,
	}

	highs, lows := core.FindSwingPoints(candles, cfg)

	// Manipulation candles should use body instead of wicks
	t.Logf("Found %d swing highs and %d swing lows with manipulation filter", len(highs), len(lows))
}

func TestFindSwingPoints_WithATRValidation(t *testing.T) {
	candles := createSwingTestCandlesN(50)
	cfg := models.SwingConfig{
		Lookback:           3,
		ATRSwingValidation: true,
		ATRSwingPeriod:     14,
		ATRSwingMultiplier: 0.5,
	}

	highs, lows := core.FindSwingPoints(candles, cfg)

	// ATR validation should filter out weak swings
	t.Logf("Found %d swing highs and %d swing lows with ATR validation", len(highs), len(lows))
}

// =============================================================================
// IsValidSwingHigh Tests
// =============================================================================

func TestIsValidSwingHigh_Valid(t *testing.T) {
	candles := createClearSwingHighCandles()

	if !core.IsValidSwingHigh(candles, 5, 2) {
		t.Error("Expected index 5 to be a valid swing high")
	}
}

func TestIsValidSwingHigh_Invalid_NotHighest(t *testing.T) {
	candles := createSwingTestCandlesN(10)
	// Index 3 is not the highest in its lookback window
	if core.IsValidSwingHigh(candles, 3, 2) {
		t.Error("Expected index 3 to NOT be a valid swing high")
	}
}

func TestIsValidSwingHigh_Invalid_EdgeCase(t *testing.T) {
	candles := createSwingTestCandlesN(10)

	// Index too close to start
	if core.IsValidSwingHigh(candles, 1, 2) {
		t.Error("Expected index 1 to NOT be valid (too close to start)")
	}

	// Index too close to end
	if core.IsValidSwingHigh(candles, 8, 2) {
		t.Error("Expected index 8 to NOT be valid (too close to end)")
	}
}

// =============================================================================
// IsValidSwingLow Tests
// =============================================================================

func TestIsValidSwingLow_Valid(t *testing.T) {
	candles := createClearSwingLowCandles()

	if !core.IsValidSwingLow(candles, 5, 2) {
		t.Error("Expected index 5 to be a valid swing low")
	}
}

func TestIsValidSwingLow_Invalid_NotLowest(t *testing.T) {
	candles := createSwingTestCandlesN(10)
	// Index 3 is not the lowest in its lookback window
	if core.IsValidSwingLow(candles, 3, 2) {
		t.Error("Expected index 3 to NOT be a valid swing low")
	}
}

func TestIsValidSwingLow_Invalid_EdgeCase(t *testing.T) {
	candles := createSwingTestCandlesN(10)

	// Index too close to start
	if core.IsValidSwingLow(candles, 1, 2) {
		t.Error("Expected index 1 to NOT be valid (too close to start)")
	}

	// Index too close to end
	if core.IsValidSwingLow(candles, 8, 2) {
		t.Error("Expected index 8 to NOT be valid (too close to end)")
	}
}

// =============================================================================
// FindSwingLowInRange Tests
// =============================================================================

func TestFindSwingLowInRange_Normal(t *testing.T) {
	candles := createSwingTestCandlesN(20)

	low := core.FindSwingLowInRange(candles, 5, 15)

	if low == 0 {
		t.Error("Expected to find a swing low in range")
	}
}

func TestFindSwingLowInRange_InvalidRange(t *testing.T) {
	candles := createSwingTestCandlesN(20)

	// Start >= End
	low := core.FindSwingLowInRange(candles, 15, 5)

	if low != 0 {
		t.Error("Expected 0 for invalid range")
	}
}

func TestFindSwingLowInRange_NegativeStart(t *testing.T) {
	candles := createSwingTestCandlesN(20)

	// Negative start should be clamped to 0
	low := core.FindSwingLowInRange(candles, -5, 10)

	if low == 0 {
		t.Error("Expected to find a swing low with negative start clamped")
	}
}

// =============================================================================
// FindSwingHighInRange Tests
// =============================================================================

func TestFindSwingHighInRange_Normal(t *testing.T) {
	candles := createSwingTestCandlesN(20)

	high := core.FindSwingHighInRange(candles, 5, 15)

	if high == 0 {
		t.Error("Expected to find a swing high in range")
	}
}

func TestFindSwingHighInRange_InvalidRange(t *testing.T) {
	candles := createSwingTestCandlesN(20)

	// Start >= End
	high := core.FindSwingHighInRange(candles, 15, 5)

	if high != 0 {
		t.Error("Expected 0 for invalid range")
	}
}

// =============================================================================
// Helper Functions
// =============================================================================

func createSwingTestCandles() models.CandleSlice {
	baseTime := time.Now()
	return models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 102, Low: 98, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 101, High: 103, Low: 99, Close: 102, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 102, High: 104, Low: 100, Close: 103, Volume: 1000},
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 103, High: 110, Low: 102, Close: 108, Volume: 1000}, // Swing high
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 108, High: 109, Low: 104, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(5 * time.Minute), Open: 105, High: 106, Low: 100, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(6 * time.Minute), Open: 101, High: 102, Low: 95, Close: 97, Volume: 1000}, // Swing low
		{Timestamp: baseTime.Add(7 * time.Minute), Open: 97, High: 100, Low: 96, Close: 99, Volume: 1000},
		{Timestamp: baseTime.Add(8 * time.Minute), Open: 99, High: 105, Low: 98, Close: 104, Volume: 1000},
		{Timestamp: baseTime.Add(9 * time.Minute), Open: 104, High: 115, Low: 103, Close: 112, Volume: 1000}, // Swing high
		{Timestamp: baseTime.Add(10 * time.Minute), Open: 112, High: 113, Low: 108, Close: 109, Volume: 1000},
		{Timestamp: baseTime.Add(11 * time.Minute), Open: 109, High: 110, Low: 105, Close: 106, Volume: 1000},
		{Timestamp: baseTime.Add(12 * time.Minute), Open: 106, High: 107, Low: 98, Close: 100, Volume: 1000},
		{Timestamp: baseTime.Add(13 * time.Minute), Open: 100, High: 104, Low: 99, Close: 103, Volume: 1000},
		{Timestamp: baseTime.Add(14 * time.Minute), Open: 103, High: 108, Low: 102, Close: 107, Volume: 1000},
	}
}

func createSwingTestCandlesN(n int) models.CandleSlice {
	candles := make(models.CandleSlice, n)
	baseTime := time.Now()
	price := 100.0

	for i := 0; i < n; i++ {
		// Create some variation
		if i%5 == 0 {
			price += 3.0
		} else if i%7 == 0 {
			price -= 2.0
		} else {
			price += 0.5 - float64(i%3)*0.3
		}

		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price,
			High:      price + 2.0,
			Low:       price - 2.0,
			Close:     price + 0.5,
			Volume:    1000,
		}
	}
	return candles
}

func createClearSwingHighCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 11)

	for i := 0; i < 11; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 5 {
			// Clear swing high at index 5
			candles[i].Open = 100
			candles[i].High = 120 // Highest
			candles[i].Low = 98
			candles[i].Close = 115
		} else {
			// Other candles have lower highs
			candles[i].Open = 100
			candles[i].High = 105
			candles[i].Low = 95
			candles[i].Close = 102
		}
	}
	return candles
}

func createClearSwingLowCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 11)

	for i := 0; i < 11; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 5 {
			// Clear swing low at index 5
			candles[i].Open = 100
			candles[i].High = 102
			candles[i].Low = 80 // Lowest
			candles[i].Close = 85
		} else {
			// Other candles have higher lows
			candles[i].Open = 100
			candles[i].High = 105
			candles[i].Low = 95
			candles[i].Close = 102
		}
	}
	return candles
}

func createEqualHighsCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 11)

	for i := 0; i < 11; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 4 || i == 6 {
			// Equal highs at index 4 and 6
			candles[i].Open = 100
			candles[i].High = 110 // Equal highest
			candles[i].Low = 95
			candles[i].Close = 105
		} else {
			candles[i].Open = 100
			candles[i].High = 105
			candles[i].Low = 95
			candles[i].Close = 102
		}
	}
	return candles
}

func createEqualLowsCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 11)

	for i := 0; i < 11; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 4 || i == 6 {
			// Equal lows at index 4 and 6
			candles[i].Open = 100
			candles[i].High = 105
			candles[i].Low = 90 // Equal lowest
			candles[i].Close = 95
		} else {
			candles[i].Open = 100
			candles[i].High = 105
			candles[i].Low = 95
			candles[i].Close = 102
		}
	}
	return candles
}

func createManipulationCandles() models.CandleSlice {
	baseTime := time.Now()
	candles := make(models.CandleSlice, 20)

	for i := 0; i < 20; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if i == 10 {
			// Manipulation candle with large wicks
			candles[i].Open = 100
			candles[i].High = 130  // Large upper wick
			candles[i].Low = 70    // Large lower wick
			candles[i].Close = 102 // Small body
		} else {
			candles[i].Open = 100
			candles[i].High = 105
			candles[i].Low = 95
			candles[i].Close = 102
		}
	}
	return candles
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkFindSwingPoints(b *testing.B) {
	candles := createSwingTestCandlesN(500)
	cfg := models.SwingConfig{
		Lookback: 5,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindSwingPoints(candles, cfg)
	}
}

func BenchmarkFindSwingPoints_WithFilters(b *testing.B) {
	candles := createSwingTestCandlesN(500)
	cfg := models.SwingConfig{
		Lookback:                  5,
		FilterManipulation:        true,
		ManipulationWickThreshold: 0.65,
		ManipulationATRMultiplier: 3.0,
		ATRSwingValidation:        true,
		ATRSwingPeriod:            14,
		ATRSwingMultiplier:        0.5,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindSwingPoints(candles, cfg)
	}
}

func BenchmarkIsValidSwingHigh(b *testing.B) {
	candles := createSwingTestCandlesN(100)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.IsValidSwingHigh(candles, 50, 5)
	}
}

func BenchmarkIsValidSwingLow(b *testing.B) {
	candles := createSwingTestCandlesN(100)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.IsValidSwingLow(candles, 50, 5)
	}
}
