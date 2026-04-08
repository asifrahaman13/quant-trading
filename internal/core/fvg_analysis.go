package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

func averageVolumeBeforeIdx(candles models.CandleSlice, endExclusive, period int) float64 {
	if period <= 0 || endExclusive <= 0 || endExclusive > len(candles) {
		return 0
	}
	start := endExclusive - period
	if start < 0 {
		return 0
	}
	var total float64
	for i := start; i < endExclusive; i++ {
		total += candles[i].Volume
	}
	return total / float64(period)
}

func maxWickPct(c *models.Candle) float64 {
	r := c.Range()
	if r <= 0 {
		return 0
	}
	uw := c.UpperWick()
	lw := c.LowerWick()
	if uw < 0 {
		uw = 0
	}
	if lw < 0 {
		lw = 0
	}
	if uw > lw {
		return uw / r
	}
	return lw / r
}

// FindFairValueGaps finds Fair Value Gap (FVG) events that create POI zones.
//
// Algorithm:
// 1. BULLISH FVG (support): C3.low > C1.high (upward gap, price jumped UP)
//   - C2 should be bullish (impulse candle)
//   - Creates SUPPORT zone (price may bounce when retesting)
//
// 2. BEARISH FVG (resistance): C1.low > C3.high (downward gap, price dropped DOWN)
//   - C2 should be bearish (impulse candle)
//   - Creates RESISTANCE zone (price may reject when retesting)
func FindFairValueGaps(candles models.CandleSlice, direction string, cfg models.FVGConfig) []models.FVGZone {
	if len(candles) < 3 {
		return nil
	}

	// Calculate ATR for gap validation
	atr := CalculateATRSingle(candles, cfg.ATRPeriod)
	minGapThreshold := atr * cfg.MinGapATRPct

	var fvgZones []models.FVGZone

	// Determine which FVG types to find based on direction
	findBullish := direction == models.DirectionBullish || direction == models.DirectionRanged
	findBearish := direction == models.DirectionBearish || direction == models.DirectionRanged

	for i := 2; i < len(candles); i++ {
		c1 := &candles[i-2] // Reference candle
		c2 := &candles[i-1] // Impulse candle
		c3 := &candles[i]   // Confirmation candle

		// BULLISH FVG CHECK (Upward gap - creates SUPPORT)
		// Gap exists BELOW C3: C3.low > C1.high
		if findBullish {
			c2IsBullish := c2.Close > c2.Open

			if c2IsBullish {
				// Optional conviction filter: impulse candle volume must be >= avgVolume * multiplier
				if cfg.ImpulseVolumeMult > 0 && cfg.VolumeAvgPeriod > 0 {
					avgVol := averageVolumeBeforeIdx(candles, i-1, cfg.VolumeAvgPeriod) // exclude C2 itself
					if avgVol <= 0 || c2.Volume < avgVol*cfg.ImpulseVolumeMult {
						continue
					}
				}
				// Optional conviction filter: impulse candle must not have large wicks
				if cfg.MaxWickPct > 0 {
					if maxWickPct(c2) > cfg.MaxWickPct {
						continue
					}
				}

				gapBottom := c1.High // Lower boundary
				gapTop := c3.Low     // Upper boundary
				gapSize := gapTop - gapBottom

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBullish(candles, i, gapBottom)

					if !isTested {
						// Find the swing low that initiated this bullish move
						lookbackStart := i - 2 - cfg.SwingLookback
						if lookbackStart < 0 {
							lookbackStart = 0
						}
						swingLow := FindSwingLowInRange(candles, lookbackStart, i-1)

						fvgZones = append(fvgZones, models.FVGZone{
							FVGType:      models.DirectionBullish,
							FVGCandleIdx: i,
							GapSize:      gapSize,
							GapTop:       gapTop,
							GapBottom:    gapBottom,
							POICandle:    c3,
							ZoneType:     models.ZoneTypeSupport,
							ATR:          atr,
							MinGapATRPct: cfg.MinGapATRPct,
							SwingLow:     swingLow, // Store swing low for stop loss
							SwingHigh:    0,        // Not used for bullish FVG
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
				// Optional conviction filter: impulse candle volume must be >= avgVolume * multiplier
				if cfg.ImpulseVolumeMult > 0 && cfg.VolumeAvgPeriod > 0 {
					avgVol := averageVolumeBeforeIdx(candles, i-1, cfg.VolumeAvgPeriod) // exclude C2 itself
					if avgVol <= 0 || c2.Volume < avgVol*cfg.ImpulseVolumeMult {
						continue
					}
				}
				// Optional conviction filter: impulse candle must not have large wicks
				if cfg.MaxWickPct > 0 {
					if maxWickPct(c2) > cfg.MaxWickPct {
						continue
					}
				}

				gapBottom := c3.High // Lower boundary
				gapTop := c1.Low     // Upper boundary
				gapSize := gapTop - gapBottom

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBearish(candles, i, gapTop)

					if !isTested {
						// Find the swing high that initiated this bearish move
						lookbackStart := i - 2 - cfg.SwingLookback
						if lookbackStart < 0 {
							lookbackStart = 0
						}
						swingHigh := FindSwingHighInRange(candles, lookbackStart, i-1)

						fvgZones = append(fvgZones, models.FVGZone{
							FVGType:      models.DirectionBearish,
							FVGCandleIdx: i,
							GapSize:      gapSize,
							GapTop:       gapTop,
							GapBottom:    gapBottom,
							POICandle:    c3,
							ZoneType:     models.ZoneTypeResistance,
							ATR:          atr,
							MinGapATRPct: cfg.MinGapATRPct,
							SwingLow:     0,         // Not used for bearish FVG
							SwingHigh:    swingHigh, // Store swing high for stop loss
						})
					}
				}
			}
		}
	}

	return fvgZones
}

// isGapTestedBullish checks if a bullish FVG gap has been invalidated.
// A bullish FVG is a SUPPORT zone - it's invalidated when support is BROKEN.
// It's INVALIDATED if any subsequent candle's LOW goes BELOW the gap (below gapBottom).
func isGapTestedBullish(candles models.CandleSlice, fvgCandleIdx int, gapBottom float64) bool {
	for j := fvgCandleIdx + 1; j < len(candles); j++ {
		// Invalidate only if candle LOW breaks BELOW the support zone
		if candles[j].Low < gapBottom {
			return true
		}
	}
	return false
}

// isGapTestedBearish checks if a bearish FVG gap has been invalidated.
// A bearish FVG is a RESISTANCE zone - it's invalidated when resistance is BROKEN.
// It's INVALIDATED if any subsequent candle's HIGH goes ABOVE the gap (above gapTop).
func isGapTestedBearish(candles models.CandleSlice, fvgCandleIdx int, gapTop float64) bool {
	for j := fvgCandleIdx + 1; j < len(candles); j++ {
		// Invalidate only if candle HIGH breaks ABOVE the resistance zone
		if candles[j].High > gapTop {
			return true
		}
	}
	return false
}

// CalculateATRSingle returns a single ATR value for the candles.
func CalculateATRSingle(candles models.CandleSlice, period int) float64 {
	atrValues := CalculateATR(candles, period)
	if len(atrValues) == 0 {
		return 0.01
	}
	return atrValues[len(atrValues)-1]
}
