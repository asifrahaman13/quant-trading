package core_test

import (
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func TestFindBullishBOSZones(t *testing.T) {
	baseTime := time.Now()

	// Create candles with a clear bullish BOS pattern
	// Swing high at index 3, then price breaks above it at index 7
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 102, Low: 98, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 101, High: 103, Low: 99, Close: 102, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 102, High: 104, Low: 100, Close: 103, Volume: 1000},
		// Swing high at index 3 (high = 110)
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 103, High: 110, Low: 102, Close: 108, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 108, High: 109, Low: 104, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(5 * time.Minute), Open: 105, High: 106, Low: 100, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(6 * time.Minute), Open: 101, High: 108, Low: 99, Close: 107, Volume: 1000},
		// BOS candle at index 7 - closes above swing high (110) and is bullish
		{Timestamp: baseTime.Add(7 * time.Minute), Open: 107, High: 115, Low: 106, Close: 112, Volume: 1000},
		{Timestamp: baseTime.Add(8 * time.Minute), Open: 112, High: 118, Low: 110, Close: 116, Volume: 1000},
	}

	swingHighs := []core.SwingPoint{
		{Index: 3, Price: 110},
	}

	bosZones := core.FindBullishBOSZones(candles, swingHighs)

	if len(bosZones) == 0 {
		t.Fatal("FindBullishBOSZones() returned no zones, expected at least 1")
	}

	// Verify the BOS zone properties
	bos := bosZones[0]
	if bos.ZoneType != models.ZoneTypeSupport {
		t.Errorf("BOS zone type = %s, want support", bos.ZoneType)
	}
	if bos.SwingIdx != 3 {
		t.Errorf("BOS swing index = %d, want 3", bos.SwingIdx)
	}
	if bos.SwingPrice != 110 {
		t.Errorf("BOS swing price = %f, want 110", bos.SwingPrice)
	}
	if bos.BOSCandleIdx != 7 {
		t.Errorf("BOS candle index = %d, want 7", bos.BOSCandleIdx)
	}
	if bos.POICandle == nil {
		t.Error("BOS POI candle is nil")
	}
}

func TestFindBullishBOSZones_NoBOS(t *testing.T) {
	baseTime := time.Now()

	// Create candles where price never breaks above swing high
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 102, Low: 98, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 101, High: 103, Low: 99, Close: 102, Volume: 1000},
		// Swing high at index 2 (high = 110)
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 102, High: 110, Low: 100, Close: 108, Volume: 1000},
		// Subsequent candles don't break above 110
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 108, High: 109, Low: 104, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 105, High: 106, Low: 100, Close: 101, Volume: 1000},
	}

	swingHighs := []core.SwingPoint{
		{Index: 2, Price: 110},
	}

	bosZones := core.FindBullishBOSZones(candles, swingHighs)

	if len(bosZones) != 0 {
		t.Errorf("FindBullishBOSZones() returned %d zones, want 0", len(bosZones))
	}
}

func TestFindBullishBOSZones_BearishBreakCandle(t *testing.T) {
	baseTime := time.Now()

	// Create candles where price breaks above swing high but with a bearish candle
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 102, Low: 98, Close: 101, Volume: 1000},
		// Swing high at index 1 (high = 105)
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 101, High: 105, Low: 99, Close: 104, Volume: 1000},
		// Bearish candle that closes above swing high - should NOT count as BOS
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 110, High: 112, Low: 104, Close: 106, Volume: 1000},
	}

	swingHighs := []core.SwingPoint{
		{Index: 1, Price: 105},
	}

	bosZones := core.FindBullishBOSZones(candles, swingHighs)

	// Should not detect BOS because the break candle is bearish (close < open)
	if len(bosZones) != 0 {
		t.Errorf("FindBullishBOSZones() with bearish break candle returned %d zones, want 0", len(bosZones))
	}
}

func TestFindBearishBOSZones(t *testing.T) {
	baseTime := time.Now()

	// Create candles with a clear bearish BOS pattern
	// Swing low at index 3, then price breaks below it at index 7
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 110, High: 112, Low: 108, Close: 109, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 109, High: 111, Low: 107, Close: 108, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 108, High: 110, Low: 106, Close: 107, Volume: 1000},
		// Swing low at index 3 (low = 100)
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 107, High: 108, Low: 100, Close: 102, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 102, High: 106, Low: 101, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(5 * time.Minute), Open: 105, High: 108, Low: 103, Close: 104, Volume: 1000},
		{Timestamp: baseTime.Add(6 * time.Minute), Open: 104, High: 105, Low: 101, Close: 102, Volume: 1000},
		// BOS candle at index 7 - closes below swing low (100) and is bearish
		{Timestamp: baseTime.Add(7 * time.Minute), Open: 102, High: 103, Low: 95, Close: 97, Volume: 1000},
		{Timestamp: baseTime.Add(8 * time.Minute), Open: 97, High: 98, Low: 92, Close: 93, Volume: 1000},
	}

	swingLows := []core.SwingPoint{
		{Index: 3, Price: 100},
	}

	bosZones := core.FindBearishBOSZones(candles, swingLows)

	if len(bosZones) == 0 {
		t.Fatal("FindBearishBOSZones() returned no zones, expected at least 1")
	}

	// Verify the BOS zone properties
	bos := bosZones[0]
	if bos.ZoneType != models.ZoneTypeResistance {
		t.Errorf("BOS zone type = %s, want resistance", bos.ZoneType)
	}
	if bos.SwingIdx != 3 {
		t.Errorf("BOS swing index = %d, want 3", bos.SwingIdx)
	}
	if bos.SwingPrice != 100 {
		t.Errorf("BOS swing price = %f, want 100", bos.SwingPrice)
	}
	if bos.BOSCandleIdx != 7 {
		t.Errorf("BOS candle index = %d, want 7", bos.BOSCandleIdx)
	}
	if bos.POICandle == nil {
		t.Error("BOS POI candle is nil")
	}
}

func TestFindBearishBOSZones_NoBOS(t *testing.T) {
	baseTime := time.Now()

	// Create candles where price never breaks below swing low
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 110, High: 112, Low: 108, Close: 109, Volume: 1000},
		// Swing low at index 1 (low = 100)
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 109, High: 111, Low: 100, Close: 102, Volume: 1000},
		// Subsequent candles don't break below 100
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 102, High: 106, Low: 101, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 105, High: 108, Low: 103, Close: 107, Volume: 1000},
	}

	swingLows := []core.SwingPoint{
		{Index: 1, Price: 100},
	}

	bosZones := core.FindBearishBOSZones(candles, swingLows)

	if len(bosZones) != 0 {
		t.Errorf("FindBearishBOSZones() returned %d zones, want 0", len(bosZones))
	}
}

func TestFindBearishBOSZones_BullishBreakCandle(t *testing.T) {
	baseTime := time.Now()

	// Create candles where price breaks below swing low but with a bullish candle
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 110, High: 112, Low: 108, Close: 109, Volume: 1000},
		// Swing low at index 1 (low = 105)
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 109, High: 111, Low: 105, Close: 106, Volume: 1000},
		// Bullish candle that closes below swing low - should NOT count as BOS
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 100, High: 106, Low: 98, Close: 104, Volume: 1000},
	}

	swingLows := []core.SwingPoint{
		{Index: 1, Price: 105},
	}

	bosZones := core.FindBearishBOSZones(candles, swingLows)

	// Should not detect BOS because the break candle is bullish (close > open)
	if len(bosZones) != 0 {
		t.Errorf("FindBearishBOSZones() with bullish break candle returned %d zones, want 0", len(bosZones))
	}
}

func TestFindBullishBOSZones_MultipleSwings(t *testing.T) {
	baseTime := time.Now()

	// Create candles with multiple swing highs
	candles := models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 102, Low: 98, Close: 101, Volume: 1000},
		// First swing high at index 1 (high = 105)
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 101, High: 105, Low: 99, Close: 104, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 104, High: 104, Low: 100, Close: 101, Volume: 1000},
		// Second swing high at index 3 (high = 108)
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 101, High: 108, Low: 100, Close: 107, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 107, High: 107, Low: 102, Close: 103, Volume: 1000},
		// Break above first swing high (105) - bullish candle
		{Timestamp: baseTime.Add(5 * time.Minute), Open: 103, High: 107, Low: 102, Close: 106, Volume: 1000},
		// Break above second swing high (108) - bullish candle
		{Timestamp: baseTime.Add(6 * time.Minute), Open: 106, High: 112, Low: 105, Close: 110, Volume: 1000},
	}

	swingHighs := []core.SwingPoint{
		{Index: 1, Price: 105},
		{Index: 3, Price: 108},
	}

	bosZones := core.FindBullishBOSZones(candles, swingHighs)

	// Should detect BOS for both swing highs
	if len(bosZones) != 2 {
		t.Errorf("FindBullishBOSZones() returned %d zones, want 2", len(bosZones))
	}
}

func TestFindBullishBOSZones_EmptySwings(t *testing.T) {
	candles := createTestCandles(10)
	swingHighs := []core.SwingPoint{}

	bosZones := core.FindBullishBOSZones(candles, swingHighs)

	if len(bosZones) != 0 {
		t.Errorf("FindBullishBOSZones() with empty swings returned %d zones, want 0", len(bosZones))
	}
}

func TestFindBearishBOSZones_EmptySwings(t *testing.T) {
	candles := createTestCandles(10)
	swingLows := []core.SwingPoint{}

	bosZones := core.FindBearishBOSZones(candles, swingLows)

	if len(bosZones) != 0 {
		t.Errorf("FindBearishBOSZones() with empty swings returned %d zones, want 0", len(bosZones))
	}
}

// Benchmark tests
func BenchmarkFindBullishBOSZones(b *testing.B) {
	candles := createTestCandles(100)
	swingHighs := []core.SwingPoint{
		{Index: 10, Price: 115},
		{Index: 30, Price: 135},
		{Index: 50, Price: 155},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindBullishBOSZones(candles, swingHighs)
	}
}

func BenchmarkFindBearishBOSZones(b *testing.B) {
	candles := createTestCandles(100)
	swingLows := []core.SwingPoint{
		{Index: 10, Price: 85},
		{Index: 30, Price: 65},
		{Index: 50, Price: 45},
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		core.FindBearishBOSZones(candles, swingLows)
	}
}
