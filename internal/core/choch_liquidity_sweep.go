package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// DetectCHOCHLiquiditySweep detects liquidity sweep pattern (CHOCH Algorithm 2)
// ALGORITHM:
// 1. Keep finding ALL BOS (candle CLOSES above swing high for bearish)
// 2. Take the LAST BOS
// 3. Find sweep candle that:
//   - Wick goes ABOVE the BOS candle's HIGH (for bearish) / BELOW BOS LOW (for bullish)
//   - Closes BELOW the BOS HIGH (for bearish) / ABOVE BOS LOW (for bullish)
//   - Has significant wick (>= min_wick_pct)
//   - Touches the HTF liquidation zone
func DetectCHOCHLiquiditySweep(candles CandleSlice, htfDirection string, cfg models.PatternConfig, poiLow, poiHigh float64) models.CHOCHConfirmationResult {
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

	lookbackCandles := len(candles)
	if cfg.CHOCHAnalysisCandles > 0 && lookbackCandles > cfg.CHOCHAnalysisCandles {
		lookbackCandles = cfg.CHOCHAnalysisCandles
	}
	startIdx := len(candles) - lookbackCandles
	if startIdx < 0 {
		startIdx = 0
	}
	currentCandleIdx := len(candles) - 1

	maxAge := cfg.CHOCHMaxAgeCandles
	if maxAge <= 0 {
		maxAge = 100
	}

	minWickPct := cfg.CHOCHLiquiditySweepMinWickPct
	if minWickPct <= 0 || minWickPct > 1 {
		minWickPct = 0.40
	}

	requireZoneTouch := cfg.CHOCHRequireLiquidationZoneTouch && poiHigh > poiLow

	switch htfDirection {
	case models.DirectionBearish:
		result = detectBearishLiquiditySweep(candles, startIdx, currentCandleIdx, maxAge, swingLookback, minWickPct, cfg, poiLow, poiHigh, requireZoneTouch)
	case models.DirectionBullish:
		result = detectBullishLiquiditySweep(candles, startIdx, currentCandleIdx, maxAge, swingLookback, minWickPct, cfg, poiLow, poiHigh, requireZoneTouch)
	}

	return result
}

func detectBearishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig, poiLow, poiHigh float64, requireZoneTouch bool) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBearish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the LOWEST point
	lowestIdx := startIdx
	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
			lowestIdx = i
		}
	}

	debug(cfg, "Liquidity Sweep (Bearish): starting from LOWEST point", map[string]any{
		"lowest_idx": lowestIdx, "lowest_price": lowestLow, "zone_low": poiLow, "zone_high": poiHigh,
	})

	// Step 2: Find first swing high
	var firstSwingHigh *SwingPoint
	for i := lowestIdx + 1; i < currentCandleIdx-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingHighWithLookback(candles, i, swingLookback) {
			firstSwingHigh = &SwingPoint{Index: i, Price: candles[i].High}
			break
		}
	}

	if firstSwingHigh == nil {
		return result
	}

	// Step 3: Find ALL BOS and keep the LAST one that's recent enough
	type BOSInfo struct {
		Idx      int
		High     float64
		Low      float64
		Close    float64
		SwingIdx int
	}
	var lastBOS *BOSInfo

	currentSwingHigh := firstSwingHigh

	for currentSwingHigh.Index < currentCandleIdx-1 {
		// Find candle that CLOSES above current swing high (BOS)
		bosIdx := -1
		for i := currentSwingHigh.Index + 1; i < currentCandleIdx; i++ {
			if candles[i].Close > currentSwingHigh.Price {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		bosCandle := candles[bosIdx]
		candlesAgo := currentCandleIdx - bosIdx

		debug(cfg, "Liquidity Sweep (Bearish): found BOS", map[string]any{
			"bos_idx": bosIdx, "bos_high": bosCandle.High, "bos_close": bosCandle.Close, "candles_ago": candlesAgo,
		})

		// Track this BOS if it's recent enough
		if candlesAgo <= maxAge {
			lastBOS = &BOSInfo{
				Idx:      bosIdx,
				High:     bosCandle.High,
				Low:      bosCandle.Low,
				Close:    bosCandle.Close,
				SwingIdx: currentSwingHigh.Index,
			}
		}

		// Move to next swing high
		var nextSwingHigh *SwingPoint
		for i := bosIdx + 1; i < currentCandleIdx-swingLookback; i++ {
			if isSwingHighWithLookback(candles, i, swingLookback) {
				nextSwingHigh = &SwingPoint{Index: i, Price: candles[i].High}
				break
			}
		}
		if nextSwingHigh == nil {
			currentSwingHigh = &SwingPoint{Index: bosIdx, Price: bosCandle.High}
		} else {
			currentSwingHigh = nextSwingHigh
		}
	}

	if lastBOS == nil {
		debug(cfg, "Liquidity Sweep (Bearish): no valid BOS found", nil)
		return result
	}

	debug(cfg, "Liquidity Sweep (Bearish): LAST BOS", map[string]any{
		"bos_idx": lastBOS.Idx, "bos_high": lastBOS.High, "bos_close": lastBOS.Close,
	})

	// Step 4: Find the HIGHEST point from BOS to current (sweep must be this point)
	highestAfterBOS := lastBOS.High
	highestAfterBOSIdx := lastBOS.Idx
	for i := lastBOS.Idx + 1; i <= currentCandleIdx; i++ {
		if candles[i].High > highestAfterBOS {
			highestAfterBOS = candles[i].High
			highestAfterBOSIdx = i
		}
	}

	debug(cfg, "Liquidity Sweep (Bearish): highest point after BOS", map[string]any{
		"highest_idx": highestAfterBOSIdx, "highest_high": highestAfterBOS,
	})

	// Step 5: Find sweep candle AFTER the last BOS
	// Sweep candle must:
	// - Have HIGH ABOVE the BOS HIGH (wick swept above)
	// - Close BELOW the BOS HIGH (rejected back down)
	// - Touch the HTF zone
	// - Have significant upper wick
	// - BE THE HIGHEST POINT from BOS to current
	for i := lastBOS.Idx + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]

		// Must be the HIGHEST point
		if candle.High < highestAfterBOS {
			continue
		}

		// Wick must go ABOVE the BOS HIGH
		if candle.High <= lastBOS.High {
			continue
		}

		// Must CLOSE BELOW the BOS HIGH
		if candle.Close >= lastBOS.High {
			continue
		}

		// Check if HIGH penetrates the zone (can go through to other side)
		touchesZone := candle.High >= poiLow
		if requireZoneTouch && !touchesZone {
			continue
		}

		// Check wick percentage
		candleRange := candle.High - candle.Low
		if candleRange <= 0 {
			continue
		}

		candleBodyHigh := candle.Open
		if candle.Close > candleBodyHigh {
			candleBodyHigh = candle.Close
		}
		upperWick := candle.High - candleBodyHigh
		upperWickPct := upperWick / candleRange

		debug(cfg, "Liquidity Sweep (Bearish): checking sweep", map[string]any{
			"candle_idx": i, "candle_high": candle.High, "candle_close": candle.Close,
			"bos_high": lastBOS.High, "touches_zone": touchesZone, "upper_wick_pct": upperWickPct,
		})

		if upperWickPct < minWickPct {
			continue
		}

		// Valid sweep found!
		debug(cfg, "✅ Liquidity Sweep (Bearish): VALID SWEEP!", map[string]any{
			"bos_idx": lastBOS.Idx, "bos_high": lastBOS.High,
			"sweep_idx": i, "sweep_high": candle.High, "sweep_close": candle.Close, "wick_pct": upperWickPct,
		})

		result.HasConfirmation = true
		result.Direction = models.DirectionBearish
		result.ExhaustedSwing1 = lastBOS.High
		result.ExhaustedSwing1Idx = lastBOS.Idx
		result.ExhaustedSwing2 = candle.High
		result.ExhaustedSwing2Idx = i
		result.ExtremeSwingPrice = candle.High
		result.ExtremeSwingIdx = i
		result.SLPrice = candle.High
		result.POIZoneStartIdx = i
		result.POIZoneEndIdx = i
		result.POIZoneLow = candle.Low
		result.POIZoneHigh = candle.High

		return result
	}

	debug(cfg, "Liquidity Sweep (Bearish): no valid sweep found after last BOS", map[string]any{
		"bos_idx": lastBOS.Idx, "bos_high": lastBOS.High,
	})
	return result
}

func detectBullishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig, poiLow, poiHigh float64, requireZoneTouch bool) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBullish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the HIGHEST point
	highestIdx := startIdx
	highestHigh := candles[startIdx].High
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].High > highestHigh {
			highestHigh = candles[i].High
			highestIdx = i
		}
	}

	debug(cfg, "Liquidity Sweep (Bullish): starting from HIGHEST point", map[string]any{
		"highest_idx": highestIdx, "highest_price": highestHigh, "zone_low": poiLow, "zone_high": poiHigh,
	})

	// Step 2: Find first swing low
	var firstSwingLow *SwingPoint
	for i := highestIdx + 1; i < currentCandleIdx-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingLowWithLookback(candles, i, swingLookback) {
			firstSwingLow = &SwingPoint{Index: i, Price: candles[i].Low}
			break
		}
	}

	if firstSwingLow == nil {
		return result
	}

	// Step 3: Find ALL BOS and keep the LAST one that's recent enough
	type BOSInfo struct {
		Idx      int
		High     float64
		Low      float64
		Close    float64
		SwingIdx int
	}
	var lastBOS *BOSInfo

	currentSwingLow := firstSwingLow

	for currentSwingLow.Index < currentCandleIdx-1 {
		// Find candle that CLOSES below current swing low (BOS)
		bosIdx := -1
		for i := currentSwingLow.Index + 1; i < currentCandleIdx; i++ {
			if candles[i].Close < currentSwingLow.Price {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		bosCandle := candles[bosIdx]
		candlesAgo := currentCandleIdx - bosIdx

		debug(cfg, "Liquidity Sweep (Bullish): found BOS", map[string]any{
			"bos_idx": bosIdx, "bos_low": bosCandle.Low, "bos_close": bosCandle.Close, "candles_ago": candlesAgo,
		})

		// Track this BOS if it's recent enough
		if candlesAgo <= maxAge {
			lastBOS = &BOSInfo{
				Idx:      bosIdx,
				High:     bosCandle.High,
				Low:      bosCandle.Low,
				Close:    bosCandle.Close,
				SwingIdx: currentSwingLow.Index,
			}
		}

		// Move to next swing low
		var nextSwingLow *SwingPoint
		for i := bosIdx + 1; i < currentCandleIdx-swingLookback; i++ {
			if isSwingLowWithLookback(candles, i, swingLookback) {
				nextSwingLow = &SwingPoint{Index: i, Price: candles[i].Low}
				break
			}
		}
		if nextSwingLow == nil {
			currentSwingLow = &SwingPoint{Index: bosIdx, Price: bosCandle.Low}
		} else {
			currentSwingLow = nextSwingLow
		}
	}

	if lastBOS == nil {
		debug(cfg, "Liquidity Sweep (Bullish): no valid BOS found", nil)
		return result
	}

	debug(cfg, "Liquidity Sweep (Bullish): LAST BOS", map[string]any{
		"bos_idx": lastBOS.Idx, "bos_low": lastBOS.Low, "bos_close": lastBOS.Close,
	})

	// Step 4: Find the LOWEST point from BOS to current (sweep must be this point)
	lowestAfterBOS := lastBOS.Low
	lowestAfterBOSIdx := lastBOS.Idx
	for i := lastBOS.Idx + 1; i <= currentCandleIdx; i++ {
		if candles[i].Low < lowestAfterBOS {
			lowestAfterBOS = candles[i].Low
			lowestAfterBOSIdx = i
		}
	}

	debug(cfg, "Liquidity Sweep (Bullish): lowest point after BOS", map[string]any{
		"lowest_idx": lowestAfterBOSIdx, "lowest_low": lowestAfterBOS,
	})

	// Step 5: Find sweep candle AFTER the last BOS
	// Sweep candle must:
	// - Have LOW BELOW the BOS LOW (wick swept below)
	// - Close ABOVE the BOS LOW (rejected back up)
	// - Touch the HTF zone
	// - Have significant lower wick
	// - BE THE LOWEST POINT from BOS to current
	for i := lastBOS.Idx + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]

		// Must be the LOWEST point
		if candle.Low > lowestAfterBOS {
			continue
		}

		// Wick must go BELOW the BOS LOW
		if candle.Low >= lastBOS.Low {
			continue
		}

		// Must CLOSE ABOVE the BOS LOW
		if candle.Close <= lastBOS.Low {
			continue
		}

		// Check if LOW penetrates the zone (can go through to other side)
		touchesZone := candle.Low <= poiHigh
		if requireZoneTouch && !touchesZone {
			continue
		}

		// Check wick percentage
		candleRange := candle.High - candle.Low
		if candleRange <= 0 {
			continue
		}

		candleBodyLow := candle.Open
		if candle.Close < candleBodyLow {
			candleBodyLow = candle.Close
		}
		lowerWick := candleBodyLow - candle.Low
		lowerWickPct := lowerWick / candleRange

		debug(cfg, "Liquidity Sweep (Bullish): checking sweep", map[string]any{
			"candle_idx": i, "candle_low": candle.Low, "candle_close": candle.Close,
			"bos_low": lastBOS.Low, "touches_zone": touchesZone, "lower_wick_pct": lowerWickPct,
		})

		if lowerWickPct < minWickPct {
			continue
		}

		// Valid sweep found!
		debug(cfg, "✅ Liquidity Sweep (Bullish): VALID SWEEP!", map[string]any{
			"bos_idx": lastBOS.Idx, "bos_low": lastBOS.Low,
			"sweep_idx": i, "sweep_low": candle.Low, "sweep_close": candle.Close, "wick_pct": lowerWickPct,
		})

		result.HasConfirmation = true
		result.Direction = models.DirectionBullish
		result.ExhaustedSwing1 = lastBOS.Low
		result.ExhaustedSwing1Idx = lastBOS.Idx
		result.ExhaustedSwing2 = candle.Low
		result.ExhaustedSwing2Idx = i
		result.ExtremeSwingPrice = candle.Low
		result.ExtremeSwingIdx = i
		result.SLPrice = candle.Low
		result.POIZoneStartIdx = i
		result.POIZoneEndIdx = i
		result.POIZoneLow = candle.Low
		result.POIZoneHigh = candle.High

		return result
	}

	debug(cfg, "Liquidity Sweep (Bullish): no valid sweep found after last BOS", map[string]any{
		"bos_idx": lastBOS.Idx, "bos_low": lastBOS.Low,
	})
	return result
}
