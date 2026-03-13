package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// DetectCHOCHLiquiditySweep detects liquidity sweep pattern (CHOCH Algorithm 2)
// This follows the same BOS detection as Algorithm 1, but then looks for a liquidity sweep candle.
//
// For Bearish HTF (looking for bearish CHOCH):
// 1. Find swing low, then find BOS candle (closes above swing high)
// 2. Look for subsequent candle with:
//   - Upper wick > 60% of candle range
//   - Wick went ABOVE the BOS candle's body high
//   - But CLOSED BELOW the BOS candle's body high
//     → Liquidity sweep confirmed → CHOCH
//
// For Bullish HTF (looking for bullish CHOCH):
// 1. Find swing high, then find BOS candle (closes below swing low)
// 2. Look for subsequent candle with:
//   - Lower wick > 60% of candle range
//   - Wick went BELOW the BOS candle's body low
//   - But CLOSED ABOVE the BOS candle's body low
//     → Liquidity sweep confirmed → CHOCH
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

	// Minimum wick percentage for liquidity sweep (from config, default 60%)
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

	// Apply max age filter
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
// Looking for: BOS (close above swing high) → subsequent candle sweeps liquidity above BOS but closes below
func detectBearishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBearish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the LOWEST point among all fetched candles (starting point)
	lowestIdx := startIdx
	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
			lowestIdx = i
		}
	}

	// Step 2: Find the first swing high after the lowest point
	var currentSwingHigh *SwingPoint
	for i := lowestIdx + swingLookback; i < currentCandleIdx-swingLookback; i++ {
		if isSwingHighWithLookback(candles, i, swingLookback) {
			currentSwingHigh = &SwingPoint{
				Index: i,
				Price: candles[i].High,
			}
			break
		}
	}

	if currentSwingHigh == nil {
		debug(cfg, "Liquidity Sweep (Bearish): no swing high found after lowest point", map[string]any{
			"lowest_idx": lowestIdx,
		})
		return result
	}

	// Step 3: Find BOS candle (closes above swing high)
	var bosCandle *struct {
		Index    int
		BodyHigh float64
		BodyLow  float64
	}

	for i := currentSwingHigh.Index + 1; i < currentCandleIdx; i++ {
		if candles[i].Close > currentSwingHigh.Price {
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

			debug(cfg, "Liquidity Sweep (Bearish): BOS candle found", map[string]any{
				"bos_idx":        i,
				"bos_body_high":  bodyHigh,
				"bos_body_low":   bodyLow,
				"swing_high":     currentSwingHigh.Price,
				"swing_high_idx": currentSwingHigh.Index,
			})
			break
		}
	}

	if bosCandle == nil {
		debug(cfg, "Liquidity Sweep (Bearish): no BOS candle found", map[string]any{
			"swing_high_idx": currentSwingHigh.Index,
		})
		return result
	}

	// Step 4: Look for liquidity sweep candle after BOS
	// Must have: upper wick > 60%, high > BOS body high, close < BOS body high
	for i := bosCandle.Index + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]
		candleRange := candle.High - candle.Low
		if candleRange == 0 {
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
		// 1. Upper wick > 60% of candle range
		// 2. High went above BOS candle's body high (swept liquidity)
		// 3. Close is below BOS candle's body high (rejection)
		if upperWickPct >= minWickPct && candle.High > bosCandle.BodyHigh && candle.Close < bosCandle.BodyHigh {
			// Check if this is recent enough
			candlesAgo := currentCandleIdx - i
			if candlesAgo > maxAge {
				debug(cfg, "Liquidity Sweep (Bearish): sweep candle too old", map[string]any{
					"sweep_idx":   i,
					"candles_ago": candlesAgo,
					"max_age":     maxAge,
				})
				continue
			}

			debug(cfg, "✅ Liquidity Sweep (Bearish): CHOCH confirmed!", map[string]any{
				"bos_idx":        bosCandle.Index,
				"bos_body_high":  bosCandle.BodyHigh,
				"sweep_idx":      i,
				"sweep_high":     candle.High,
				"sweep_close":    candle.Close,
				"upper_wick_pct": upperWickPct,
				"swing_high_idx": currentSwingHigh.Index,
				"swing_high":     currentSwingHigh.Price,
			})

			result.HasConfirmation = true
			result.Direction = models.DirectionBearish
			result.ExhaustedSwing1 = currentSwingHigh.Price
			result.ExhaustedSwing1Idx = currentSwingHigh.Index
			result.ExhaustedSwing2 = candle.High // The sweep high
			result.ExhaustedSwing2Idx = i
			result.ExtremeSwingPrice = candle.High
			result.ExtremeSwingIdx = i
			result.SLPrice = candle.High // SL above the sweep high

			// POI Zone: 0.618-1 Fibonacci retracement from sweep high to CHOCH low
			// For bearish CHOCH, we expect price to retrace up into this zone before continuing down
			result.POIZoneStartIdx = bosCandle.Index
			result.POIZoneEndIdx = i

			// Calculate full range from BOS to sweep candle
			fullRangeHigh := candle.High // The sweep high (liquidity grab point)
			fullRangeLow := candle.Low
			for k := bosCandle.Index; k <= i; k++ {
				if candles[k].Low < fullRangeLow {
					fullRangeLow = candles[k].Low
				}
			}

			// POI Zone is 0.618-1 Fib retracement (upper portion of the range)
			fullRange := fullRangeHigh - fullRangeLow
			result.POIZoneLow = fullRangeLow + 0.618*fullRange
			result.POIZoneHigh = fullRangeHigh

			return result
		}
	}

	debug(cfg, "Liquidity Sweep (Bearish): no sweep candle found after BOS", map[string]any{
		"bos_idx": bosCandle.Index,
	})

	return result
}

// detectBullishLiquiditySweep detects liquidity sweep for bullish HTF
// Looking for: Price sweeps liquidity below support zone, then reverses up
// 1. Find the LOWEST point (should be near/in support zone)
// 2. Find swing high after that
// 3. Find BOS candle (closes above swing high)
// 4. Look for sweep candle with wick below BOS but closes above
func detectBullishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBullish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the LOWEST point among all fetched candles (starting point)
	// This should be near/touching the support zone
	lowestIdx := startIdx
	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
			lowestIdx = i
		}
	}

	// Step 2: Find the first swing high after the lowest point
	var currentSwingHigh *SwingPoint
	for i := lowestIdx + swingLookback; i < currentCandleIdx-swingLookback; i++ {
		if isSwingHighWithLookback(candles, i, swingLookback) {
			currentSwingHigh = &SwingPoint{
				Index: i,
				Price: candles[i].High,
			}
			break
		}
	}

	if currentSwingHigh == nil {
		debug(cfg, "Liquidity Sweep (Bullish): no swing high found after lowest point", map[string]any{
			"lowest_idx": lowestIdx,
		})
		return result
	}

	// Step 3: Find BOS candle (closes above swing high)
	var bosCandle *struct {
		Index    int
		BodyHigh float64
		BodyLow  float64
	}

	for i := currentSwingHigh.Index + 1; i < currentCandleIdx; i++ {
		if candles[i].Close > currentSwingHigh.Price {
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

			debug(cfg, "Liquidity Sweep (Bullish): BOS candle found", map[string]any{
				"bos_idx":        i,
				"bos_body_high":  bodyHigh,
				"bos_body_low":   bodyLow,
				"swing_high":     currentSwingHigh.Price,
				"swing_high_idx": currentSwingHigh.Index,
			})
			break
		}
	}

	if bosCandle == nil {
		debug(cfg, "Liquidity Sweep (Bullish): no BOS candle found", map[string]any{
			"swing_high_idx": currentSwingHigh.Index,
		})
		return result
	}

	// Step 4: Look for liquidity sweep candle after BOS
	// Must have: lower wick > 60%, low < BOS body low, close > BOS body low
	for i := bosCandle.Index + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]
		candleRange := candle.High - candle.Low
		if candleRange == 0 {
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
		// 1. Lower wick > 60% of candle range
		// 2. Low went below BOS candle's body low (swept liquidity)
		// 3. Close is above BOS candle's body low (rejection)
		if lowerWickPct >= minWickPct && candle.Low < bosCandle.BodyLow && candle.Close > bosCandle.BodyLow {
			// Check if this is recent enough
			candlesAgo := currentCandleIdx - i
			if candlesAgo > maxAge {
				debug(cfg, "Liquidity Sweep (Bullish): sweep candle too old", map[string]any{
					"sweep_idx":   i,
					"candles_ago": candlesAgo,
					"max_age":     maxAge,
				})
				continue
			}

			debug(cfg, "✅ Liquidity Sweep (Bullish): CHOCH confirmed!", map[string]any{
				"bos_idx":        bosCandle.Index,
				"bos_body_low":   bosCandle.BodyLow,
				"sweep_idx":      i,
				"sweep_low":      candle.Low,
				"sweep_close":    candle.Close,
				"lower_wick_pct": lowerWickPct,
				"swing_high_idx": currentSwingHigh.Index,
				"swing_high":     currentSwingHigh.Price,
				"lowest_idx":     lowestIdx,
				"lowest_low":     lowestLow,
			})

			result.HasConfirmation = true
			result.Direction = models.DirectionBullish
			result.ExhaustedSwing1 = lowestLow // The lowest point (should touch support zone)
			result.ExhaustedSwing1Idx = lowestIdx
			result.ExhaustedSwing2 = candle.Low // The sweep low
			result.ExhaustedSwing2Idx = i
			result.ExtremeSwingPrice = lowestLow // Use lowest point for zone validation
			result.ExtremeSwingIdx = lowestIdx
			result.SLPrice = candle.Low // SL below the sweep low

			// POI Zone: 0-0.382 Fibonacci retracement from sweep low to high
			result.POIZoneStartIdx = bosCandle.Index
			result.POIZoneEndIdx = i

			// Calculate full range from BOS to sweep candle
			fullRangeLow := candle.Low
			fullRangeHigh := candle.High
			for k := bosCandle.Index; k <= i; k++ {
				if candles[k].High > fullRangeHigh {
					fullRangeHigh = candles[k].High
				}
				if candles[k].Low < fullRangeLow {
					fullRangeLow = candles[k].Low
				}
			}

			// POI Zone is 0-0.382 Fib retracement (lower portion of the range)
			fullRange := fullRangeHigh - fullRangeLow
			result.POIZoneLow = fullRangeLow
			result.POIZoneHigh = fullRangeLow + 0.382*fullRange

			return result
		}
	}

	debug(cfg, "Liquidity Sweep (Bullish): no sweep candle found after BOS", map[string]any{
		"bos_idx": bosCandle.Index,
	})

	return result
}
