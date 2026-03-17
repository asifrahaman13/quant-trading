package models

// BOSZone represents a Break of Structure zone.
type BOSZone struct {
	BOSCandleIdx int
	SwingIdx     int
	SwingPrice   float64
	BOSPrice     float64
	POICandle    *Candle
	ZoneType     string // "support" or "resistance"
}

// BOSInfoHigh represents BOS information for bearish detection (tracking swing highs).
type BOSInfoHigh struct {
	Idx       int
	SwingHigh float64
}

// BOSInfoLow represents BOS information for bullish detection (tracking swing lows).
type BOSInfoLow struct {
	Idx      int
	SwingLow float64
}

// SwingHighPoint represents a swing high point for liquidity sweep detection.
type SwingHighPoint struct {
	Idx   int
	Price float64
}

// SwingLowPoint represents a swing low point for liquidity sweep detection.
type SwingLowPoint struct {
	Idx   int
	Price float64
}

// BOSLevelBearish represents a BOS level for bearish liquidity sweep detection.
type BOSLevelBearish struct {
	SwingIdx   int
	SwingHigh  float64
	BreakIdx   int
	BreakHigh  float64 // The HIGHEST high reached after breaking the swing
	BreakClose float64 // The CLOSE of the BOS candle (for stricter sweep validation)
}

// BOSLevelBullish represents a BOS level for bullish liquidity sweep detection.
type BOSLevelBullish struct {
	SwingIdx   int
	SwingLow   float64
	BreakIdx   int
	BreakLow   float64 // The LOWEST low reached after breaking the swing
	BreakClose float64 // The CLOSE of the BOS candle (for stricter sweep validation)
}
