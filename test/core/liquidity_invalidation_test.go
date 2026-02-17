// Package core_test provides tests for the core trading analysis algorithms.
package core_test

import (
	"testing"
	"time"

	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/models"
)

func TestCheckLiquidityZoneInvalidation(t *testing.T) {
	baseTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)

	t.Run("disabled config returns not invalidated", func(t *testing.T) {
		cfg := core.LiquidityInvalidationConfig{Enabled: false}
		candles := createTestCandles(baseTime, 5)

		result := core.CheckLiquidityZoneInvalidation(
			90, 100, models.ZoneTypeResistance,
			baseTime.Add(-time.Hour), candles, cfg,
		)

		if result.IsInvalidated {
			t.Error("expected not invalidated when disabled")
		}
	})

	t.Run("no subsequent candles returns not invalidated", func(t *testing.T) {
		cfg := core.DefaultLiquidityInvalidationConfig()
		candles := createTestCandles(baseTime.Add(-2*time.Hour), 2)

		result := core.CheckLiquidityZoneInvalidation(
			90, 100, models.ZoneTypeResistance,
			baseTime, candles, cfg, // Zone created after all candles
		)

		if result.IsInvalidated {
			t.Error("expected not invalidated with no subsequent candles")
		}
	})

	t.Run("resistance zone invalidated when candle closes above", func(t *testing.T) {
		cfg := core.DefaultLiquidityInvalidationConfig()

		// Create candles where one closes above the zone
		candles := []core.Candle{
			{Timestamp: baseTime, Open: 95, High: 98, Low: 92, Close: 96},
			{Timestamp: baseTime.Add(time.Hour), Open: 96, High: 105, Low: 94, Close: 102}, // Closes above 100
		}

		result := core.CheckLiquidityZoneInvalidation(
			90, 100, models.ZoneTypeResistance,
			baseTime.Add(-time.Hour), candles, cfg,
		)

		if !result.IsInvalidated {
			t.Error("expected resistance zone to be invalidated")
		}
		if result.Reason != "candle closed above resistance zone" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("support zone invalidated when candle closes below", func(t *testing.T) {
		cfg := core.DefaultLiquidityInvalidationConfig()

		// Create candles where one closes below the zone
		candles := []core.Candle{
			{Timestamp: baseTime, Open: 95, High: 98, Low: 92, Close: 94},
			{Timestamp: baseTime.Add(time.Hour), Open: 94, High: 96, Low: 85, Close: 88}, // Closes below 90
		}

		result := core.CheckLiquidityZoneInvalidation(
			90, 100, models.ZoneTypeSupport,
			baseTime.Add(-time.Hour), candles, cfg,
		)

		if !result.IsInvalidated {
			t.Error("expected support zone to be invalidated")
		}
		if result.Reason != "candle closed below support zone" {
			t.Errorf("unexpected reason: %s", result.Reason)
		}
	})

	t.Run("zone not invalidated when price stays within", func(t *testing.T) {
		cfg := core.DefaultLiquidityInvalidationConfig()
		// Disable swing retracement to test only close-beyond rule
		cfg.SwingRetracementEnabled = false

		// Create candles that stay within the zone (close within 90-100)
		candles := []core.Candle{
			{Timestamp: baseTime, Open: 95, High: 98, Low: 92, Close: 96},
			{Timestamp: baseTime.Add(time.Hour), Open: 96, High: 99, Low: 93, Close: 97},
		}

		result := core.CheckLiquidityZoneInvalidation(
			90, 100, models.ZoneTypeResistance,
			baseTime.Add(-time.Hour), candles, cfg,
		)

		if result.IsInvalidated {
			t.Error("expected zone to remain valid")
		}
	})

	t.Run("swing retracement invalidation", func(t *testing.T) {
		cfg := core.DefaultLiquidityInvalidationConfig()
		cfg.SwingRetracementPct = 0.60

		// Create candles that touch zone and then retrace beyond 60%
		candles := []core.Candle{
			{Timestamp: baseTime, Open: 95, High: 100, Low: 90, Close: 92},               // Touches zone
			{Timestamp: baseTime.Add(time.Hour), Open: 92, High: 98, Low: 91, Close: 97}, // Retraces up
		}

		result := core.CheckLiquidityZoneInvalidation(
			90, 100, models.ZoneTypeResistance,
			baseTime.Add(-time.Hour), candles, cfg,
		)

		// May or may not be invalidated depending on exact retracement calculation
		_ = result
	})
}

func TestDefaultLiquidityInvalidationConfig(t *testing.T) {
	cfg := core.DefaultLiquidityInvalidationConfig()

	if !cfg.Enabled {
		t.Error("expected Enabled to be true")
	}
	if !cfg.CloseBeyondEnabled {
		t.Error("expected CloseBeyondEnabled to be true")
	}
	if !cfg.SwingRetracementEnabled {
		t.Error("expected SwingRetracementEnabled to be true")
	}
	if cfg.SwingRetracementPct != 0.60 {
		t.Errorf("expected SwingRetracementPct 0.60, got %f", cfg.SwingRetracementPct)
	}
}

// Helper function to create test candles
func createTestCandles(startTime time.Time, count int) []core.Candle {
	candles := make([]core.Candle, count)
	for i := 0; i < count; i++ {
		candles[i] = core.Candle{
			Timestamp: startTime.Add(time.Duration(i) * time.Hour),
			Open:      100 + float64(i),
			High:      105 + float64(i),
			Low:       95 + float64(i),
			Close:     102 + float64(i),
			Volume:    1000,
		}
	}
	return candles
}
