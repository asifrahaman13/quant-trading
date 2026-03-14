package models

// POIZone represents a Point of Interest zone.
type POIZone struct {
	SwingIdx    int
	SwingPrice  float64
	POICandle   *Candle
	ZoneType    string // "support" or "resistance"
	ZoneLow     float64
	ZoneHigh    float64
	RawLow      float64
	RawHigh     float64
	Direction   string
	SizePercent float64
}
