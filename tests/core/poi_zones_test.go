package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func TestCreatePOIZonesFromSwings(t *testing.T) {
	baseTime := time.Now()

	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 105, Low: 95, Close: 102, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 102, High: 108, Low: 98, Close: 106, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 106, High: 115, Low: 102, Close: 112, Volume: 1000},
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 112, High: 120, Low: 108, Close: 118, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 118, High: 125, Low: 115, Close: 122, Volume: 1000},
	}

	swingHighs := []core.SwingPoint{
		{Index: 2, Price: 115},
		{Index: 4, Price: 125},
	}

	swingLows := []core.SwingPoint{
		{Index: 0, Price: 95},
		{Index: 1, Price: 98},
	}

	tests := []struct {
		name               string
		direction          string
		maxResistance      int
		maxSupport         int
		expectedResistance int
		expectedSupport    int
	}{
		{
			name:               "bullish direction with limits",
			direction:          models.DirectionBullish,
			maxResistance:      2,
			maxSupport:         2,
			expectedResistance: 2,
			expectedSupport:    2,
		},
		{
			name:               "bearish direction with limits",
			direction:          models.DirectionBearish,
			maxResistance:      1,
			maxSupport:         1,
			expectedResistance: 1,
			expectedSupport:    1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, tt.maxResistance, tt.maxSupport, tt.direction)

			resistanceCount := 0
			supportCount := 0
			for _, zone := range result {
				if zone.ZoneType == models.ZoneTypeResistance {
					resistanceCount++
				} else if zone.ZoneType == models.ZoneTypeSupport {
					supportCount++
				}
			}

			if resistanceCount != tt.expectedResistance {
				t.Errorf("Resistance zones = %d, want %d", resistanceCount, tt.expectedResistance)
			}
			if supportCount != tt.expectedSupport {
				t.Errorf("Support zones = %d, want %d", supportCount, tt.expectedSupport)
			}
		})
	}
}

func TestCreatePOIZonesFromSwings_EmptySwings(t *testing.T) {
	candles := createTestCandles(10)

	result := core.CreatePOIZonesFromSwings(candles, nil, nil, 5, 5, models.DirectionBullish)

	if len(result) != 0 {
		t.Errorf("CreatePOIZonesFromSwings with empty swings = %d zones, want 0", len(result))
	}
}

func TestCreatePOIZonesFromSwings_ZoneProperties(t *testing.T) {
	baseTime := time.Now()

	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 110, Low: 90, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 105, High: 115, Low: 95, Close: 110, Volume: 1000},
	}

	swingHighs := []core.SwingPoint{{Index: 1, Price: 115}}
	swingLows := []core.SwingPoint{{Index: 0, Price: 90}}

	result := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 1, 1, models.DirectionBullish)

	for _, zone := range result {
		if zone.ZoneLow > zone.ZoneHigh {
			t.Errorf("Zone low (%f) > zone high (%f)", zone.ZoneLow, zone.ZoneHigh)
		}
		if zone.POICandle == nil {
			t.Error("Zone POI candle is nil")
		}
		if zone.Direction != models.DirectionBullish {
			t.Errorf("Zone direction = %s, want bullish", zone.Direction)
		}
	}
}

func TestCreatePOIZonesFromSwings_InvalidIndex(t *testing.T) {
	candles := createTestCandles(5)

	swingHighs := []core.SwingPoint{{Index: 10, Price: 150}}
	swingLows := []core.SwingPoint{{Index: 0, Price: 95}}

	result := core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 1, 1, models.DirectionBullish)

	resistanceCount := 0
	supportCount := 0
	for _, zone := range result {
		if zone.ZoneType == models.ZoneTypeResistance {
			resistanceCount++
		} else if zone.ZoneType == models.ZoneTypeSupport {
			supportCount++
		}
	}

	if resistanceCount != 0 {
		t.Errorf("Should skip invalid swing index, got %d resistance zones", resistanceCount)
	}
	if supportCount != 1 {
		t.Errorf("Should create 1 support zone, got %d", supportCount)
	}
}

// Benchmark tests
func BenchmarkCreatePOIZonesFromSwings(b *testing.B) {
	candles := createTestCandles(100)

	swingHighs := make([]core.SwingPoint, 20)
	swingLows := make([]core.SwingPoint, 20)
	for i := 0; i < 20; i++ {
		swingHighs[i] = core.SwingPoint{Index: i * 5, Price: 100 + float64(i)*5}
		swingLows[i] = core.SwingPoint{Index: i*5 + 2, Price: 95 + float64(i)*5}
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.CreatePOIZonesFromSwings(candles, swingHighs, swingLows, 5, 5, models.DirectionBullish)
	}
}
