// Package fixtures provides test data builders for market data structures.
package fixtures

import (
	"time"

	"github.com/asifr/go-scalping/internal/models"
)

// CandleBuilder provides a fluent API for constructing test candles.
type CandleBuilder struct {
	timestamp time.Time
	open      float64
	high      float64
	low       float64
	close     float64
	volume    float64
}

// NewCandle creates a new CandleBuilder with default values.
func NewCandle() *CandleBuilder {
	return &CandleBuilder{
		timestamp: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		volume:    1000,
	}
}

// At sets the timestamp.
func (b *CandleBuilder) At(t time.Time) *CandleBuilder {
	b.timestamp = t
	return b
}

// OHLC sets open, high, low, close values.
func (b *CandleBuilder) OHLC(open, high, low, close float64) *CandleBuilder {
	b.open = open
	b.high = high
	b.low = low
	b.close = close
	return b
}

// Volume sets the volume.
func (b *CandleBuilder) Volume(v float64) *CandleBuilder {
	b.volume = v
	return b
}

// Build creates the Candle.
func (b *CandleBuilder) Build() models.Candle {
	return models.Candle{
		Timestamp: b.timestamp,
		Open:      b.open,
		High:      b.high,
		Low:       b.low,
		Close:     b.close,
		Volume:    b.volume,
	}
}

// Candle creates a single candle with the given OHLC values.
func Candle(open, high, low, close float64) models.Candle {
	return NewCandle().OHLC(open, high, low, close).Build()
}

// CandleAt creates a candle with a specific timestamp.
func CandleAt(t time.Time, open, high, low, close float64) models.Candle {
	return NewCandle().At(t).OHLC(open, high, low, close).Build()
}

// Candles creates a slice of candles from OHLC arrays.
// Each element in prices should be [open, high, low, close].
func Candles(prices [][]float64) models.CandleSlice {
	candles := make(models.CandleSlice, len(prices))
	baseTime := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, p := range prices {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Hour),
			Open:      p[0],
			High:      p[1],
			Low:       p[2],
			Close:     p[3],
			Volume:    1000,
		}
	}
	return candles
}

// ManipulationCandle creates a candle with large wicks (manipulation pattern).
func ManipulationCandle(bodyMid, bodySize, wickMultiplier float64) models.Candle {
	wickSize := bodySize * wickMultiplier
	return models.Candle{
		Timestamp: time.Now(),
		Open:      bodyMid - bodySize/2,
		High:      bodyMid + bodySize/2 + wickSize,
		Low:       bodyMid - bodySize/2 - wickSize,
		Close:     bodyMid + bodySize/2,
		Volume:    1000,
	}
}
