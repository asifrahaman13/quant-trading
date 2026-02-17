package models_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

func TestCandle_Range(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "positive range",
			candle:   models.Candle{High: 100.0, Low: 90.0},
			expected: 10.0,
		},
		{
			name:     "zero range (doji)",
			candle:   models.Candle{High: 100.0, Low: 100.0},
			expected: 0.0,
		},
		{
			name:     "small range",
			candle:   models.Candle{High: 100.5, Low: 100.0},
			expected: 0.5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.Range()
			if result != tt.expected {
				t.Errorf("Range() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_BodyHigh(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "bullish candle",
			candle:   models.Candle{Open: 90.0, Close: 100.0},
			expected: 100.0,
		},
		{
			name:     "bearish candle",
			candle:   models.Candle{Open: 100.0, Close: 90.0},
			expected: 100.0,
		},
		{
			name:     "doji candle",
			candle:   models.Candle{Open: 100.0, Close: 100.0},
			expected: 100.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.BodyHigh()
			if result != tt.expected {
				t.Errorf("BodyHigh() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_BodyLow(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "bullish candle",
			candle:   models.Candle{Open: 90.0, Close: 100.0},
			expected: 90.0,
		},
		{
			name:     "bearish candle",
			candle:   models.Candle{Open: 100.0, Close: 90.0},
			expected: 90.0,
		},
		{
			name:     "doji candle",
			candle:   models.Candle{Open: 100.0, Close: 100.0},
			expected: 100.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.BodyLow()
			if result != tt.expected {
				t.Errorf("BodyLow() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_BodySize(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "bullish candle",
			candle:   models.Candle{Open: 90.0, Close: 100.0},
			expected: 10.0,
		},
		{
			name:     "bearish candle",
			candle:   models.Candle{Open: 100.0, Close: 90.0},
			expected: 10.0,
		},
		{
			name:     "doji candle",
			candle:   models.Candle{Open: 100.0, Close: 100.0},
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.BodySize()
			if result != tt.expected {
				t.Errorf("BodySize() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_UpperWick(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "bullish candle with upper wick",
			candle:   models.Candle{Open: 90.0, High: 105.0, Low: 85.0, Close: 100.0},
			expected: 5.0, // High(105) - BodyHigh(100)
		},
		{
			name:     "bearish candle with upper wick",
			candle:   models.Candle{Open: 100.0, High: 110.0, Low: 85.0, Close: 90.0},
			expected: 10.0, // High(110) - BodyHigh(100)
		},
		{
			name:     "no upper wick",
			candle:   models.Candle{Open: 90.0, High: 100.0, Low: 85.0, Close: 100.0},
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.UpperWick()
			if result != tt.expected {
				t.Errorf("UpperWick() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_LowerWick(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "bullish candle with lower wick",
			candle:   models.Candle{Open: 90.0, High: 105.0, Low: 85.0, Close: 100.0},
			expected: 5.0, // BodyLow(90) - Low(85)
		},
		{
			name:     "bearish candle with lower wick",
			candle:   models.Candle{Open: 100.0, High: 110.0, Low: 80.0, Close: 90.0},
			expected: 10.0, // BodyLow(90) - Low(80)
		},
		{
			name:     "no lower wick",
			candle:   models.Candle{Open: 90.0, High: 100.0, Low: 90.0, Close: 100.0},
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.LowerWick()
			if result != tt.expected {
				t.Errorf("LowerWick() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_WickSize(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "candle with both wicks",
			candle:   models.Candle{Open: 90.0, High: 105.0, Low: 85.0, Close: 100.0},
			expected: 10.0, // UpperWick(5) + LowerWick(5)
		},
		{
			name:     "no wicks (marubozu)",
			candle:   models.Candle{Open: 90.0, High: 100.0, Low: 90.0, Close: 100.0},
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.WickSize()
			if result != tt.expected {
				t.Errorf("WickSize() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_WickRatio(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected float64
	}{
		{
			name:     "50% wick ratio",
			candle:   models.Candle{Open: 90.0, High: 105.0, Low: 85.0, Close: 100.0},
			expected: 0.5, // WickSize(10) / Range(20)
		},
		{
			name:     "zero range returns zero",
			candle:   models.Candle{Open: 100.0, High: 100.0, Low: 100.0, Close: 100.0},
			expected: 0.0,
		},
		{
			name:     "no wicks (marubozu)",
			candle:   models.Candle{Open: 90.0, High: 100.0, Low: 90.0, Close: 100.0},
			expected: 0.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.WickRatio()
			if result != tt.expected {
				t.Errorf("WickRatio() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_IsBullish(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected bool
	}{
		{
			name:     "bullish candle",
			candle:   models.Candle{Open: 90.0, Close: 100.0},
			expected: true,
		},
		{
			name:     "bearish candle",
			candle:   models.Candle{Open: 100.0, Close: 90.0},
			expected: false,
		},
		{
			name:     "doji candle",
			candle:   models.Candle{Open: 100.0, Close: 100.0},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.IsBullish()
			if result != tt.expected {
				t.Errorf("IsBullish() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandle_IsBearish(t *testing.T) {
	tests := []struct {
		name     string
		candle   models.Candle
		expected bool
	}{
		{
			name:     "bearish candle",
			candle:   models.Candle{Open: 100.0, Close: 90.0},
			expected: true,
		},
		{
			name:     "bullish candle",
			candle:   models.Candle{Open: 90.0, Close: 100.0},
			expected: false,
		},
		{
			name:     "doji candle",
			candle:   models.Candle{Open: 100.0, Close: 100.0},
			expected: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.candle.IsBearish()
			if result != tt.expected {
				t.Errorf("IsBearish() = %v, want %v", result, tt.expected)
			}
		})
	}
}

// CandleSlice tests

func TestCandleSlice_Len(t *testing.T) {
	tests := []struct {
		name     string
		slice    models.CandleSlice
		expected int
	}{
		{
			name:     "empty slice",
			slice:    models.CandleSlice{},
			expected: 0,
		},
		{
			name:     "single candle",
			slice:    models.CandleSlice{{Open: 100}},
			expected: 1,
		},
		{
			name:     "multiple candles",
			slice:    models.CandleSlice{{Open: 100}, {Open: 101}, {Open: 102}},
			expected: 3,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := tt.slice.Len()
			if result != tt.expected {
				t.Errorf("Len() = %v, want %v", result, tt.expected)
			}
		})
	}
}

func TestCandleSlice_Tail(t *testing.T) {
	candles := models.CandleSlice{
		{Open: 100}, {Open: 101}, {Open: 102}, {Open: 103}, {Open: 104},
	}

	tests := []struct {
		name     string
		n        int
		expected int
	}{
		{
			name:     "tail 2",
			n:        2,
			expected: 2,
		},
		{
			name:     "tail 5 (full slice)",
			n:        5,
			expected: 5,
		},
		{
			name:     "tail 10 (more than available)",
			n:        10,
			expected: 5,
		},
		{
			name:     "tail 0",
			n:        0,
			expected: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := candles.Tail(tt.n)
			if len(result) != tt.expected {
				t.Errorf("Tail(%d) length = %v, want %v", tt.n, len(result), tt.expected)
			}
		})
	}
}

func TestCandleSlice_Last(t *testing.T) {
	t.Run("empty slice returns nil", func(t *testing.T) {
		slice := models.CandleSlice{}
		result := slice.Last()
		if result != nil {
			t.Errorf("Last() = %v, want nil", result)
		}
	})

	t.Run("returns last candle", func(t *testing.T) {
		slice := models.CandleSlice{
			{Open: 100}, {Open: 101}, {Open: 102},
		}
		result := slice.Last()
		if result == nil {
			t.Fatal("Last() returned nil, want candle")
		}
		if result.Open != 102 {
			t.Errorf("Last().Open = %v, want 102", result.Open)
		}
	})
}

func TestCandleSlice_Highs(t *testing.T) {
	slice := models.CandleSlice{
		{High: 100}, {High: 105}, {High: 103},
	}

	result := slice.Highs()

	expected := []float64{100, 105, 103}
	if len(result) != len(expected) {
		t.Fatalf("Highs() length = %v, want %v", len(result), len(expected))
	}

	for i, v := range result {
		if v != expected[i] {
			t.Errorf("Highs()[%d] = %v, want %v", i, v, expected[i])
		}
	}
}

func TestCandleSlice_Lows(t *testing.T) {
	slice := models.CandleSlice{
		{Low: 90}, {Low: 95}, {Low: 93},
	}

	result := slice.Lows()

	expected := []float64{90, 95, 93}
	if len(result) != len(expected) {
		t.Fatalf("Lows() length = %v, want %v", len(result), len(expected))
	}

	for i, v := range result {
		if v != expected[i] {
			t.Errorf("Lows()[%d] = %v, want %v", i, v, expected[i])
		}
	}
}

func TestCandleSlice_Closes(t *testing.T) {
	slice := models.CandleSlice{
		{Close: 100}, {Close: 102}, {Close: 101},
	}

	result := slice.Closes()

	expected := []float64{100, 102, 101}
	if len(result) != len(expected) {
		t.Fatalf("Closes() length = %v, want %v", len(result), len(expected))
	}

	for i, v := range result {
		if v != expected[i] {
			t.Errorf("Closes()[%d] = %v, want %v", i, v, expected[i])
		}
	}
}

// Helper function to create test candles
func createTestCandles(count int) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now()
	for i := 0; i < count; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      100.0 + float64(i),
			High:      105.0 + float64(i),
			Low:       95.0 + float64(i),
			Close:     102.0 + float64(i),
			Volume:    1000.0,
		}
	}
	return candles
}

// Benchmark tests
func BenchmarkCandle_Range(b *testing.B) {
	candle := models.Candle{High: 100.0, Low: 90.0}
	for i := 0; i < b.N; i++ {
		candle.Range()
	}
}

func BenchmarkCandle_WickRatio(b *testing.B) {
	candle := models.Candle{Open: 90.0, High: 105.0, Low: 85.0, Close: 100.0}
	for i := 0; i < b.N; i++ {
		candle.WickRatio()
	}
}

func BenchmarkCandleSlice_Highs(b *testing.B) {
	candles := createTestCandles(500)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		candles.Highs()
	}
}
