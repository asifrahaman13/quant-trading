package models

// FVGZone represents a Fair Value Gap zone.
type FVGZone struct {
	FVGType      string  // "bullish" or "bearish"
	FVGCandleIdx int     // Index of C3 (confirmation candle)
	GapSize      float64 // Absolute size of the gap
	GapTop       float64 // Upper boundary of gap
	GapBottom    float64 // Lower boundary of gap
	POICandle    *Candle // The confirmation candle (C3)
	ZoneType     string  // "support" or "resistance"
	ATR          float64 // ATR value used
	MinGapATRPct float64 // Minimum gap % of ATR used for validation
	// SMC swing point for stop loss calculation
	SwingLow  float64 // Lowest swing point that initiated the bullish move
	SwingHigh float64 // Highest swing point that initiated the bearish move
}

// FVGConfig holds configuration for FVG detection.
type FVGConfig struct {
	MinGapATRPct  float64 // Minimum gap size as % of ATR (0.30 = 30%)
	ATRPeriod     int     // ATR period (default: 20)
	SwingLookback int     // Lookback candles for swing point detection (default: 10)
}

// FVGEntryResult holds the result of FVG detection pipeline.
type FVGEntryResult struct {
	FVG        FVGZone
	EntryPrice float64
	StopLoss   float64
}

// BOSRangeFilterConfig holds the data needed for BOS-range-based FVG filtering.
type BOSRangeFilterConfig struct {
	BOSLevels []BOSLevel
	Candles   CandleSlice
	Direction string // "bullish" or "bearish"
}
