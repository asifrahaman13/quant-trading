package core

import "fmt"

// FVGZone represents a Fair Value Gap zone.
type FVGZone struct {
	FVGType       string  // "bullish" or "bearish"
	FVGCandleIdx  int     // Index of C3 (confirmation candle)
	GapSize       float64 // Absolute size of the gap
	GapTop        float64 // Upper boundary of gap
	GapBottom     float64 // Lower boundary of gap
	POICandle     *Candle // The confirmation candle (C3)
	ZoneType      string  // "support" or "resistance"
	ATR           float64 // ATR value used
	ATRMultiplier float64 // Multiplier used
	// SMC swing point for stop loss calculation
	SwingLow  float64 // Lowest swing point that initiated the bullish move
	SwingHigh float64 // Highest swing point that initiated the bearish move
}

// FVGConfig holds configuration for FVG detection.
type FVGConfig struct {
	ATRMultiplier float64 // α multiplier for ATR-based gap validation (default: 0.15)
	ATRPeriod     int     // ATR period (default: 20)
}

// DefaultFVGConfig returns the default FVG configuration.
func DefaultFVGConfig() FVGConfig {
	return FVGConfig{
		ATRMultiplier: 0.08, // Reduced from 0.15 to 0.08 for more FVG detection
		ATRPeriod:     20,
	}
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

		// DETAILED DEBUG: Check specific indices we're looking for
		if i == 479 || i == 481 {
			fmt.Printf("🔍 FVG DEBUG: Checking candle %d (direction=%s)\n", i, direction)
			fmt.Printf("  C1[%d]: O=%.6f H=%.6f L=%.6f C=%.6f\n", i-2, c1.Open, c1.High, c1.Low, c1.Close)
			fmt.Printf("  C2[%d]: O=%.6f H=%.6f L=%.6f C=%.6f (bullish=%t, bearish=%t)\n", i-1, c2.Open, c2.High, c2.Low, c2.Close, c2.Close > c2.Open, c2.Close < c2.Open)
			fmt.Printf("  C3[%d]: O=%.6f H=%.6f L=%.6f C=%.6f\n", i, c3.Open, c3.High, c3.Low, c3.Close)
			fmt.Printf("  ATR=%.6f, minGapThreshold=%.6f (%.2f%%)\n", atr, minGapThreshold, cfg.ATRMultiplier*100)
		}

		// BULLISH FVG CHECK (Upward gap - creates SUPPORT)
		// Gap exists BELOW C3: C3.low > C1.high
		if findBullish {
			c2IsBullish := c2.Close > c2.Open

			if c2IsBullish {
				gapBottom := c1.High // Lower boundary
				gapTop := c3.Low     // Upper boundary
				gapSize := gapTop - gapBottom

				// DEBUG: Log bullish FVG analysis for target indices
				if i == 479 || i == 481 {
					fmt.Printf("  🟢 BULLISH FVG: C3.low(%.6f) > C1.high(%.6f)? %t\n", c3.Low, c1.High, c3.Low > c1.High)
					fmt.Printf("     Gap: [%.6f - %.6f] = %.6f (vs threshold %.6f) - %s\n",
						gapBottom, gapTop, gapSize, minGapThreshold,
						map[bool]string{true: "PASS", false: "FAIL"}[gapSize >= minGapThreshold])
				}

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBullish(candles, i, gapBottom)

					// DEBUG: Log gap testing for target indices
					if i == 479 || i == 481 {
						fmt.Printf("     Gap tested? %t\n", isTested)
					}

					if !isTested {
						// Find the swing low that initiated this bullish move
						swingLow := findSwingLowForBullishFVG(candles, i-2, i) // Look from C1 backwards

						if i == 479 || i == 481 {
							fmt.Printf("     ✅ BULLISH FVG ADDED at index %d\n", i)
						}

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
							SwingLow:      swingLow, // Store swing low for stop loss
							SwingHigh:     0,        // Not used for bullish FVG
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

				// DEBUG: Log bearish FVG analysis for target indices
				if i == 479 || i == 481 {
					fmt.Printf("  🔴 BEARISH FVG: C1.low(%.6f) > C3.high(%.6f)? %t\n", c1.Low, c3.High, c1.Low > c3.High)
					fmt.Printf("     Gap: [%.6f - %.6f] = %.6f (vs threshold %.6f) - %s\n",
						gapBottom, gapTop, gapSize, minGapThreshold,
						map[bool]string{true: "PASS", false: "FAIL"}[gapSize >= minGapThreshold])
				}

				if gapSize >= minGapThreshold {
					// Check if gap has been tested
					isTested := isGapTestedBearish(candles, i, gapTop)

					// DEBUG: Log gap testing for target indices
					if i == 479 || i == 481 {
						fmt.Printf("     Gap tested? %t\n", isTested)
					}

					if !isTested {
						// Find the swing high that initiated this bearish move
						swingHigh := findSwingHighForBearishFVG(candles, i-2, i) // Look from C1 backwards

						if i == 479 || i == 481 {
							fmt.Printf("     ✅ BEARISH FVG ADDED at index %d\n", i)
						}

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
							SwingLow:      0,         // Not used for bearish FVG
							SwingHigh:     swingHigh, // Store swing high for stop loss
						})
					}
				}
			} else if i == 479 || i == 481 {
				fmt.Printf("  🔴 BEARISH FVG: C2 not bearish (close=%.6f, open=%.6f)\n", c2.Close, c2.Open)
			}
		}

		if i == 479 || i == 481 {
			fmt.Printf("  End index %d analysis\n\n", i)
		}
	}

	return fvgZones
}

// isGapTestedBullish checks if a bullish FVG gap has been invalidated.
// A bullish FVG is a SUPPORT zone - it's invalidated when support is BROKEN.
// It's INVALIDATED if any subsequent candle's LOW goes BELOW the gap (below gapBottom).
func isGapTestedBullish(candles CandleSlice, fvgCandleIdx int, gapBottom float64) bool {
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
func isGapTestedBearish(candles CandleSlice, fvgCandleIdx int, gapTop float64) bool {
	for j := fvgCandleIdx + 1; j < len(candles); j++ {
		// Invalidate only if candle HIGH breaks ABOVE the resistance zone
		if candles[j].High > gapTop {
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

// findSwingLowForBullishFVG finds the swing low that initiated the bullish move leading to FVG
func findSwingLowForBullishFVG(candles CandleSlice, startIdx, endIdx int) float64 {
	if startIdx < 5 || endIdx >= len(candles) {
		return 0
	}

	// Look back from the FVG formation point to find the swing low
	// This is the lowest point in recent swing structure (5-10 candles back)
	minLow := candles[startIdx].Low
	lookback := 10 // Look back 10 candles for swing structure

	searchStart := startIdx - lookback
	if searchStart < 0 {
		searchStart = 0
	}

	// Find the lowest low in the lookback period
	for i := searchStart; i <= startIdx; i++ {
		if candles[i].Low < minLow {
			minLow = candles[i].Low
		}
	}

	return minLow
}

// findSwingHighForBearishFVG finds the swing high that initiated the bearish move leading to FVG
func findSwingHighForBearishFVG(candles CandleSlice, startIdx, endIdx int) float64 {
	if startIdx < 5 || endIdx >= len(candles) {
		return 0
	}

	// Look back from the FVG formation point to find the swing high
	// This is the highest point in recent swing structure (5-10 candles back)
	maxHigh := candles[startIdx].High
	lookback := 10 // Look back 10 candles for swing structure

	searchStart := startIdx - lookback
	if searchStart < 0 {
		searchStart = 0
	}

	// Find the highest high in the lookback period
	for i := searchStart; i <= startIdx; i++ {
		if candles[i].High > maxHigh {
			maxHigh = candles[i].High
		}
	}

	return maxHigh
}
