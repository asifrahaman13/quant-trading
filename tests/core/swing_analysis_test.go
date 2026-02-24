package core_test

import (
	"testing"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func TestDefaultSwingConfig(t *testing.T) {
	cfg := core.DefaultSwingConfig()

	if cfg.Lookback != 3 {
		t.Errorf("DefaultSwingConfig().Lookback = %d, want 3", cfg.Lookback)
	}
	if !cfg.FilterManipulation {
		t.Error("DefaultSwingConfig().FilterManipulation = false, want true")
	}
	if cfg.ManipulationWickThreshold != 0.65 {
		t.Errorf("DefaultSwingConfig().ManipulationWickThreshold = %f, want 0.65", cfg.ManipulationWickThreshold)
	}
	if cfg.ManipulationATRMultiplier != 3.0 {
		t.Errorf("DefaultSwingConfig().ManipulationATRMultiplier = %f, want 3.0", cfg.ManipulationATRMultiplier)
	}
}

func TestFindSwingPoints_InsufficientCandles(t *testing.T) {
	cfg := models.SwingConfig{Lookback: 3}
	candles := createTestCandles(5)

	highs, lows := core.FindSwingPoints(candles, cfg)

	if highs != nil {
		t.Errorf("FindSwingPoints with insufficient candles returned highs: %v", highs)
	}
	if lows != nil {
		t.Errorf("FindSwingPoints with insufficient candles returned lows: %v", lows)
	}
}

func TestFindSwingPoints_DetectsSwings(t *testing.T) {
	cfg := models.SwingConfig{
		Lookback:           2,
		FilterManipulation: false,
	}

	candles := createSwingCandles()

	highs, lows := core.FindSwingPoints(candles, cfg)

	if len(highs) == 0 {
		t.Error("FindSwingPoints did not detect any swing highs")
	}
	if len(lows) == 0 {
		t.Error("FindSwingPoints did not detect any swing lows")
	}

	for _, sh := range highs {
		if sh.Index < cfg.Lookback || sh.Index >= len(candles)-cfg.Lookback {
			t.Errorf("Swing high index %d is outside valid range", sh.Index)
		}
	}
	for _, sl := range lows {
		if sl.Index < cfg.Lookback || sl.Index >= len(candles)-cfg.Lookback {
			t.Errorf("Swing low index %d is outside valid range", sl.Index)
		}
	}
}

func TestFindLongestIncreasingSubsequence(t *testing.T) {
	tests := []struct {
		name           string
		values         []float64
		expectedLength int
	}{
		{
			name:           "empty slice",
			values:         []float64{},
			expectedLength: 0,
		},
		{
			name:           "single element",
			values:         []float64{5.0},
			expectedLength: 1,
		},
		{
			name:           "already increasing",
			values:         []float64{1.0, 2.0, 3.0, 4.0, 5.0},
			expectedLength: 5,
		},
		{
			name:           "decreasing sequence",
			values:         []float64{5.0, 4.0, 3.0, 2.0, 1.0},
			expectedLength: 1,
		},
		{
			name:           "mixed sequence",
			values:         []float64{3.0, 1.0, 4.0, 1.0, 5.0, 9.0, 2.0, 6.0},
			expectedLength: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := core.FindLongestIncreasingSubsequence(tt.values)
			if len(result) != tt.expectedLength {
				t.Errorf("FindLongestIncreasingSubsequence() length = %d, want %d", len(result), tt.expectedLength)
			}

			if len(result) > 1 {
				for i := 1; i < len(result); i++ {
					if tt.values[result[i]] <= tt.values[result[i-1]] {
						t.Errorf("Subsequence is not increasing at index %d", i)
					}
				}
			}
		})
	}
}

func TestFindLongestDecreasingSubsequence(t *testing.T) {
	tests := []struct {
		name           string
		values         []float64
		expectedLength int
	}{
		{
			name:           "empty slice",
			values:         []float64{},
			expectedLength: 0,
		},
		{
			name:           "single element",
			values:         []float64{5.0},
			expectedLength: 1,
		},
		{
			name:           "already decreasing",
			values:         []float64{5.0, 4.0, 3.0, 2.0, 1.0},
			expectedLength: 5,
		},
		{
			name:           "increasing sequence",
			values:         []float64{1.0, 2.0, 3.0, 4.0, 5.0},
			expectedLength: 1,
		},
		{
			name:           "mixed sequence",
			values:         []float64{9.0, 2.0, 8.0, 7.0, 3.0, 1.0, 6.0, 4.0},
			expectedLength: 5,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := core.FindLongestDecreasingSubsequence(tt.values)
			if len(result) != tt.expectedLength {
				t.Errorf("FindLongestDecreasingSubsequence() length = %d, want %d", len(result), tt.expectedLength)
			}

			if len(result) > 1 {
				for i := 1; i < len(result); i++ {
					if tt.values[result[i]] >= tt.values[result[i-1]] {
						t.Errorf("Subsequence is not decreasing at index %d", i)
					}
				}
			}
		})
	}
}

func TestFilterSwingsByDirection(t *testing.T) {
	candles := createSwingCandles()
	cfg := models.SwingConfig{Lookback: 2, FilterManipulation: false}

	swingHighs, swingLows := core.FindSwingPoints(candles, cfg)

	tests := []struct {
		name      string
		direction string
	}{
		{name: "bullish", direction: models.DirectionBullish},
		{name: "bearish", direction: models.DirectionBearish},
		{name: "ranged", direction: models.DirectionRanged},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			filteredHighs, filteredLows := core.FilterSwingsByDirection(candles, swingHighs, swingLows, tt.direction)

			if tt.direction == models.DirectionRanged {
				if len(filteredHighs) != len(swingHighs) {
					t.Errorf("Ranged direction should return raw highs, got %d want %d",
						len(filteredHighs), len(swingHighs))
				}
				if len(filteredLows) != len(swingLows) {
					t.Errorf("Ranged direction should return raw lows, got %d want %d",
						len(filteredLows), len(swingLows))
				}
			}
		})
	}
}

func TestDefaultMarketStructureConfig(t *testing.T) {
	cfg := core.DefaultMarketStructureConfig()

	if cfg.Lookback != 3 {
		t.Errorf("DefaultMarketStructureConfig().Lookback = %d, want 3", cfg.Lookback)
	}
	if cfg.SubsequenceThresholdPct != 50.0 {
		t.Errorf("DefaultMarketStructureConfig().SubsequenceThresholdPct = %f, want 50.0", cfg.SubsequenceThresholdPct)
	}
	if cfg.MinSwingsRequired != 3 {
		t.Errorf("DefaultMarketStructureConfig().MinSwingsRequired = %d, want 3", cfg.MinSwingsRequired)
	}
}

func TestAnalyzeMarketStructure_InsufficientSwings(t *testing.T) {
	cfg := core.DefaultMarketStructureConfig()
	candles := createTestCandles(10)

	result := core.AnalyzeMarketStructure(candles, cfg)

	if result.Direction != models.DirectionRanged {
		t.Errorf("AnalyzeMarketStructure with insufficient swings = %s, want ranged", result.Direction)
	}
}

func TestAnalyzeMarketStructure_ResultFields(t *testing.T) {
	cfg := core.DefaultMarketStructureConfig()
	cfg.MinSwingsRequired = 2
	candles := createSwingCandles()

	result := core.AnalyzeMarketStructure(candles, cfg)

	if result.Direction == "" {
		t.Error("AnalyzeMarketStructure result.Direction is empty")
	}

	if result.LISHighsLength < 0 || result.LDSHighsLength < 0 ||
		result.LISLowsLength < 0 || result.LDSLowsLength < 0 {
		t.Error("AnalyzeMarketStructure LIS/LDS lengths are negative")
	}

	if result.Reason == "" {
		t.Error("AnalyzeMarketStructure result.Reason is empty")
	}
}

// Benchmark tests
func BenchmarkFindSwingPoints(b *testing.B) {
	candles := createTestCandles(500)
	cfg := core.DefaultSwingConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindSwingPoints(candles, cfg)
	}
}

func BenchmarkFindLongestIncreasingSubsequence(b *testing.B) {
	values := make([]float64, 100)
	for i := range values {
		values[i] = float64(i%10) + float64(i)/10
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindLongestIncreasingSubsequence(values)
	}
}

func BenchmarkAnalyzeMarketStructure(b *testing.B) {
	candles := createSwingCandles()
	cfg := core.DefaultMarketStructureConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.AnalyzeMarketStructure(candles, cfg)
	}
}
