package core

import (
	"github.com/asifr/quant-trading/internal/models"
)

// DetectCHOCHLiquiditySweep detects liquidity sweep pattern (CHOCH Algorithm 2)
// SIMPLE ALGORITHM:
// 1. Use the same BOS chain logic as Algorithm 1
// 2. Take the LAST BOS
// 3. Check if any candle AFTER the last BOS swept it (wick beyond, close back)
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

	// Step 1: Find the LOWEST point (same as Algorithm 1)
	lowestIdx := startIdx
	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
			lowestIdx = i
		}
	}

	debug(cfg, "Liquidity Sweep (Bearish): starting from LOWEST point", map[string]any{
		"lowest_idx": lowestIdx, "lowest_price": lowestLow,
	})

	// Step 2: Find ALL swing highs after lowest point (monotonically increasing)
	type SwingHigh struct {
		Idx   int
		Price float64
	}
	var swingHighs []SwingHigh
	highestSeen := 0.0

	for i := lowestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingHighWithLookback(candles, i, swingLookback) {
			// Only add if it's higher than all previous swing highs (monotonically increasing)
			if candles[i].High > highestSeen {
				swingHighs = append(swingHighs, SwingHigh{Idx: i, Price: candles[i].High})
				highestSeen = candles[i].High
			}
		}
	}

	if len(swingHighs) == 0 {
		debug(cfg, "Liquidity Sweep (Bearish): no swing high found", nil)
		return result
	}

	// Step 3: Find ALL BOS - for each swing high, find candles that CLOSE above it
	// Then find the HIGHEST HIGH reached after the break (the extended BOS level)
	type BOSLevel struct {
		SwingIdx  int
		SwingHigh float64
		BreakIdx  int
		BreakHigh float64 // The HIGHEST high reached after breaking the swing
	}
	var allBOS []BOSLevel

	for swingIdx, swing := range swingHighs {
		// Find the FIRST candle after this swing that closes above it
		breakIdx := -1
		for i := swing.Idx + 1; i < len(candles); i++ {
			if candles[i].Close > swing.Price {
				breakIdx = i
				break
			}
		}

		if breakIdx == -1 {
			continue // No break found for this swing
		}

		// Find the HIGHEST HIGH from the break candle until:
		// - The next swing high in our list, OR
		// - The end of candles
		endIdx := len(candles) - 1
		if swingIdx+1 < len(swingHighs) {
			endIdx = swingHighs[swingIdx+1].Idx
		}

		highestHigh := candles[breakIdx].High
		highestIdx := breakIdx
		for i := breakIdx; i <= endIdx && i < len(candles); i++ {
			if candles[i].High > highestHigh {
				highestHigh = candles[i].High
				highestIdx = i
			}
		}

		allBOS = append(allBOS, BOSLevel{
			SwingIdx:  swing.Idx,
			SwingHigh: swing.Price,
			BreakIdx:  highestIdx, // Use the index of the highest high
			BreakHigh: highestHigh,
		})
	}

	if len(allBOS) == 0 {
		debug(cfg, "Liquidity Sweep (Bearish): no BOS found", nil)
		return result
	}

	// Step 4: Take the LAST BOS (the one with the highest BreakIdx)
	lastBOS := allBOS[0]
	for _, bos := range allBOS {
		if bos.BreakIdx > lastBOS.BreakIdx {
			lastBOS = bos
		}
	}
	sweepLevel := lastBOS.BreakHigh // The level to check for sweep

	debug(cfg, "Liquidity Sweep (Bearish): LAST BOS", map[string]any{
		"bos_idx": lastBOS.BreakIdx, "sweep_level": sweepLevel, "total_bos": len(allBOS),
	})

	// Step 5: Find the MOST RECENT sweep candle AFTER the last BOS
	// Sweep = HIGH > sweepLevel AND CLOSE < sweepLevel
	var lastValidSweep struct {
		idx          int
		candle       models.Candle
		upperWickPct float64
		found        bool
	}

	for i := lastBOS.BreakIdx + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]

		// HIGH must go ABOVE the sweep level
		if candle.High <= sweepLevel {
			continue
		}

		// CLOSE must be BELOW the sweep level (rejection)
		if candle.Close >= sweepLevel {
			continue
		}

		// Check zone touch
		touchesZone := candle.High >= poiLow
		if requireZoneTouch && !touchesZone {
			continue
		}

		// Check wick percentage
		candleRange := candle.High - candle.Low
		if candleRange <= 0 {
			continue
		}
		bodyHigh := candle.Open
		if candle.Close > bodyHigh {
			bodyHigh = candle.Close
		}
		upperWick := candle.High - bodyHigh
		upperWickPct := upperWick / candleRange

		debug(cfg, "Liquidity Sweep (Bearish): checking sweep", map[string]any{
			"idx": i, "high": candle.High, "close": candle.Close,
			"sweep_level": sweepLevel, "wick_pct": upperWickPct,
		})

		if upperWickPct < minWickPct {
			continue
		}

		// Check age
		candlesAgo := currentCandleIdx - i
		if candlesAgo > maxAge {
			continue
		}

		// This is a valid sweep - record it (we want the most recent one)
		lastValidSweep.idx = i
		lastValidSweep.candle = candle
		lastValidSweep.upperWickPct = upperWickPct
		lastValidSweep.found = true
	}

	if !lastValidSweep.found {
		debug(cfg, "Liquidity Sweep (Bearish): no valid sweep found", map[string]any{
			"sweep_level": sweepLevel,
		})
		return result
	}

	// Use the most recent valid sweep
	i := lastValidSweep.idx
	candle := lastValidSweep.candle

	// Valid sweep!
	debug(cfg, "✅ Liquidity Sweep (Bearish): VALID SWEEP!", map[string]any{
		"sweep_idx": i, "sweep_high": candle.High, "sweep_level": sweepLevel,
	})

	// Convert allBOS to models.BOSLevel for output
	var bosLevels []models.BOSLevel
	for _, bos := range allBOS {
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     bos.BreakIdx,
			Price:     bos.SwingHigh,
			BOSPrice:  bos.BreakHigh,
			Timestamp: candles[bos.BreakIdx].Timestamp.Unix(),
		})
	}

	result.HasConfirmation = true
	result.Direction = models.DirectionBearish
	result.ExhaustedSwing1 = sweepLevel
	result.ExhaustedSwing1Idx = lastBOS.BreakIdx
	result.ExhaustedSwing2 = candle.High
	result.ExhaustedSwing2Idx = i
	result.ExtremeSwingPrice = candle.High
	result.ExtremeSwingIdx = i
	result.SLPrice = candle.High
	result.POIZoneStartIdx = i
	result.POIZoneEndIdx = i
	result.POIZoneLow = candle.Low
	result.POIZoneHigh = candle.High
	result.BOSLevels = bosLevels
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

	// Step 1: Find the HIGHEST point (same as Algorithm 1)
	highestIdx := startIdx
	highestHigh := candles[startIdx].High
	for i := startIdx + 1; i < currentCandleIdx; i++ {
		if candles[i].High > highestHigh {
			highestHigh = candles[i].High
			highestIdx = i
		}
	}

	debug(cfg, "Liquidity Sweep (Bullish): starting from HIGHEST point", map[string]any{
		"highest_idx": highestIdx, "highest_price": highestHigh,
	})

	// Step 2: Find ALL swing lows after highest point (monotonically decreasing)
	type SwingLow struct {
		Idx   int
		Price float64
	}
	var swingLows []SwingLow
	lowestSeen := highestHigh // Start with a high value

	for i := highestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingLowWithLookback(candles, i, swingLookback) {
			// Only add if it's lower than all previous swing lows (monotonically decreasing)
			if candles[i].Low < lowestSeen {
				swingLows = append(swingLows, SwingLow{Idx: i, Price: candles[i].Low})
				lowestSeen = candles[i].Low
			}
		}
	}

	if len(swingLows) == 0 {
		debug(cfg, "Liquidity Sweep (Bullish): no swing low found", nil)
		return result
	}

	// Step 3: Find ALL BOS - for each swing low, find candles that CLOSE below it
	// Then find the LOWEST LOW reached after the break (the extended BOS level)
	type BOSLevel struct {
		SwingIdx int
		SwingLow float64
		BreakIdx int
		BreakLow float64 // The LOWEST low reached after breaking the swing
	}
	var allBOS []BOSLevel

	for swingIdx, swing := range swingLows {
		// Find the FIRST candle after this swing that closes below it
		breakIdx := -1
		for i := swing.Idx + 1; i < len(candles); i++ {
			if candles[i].Close < swing.Price {
				breakIdx = i
				break
			}
		}

		if breakIdx == -1 {
			continue // No break found for this swing
		}

		// Find the LOWEST LOW from the break candle until:
		// - The next swing low in our list, OR
		// - The end of candles
		endIdx := len(candles) - 1
		if swingIdx+1 < len(swingLows) {
			endIdx = swingLows[swingIdx+1].Idx
		}

		lowestLow := candles[breakIdx].Low
		lowestIdx := breakIdx
		for i := breakIdx; i <= endIdx && i < len(candles); i++ {
			if candles[i].Low < lowestLow {
				lowestLow = candles[i].Low
				lowestIdx = i
			}
		}

		allBOS = append(allBOS, BOSLevel{
			SwingIdx: swing.Idx,
			SwingLow: swing.Price,
			BreakIdx: lowestIdx, // Use the index of the lowest low
			BreakLow: lowestLow,
		})
	}

	if len(allBOS) == 0 {
		debug(cfg, "Liquidity Sweep (Bullish): no BOS found", nil)
		return result
	}

	// Step 4: Take the LAST BOS (the one with the highest BreakIdx)
	lastBOS := allBOS[0]
	for _, bos := range allBOS {
		if bos.BreakIdx > lastBOS.BreakIdx {
			lastBOS = bos
		}
	}
	sweepLevel := lastBOS.BreakLow // The level to check for sweep

	debug(cfg, "Liquidity Sweep (Bullish): LAST BOS", map[string]any{
		"bos_idx": lastBOS.BreakIdx, "sweep_level": sweepLevel, "total_bos": len(allBOS),
	})

	// Step 5: Find the MOST RECENT sweep candle AFTER the last BOS
	// Sweep = LOW < sweepLevel AND CLOSE > sweepLevel
	var lastValidSweep struct {
		idx          int
		candle       models.Candle
		lowerWickPct float64
		found        bool
	}

	for i := lastBOS.BreakIdx + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]

		// LOW must go BELOW the sweep level
		if candle.Low >= sweepLevel {
			continue
		}

		// CLOSE must be ABOVE the sweep level (rejection)
		if candle.Close <= sweepLevel {
			continue
		}

		// Check zone touch
		touchesZone := candle.Low <= poiHigh
		if requireZoneTouch && !touchesZone {
			continue
		}

		// Check wick percentage
		candleRange := candle.High - candle.Low
		if candleRange <= 0 {
			continue
		}
		bodyLow := candle.Open
		if candle.Close < bodyLow {
			bodyLow = candle.Close
		}
		lowerWick := bodyLow - candle.Low
		lowerWickPct := lowerWick / candleRange

		debug(cfg, "Liquidity Sweep (Bullish): checking sweep", map[string]any{
			"idx": i, "low": candle.Low, "close": candle.Close,
			"sweep_level": sweepLevel, "wick_pct": lowerWickPct,
		})

		if lowerWickPct < minWickPct {
			continue
		}

		// Check age
		candlesAgo := currentCandleIdx - i
		if candlesAgo > maxAge {
			continue
		}

		// This is a valid sweep - record it (we want the most recent one)
		lastValidSweep.idx = i
		lastValidSweep.candle = candle
		lastValidSweep.lowerWickPct = lowerWickPct
		lastValidSweep.found = true
	}

	if !lastValidSweep.found {
		debug(cfg, "Liquidity Sweep (Bullish): no valid sweep found", map[string]any{
			"sweep_level": sweepLevel,
		})
		return result
	}

	// Use the most recent valid sweep
	i := lastValidSweep.idx
	candle := lastValidSweep.candle

	// Valid sweep!
	debug(cfg, "✅ Liquidity Sweep (Bullish): VALID SWEEP!", map[string]any{
		"sweep_idx": i, "sweep_low": candle.Low, "sweep_level": sweepLevel,
	})

	// Convert allBOS to models.BOSLevel for output
	var bosLevels []models.BOSLevel
	for _, bos := range allBOS {
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     bos.BreakIdx,
			Price:     bos.SwingLow,
			BOSPrice:  bos.BreakLow,
			Timestamp: candles[bos.BreakIdx].Timestamp.Unix(),
		})
	}

	result.HasConfirmation = true
	result.Direction = models.DirectionBullish
	result.ExhaustedSwing1 = sweepLevel
	result.ExhaustedSwing1Idx = lastBOS.BreakIdx
	result.ExhaustedSwing2 = candle.Low
	result.ExhaustedSwing2Idx = i
	result.ExtremeSwingPrice = candle.Low
	result.ExtremeSwingIdx = i
	result.SLPrice = candle.Low
	result.POIZoneStartIdx = i
	result.POIZoneEndIdx = i
	result.POIZoneLow = candle.Low
	result.POIZoneHigh = candle.High
	result.BOSLevels = bosLevels
	return result
}
