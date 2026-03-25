package core

import (
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// ValidateBOSAfterZone checks if a zone (FVG, OB, OTE) led to a Break of Structure.
// For bearish direction: at least one candle after the zone must close below the swing low
// For bullish direction: at least one candle after the zone must close above the swing high
//
// Parameters:
// - direction: models.DirectionBullish or models.DirectionBearish
// - swingLow: the swing low price (used for bearish BOS validation)
// - swingHigh: the swing high price (used for bullish BOS validation)
// - candles: the candle slice to check
// - startIdx: index to start checking from (typically the candle after the zone formed)
//
// Returns true if BOS is validated (a candle closed beyond the swing point).
func ValidateBOSAfterZone(direction string, swingLow, swingHigh float64, candles models.CandleSlice, startIdx int) bool {
	if startIdx < 0 {
		startIdx = 0
	}

	for i := startIdx; i < len(candles); i++ {
		if direction == models.DirectionBearish && swingLow > 0 {
			// Bearish: candle must CLOSE below the swing low
			if candles[i].Close < swingLow {
				return true
			}
		} else if direction == models.DirectionBullish && swingHigh > 0 {
			// Bullish: candle must CLOSE above the swing high
			if candles[i].Close > swingHigh {
				return true
			}
		}
	}
	return false
}

// IsZoneInvalidatedByFullMitigation checks if a zone (OB/FVG) has been invalidated by price
// closing beyond the ENTIRE zone (full mitigation).
// - For bearish zones (resistance/short): invalidated if candle closes ABOVE zone high
// - For bullish zones (support/long): invalidated if candle closes BELOW zone low
//
// Parameters:
// - zoneLow, zoneHigh: the zone boundaries
// - direction: models.DirectionBullish or models.DirectionBearish
// - candles: the candle slice to check
// - startIdx: index to start checking from (typically after the zone was formed)
// - endIdx: index to stop checking at (typically len(candles)-2 to exclude developing candle)
//
// Returns the index of the invalidating candle, or -1 if not invalidated.
func IsZoneInvalidatedByMidpoint(zoneLow, zoneHigh float64, direction string, candles models.CandleSlice, startIdx, endIdx int) int {
	if startIdx < 0 {
		startIdx = 0
	}
	if endIdx >= len(candles) {
		endIdx = len(candles) - 1
	}
	if startIdx > endIdx {
		return -1
	}

	for i := startIdx; i <= endIdx; i++ {
		closePrice := candles[i].Close
		if direction == models.DirectionBearish {
			// For bearish zone (resistance/short): invalidated if candle closes above entire zone
			if closePrice > zoneHigh {
				return i
			}
		} else {
			// For bullish zone (support/long): invalidated if candle closes below entire zone
			if closePrice < zoneLow {
				return i
			}
		}
	}

	return -1 // Not invalidated
}

// IsFVGWithinOBImpulsiveMove checks if an FVG's candle index falls within any Order Block's
// impulsive move range. If so, the FVG should be discarded because trading from the OB origin
// is more profitable than trading from an FVG within the move.
//
// Parameters:
// - fvgCandleIdx: the candle index where the FVG was formed
// - obResults: slice of Order Block results to check against
//
// Returns true if the FVG is within any OB's impulsive move range (should be discarded).
func IsFVGWithinOBImpulsiveMove(fvgCandleIdx int, obResults []models.OrderBlockResult) bool {
	for _, ob := range obResults {
		if fvgCandleIdx >= ob.ImpulsiveStartIdx && fvgCandleIdx <= ob.ImpulsiveEndIdx {
			return true
		}
	}
	return false
}

// CheckLiquidityZoneInvalidation checks if a liquidity zone should be invalidated
// based on subsequent price action after the zone was created.
func CheckLiquidityZoneInvalidation(
	zoneLow, zoneHigh float64,
	zoneType string, // models.ZoneTypeSupport, models.ZoneTypeResistance, "demand", "supply"
	zoneCreatedTime time.Time,
	candles models.CandleSlice,
	config models.LiquidityInvalidationConfig,
) *models.LiquidityInvalidationResult {

	if !config.Enabled {
		return &models.LiquidityInvalidationResult{IsInvalidated: false}
	}

	// Find candles that came after the zone was created
	var subsequentCandles []models.Candle
	for _, candle := range candles {
		if candle.Timestamp.After(zoneCreatedTime) {
			subsequentCandles = append(subsequentCandles, candle)
		}
	}

	if len(subsequentCandles) == 0 {
		return &models.LiquidityInvalidationResult{IsInvalidated: false}
	}

	// Rule 1: Check if any candle closed beyond the zone
	if config.CloseBeyondEnabled {
		if result := checkCloseBeyondInvalidation(zoneLow, zoneHigh, zoneType, subsequentCandles); result.IsInvalidated {
			return result
		}
	}

	// Rule 2: Check for swing retracement invalidation
	if config.SwingRetracementEnabled {
		if result := checkSwingRetracementInvalidation(zoneLow, zoneHigh, zoneType, subsequentCandles, config.SwingRetracementPct); result.IsInvalidated {
			return result
		}
	}

	return &models.LiquidityInvalidationResult{IsInvalidated: false}
}

// checkCloseBeyondInvalidation implements Rule 1:
// A candle closed beyond (to the opposite side of) a liquidity zone.
//
// For resistance/supply zones: invalidated if candle closes ABOVE zone high
// For support/demand zones: invalidated if candle closes BELOW zone low
func checkCloseBeyondInvalidation(zoneLow, zoneHigh float64, zoneType string, candles []models.Candle) *models.LiquidityInvalidationResult {
	for _, candle := range candles {
		var invalidated bool
		var reason string

		switch zoneType {
		case models.ZoneTypeResistance, "supply":
			// Zone should act as resistance - if price closes above, zone is broken
			if candle.Close > zoneHigh {
				invalidated = true
				reason = "candle closed above resistance zone"
			}

		case models.ZoneTypeSupport, "demand":
			// Zone should act as support - if price closes below, zone is broken
			if candle.Close < zoneLow {
				invalidated = true
				reason = "candle closed below support zone"
			}
		}

		if invalidated {
			return &models.LiquidityInvalidationResult{
				IsInvalidated: true,
				Reason:        reason,
				InvalidatedBy: candle.Timestamp.Format(time.RFC3339),
				Details: map[string]interface{}{
					"rule":         "close_beyond",
					"zone_low":     zoneLow,
					"zone_high":    zoneHigh,
					"zone_type":    zoneType,
					"candle_close": candle.Close,
					"candle_high":  candle.High,
					"candle_low":   candle.Low,
				},
			}
		}
	}

	return &models.LiquidityInvalidationResult{IsInvalidated: false}
}

// checkSwingRetracementInvalidation implements Rule 2:
// A candle had range in the zone and then subsequent candles went in the favorable
// direction and crossed 60% (configurable) of that swing high/low range.
//
// Example: Zone 90-100 (resistance)
// 1. Candle touches zone (e.g., high=95, close=92)
// 2. Later candles retrace up and close above 60% of the swing range
func checkSwingRetracementInvalidation(zoneLow, zoneHigh float64, zoneType string, candles []models.Candle, retracementPct float64) *models.LiquidityInvalidationResult {

	// First, find candles that interacted with the zone
	var touchingCandles []models.Candle
	for _, candle := range candles {
		// Check if candle range overlaps with zone
		if candle.Low <= zoneHigh && candle.High >= zoneLow {
			touchingCandles = append(touchingCandles, candle)
		}
	}

	if len(touchingCandles) == 0 {
		return &models.LiquidityInvalidationResult{IsInvalidated: false}
	}

	// For each touching candle, check if subsequent price action invalidates the zone
	for i, touchCandle := range touchingCandles {
		// Find subsequent candles after this touch
		var laterCandles []models.Candle
		for j := i + 1; j < len(candles); j++ {
			if candles[j].Timestamp.After(touchCandle.Timestamp) {
				laterCandles = append(laterCandles, candles[j])
			}
		}

		if len(laterCandles) == 0 {
			continue
		}

		// Calculate the swing range from the touching candle
		swingHigh := touchCandle.High
		swingLow := touchCandle.Low
		swingRange := swingHigh - swingLow

		if swingRange <= 0 {
			continue
		}

		// Check for invalidation based on zone type
		var invalidationLevel float64
		var checkCondition func(float64) bool

		switch zoneType {
		case models.ZoneTypeResistance, "supply":
			// For resistance: invalidated if price retraces up beyond X% of swing range
			invalidationLevel = swingLow + (swingRange * retracementPct)
			checkCondition = func(close float64) bool { return close > invalidationLevel }

		case models.ZoneTypeSupport, "demand":
			// For support: invalidated if price retraces down beyond X% of swing range
			invalidationLevel = swingHigh - (swingRange * retracementPct)
			checkCondition = func(close float64) bool { return close < invalidationLevel }

		default:
			continue
		}

		// Check later candles for invalidation
		for _, laterCandle := range laterCandles {
			if checkCondition(laterCandle.Close) {
				return &models.LiquidityInvalidationResult{
					IsInvalidated: true,
					Reason:        "swing retracement exceeded threshold",
					InvalidatedBy: laterCandle.Timestamp.Format(time.RFC3339),
					Details: map[string]interface{}{
						"rule":               "swing_retracement",
						"zone_low":           zoneLow,
						"zone_high":          zoneHigh,
						"zone_type":          zoneType,
						"touch_candle_time":  touchCandle.Timestamp.Format(time.RFC3339),
						"swing_high":         swingHigh,
						"swing_low":          swingLow,
						"swing_range":        swingRange,
						"retracement_pct":    retracementPct,
						"invalidation_level": invalidationLevel,
						"later_candle_close": laterCandle.Close,
						"later_candle_time":  laterCandle.Timestamp.Format(time.RFC3339),
					},
				}
			}
		}
	}

	return &models.LiquidityInvalidationResult{IsInvalidated: false}
}
