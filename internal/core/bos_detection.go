package core

// BOSZone represents a Break of Structure zone.
type BOSZone struct {
	BOSCandleIdx    int
	SwingIdx        int
	SwingPrice      float64
	BOSPrice        float64
	POICandle       *Candle
	ZoneType        string // "support" or "resistance"
}

// FindBullishBOSZones finds bullish Break of Structure zones.
// A bullish BOS occurs when a candle CLOSES ABOVE a swing high
// AND the candle is bullish (close > open).
// The candle BEFORE the BOS becomes a POI (support zone).
func FindBullishBOSZones(candles CandleSlice, swingHighs []SwingPoint) []BOSZone {
	var bosZones []BOSZone

	for _, sh := range swingHighs {
		swingIdx := sh.Index
		swingHighPrice := sh.Price

		// Look for candle that breaks above swing high
		for i := swingIdx + 1; i < len(candles); i++ {
			candle := &candles[i]
			
			// Check if this candle closes above swing high and is bullish
			if candle.Close > swingHighPrice && candle.Close > candle.Open {
				// The candle before becomes POI
				if i > 0 {
					poiCandle := &candles[i-1]
					bosZones = append(bosZones, BOSZone{
						BOSCandleIdx: i,
						SwingIdx:     swingIdx,
						SwingPrice:   swingHighPrice,
						BOSPrice:     candle.Close,
						POICandle:    poiCandle,
						ZoneType:     "support",
					})
				}
				break // Only first BOS for each swing
			}
		}
	}

	return bosZones
}

// FindBearishBOSZones finds bearish Break of Structure zones.
// A bearish BOS occurs when a candle CLOSES BELOW a swing low
// AND the candle is bearish (close < open).
// The candle BEFORE the BOS becomes a POI (resistance zone).
func FindBearishBOSZones(candles CandleSlice, swingLows []SwingPoint) []BOSZone {
	var bosZones []BOSZone

	for _, sl := range swingLows {
		swingIdx := sl.Index
		swingLowPrice := sl.Price

		// Look for candle that breaks below swing low
		for i := swingIdx + 1; i < len(candles); i++ {
			candle := &candles[i]
			
			// Check if this candle closes below swing low and is bearish
			if candle.Close < swingLowPrice && candle.Close < candle.Open {
				// The candle before becomes POI
				if i > 0 {
					poiCandle := &candles[i-1]
					bosZones = append(bosZones, BOSZone{
						BOSCandleIdx: i,
						SwingIdx:     swingIdx,
						SwingPrice:   swingLowPrice,
						BOSPrice:     candle.Close,
						POICandle:    poiCandle,
						ZoneType:     "resistance",
					})
				}
				break // Only first BOS for each swing
			}
		}
	}

	return bosZones
}
