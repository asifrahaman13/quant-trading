package models

import (
	"time"
)

// InvalidatedZone represents a zone that was invalidated due to structure change
type InvalidatedZone struct {
	Reason        string    `json:"reason"` // "structure_change", "breakout"
	InvalidatedAt time.Time `json:"invalidated_at"`
}

// CandleData represents OHLCV candle data for storage/serialization.
type CandleData struct {
	Timestamp string  `json:"timestamp"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
}

// LiquidationZone represents a POI zone with full metadata.
type LiquidationZone struct {
	Low             float64
	High            float64
	RawLow          float64
	RawHigh         float64
	ZoneType        string // "normal_support", "breakout_support", etc.
	Direction       string
	Confidence      float64
	CandlesAnalyzed int
	LastPrice       float64
	SizePercent     float64
	OriginCandle    *CandleData
	// New fields for structure change context
	Origin          string    `json:"origin"`            // "OB", "FVG", "OTE", "EQH", "EQL", "SWING"
	OriginCandleIdx int       `json:"origin_candle_idx"` // Candle index in HTF timeframe for dynamic CHOCH calculation
	CreatedAt       time.Time `json:"created_at"`
}

// LiquidationResult holds the result of liquidation zone analysis.
type LiquidationResult struct {
	Symbol           string
	Direction        string
	Zones            []LiquidationZone
	Success          bool
	CurrentPrice     float64                    // Current price at time of analysis
	LiquidityTargets *LiquidityTargetsForResult // Liquidity targets for TP calculation
	CacheData        *LiquidationCacheData      // Pre-built cache data for bulk publishing
}

// LiquidityTargetsForResult holds liquidity targets for display in results.
type LiquidityTargetsForResult struct {
	NearestSellSide *LiquidityTargetInfo // Nearest swing high above price (for long TP)
	NearestBuySide  *LiquidityTargetInfo // Nearest swing low below price (for short TP)
}

// LiquidityTargetInfo holds info about a single liquidity target.
type LiquidityTargetInfo struct {
	Price       float64
	DistancePct float64
}

// RawPOIZone represents a raw POI zone before processing.
type RawPOIZone struct {
	ZoneLow         float64
	ZoneHigh        float64
	ZoneType        string
	POICandle       *Candle
	Origin          string // Source: "OB", "OTE", "FVG", "SWING", "EQH", "EQL"
	OriginCandleIdx int    // Candle index in HTF timeframe (for dynamic CHOCH calculation)
}

// StructureBreak represents a significant market structure break
type StructureBreak struct {
	SwingPrice   float64 // The structure level that was broken
	SwingIndex   int     // Index of the swing point
	BreakIndex   int     // Index where the break occurred
	ExtremePoint float64 // The most extreme point reached after the break
}
