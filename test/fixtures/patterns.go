// Package fixtures provides test data builders for market data structures.
package fixtures

import (
	"time"

	"github.com/asifr/go-scalping/internal/models"
)

// SwingHighPattern creates candles forming a swing high at the peak index.
// lookback determines how many candles on each side should have lower highs.
func SwingHighPattern(peakPrice float64, lookback, totalCandles int) models.CandleSlice {
	if totalCandles < lookback*2+1 {
		totalCandles = lookback*2 + 1
	}
	candles := make(models.CandleSlice, totalCandles)
	baseTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	peakIndex := lookback

	for i := 0; i < totalCandles; i++ {
		var high float64
		if i == peakIndex {
			high = peakPrice
		} else {
			distFromPeak := abs(i - peakIndex)
			high = peakPrice - float64(distFromPeak)*10
		}
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Hour),
			Open:      high - 5,
			High:      high,
			Low:       high - 10,
			Close:     high - 3,
			Volume:    1000,
		}
	}
	return candles
}

// SwingLowPattern creates candles forming a swing low at the trough index.
// lookback determines how many candles on each side should have higher lows.
func SwingLowPattern(troughPrice float64, lookback, totalCandles int) models.CandleSlice {
	if totalCandles < lookback*2+1 {
		totalCandles = lookback*2 + 1
	}
	candles := make(models.CandleSlice, totalCandles)
	baseTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	troughIndex := lookback

	for i := 0; i < totalCandles; i++ {
		var low float64
		if i == troughIndex {
			low = troughPrice
		} else {
			distFromTrough := abs(i - troughIndex)
			low = troughPrice + float64(distFromTrough)*10
		}
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Hour),
			Open:      low + 5,
			High:      low + 10,
			Low:       low,
			Close:     low + 3,
			Volume:    1000,
		}
	}
	return candles
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
