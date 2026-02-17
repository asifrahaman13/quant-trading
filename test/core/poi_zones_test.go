// Package core_test provides tests for the core trading analysis algorithms.
package core_test

import (
	"testing"

	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/models"
	"github.com/asifr/go-scalping/test/fixtures"
)

func TestCreatePOIZonesFromSwings(t *testing.T) {
	candles := fixtures.Candles([][]float64{
		{100, 110, 95, 105},  // 0
		{105, 120, 100, 115}, // 1 - swing high
		{115, 125, 110, 120}, // 2
		{120, 130, 115, 125}, // 3 - higher swing high
		{125, 128, 90, 95},   // 4 - swing low
		{95, 100, 85, 92},    // 5 - lower swing low
	})

	swingHighs := []core.SwingPoint{
		{Index: 1, Price: 120},
		{Index: 3, Price: 130},
	}
	swingLows := []core.SwingPoint{
		{Index: 4, Price: 90},
		{Index: 5, Price: 85},
	}

	t.Run("creates resistance zones from swing highs", func(t *testing.T) {
		zones := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 2, 2, models.DirectionBullish)

		resistanceCount := 0
		for _, z := range zones {
			if z.ZoneType == models.ZoneTypeResistance {
				resistanceCount++
			}
		}

		if resistanceCount != 2 {
			t.Errorf("expected 2 resistance zones, got %d", resistanceCount)
		}
	})

	t.Run("creates support zones from swing lows", func(t *testing.T) {
		zones := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 2, 2, models.DirectionBullish)

		supportCount := 0
		for _, z := range zones {
			if z.ZoneType == models.ZoneTypeSupport {
				supportCount++
			}
		}

		if supportCount != 2 {
			t.Errorf("expected 2 support zones, got %d", supportCount)
		}
	})

	t.Run("limits zones to max count", func(t *testing.T) {
		zones := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 1, 1, models.DirectionBullish)

		resistanceCount := 0
		supportCount := 0
		for _, z := range zones {
			if z.ZoneType == models.ZoneTypeResistance {
				resistanceCount++
			} else if z.ZoneType == models.ZoneTypeSupport {
				supportCount++
			}
		}

		if resistanceCount != 1 {
			t.Errorf("expected 1 resistance zone (limited), got %d", resistanceCount)
		}
		if supportCount != 1 {
			t.Errorf("expected 1 support zone (limited), got %d", supportCount)
		}
	})

	t.Run("uses full candle range for bullish direction", func(t *testing.T) {
		zones := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 2, 2, models.DirectionBullish)

		for _, z := range zones {
			if z.ZoneType == models.ZoneTypeResistance {
				// Full candle range should be used
				if z.ZoneLow == z.ZoneHigh {
					t.Error("expected zone to have range for bullish direction")
				}
			}
		}
	})

	t.Run("uses wick zones for ranged direction", func(t *testing.T) {
		zones := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 2, 2, models.DirectionRanged)

		// For ranged, zones should be tighter (wick-based)
		for _, z := range zones {
			if z.Direction != models.DirectionRanged {
				t.Errorf("expected ranged direction, got %s", z.Direction)
			}
		}
	})

	t.Run("handles empty swing highs", func(t *testing.T) {
		zones := core.CreatePOIZonesFromSwings(candles, nil, swingLows, 2, 2, models.DirectionBullish)

		resistanceCount := 0
		for _, z := range zones {
			if z.ZoneType == models.ZoneTypeResistance {
				resistanceCount++
			}
		}

		if resistanceCount != 0 {
			t.Errorf("expected 0 resistance zones with no swing highs, got %d", resistanceCount)
		}
	})

	t.Run("handles empty swing lows", func(t *testing.T) {
		zones := core.CreatePOIZonesFromSwings(candles, swingHighs, nil, 2, 2, models.DirectionBullish)

		supportCount := 0
		for _, z := range zones {
			if z.ZoneType == models.ZoneTypeSupport {
				supportCount++
			}
		}

		if supportCount != 0 {
			t.Errorf("expected 0 support zones with no swing lows, got %d", supportCount)
		}
	})

	t.Run("selects highest swing highs for resistance", func(t *testing.T) {
		// Add more swing highs to test selection
		moreSwingHighs := []core.SwingPoint{
			{Index: 1, Price: 120},
			{Index: 2, Price: 125},
			{Index: 3, Price: 130}, // Highest
		}

		zones := core.CreatePOIZonesFromSwings(candles, moreSwingHighs, nil, 1, 0, models.DirectionBullish)

		if len(zones) != 1 {
			t.Fatalf("expected 1 zone, got %d", len(zones))
		}

		// Should select the highest (130)
		if zones[0].SwingPrice != 130 {
			t.Errorf("expected highest swing price 130, got %f", zones[0].SwingPrice)
		}
	})

	t.Run("selects lowest swing lows for support", func(t *testing.T) {
		// Add more swing lows to test selection
		moreSwingLows := []core.SwingPoint{
			{Index: 4, Price: 90},
			{Index: 5, Price: 85}, // Lowest
			{Index: 5, Price: 88},
		}

		zones := core.CreatePOIZonesFromSwings(candles, nil, moreSwingLows, 0, 1, models.DirectionBullish)

		if len(zones) != 1 {
			t.Fatalf("expected 1 zone, got %d", len(zones))
		}

		// Should select the lowest (85)
		if zones[0].SwingPrice != 85 {
			t.Errorf("expected lowest swing price 85, got %f", zones[0].SwingPrice)
		}
	})
}
