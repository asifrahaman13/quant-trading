// Package core_test provides tests for the core trading analysis algorithms.
package core_test

import (
	"testing"

	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/models"
	"github.com/asifr/go-scalping/test/fixtures"
)

func TestFindBullishBOSZones(t *testing.T) {
	t.Run("detects BOS when candle closes above swing high", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},  // 0
			{102, 110, 100, 108}, // 1 - swing high at 110
			{108, 112, 105, 110}, // 2
			{110, 115, 108, 114}, // 3
			{114, 120, 112, 118}, // 4 - closes above 110, bullish candle -> BOS
		})

		swingHighs := []core.SwingPoint{
			{Index: 1, Price: 110},
		}

		bosZones := core.FindBullishBOSZones(candles, swingHighs)

		if len(bosZones) == 0 {
			t.Fatal("expected at least one BOS zone")
		}

		bos := bosZones[0]
		if bos.ZoneType != models.ZoneTypeSupport {
			t.Errorf("expected support zone, got %s", bos.ZoneType)
		}
		if bos.SwingPrice != 110 {
			t.Errorf("expected swing price 110, got %f", bos.SwingPrice)
		}
	})

	t.Run("no BOS when candle is bearish", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},
			{102, 110, 100, 108}, // swing high at 110
			{108, 112, 105, 110},
			{115, 120, 112, 111}, // closes above 110 but bearish (close < open)
		})

		swingHighs := []core.SwingPoint{
			{Index: 1, Price: 110},
		}

		bosZones := core.FindBullishBOSZones(candles, swingHighs)

		if len(bosZones) != 0 {
			t.Errorf("expected no BOS for bearish candle, got %d", len(bosZones))
		}
	})

	t.Run("no BOS when price doesn't break swing high", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},
			{102, 110, 100, 108}, // swing high at 110
			{108, 109, 105, 107}, // doesn't break 110
		})

		swingHighs := []core.SwingPoint{
			{Index: 1, Price: 110},
		}

		bosZones := core.FindBullishBOSZones(candles, swingHighs)

		if len(bosZones) != 0 {
			t.Errorf("expected no BOS, got %d", len(bosZones))
		}
	})
}

func TestFindBearishBOSZones(t *testing.T) {
	t.Run("detects BOS when candle closes below swing low", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102}, // 0
			{102, 108, 90, 95},  // 1 - swing low at 90
			{95, 100, 92, 98},   // 2
			{98, 102, 95, 96},   // 3
			{96, 98, 85, 88},    // 4 - closes below 90, bearish candle -> BOS
		})

		swingLows := []core.SwingPoint{
			{Index: 1, Price: 90},
		}

		bosZones := core.FindBearishBOSZones(candles, swingLows)

		if len(bosZones) == 0 {
			t.Fatal("expected at least one BOS zone")
		}

		bos := bosZones[0]
		if bos.ZoneType != models.ZoneTypeResistance {
			t.Errorf("expected resistance zone, got %s", bos.ZoneType)
		}
		if bos.SwingPrice != 90 {
			t.Errorf("expected swing price 90, got %f", bos.SwingPrice)
		}
	})

	t.Run("no BOS when candle is bullish", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 105, 95, 102},
			{102, 108, 90, 95}, // swing low at 90
			{95, 100, 92, 98},
			{85, 98, 85, 88}, // closes below 90 but bullish (close > open)
		})

		swingLows := []core.SwingPoint{
			{Index: 1, Price: 90},
		}

		bosZones := core.FindBearishBOSZones(candles, swingLows)

		if len(bosZones) != 0 {
			t.Errorf("expected no BOS for bullish candle, got %d", len(bosZones))
		}
	})
}
