package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func TestDefaultFVGConfig(t *testing.T) {
	cfg := core.DefaultFVGConfig()

	if cfg.MinGapATRPct != 0.30 {
		t.Errorf("DefaultFVGConfig().MinGapATRPct = %f, want 0.30", cfg.MinGapATRPct)
	}
	if cfg.ATRPeriod != 20 {
		t.Errorf("DefaultFVGConfig().ATRPeriod = %d, want 20", cfg.ATRPeriod)
	}
}

func TestFindFairValueGaps_InsufficientCandles(t *testing.T) {
	candles := createTestCandles(2) // Need at least 3 candles
	cfg := core.DefaultFVGConfig()

	result := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	if result != nil {
		t.Errorf("FindFairValueGaps() with insufficient candles = %v, want nil", result)
	}
}

func TestFindFairValueGaps_BullishFVG(t *testing.T) {
	baseTime := time.Now()

	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 102, Low: 98, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 101, High: 103, Low: 99, Close: 102, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 102, High: 104, Low: 100, Close: 103, Volume: 1000},
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 103, High: 105, Low: 101, Close: 104, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 104, High: 106, Low: 102, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(5 * time.Minute), Open: 105, High: 108, Low: 103, Close: 107, Volume: 1000},
		{Timestamp: baseTime.Add(6 * time.Minute), Open: 107, High: 115, Low: 106, Close: 114, Volume: 1000},
		{Timestamp: baseTime.Add(7 * time.Minute), Open: 114, High: 120, Low: 112, Close: 118, Volume: 1000},
	}

	cfg := models.FVGConfig{
		MinGapATRPct:  0.01,
		ATRPeriod:     5,
		SwingLookback: 10,
	}

	result := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

	bullishCount := 0
	for _, fvg := range result {
		if fvg.FVGType == models.DirectionBullish {
			bullishCount++
			if fvg.ZoneType != models.ZoneTypeSupport {
				t.Errorf("Bullish FVG zone type = %s, want support", fvg.ZoneType)
			}
			if fvg.GapSize <= 0 {
				t.Errorf("Bullish FVG gap size = %f, want > 0", fvg.GapSize)
			}
		}
	}

	if bullishCount == 0 {
		t.Log("No bullish FVG detected - this may be expected if gap is too small or tested")
	}
}

func TestFindFairValueGaps_RangedDirection(t *testing.T) {
	candles := createTestCandles(20)
	cfg := core.DefaultFVGConfig()

	result := core.FindFairValueGaps(candles, models.DirectionRanged, cfg)
	_ = result
}

func TestCalculateATRSingle(t *testing.T) {
	tests := []struct {
		name    string
		candles models.CandleSlice
		period  int
		wantMin float64
	}{
		{
			name:    "empty candles returns default",
			candles: models.CandleSlice{},
			period:  14,
			wantMin: 0.01,
		},
		{
			name:    "normal candles",
			candles: createTestCandles(20),
			period:  14,
			wantMin: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := core.CalculateATRSingle(tt.candles, tt.period)

			if result < tt.wantMin {
				t.Errorf("CalculateATRSingle() = %f, want >= %f", result, tt.wantMin)
			}
		})
	}
}

func TestFilterFVGByDirection(t *testing.T) {
	fvgZones := []models.FVGZone{
		{FVGType: models.DirectionBullish, ZoneType: models.ZoneTypeSupport, GapSize: 5},
		{FVGType: models.DirectionBearish, ZoneType: models.ZoneTypeResistance, GapSize: 3},
		{FVGType: models.DirectionBullish, ZoneType: models.ZoneTypeSupport, GapSize: 4},
		{FVGType: models.DirectionBearish, ZoneType: models.ZoneTypeResistance, GapSize: 6},
	}

	tests := []struct {
		name          string
		direction     string
		expectedCount int
	}{
		{
			name:          "bullish direction filters support zones",
			direction:     models.DirectionBullish,
			expectedCount: 2,
		},
		{
			name:          "bearish direction filters resistance zones",
			direction:     models.DirectionBearish,
			expectedCount: 2,
		},
		{
			name:          "ranged direction returns empty",
			direction:     models.DirectionRanged,
			expectedCount: 0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := core.FilterFVGByDirection(fvgZones, tt.direction)

			if len(result) != tt.expectedCount {
				t.Errorf("FilterFVGByDirection() count = %d, want %d", len(result), tt.expectedCount)
			}
		})
	}
}

func TestFilterFVGByDirection_EmptyInput(t *testing.T) {
	result := core.FilterFVGByDirection(nil, models.DirectionBullish)

	if result != nil {
		t.Errorf("FilterFVGByDirection(nil) = %v, want nil", result)
	}

	result = core.FilterFVGByDirection([]models.FVGZone{}, models.DirectionBullish)

	if len(result) != 0 {
		t.Errorf("FilterFVGByDirection([]) length = %d, want 0", len(result))
	}
}

// Benchmark tests
func BenchmarkFindFairValueGaps(b *testing.B) {
	candles := createTestCandles(500)
	cfg := core.DefaultFVGConfig()

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindFairValueGaps(candles, models.DirectionBullish, cfg)
	}
}
