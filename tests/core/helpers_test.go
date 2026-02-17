package core_test

import (
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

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

// Create candles with a clear uptrend pattern (higher highs, higher lows)
func createUptrendCandles(count int) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now()
	for i := 0; i < count; i++ {
		base := 100.0 + float64(i)*2
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      base,
			High:      base + 5.0,
			Low:       base - 2.0,
			Close:     base + 3.0,
			Volume:    1000.0,
		}
	}
	return candles
}

// Create candles with a clear downtrend pattern (lower highs, lower lows)
func createDowntrendCandles(count int) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now()
	for i := 0; i < count; i++ {
		base := 200.0 - float64(i)*2
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      base,
			High:      base + 2.0,
			Low:       base - 5.0,
			Close:     base - 3.0,
			Volume:    1000.0,
		}
	}
	return candles
}

// Create candles with swing points for testing
func createSwingCandles() models.CandleSlice {
	baseTime := time.Now()
	return models.CandleSlice{
		{Timestamp: baseTime.Add(0 * time.Minute), Open: 100, High: 102, Low: 98, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(1 * time.Minute), Open: 101, High: 103, Low: 99, Close: 102, Volume: 1000},
		{Timestamp: baseTime.Add(2 * time.Minute), Open: 102, High: 104, Low: 100, Close: 103, Volume: 1000},
		{Timestamp: baseTime.Add(3 * time.Minute), Open: 103, High: 110, Low: 102, Close: 108, Volume: 1000},
		{Timestamp: baseTime.Add(4 * time.Minute), Open: 108, High: 109, Low: 104, Close: 105, Volume: 1000},
		{Timestamp: baseTime.Add(5 * time.Minute), Open: 105, High: 106, Low: 100, Close: 101, Volume: 1000},
		{Timestamp: baseTime.Add(6 * time.Minute), Open: 101, High: 102, Low: 95, Close: 97, Volume: 1000},
		{Timestamp: baseTime.Add(7 * time.Minute), Open: 97, High: 100, Low: 96, Close: 99, Volume: 1000},
		{Timestamp: baseTime.Add(8 * time.Minute), Open: 99, High: 105, Low: 98, Close: 104, Volume: 1000},
		{Timestamp: baseTime.Add(9 * time.Minute), Open: 104, High: 115, Low: 103, Close: 112, Volume: 1000},
		{Timestamp: baseTime.Add(10 * time.Minute), Open: 112, High: 113, Low: 108, Close: 109, Volume: 1000},
		{Timestamp: baseTime.Add(11 * time.Minute), Open: 109, High: 110, Low: 105, Close: 106, Volume: 1000},
		{Timestamp: baseTime.Add(12 * time.Minute), Open: 106, High: 107, Low: 98, Close: 100, Volume: 1000},
		{Timestamp: baseTime.Add(13 * time.Minute), Open: 100, High: 104, Low: 99, Close: 103, Volume: 1000},
		{Timestamp: baseTime.Add(14 * time.Minute), Open: 103, High: 108, Low: 102, Close: 107, Volume: 1000},
	}
}
