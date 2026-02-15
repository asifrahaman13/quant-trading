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
