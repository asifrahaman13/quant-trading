package core

import (
	"time"
)

// LiquidityInvalidationConfig holds invalidation settings for liquidity zones.
type LiquidityInvalidationConfig struct {
	// Enable liquidity zone invalidation logic
	Enabled bool

	// Rule 1: Close beyond zone threshold
	CloseBeyondEnabled bool

	// Rule 2: Swing retracement invalidation
	SwingRetracementEnabled bool
	SwingRetracementPct     float64 // Default: 0.60 (60%)
}

// LiquidityInvalidationResult represents the result of invalidation check.
type LiquidityInvalidationResult struct {
	IsInvalidated bool
	Reason        string
	InvalidatedBy string // candle timestamp
	Details       map[string]interface{}
}

// CheckLiquidityZoneInvalidation checks if a liquidity zone should be invalidated
// based on subsequent price action after the zone was created.
func CheckLiquidityZoneInvalidation(
	zoneLow, zoneHigh float64,
	zoneType string, // "support", "resistance", "demand", "supply"
	zoneCreatedTime time.Time,
	candles CandleSlice,
	config LiquidityInvalidationConfig,
) *LiquidityInvalidationResult {

	if !config.Enabled {
		return &LiquidityInvalidationResult{IsInvalidated: false}
	}

	// Find candles that came after the zone was created
	var subsequentCandles []Candle
	for _, candle := range candles {
		if candle.Timestamp.After(zoneCreatedTime) {
			subsequentCandles = append(subsequentCandles, candle)
		}
	}

	if len(subsequentCandles) == 0 {
		return &LiquidityInvalidationResult{IsInvalidated: false}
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

	return &LiquidityInvalidationResult{IsInvalidated: false}
}

// checkCloseBeyondInvalidation implements Rule 1:
// A candle closed beyond (to the opposite side of) a liquidity zone.
//
// For resistance/supply zones: invalidated if candle closes ABOVE zone high
// For support/demand zones: invalidated if candle closes BELOW zone low
func checkCloseBeyondInvalidation(zoneLow, zoneHigh float64, zoneType string, candles []Candle) *LiquidityInvalidationResult {
	for _, candle := range candles {
		var invalidated bool
		var reason string

		switch zoneType {
		case "resistance", "supply":
			// Zone should act as resistance - if price closes above, zone is broken
			if candle.Close > zoneHigh {
				invalidated = true
				reason = "candle closed above resistance zone"
			}

		case "support", "demand":
			// Zone should act as support - if price closes below, zone is broken
			if candle.Close < zoneLow {
				invalidated = true
				reason = "candle closed below support zone"
			}
		}

		if invalidated {
			return &LiquidityInvalidationResult{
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

	return &LiquidityInvalidationResult{IsInvalidated: false}
}

// checkSwingRetracementInvalidation implements Rule 2:
// A candle had range in the zone and then subsequent candles went in the favorable
// direction and crossed 60% (configurable) of that swing high/low range.
//
// Example: Zone 90-100 (resistance)
// 1. Candle touches zone (e.g., high=95, close=92)
// 2. Later candles retrace up and close above 60% of the swing range
func checkSwingRetracementInvalidation(zoneLow, zoneHigh float64, zoneType string, candles []Candle, retracementPct float64) *LiquidityInvalidationResult {

	// First, find candles that interacted with the zone
	var touchingCandles []Candle
	for _, candle := range candles {
		// Check if candle range overlaps with zone
		if candle.Low <= zoneHigh && candle.High >= zoneLow {
			touchingCandles = append(touchingCandles, candle)
		}
	}

	if len(touchingCandles) == 0 {
		return &LiquidityInvalidationResult{IsInvalidated: false}
	}

	// For each touching candle, check if subsequent price action invalidates the zone
	for i, touchCandle := range touchingCandles {
		// Find subsequent candles after this touch
		var laterCandles []Candle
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
		case "resistance", "supply":
			// For resistance: invalidated if price retraces up beyond X% of swing range
			invalidationLevel = swingLow + (swingRange * retracementPct)
			checkCondition = func(close float64) bool { return close > invalidationLevel }

		case "support", "demand":
			// For support: invalidated if price retraces down beyond X% of swing range
			invalidationLevel = swingHigh - (swingRange * retracementPct)
			checkCondition = func(close float64) bool { return close < invalidationLevel }

		default:
			continue
		}

		// Check later candles for invalidation
		for _, laterCandle := range laterCandles {
			if checkCondition(laterCandle.Close) {
				return &LiquidityInvalidationResult{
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

	return &LiquidityInvalidationResult{IsInvalidated: false}
}

// DefaultLiquidityInvalidationConfig returns default invalidation settings.
func DefaultLiquidityInvalidationConfig() LiquidityInvalidationConfig {
	return LiquidityInvalidationConfig{
		Enabled:                 true,
		CloseBeyondEnabled:      true,
		SwingRetracementEnabled: true,
		SwingRetracementPct:     0.60, // 60%
	}
}
