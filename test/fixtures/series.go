// Package fixtures provides test data builders for market data structures.
package fixtures

import (
	"time"

	"github.com/asifr/go-scalping/internal/models"
)

// SeriesBuilder provides a fluent API for constructing candle series.
type SeriesBuilder struct {
	baseTime   time.Time
	interval   time.Duration
	startPrice float64
}

// NewSeries creates a new SeriesBuilder.
func NewSeries() *SeriesBuilder {
	return &SeriesBuilder{
		baseTime:   time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		interval:   time.Hour,
		startPrice: 100,
	}
}

// From sets the starting price.
func (b *SeriesBuilder) From(price float64) *SeriesBuilder {
	b.startPrice = price
	return b
}

// StartingAt sets the base timestamp.
func (b *SeriesBuilder) StartingAt(t time.Time) *SeriesBuilder {
	b.baseTime = t
	return b
}

// Interval sets the time interval between candles.
func (b *SeriesBuilder) Interval(d time.Duration) *SeriesBuilder {
	b.interval = d
	return b
}

// Bullish creates a series of bullish candles with increasing prices.
func (b *SeriesBuilder) Bullish(count int, increment float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	price := b.startPrice
	for i := 0; i < count; i++ {
		open := price
		close := price + increment*0.8
		high := close + increment*0.1
		low := open - increment*0.1
		candles[i] = models.Candle{
			Timestamp: b.baseTime.Add(time.Duration(i) * b.interval),
			Open:      open,
			High:      high,
			Low:       low,
			Close:     close,
			Volume:    1000,
		}
		price = close
	}
	return candles
}

// Bearish creates a series of bearish candles with decreasing prices.
func (b *SeriesBuilder) Bearish(count int, decrement float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	price := b.startPrice
	for i := 0; i < count; i++ {
		open := price
		close := price - decrement*0.8
		high := open + decrement*0.1
		low := close - decrement*0.1
		candles[i] = models.Candle{
			Timestamp: b.baseTime.Add(time.Duration(i) * b.interval),
			Open:      open,
			High:      high,
			Low:       low,
			Close:     close,
			Volume:    1000,
		}
		price = close
	}
	return candles
}

// Ranging creates candles that oscillate within a range around the start price.
func (b *SeriesBuilder) Ranging(count int, amplitude float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	midPrice := b.startPrice
	for i := 0; i < count; i++ {
		isBullish := i%2 == 0
		var open, close float64
		if isBullish {
			open = midPrice - amplitude*0.3
			close = midPrice + amplitude*0.3
		} else {
			open = midPrice + amplitude*0.3
			close = midPrice - amplitude*0.3
		}
		high := midPrice + amplitude*0.5
		low := midPrice - amplitude*0.5
		candles[i] = models.Candle{
			Timestamp: b.baseTime.Add(time.Duration(i) * b.interval),
			Open:      open,
			High:      high,
			Low:       low,
			Close:     close,
			Volume:    1000,
		}
	}
	return candles
}

// BullishCandles creates bullish candles with default settings.
func BullishCandles(startPrice, increment float64, count int) models.CandleSlice {
	return NewSeries().From(startPrice).Bullish(count, increment)
}

// BearishCandles creates bearish candles with default settings.
func BearishCandles(startPrice, decrement float64, count int) models.CandleSlice {
	return NewSeries().From(startPrice).Bearish(count, decrement)
}

// RangingCandles creates ranging candles with default settings.
func RangingCandles(midPrice, amplitude float64, count int) models.CandleSlice {
	return NewSeries().From(midPrice).Ranging(count, amplitude)
}
