package core

// FVGZone represents a Fair Value Gap zone.
type FVGZone struct {
	FVGType       string            // "bullish" or "bearish"
	FVGCandleIdx  int               // Index of C3 (confirmation candle)
	GapSize       float64           // Absolute size of the gap
	GapTop        float64           // Upper boundary of gap
	GapBottom     float64           // Lower boundary of gap
	POICandle     *Candle           // The confirmation candle (C3)
	ZoneType      string            // "support" or "resistance"
	ATR           float64           // ATR value used
	ATRMultiplier float64           // Multiplier used
}

// FVGConfig holds configuration for FVG detection.
type FVGConfig struct {
	ATRMultiplier float64 // α multiplier for ATR-based gap validation (default: 0.15)
	ATRPeriod     int     // ATR period (default: 20)
}

// DefaultFVGConfig returns the default FVG configuration.
func DefaultFVGConfig() FVGConfig {
	return FVGConfig{
		ATRMultiplier: 0.15,
		ATRPeriod:     20,
	}
}

// FindFairValueGaps finds Fair Value Gap (FVG) events that create POI zones.
//
// Algorithm:
// 1. BULLISH FVG (support): C3.low > C1.high (upward gap, price jumped UP)
//    - C2 should be bullish (impulse candle)
//    - Creates SUPPORT zone (price may bounce when retesting)
//
// 2. BEARISH FVG (resistance): C1.low > C3.high (downward gap, price dropped DOWN)
//    - C2 should be bearish (impulse candle)
//    - Creates RESISTANCE zone (price may reject when retesting)
func FindFairValueGaps(candles CandleSlice, direction string, cfg FVGConfig) []FVGZone {
	if len(candles) < 3 {
		return nil
	}

	// Calculate ATR for gap validation
	atr := CalculateATRSingle(candles, cfg.ATRPeriod)
	minGapThreshold := atr * cfg.ATRMultiplier

	var fvgZones []FVGZone

	// Determine which FVG types to find based on direction
	findBullish := direction == "bullish" || direction == "ranged"
	findBearish := direction == "bearish" || direction == "ranged"

	for i := 2; i < len(candles); i++ {
		c1 := &candles[i-2] // Reference candle
		c2 := &candles[i-1] // Impulse candle
		c3 := &candles[i]   // Confirmation candle

		// BULLISH FVG CHECK (Upward gap - creates SUPPORT)
		// Gap exists BELOW C3: C3.low > C1.high
		if findBullish {
			c2IsBullish := c2.Close > c2.Open

			if c2IsBullish {
				gapBottom := c1.High // Lower boundary
				gapTop := c3.Low     // Upper boundary
				gapSize := gapTop - gapBottom

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBullish(candles, i, gapTop, gapBottom)

					if !isTested {
						fvgZones = append(fvgZones, FVGZone{
							FVGType:       "bullish",
							FVGCandleIdx:  i,
							GapSize:       gapSize,
							GapTop:        gapTop,
							GapBottom:     gapBottom,
							POICandle:     c3,
							ZoneType:      "support",
							ATR:           atr,
							ATRMultiplier: cfg.ATRMultiplier,
						})
					}
				}
			}
		}

		// BEARISH FVG CHECK (Downward gap - creates RESISTANCE)
		// Gap exists ABOVE C3: C1.low > C3.high
		if findBearish {
			c2IsBearish := c2.Close < c2.Open

			if c2IsBearish {
				gapBottom := c3.High // Lower boundary
				gapTop := c1.Low     // Upper boundary
				gapSize := gapTop - gapBottom

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBearish(candles, i, gapTop, gapBottom)

					if !isTested {
						fvgZones = append(fvgZones, FVGZone{
							FVGType:       "bearish",
							FVGCandleIdx:  i,
							GapSize:       gapSize,
							GapTop:        gapTop,
							GapBottom:     gapBottom,
							POICandle:     c3,
							ZoneType:      "resistance",
							ATR:           atr,
							ATRMultiplier: cfg.ATRMultiplier,
						})
					}
				}
			}
		}
	}

	return fvgZones
}

// isGapTestedBullish checks if a bullish FVG gap has been tested.
// A bullish FVG gap is BELOW C3 (between C1.high and C3.low).
// It's TESTED if any subsequent candle's LOW dropped INTO the gap zone.
func isGapTestedBullish(candles CandleSlice, fvgCandleIdx int, gapTop, gapBottom float64) bool {
	for j := fvgCandleIdx + 1; j < len(candles); j++ {
		if candles[j].Low <= gapTop {
			return true
		}
	}
	return false
}

// isGapTestedBearish checks if a bearish FVG gap has been tested.
// A bearish FVG gap is ABOVE C3 (between C3.high and C1.low).
// It's TESTED if any subsequent candle's HIGH rose INTO the gap zone.
func isGapTestedBearish(candles CandleSlice, fvgCandleIdx int, gapTop, gapBottom float64) bool {
	for j := fvgCandleIdx + 1; j < len(candles); j++ {
		if candles[j].High >= gapBottom {
			return true
		}
	}
	return false
}

// CalculateATRSingle returns a single ATR value for the candles.
func CalculateATRSingle(candles CandleSlice, period int) float64 {
	atrValues := CalculateATR(candles, period)
	if len(atrValues) == 0 {
		return 0.01
	}
	return atrValues[len(atrValues)-1]
}

// FilterFVGByDirection filters FVG zones based on market direction.
func FilterFVGByDirection(fvgZones []FVGZone, direction string) []FVGZone {
	var relevant []FVGZone
	for _, fvg := range fvgZones {
		if direction == "bullish" && fvg.ZoneType == "support" {
			relevant = append(relevant, fvg)
		} else if direction == "bearish" && fvg.ZoneType == "resistance" {
			relevant = append(relevant, fvg)
		}
	}
	return relevant
}
