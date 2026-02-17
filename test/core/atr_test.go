// Package core_test provides tests for the core trading analysis algorithms.
package core_test

import (
	"testing"

	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/test/assert"
	"github.com/asifr/go-scalping/test/fixtures"
)

func TestCalculateATR(t *testing.T) {
	t.Run("empty candles returns nil", func(t *testing.T) {
		result := core.CalculateATR(nil, 14)
		if result != nil {
			t.Errorf("expected nil, got %v", result)
		}
	})

	t.Run("single candle returns TR as ATR", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 110, 95, 105}, // TR = 110 - 95 = 15
		})
		result := core.CalculateATR(candles, 14)

		if len(result) != 1 {
			t.Fatalf("expected 1 ATR value, got %d", len(result))
		}
		assert.Float(t, 15.0, result[0], 0.001, "ATR for single candle")
	})

	t.Run("calculates ATR with previous close gaps", func(t *testing.T) {
		// Create candles with gaps
		candles := fixtures.Candles([][]float64{
			{100, 110, 95, 105},  // TR = 15 (high - low)
			{108, 115, 103, 112}, // TR = max(12, |115-105|=10, |103-105|=2) = 12
			{115, 125, 110, 120}, // TR = max(15, |125-112|=13, |110-112|=2) = 15
		})
		result := core.CalculateATR(candles, 3)

		if len(result) != 3 {
			t.Fatalf("expected 3 ATR values, got %d", len(result))
		}

		// Last ATR should be average of all 3 TRs
		expectedATR := (15.0 + 12.0 + 15.0) / 3.0
		assert.Float(t, expectedATR, result[2], 0.001, "ATR with 3 candles")
	})

	t.Run("handles period larger than candle count", func(t *testing.T) {
		candles := fixtures.Candles([][]float64{
			{100, 110, 95, 105},
			{105, 115, 100, 110},
		})
		result := core.CalculateATR(candles, 14)

		if len(result) != 2 {
			t.Fatalf("expected 2 ATR values, got %d", len(result))
		}
		// Should use available data when period > candle count
	})
}

func TestGetEffectiveHighLow(t *testing.T) {
	t.Run("normal candle returns actual high/low", func(t *testing.T) {
		// Create a candle with small wicks (not manipulation)
		// Body: 100-105, Range: 95-110, Wick ratio = (5+5)/15 = 0.67
		// But range (15) is not > 3 * ATR (15), so not manipulation
		candle := fixtures.Candle(100, 110, 95, 105)
		atr := 10.0 // Range is 15, which is < 3 * 10 = 30, so not manipulation
		high, low := core.GetEffectiveHighLow(&candle, atr, 0.65, 3.0)

		assert.Float(t, 110.0, high, 0.001, "effective high")
		assert.Float(t, 95.0, low, 0.001, "effective low")
	})

	t.Run("manipulation candle returns body high/low", func(t *testing.T) {
		// Create manipulation candle: large wicks, range > 3x ATR
		// Body: 100-105, Wicks extend to 80-130 (wick ratio > 65%)
		candle := fixtures.ManipulationCandle(102.5, 5, 5) // bodyMid=102.5, bodySize=5, wickMultiplier=5
		// This creates: open=100, close=105, low=75, high=130

		atr := 5.0 // Range is 55, which is > 3 * 5 = 15
		high, low := core.GetEffectiveHighLow(&candle, atr, 0.65, 3.0)

		// Should return body high/low instead of full range
		assert.Float(t, 105.0, high, 0.001, "effective high (body)")
		assert.Float(t, 100.0, low, 0.001, "effective low (body)")
	})

	t.Run("zero range candle returns actual values", func(t *testing.T) {
		candle := fixtures.Candle(100, 100, 100, 100)
		high, low := core.GetEffectiveHighLow(&candle, 5.0, 0.65, 3.0)

		assert.Float(t, 100.0, high, 0.001, "effective high")
		assert.Float(t, 100.0, low, 0.001, "effective low")
	})
}
