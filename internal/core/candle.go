// Package core provides core trading analysis algorithms.
package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// CandleSlice is an alias for models.CandleSlice.
// This alias is kept because CandleSlice is used extensively throughout the core package
// and removing it would require updating hundreds of function signatures.
type CandleSlice = models.CandleSlice

// Candle is an alias for models.Candle.
// This alias is kept because Candle is used extensively throughout the core package.
type Candle = models.Candle
