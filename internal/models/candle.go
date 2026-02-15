// Package models contains all data structures used across the application.
package models

import (
	"math"
	"time"
)

// Candle represents a single OHLCV candle.
type Candle struct {
	Timestamp time.Time
	Open      float64
	High      float64
	Low       float64
	Close     float64
	Volume    float64
}

// Range returns the candle's price range (high - low).
func (c *Candle) Range() float64 {
	return c.High - c.Low
}

// BodyHigh returns the higher of open or close.
func (c *Candle) BodyHigh() float64 {
	return math.Max(c.Open, c.Close)
}

// BodyLow returns the lower of open or close.
func (c *Candle) BodyLow() float64 {
	return math.Min(c.Open, c.Close)
}

// BodySize returns the absolute size of the candle body.
func (c *Candle) BodySize() float64 {
	return math.Abs(c.Close - c.Open)
}

// UpperWick returns the size of the upper wick.
func (c *Candle) UpperWick() float64 {
	return c.High - c.BodyHigh()
}

// LowerWick returns the size of the lower wick.
func (c *Candle) LowerWick() float64 {
	return c.BodyLow() - c.Low
}

// WickSize returns the total wick size (upper + lower).
func (c *Candle) WickSize() float64 {
	return c.UpperWick() + c.LowerWick()
}

// WickRatio returns the ratio of wick size to total range.
func (c *Candle) WickRatio() float64 {
	r := c.Range()
	if r <= 0 {
		return 0
	}
	return c.WickSize() / r
}

// IsBullish returns true if the candle closed higher than it opened.
func (c *Candle) IsBullish() bool {
	return c.Close > c.Open
}

// IsBearish returns true if the candle closed lower than it opened.
func (c *Candle) IsBearish() bool {
	return c.Close < c.Open
}

// CandleSlice is a slice of candles with helper methods.
type CandleSlice []Candle

// Len returns the number of candles.
func (cs CandleSlice) Len() int {
	return len(cs)
}

// Tail returns the last n candles.
func (cs CandleSlice) Tail(n int) CandleSlice {
	if n >= len(cs) {
		return cs
	}
	return cs[len(cs)-n:]
}

// Last returns the last candle, or nil if empty.
func (cs CandleSlice) Last() *Candle {
	if len(cs) == 0 {
		return nil
	}
	return &cs[len(cs)-1]
}

// Highs returns a slice of all high prices.
func (cs CandleSlice) Highs() []float64 {
	result := make([]float64, len(cs))
	for i, c := range cs {
		result[i] = c.High
	}
	return result
}

// Lows returns a slice of all low prices.
func (cs CandleSlice) Lows() []float64 {
	result := make([]float64, len(cs))
	for i, c := range cs {
		result[i] = c.Low
	}
	return result
}

// Closes returns a slice of all close prices.
func (cs CandleSlice) Closes() []float64 {
	result := make([]float64, len(cs))
	for i, c := range cs {
		result[i] = c.Close
	}
	return result
}
