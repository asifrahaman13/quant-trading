package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func TestCalculateATR(t *testing.T) {
	tests := []struct {
		name     string
		candles  models.CandleSlice
		period   int
		wantNil  bool
		checkLen int
	}{
		{
			name:    "empty candles",
			candles: models.CandleSlice{},
			period:  14,
			wantNil: true,
		},
		{
			name:     "single candle",
			candles:  createATRTestCandles(1),
			period:   14,
			wantNil:  false,
			checkLen: 1,
		},
		{
			name:     "less than period candles",
			candles:  createATRTestCandles(10),
			period:   14,
			wantNil:  false,
			checkLen: 10,
		},
		{
			name:     "exactly period candles",
			candles:  createATRTestCandles(14),
			period:   14,
			wantNil:  false,
			checkLen: 14,
		},
		{
			name:     "more than period candles",
			candles:  createATRTestCandles(30),
			period:   14,
			wantNil:  false,
			checkLen: 30,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := core.CalculateATR(tt.candles, tt.period)

			if tt.wantNil {
				if result != nil {
					t.Errorf("CalculateATR() = %v, want nil", result)
				}
				return
			}

			if result == nil {
				t.Fatal("CalculateATR() returned nil, want non-nil")
			}

			if len(result) != tt.checkLen {
				t.Errorf("CalculateATR() length = %d, want %d", len(result), tt.checkLen)
			}

			// All ATR values should be non-negative
			for i, atr := range result {
				if atr < 0 {
					t.Errorf("CalculateATR()[%d] = %f, want non-negative", i, atr)
				}
			}
		})
	}
}

func TestCalculateATR_Values(t *testing.T) {
	// Create candles with known values for predictable ATR
	baseTime := time.Now()
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 105, Low: 95, Close: 102, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 102, High: 108, Low: 98, Close: 106, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 106, High: 112, Low: 102, Close: 110, Volume: 1000},
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 110, High: 115, Low: 105, Close: 108, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 108, High: 113, Low: 103, Close: 111, Volume: 1000},
	}

	result := core.CalculateATR(candles, 3)

	if result == nil {
		t.Fatal("CalculateATR() returned nil")
	}

	// First candle TR = High - Low = 105 - 95 = 10
	// ATR[0] should be 10 (only one TR value)
	if result[0] != 10.0 {
		t.Errorf("CalculateATR()[0] = %f, want 10.0", result[0])
	}

	// Verify ATR values are reasonable (between min and max TR)
	for i, atr := range result {
		if atr < 0 || atr > 20 { // Max possible TR in our test data
			t.Errorf("CalculateATR()[%d] = %f, outside reasonable range", i, atr)
		}
	}
}

func TestGetEffectiveHighLow_NoManipulation(t *testing.T) {
	// Normal candle - should return actual high/low
	candle := &models.Candle{
		Open:  100,
		High:  105,
		Low:   95,
		Close: 102,
	}

	atrValue := 5.0
	wickThreshold := 0.65
	atrMultiplier := 3.0

	effectiveHigh, effectiveLow := core.GetEffectiveHighLow(candle, atrValue, wickThreshold, atrMultiplier)

	// Normal candle should return actual high/low
	if effectiveHigh != 105 {
		t.Errorf("GetEffectiveHighLow() effectiveHigh = %f, want 105", effectiveHigh)
	}
	if effectiveLow != 95 {
		t.Errorf("GetEffectiveHighLow() effectiveLow = %f, want 95", effectiveLow)
	}
}

func TestGetEffectiveHighLow_ManipulationCandle(t *testing.T) {
	// Manipulation candle - large wicks, range > 3x ATR
	// Wick ratio > 65%, range >= 3x ATR
	candle := &models.Candle{
		Open:  100,
		High:  120, // Large upper wick
		Low:   80,  // Large lower wick
		Close: 102, // Small body
	}

	atrValue := 5.0 // Range (40) > 3 * 5 = 15
	wickThreshold := 0.65
	atrMultiplier := 3.0

	effectiveHigh, effectiveLow := core.GetEffectiveHighLow(candle, atrValue, wickThreshold, atrMultiplier)

	// Manipulation candle should return body high/low
	expectedHigh := candle.BodyHigh() // max(100, 102) = 102
	expectedLow := candle.BodyLow()   // min(100, 102) = 100

	if effectiveHigh != expectedHigh {
		t.Errorf("GetEffectiveHighLow() effectiveHigh = %f, want %f (body high)", effectiveHigh, expectedHigh)
	}
	if effectiveLow != expectedLow {
		t.Errorf("GetEffectiveHighLow() effectiveLow = %f, want %f (body low)", effectiveLow, expectedLow)
	}
}

func TestGetEffectiveHighLow_ZeroRange(t *testing.T) {
	// Doji candle with zero range
	candle := &models.Candle{
		Open:  100,
		High:  100,
		Low:   100,
		Close: 100,
	}

	effectiveHigh, effectiveLow := core.GetEffectiveHighLow(candle, 5.0, 0.65, 3.0)

	if effectiveHigh != 100 {
		t.Errorf("GetEffectiveHighLow() effectiveHigh = %f, want 100", effectiveHigh)
	}
	if effectiveLow != 100 {
		t.Errorf("GetEffectiveHighLow() effectiveLow = %f, want 100", effectiveLow)
	}
}

func TestGetEffectiveHighLow_ZeroATR(t *testing.T) {
	// With zero ATR, manipulation check should fail
	candle := &models.Candle{
		Open:  100,
		High:  120,
		Low:   80,
		Close: 102,
	}

	effectiveHigh, effectiveLow := core.GetEffectiveHighLow(candle, 0, 0.65, 3.0)

	// Should return actual high/low when ATR is zero
	if effectiveHigh != 120 {
		t.Errorf("GetEffectiveHighLow() with zero ATR effectiveHigh = %f, want 120", effectiveHigh)
	}
	if effectiveLow != 80 {
		t.Errorf("GetEffectiveHighLow() with zero ATR effectiveLow = %f, want 80", effectiveLow)
	}
}

func TestGetEffectiveHighLow_HighWickRatioSmallRange(t *testing.T) {
	// High wick ratio but small range (not manipulation)
	candle := &models.Candle{
		Open:  100,
		High:  103, // Small upper wick
		Low:   97,  // Small lower wick
		Close: 100, // Doji-like
	}

	atrValue := 5.0 // Range (6) < 3 * 5 = 15
	wickThreshold := 0.65
	atrMultiplier := 3.0

	effectiveHigh, effectiveLow := core.GetEffectiveHighLow(candle, atrValue, wickThreshold, atrMultiplier)

	// Not manipulation (range too small), should return actual high/low
	if effectiveHigh != 103 {
		t.Errorf("GetEffectiveHighLow() effectiveHigh = %f, want 103", effectiveHigh)
	}
	if effectiveLow != 97 {
		t.Errorf("GetEffectiveHighLow() effectiveLow = %f, want 97", effectiveLow)
	}
}

// Helper function to create test candles for ATR testing
func createATRTestCandles(count int) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now()
	for i := 0; i < count; i++ {
		base := 100.0 + float64(i)
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      base,
			High:      base + 5.0,
			Low:       base - 5.0,
			Close:     base + 2.0,
			Volume:    1000.0,
		}
	}
	return candles
}

// Benchmark tests
func BenchmarkCalculateATR(b *testing.B) {
	candles := createATRTestCandles(500)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.CalculateATR(candles, 14)
	}
}

func BenchmarkGetEffectiveHighLow(b *testing.B) {
	candle := &models.Candle{
		Open:  100,
		High:  120,
		Low:   80,
		Close: 102,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.GetEffectiveHighLow(candle, 5.0, 0.65, 3.0)
	}
}
