// Package core_test provides tests for the core trading analysis algorithms.
package core_test

import (
	"testing"

	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/models"
	"github.com/asifr/go-scalping/test/assert"
	"github.com/asifr/go-scalping/test/fixtures"
)

func TestFindFairValueGaps(t *testing.T) {
	t.Run("insufficient candles returns nil", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},
			{102, 108, 98, 105},
		})
		cfg := core.DefaultFVGConfig()

		result := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

		if result != nil {
			t.Errorf("expected nil for insufficient candles, got %v", result)
		}
	})

	t.Run("detects bullish FVG (upward gap)", func(t *testing.T) {
		// Bullish FVG: C3.low > C1.high (gap below C3)
		// C1: high=105, C2: bullish impulse, C3: low=110
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},  // C1: high=105
			{102, 115, 100, 112}, // C2: bullish impulse
			{112, 120, 110, 118}, // C3: low=110 > C1.high=105 -> GAP!
		})
		cfg := core.DefaultFVGConfig()
		cfg.ATRMultiplier = 0.01 // Lower threshold to detect small gaps

		result := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

		if len(result) == 0 {
			t.Fatal("expected bullish FVG to be detected")
		}

		fvg := result[0]
		if fvg.FVGType != models.DirectionBullish {
			t.Errorf("expected bullish FVG type, got %s", fvg.FVGType)
		}
		if fvg.ZoneType != models.ZoneTypeSupport {
			t.Errorf("expected support zone type, got %s", fvg.ZoneType)
		}
		// Gap should be between C1.high (105) and C3.low (110)
		assert.Float(t, 105.0, fvg.GapBottom, 0.001, "gap bottom")
		assert.Float(t, 110.0, fvg.GapTop, 0.001, "gap top")
	})

	t.Run("detects bearish FVG (downward gap)", func(t *testing.T) {
		// Bearish FVG: C1.low > C3.high (gap above C3)
		// C1: low=95, C2: bearish impulse, C3: high=90
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 98}, // C1: low=95
			{98, 100, 85, 88},  // C2: bearish impulse
			{88, 90, 82, 85},   // C3: high=90 < C1.low=95 -> GAP!
		})
		cfg := core.DefaultFVGConfig()
		cfg.ATRMultiplier = 0.01

		result := core.FindFairValueGaps(candles, models.DirectionBearish, cfg)

		if len(result) == 0 {
			t.Fatal("expected bearish FVG to be detected")
		}

		fvg := result[0]
		if fvg.FVGType != models.DirectionBearish {
			t.Errorf("expected bearish FVG type, got %s", fvg.FVGType)
		}
		if fvg.ZoneType != models.ZoneTypeResistance {
			t.Errorf("expected resistance zone type, got %s", fvg.ZoneType)
		}
		// Gap should be between C3.high (90) and C1.low (95)
		assert.Float(t, 90.0, fvg.GapBottom, 0.001, "gap bottom")
		assert.Float(t, 95.0, fvg.GapTop, 0.001, "gap top")
	})

	t.Run("no FVG when gap is too small", func(t *testing.T) {
		// Create candles with tiny gap
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},
			{102, 108, 100, 106},
			{106, 110, 105.5, 108}, // Gap of only 0.5
		})
		cfg := core.DefaultFVGConfig()
		cfg.ATRMultiplier = 0.5 // High threshold

		result := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

		if len(result) != 0 {
			t.Errorf("expected no FVG for small gap, got %d", len(result))
		}
	})

	t.Run("no bullish FVG when C2 is bearish", func(t *testing.T) {
		// C2 must be bullish for bullish FVG
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},
			{108, 115, 100, 102}, // C2: bearish (close < open)
			{112, 120, 110, 118},
		})
		cfg := core.DefaultFVGConfig()
		cfg.ATRMultiplier = 0.01

		result := core.FindFairValueGaps(candles, models.DirectionBullish, cfg)

		if len(result) != 0 {
			t.Errorf("expected no bullish FVG when C2 is bearish, got %d", len(result))
		}
	})
}

func TestDefaultFVGConfig(t *testing.T) {
	cfg := core.DefaultFVGConfig()

	if cfg.ATRMultiplier != 0.08 {
		t.Errorf("expected ATR multiplier 0.08, got %f", cfg.ATRMultiplier)
	}
	if cfg.ATRPeriod != 20 {
		t.Errorf("expected ATR period 20, got %d", cfg.ATRPeriod)
	}
}

func TestFilterFVGByDirection(t *testing.T) {
	fvgZones := []core.FVGZone{
		{FVGType: models.DirectionBullish, ZoneType: models.ZoneTypeSupport},
		{FVGType: models.DirectionBearish, ZoneType: models.ZoneTypeResistance},
		{FVGType: models.DirectionBullish, ZoneType: models.ZoneTypeSupport},
	}

	t.Run("filters for bullish direction", func(t *testing.T) {
		result := core.FilterFVGByDirection(fvgZones, models.DirectionBullish)

		if len(result) != 2 {
			t.Errorf("expected 2 bullish FVGs, got %d", len(result))
		}
		for _, fvg := range result {
			if fvg.ZoneType != models.ZoneTypeSupport {
				t.Errorf("expected support zone, got %s", fvg.ZoneType)
			}
		}
	})

	t.Run("filters for bearish direction", func(t *testing.T) {
		result := core.FilterFVGByDirection(fvgZones, models.DirectionBearish)

		if len(result) != 1 {
			t.Errorf("expected 1 bearish FVG, got %d", len(result))
		}
		if result[0].ZoneType != models.ZoneTypeResistance {
			t.Errorf("expected resistance zone, got %s", result[0].ZoneType)
		}
	})
}

func TestCalculateATRSingle(t *testing.T) {
	t.Run("returns last ATR value", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 110, 95, 105},
			{105, 115, 100, 110},
			{110, 120, 105, 115},
		})

		atr := core.CalculateATRSingle(candles, 3)

		if atr <= 0 {
			t.Errorf("expected positive ATR, got %f", atr)
		}
	})

	t.Run("returns default for empty candles", func(t *testing.T) {
		atr := core.CalculateATRSingle(nil, 14)

		if atr != 0.01 {
			t.Errorf("expected default 0.01, got %f", atr)
		}
	})
}
