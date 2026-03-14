package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// DetectCHOCHLiquiditySweep detects liquidity sweep pattern (CHOCH Algorithm 2)
// This follows the same iterative BOS detection as Algorithm 1, but looks for liquidity sweep on each BOS.
//
// For Bearish HTF (looking for bearish CHOCH):
// 1. Find swing high, then find BOS candle (closes above swing high's body)
// 2. Check if any candle after BOS swept liquidity above BOS body high but closed below
// 3. The sweep candle must be the HIGHEST point in the range
// 4. Move to next swing high and repeat, keeping the LAST valid sweep
//
// For Bullish HTF (looking for bullish CHOCH):
// 1. Find swing low, then find BOS candle (closes below swing low's body)
// 2. Check if any candle after BOS swept liquidity below BOS body low but closed above
// 3. The sweep candle must be the LOWEST point in the range
// 4. Move to next swing low and repeat, keeping the LAST valid sweep
func DetectCHOCHLiquiditySweep(candles CandleSlice, htfDirection string, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          "",
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	if !cfg.CHOCHExhaustionEnabled {
		return result
	}

	swingLookback := cfg.CHOCHSwingLookback
	if swingLookback <= 0 {
		swingLookback = 10
	}

	minWickPct := cfg.CHOCHLiquiditySweepMinWickPct
	if minWickPct <= 0 {
		minWickPct = 0.60
	}

	analysisCandles := cfg.CHOCHAnalysisCandles
	if analysisCandles <= 0 {
		analysisCandles = 100
	}

	if len(candles) < analysisCandles {
		return result
	}

	startIdx := len(candles) - analysisCandles
	if startIdx < 0 {
		startIdx = 0
	}
	currentCandleIdx := len(candles) - 1

	maxAge := cfg.CHOCHMaxAgeCandles
	if maxAge <= 0 {
		maxAge = 100
	}

	switch htfDirection {
	case models.DirectionBearish:
		result = detectBearishLiquiditySweep(candles, startIdx, currentCandleIdx, maxAge, swingLookback, minWickPct, cfg)

	case models.DirectionBullish:
		result = detectBullishLiquiditySweep(candles, startIdx, currentCandleIdx, maxAge, swingLookback, minWickPct, cfg)

	default:
		debug(cfg, "Liquidity Sweep: invalid HTF direction", map[string]any{
			"htf_direction": htfDirection,
		})
	}

	return result
}

// detectBearishLiquiditySweep detects liquidity sweep for bearish HTF
// Iterates through BOS candles like Algorithm 1, checking for sweep on each
func detectBearishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBearish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the LOWEST point (starting point for bearish - looking for reversal up then down)
	lowestIdx := startIdx
	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
			lowestIdx = i
		}
	}

	// Track all BOS and sweeps found for debugging
	var lastBosIdx int
	var lastBosBodyHigh float64
	var lastSwingHighIdx int
	var lastSwingHighPrice float64

	// Step 2: Find swing highs iteratively after the lowest point
	currentSwingIdx := lowestIdx + swingLookback

	for currentSwingIdx < currentCandleIdx-swingLookback {
		// Find next swing high
		var swingHigh *SwingPoint
		for i := currentSwingIdx; i < currentCandleIdx-swingLookback; i++ {
			if isSwingHighWithLookback(candles, i, swingLookback) {
				// Use body high for BOS validation
				swingBodyHigh := candles[i].Close
				if candles[i].Open > candles[i].Close {
					swingBodyHigh = candles[i].Open
				}
				swingHigh = &SwingPoint{
					Index: i,
					Price: swingBodyHigh,
				}
				currentSwingIdx = i + 1
				break
			}
		}

		if swingHigh == nil {
			break // No more swing highs
		}

		// Step 3: Find BOS candle (body closes above swing high's body)
		var bosCandle *struct {
			Index    int
			BodyHigh float64
			BodyLow  float64
		}

		for i := swingHigh.Index + 1; i < currentCandleIdx; i++ {
			if candles[i].Close > swingHigh.Price {
				bodyHigh := candles[i].Close
				bodyLow := candles[i].Open
				if candles[i].Open > candles[i].Close {
					bodyHigh = candles[i].Open
					bodyLow = candles[i].Close
				}
				bosCandle = &struct {
					Index    int
					BodyHigh float64
					BodyLow  float64
				}{
					Index:    i,
					BodyHigh: bodyHigh,
					BodyLow:  bodyLow,
				}
				// Track for debugging
				lastBosIdx = i
				lastBosBodyHigh = bodyHigh
				lastSwingHighIdx = swingHigh.Index
				lastSwingHighPrice = swingHigh.Price
				break
			}
		}

		if bosCandle == nil {
			continue // No BOS for this swing, try next swing
		}

		debug(cfg, "Liquidity Sweep (Bearish): checking BOS", map[string]any{
			"bos_idx":         bosCandle.Index,
			"bos_body_high":   bosCandle.BodyHigh,
			"bos_candle_high": candles[bosCandle.Index].High,
			"bos_candle_low":  candles[bosCandle.Index].Low,
			"swing_high_idx":  swingHigh.Index,
			"swing_high":      swingHigh.Price,
		})

		// Step 4: Look for liquidity sweep candle after BOS
		// The sweep candle must be the HIGHEST point and have wick > minWickPct
		for i := bosCandle.Index + 1; i <= currentCandleIdx; i++ {
			candle := candles[i]
			candleRange := candle.High - candle.Low
			if candleRange == 0 {
				continue
			}

			// Check if this is recent enough
			candlesAgo := currentCandleIdx - i
			if candlesAgo > maxAge {
				continue
			}

			// Calculate upper wick
			bodyHigh := candle.Close
			if candle.Open > candle.Close {
				bodyHigh = candle.Open
			}
			upperWick := candle.High - bodyHigh
			upperWickPct := upperWick / candleRange

			// Check liquidity sweep conditions:
			// 1. Upper wick > minWickPct of candle range
			// 2. High went above BOS candle's body high (swept liquidity)
			// 3. Close is below BOS candle's body high (rejection)
			if upperWickPct >= minWickPct && candle.High > bosCandle.BodyHigh && candle.Close < bosCandle.BodyHigh {
				// Check if this candle is the HIGHEST point from BOS to current
				isHighestPoint := true
				for k := bosCandle.Index; k <= currentCandleIdx; k++ {
					if candles[k].High > candle.High {
						isHighestPoint = false
						break
					}
				}

				if isHighestPoint {
					// Valid sweep - update result (keep last one)
					result.HasConfirmation = true
					result.Direction = models.DirectionBearish
					result.ExhaustedSwing1 = swingHigh.Price
					result.ExhaustedSwing1Idx = swingHigh.Index
					result.ExhaustedSwing2 = candle.High
					result.ExhaustedSwing2Idx = i
					result.ExtremeSwingPrice = candle.High
					result.ExtremeSwingIdx = i
					result.SLPrice = candle.High

					// POI Zone: The sweep candle itself
					result.POIZoneStartIdx = i
					result.POIZoneEndIdx = i
					result.POIZoneLow = candle.Low
					result.POIZoneHigh = candle.High

					debug(cfg, "Liquidity Sweep (Bearish): VALID sweep found!", map[string]any{
						"bos_idx":        bosCandle.Index,
						"bos_body_high":  bosCandle.BodyHigh,
						"sweep_idx":      i,
						"sweep_high":     candle.High,
						"sweep_low":      candle.Low,
						"upper_wick_pct": upperWickPct,
						"swing_high_idx": swingHigh.Index,
						"swing_high":     swingHigh.Price,
					})
				}
			}
		}

		// Move to next swing high (continue iteration)
		currentSwingIdx = swingHigh.Index + 1
	}

	// Always log the last BOS found for debugging
	debug(cfg, "Liquidity Sweep (Bearish): iteration complete", map[string]any{
		"last_bos_idx":        lastBosIdx,
		"last_bos_body_high":  lastBosBodyHigh,
		"last_swing_high_idx": lastSwingHighIdx,
		"last_swing_high":     lastSwingHighPrice,
		"has_confirmation":    result.HasConfirmation,
		"result_sweep_idx":    result.ExhaustedSwing2Idx,
		"result_poi_low":      result.POIZoneLow,
		"result_poi_high":     result.POIZoneHigh,
	})

	if result.HasConfirmation {
		debug(cfg, "✅ Liquidity Sweep (Bearish): CHOCH confirmed with LAST sweep!", map[string]any{
			"sweep_idx":  result.ExhaustedSwing2Idx,
			"sweep_high": result.ExhaustedSwing2,
			"poi_low":    result.POIZoneLow,
			"poi_high":   result.POIZoneHigh,
		})
	} else {
		debug(cfg, "Liquidity Sweep (Bearish): no valid sweep found", nil)
	}

	return result
}

// detectBullishLiquiditySweep detects liquidity sweep for bullish HTF
// Iterates through BOS candles like Algorithm 1, checking for sweep on each
func detectBullishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBullish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the HIGHEST point (starting point for bullish - looking for reversal down then up)
	highestIdx := startIdx
	highestHigh := candles[startIdx].High
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].High > highestHigh {
			highestHigh = candles[i].High
			highestIdx = i
		}
	}

	// Step 2: Find swing lows iteratively after the highest point
	currentSwingIdx := highestIdx + swingLookback

	for currentSwingIdx < currentCandleIdx-swingLookback {
		// Find next swing low
		var swingLow *SwingPoint
		for i := currentSwingIdx; i < currentCandleIdx-swingLookback; i++ {
			if isSwingLowWithLookback(candles, i, swingLookback) {
				// Use body low for BOS validation
				swingBodyLow := candles[i].Close
				if candles[i].Open < candles[i].Close {
					swingBodyLow = candles[i].Open
				}
				swingLow = &SwingPoint{
					Index: i,
					Price: swingBodyLow,
				}
				currentSwingIdx = i + 1
				break
			}
		}

		if swingLow == nil {
			break // No more swing lows
		}

		// Step 3: Find BOS candle (body closes below swing low's body)
		var bosCandle *struct {
			Index    int
			BodyHigh float64
			BodyLow  float64
		}

		for i := swingLow.Index + 1; i < currentCandleIdx; i++ {
			if candles[i].Close < swingLow.Price {
				bodyHigh := candles[i].Close
				bodyLow := candles[i].Open
				if candles[i].Open > candles[i].Close {
					bodyHigh = candles[i].Open
					bodyLow = candles[i].Close
				}
				bosCandle = &struct {
					Index    int
					BodyHigh float64
					BodyLow  float64
				}{
					Index:    i,
					BodyHigh: bodyHigh,
					BodyLow:  bodyLow,
				}
				break
			}
		}

		if bosCandle == nil {
			continue // No BOS for this swing, try next swing
		}

		// Step 4: Look for liquidity sweep candle after BOS
		// Must have: lower wick > minWickPct, low < BOS body low, close > BOS body low
		for i := bosCandle.Index + 1; i <= currentCandleIdx; i++ {
			candle := candles[i]
			candleRange := candle.High - candle.Low
			if candleRange == 0 {
				continue
			}

			// Check if this is recent enough
			candlesAgo := currentCandleIdx - i
			if candlesAgo > maxAge {
				continue
			}

			// Calculate lower wick
			bodyLow := candle.Close
			if candle.Open < candle.Close {
				bodyLow = candle.Open
			}
			lowerWick := bodyLow - candle.Low
			lowerWickPct := lowerWick / candleRange

			// Check liquidity sweep conditions:
			// 1. Lower wick > minWickPct of candle range
			// 2. Low went below BOS candle's body low (swept liquidity)
			// 3. Close is above BOS candle's body low (rejection)
			if lowerWickPct >= minWickPct && candle.Low < bosCandle.BodyLow && candle.Close > bosCandle.BodyLow {
				// Check if this candle is the LOWEST point from BOS to current
				isLowestPoint := true
				for k := bosCandle.Index; k <= currentCandleIdx; k++ {
					if candles[k].Low < candle.Low {
						isLowestPoint = false
						break
					}
				}

				if isLowestPoint {
					// Valid sweep - update result (keep last one)
					result.HasConfirmation = true
					result.Direction = models.DirectionBullish
					result.ExhaustedSwing1 = swingLow.Price
					result.ExhaustedSwing1Idx = swingLow.Index
					result.ExhaustedSwing2 = candle.Low
					result.ExhaustedSwing2Idx = i
					result.ExtremeSwingPrice = candle.Low
					result.ExtremeSwingIdx = i
					result.SLPrice = candle.Low

					// POI Zone: The sweep candle itself
					result.POIZoneStartIdx = i
					result.POIZoneEndIdx = i
					result.POIZoneLow = candle.Low
					result.POIZoneHigh = candle.High

					debug(cfg, "Liquidity Sweep (Bullish): VALID sweep found!", map[string]any{
						"bos_idx":        bosCandle.Index,
						"bos_body_low":   bosCandle.BodyLow,
						"sweep_idx":      i,
						"sweep_low":      candle.Low,
						"sweep_high":     candle.High,
						"lower_wick_pct": lowerWickPct,
						"swing_low_idx":  swingLow.Index,
						"swing_low":      swingLow.Price,
					})
				}
			}
		}

		// Move to next swing low (continue iteration)
		currentSwingIdx = swingLow.Index + 1
	}

	if result.HasConfirmation {
		debug(cfg, "✅ Liquidity Sweep (Bullish): CHOCH confirmed with LAST sweep!", map[string]any{
			"sweep_idx": result.ExhaustedSwing2Idx,
			"sweep_low": result.ExhaustedSwing2,
			"poi_low":   result.POIZoneLow,
			"poi_high":  result.POIZoneHigh,
		})
	} else {
		debug(cfg, "Liquidity Sweep (Bullish): no valid sweep found", nil)
	}

	return result
}
