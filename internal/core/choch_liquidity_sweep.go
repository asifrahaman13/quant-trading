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

	// Use LiquiditySweepMinAgeCandles and LiquiditySweepMaxAgeCandles for liquidity sweep age validation
	minAge := cfg.LiquiditySweepMinAgeCandles
	maxAge := cfg.LiquiditySweepMaxAgeCandles

	minWickPct := cfg.CHOCHLiquiditySweepMinWickPct
	if minWickPct <= 0 || minWickPct > 1 {
		minWickPct = 0.40
	}

	switch htfDirection {
	case models.DirectionBearish:
		result = detectBearishLiquiditySweep(candles, startIdx, currentCandleIdx, minAge, maxAge, swingLookback, minWickPct, cfg)
	case models.DirectionBullish:
		result = detectBullishLiquiditySweep(candles, startIdx, currentCandleIdx, minAge, maxAge, swingLookback, minWickPct, cfg)
	}

	return result
}

func detectBearishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, minAge, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBearish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the LOWEST point (same as structure break Algorithm 1)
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

	// Step 2: Find first swing high after lowest point (same as structure break)
	firstSwingIdx := -1
	for i := lowestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingHighWithLookback(candles, i, swingLookback) {
			firstSwingIdx = i
			break
		}
	}

	if firstSwingIdx == -1 {
		debug(cfg, "Liquidity Sweep (Bearish): no swing high found", nil)
		return result
	}

	// Step 3: Build BOS chain using SAME logic as structure break algorithm
	// (close-based extension)
	var allBOS []models.BOSLevelBearish
	var bosLevels []models.BOSLevel
	currentSwingHigh := candles[firstSwingIdx].High
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle CLOSES above swing high - close required for BOS)
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			if candles[i].Close > currentSwingHigh {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Extend the BOS: keep going as long as candles make higher highs (wicks count for extension)
		extendedHigh := candles[bosIdx].High
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].High > candles[extendedIdx].High {
				extendedHigh = candles[i].High
				extendedIdx = i
			} else {
				break
			}
		}

		// BOS Swing Validation: The extended BOS candle must be a valid swing high
		if cfg.CHOCHSwingLookback > 0 {
			if !IsValidSwingHigh(candles, extendedIdx, cfg.CHOCHSwingLookback) {
				debug(cfg, "Liquidity Sweep (Bearish): BOS rejected - not a valid swing high", map[string]any{
					"extended_idx": extendedIdx,
					"lookback":     cfg.CHOCHSwingLookback,
				})
				searchFrom = extendedIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSLevelBearish{
			SwingIdx:   firstSwingIdx,
			SwingHigh:  currentSwingHigh,
			BreakIdx:   extendedIdx,
			BreakHigh:  extendedHigh,
			BreakClose: candles[extendedIdx].Close,
		})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentSwingHigh,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "Liquidity Sweep (Bearish): BOS found", map[string]any{
			"bos_idx": bosIdx, "extended_idx": extendedIdx, "bos_num": len(allBOS),
			"swing_high": currentSwingHigh, "extended_high": extendedHigh,
		})

		// The new swing high to break is the extended high
		currentSwingHigh = extendedHigh
		searchFrom = extendedIdx + 1
	}

	if len(allBOS) == 0 {
		debug(cfg, "Liquidity Sweep (Bearish): no BOS found", nil)
		return result
	}

	// Calculate internal levels between each consecutive BOS pair
	// For bearish structure (bullish BOS chain), internal level is the LOW between BOS candles
	var internalLevels []models.InternalLevel
	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].BreakIdx
		nextIdx := allBOS[i+1].BreakIdx

		// Find internal LOW between this BOS and next BOS (excluding both BOS candles)
		if nextIdx-priorIdx >= 2 {
			internalLow := candles[priorIdx+1].Low
			internalLowIdx := priorIdx + 1
			for j := priorIdx + 1; j < nextIdx; j++ {
				if candles[j].Low < internalLow {
					internalLow = candles[j].Low
					internalLowIdx = j
				}
			}
			internalLevels = append(internalLevels, models.InternalLevel{
				Price:     internalLow,
				Index:     internalLowIdx,
				Timestamp: candles[internalLowIdx].Timestamp.Unix(),
				FromBOS:   i,
				ToBOS:     i + 1,
			})
		}
	}
	_ = internalLevels // TODO: use for future internal level analysis

	// Step 4: Take the LAST BOS
	lastBOS := allBOS[len(allBOS)-1]
	sweepLevel := lastBOS.BreakHigh // The HIGH level to check for sweep
	bosClose := lastBOS.BreakClose  // The CLOSE of the BOS candle for stricter validation

	debug(cfg, "Liquidity Sweep (Bearish): LAST BOS", map[string]any{
		"bos_idx": lastBOS.BreakIdx, "sweep_level": sweepLevel, "bos_close": bosClose, "total_bos": len(allBOS),
	})

	// Step 5: Find the MOST RECENT sweep candle AFTER the last BOS
	// STRICT SWEEP RULE:
	// - HIGH > BOS HIGH (wick swept above)
	// - CLOSE < BOS CLOSE (rejected back below the BOS candle's close)
	var lastValidSweep struct {
		idx    int
		candle models.Candle
		found  bool
	}

	debug(cfg, "Liquidity Sweep (Bearish): checking candles for sweep", map[string]any{
		"from_idx": lastBOS.BreakIdx + 1, "to_idx": currentCandleIdx, "sweep_level": sweepLevel, "bos_close": bosClose,
	})

	for i := lastBOS.BreakIdx + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]

		// HIGH must go ABOVE the BOS HIGH (sweep level)
		if candle.High <= sweepLevel {
			continue
		}

		debug(cfg, "Liquidity Sweep (Bearish): candle HIGH above sweep level", map[string]any{
			"idx": i, "high": candle.High, "close": candle.Close, "sweep_level": sweepLevel, "bos_close": bosClose,
		})

		// STRICT: CLOSE must be BELOW the BOS CLOSE (not just below the high)
		if candle.Close >= bosClose {
			debug(cfg, "Liquidity Sweep (Bearish): REJECTED - close not below BOS close", map[string]any{
				"idx": i, "close": candle.Close, "bos_close": bosClose,
			})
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

		// Check age - sweep must be between minAge and maxAge candles old (range-bound)
		candlesAgo := currentCandleIdx - i
		if candlesAgo < minAge {
			debug(cfg, "Liquidity Sweep (Bearish): REJECTED - sweep too recent", map[string]any{
				"idx": i, "candles_ago": candlesAgo, "min_age": minAge,
			})
			continue
		}
		if candlesAgo > maxAge {
			debug(cfg, "Liquidity Sweep (Bearish): REJECTED - sweep too old", map[string]any{
				"idx": i, "candles_ago": candlesAgo, "max_age": maxAge,
			})
			continue
		}

		// CRITICAL: Sweep candle must be the HIGHEST point from last BOS to current
		// This ensures it's a true liquidity sweep at the extreme
		isHighestPoint := true
		for j := lastBOS.BreakIdx + 1; j <= currentCandleIdx; j++ {
			if j != i && candles[j].High > candle.High {
				isHighestPoint = false
				break
			}
		}
		if !isHighestPoint {
			debug(cfg, "Liquidity Sweep (Bearish): REJECTED - not the highest point", map[string]any{
				"idx": i, "high": candle.High,
			})
			continue
		}

		// This is a valid sweep - record it (we want the most recent one)
		lastValidSweep.idx = i
		lastValidSweep.candle = candle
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

func detectBullishLiquiditySweep(candles CandleSlice, startIdx, currentCandleIdx, minAge, maxAge, swingLookback int, minWickPct float64, cfg models.PatternConfig) models.CHOCHConfirmationResult {
	result := models.CHOCHConfirmationResult{
		HasConfirmation:    false,
		Direction:          models.DirectionBullish,
		ExhaustedSwing1Idx: -1,
		ExhaustedSwing2Idx: -1,
		ExtremeSwingIdx:    -1,
	}

	// Step 1: Find the HIGHEST point (same as structure break Algorithm 1)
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

	// Step 2: Find first swing low after highest point (same as structure break)
	firstSwingIdx := -1
	for i := highestIdx + 1; i < len(candles)-swingLookback; i++ {
		if i < swingLookback {
			continue
		}
		if isSwingLowWithLookback(candles, i, swingLookback) {
			firstSwingIdx = i
			break
		}
	}

	if firstSwingIdx == -1 {
		debug(cfg, "Liquidity Sweep (Bullish): no swing low found", nil)
		return result
	}

	// Step 3: Build BOS chain using SAME logic as structure break algorithm
	// (close-based extension)
	var allBOS []models.BOSLevelBullish
	var bosLevels []models.BOSLevel
	currentSwingLow := candles[firstSwingIdx].Low
	searchFrom := firstSwingIdx + 1

	for {
		// Find next BOS (candle CLOSES below swing low - close required for BOS)
		bosIdx := -1
		for i := searchFrom; i < len(candles); i++ {
			if candles[i].Close < currentSwingLow {
				bosIdx = i
				break
			}
		}

		if bosIdx == -1 {
			break
		}

		// Extend the BOS: keep going as long as candles make lower lows (wicks count for extension)
		extendedLow := candles[bosIdx].Low
		extendedIdx := bosIdx
		for i := bosIdx + 1; i < len(candles); i++ {
			if candles[i].Low < candles[extendedIdx].Low {
				extendedLow = candles[i].Low
				extendedIdx = i
			} else {
				break
			}
		}

		// BOS Swing Validation: The extended BOS candle must be a valid swing low
		if cfg.CHOCHSwingLookback > 0 {
			if !IsValidSwingLow(candles, extendedIdx, cfg.CHOCHSwingLookback) {
				debug(cfg, "Liquidity Sweep (Bullish): BOS rejected - not a valid swing low", map[string]any{
					"extended_idx": extendedIdx,
					"lookback":     cfg.CHOCHSwingLookback,
				})
				searchFrom = extendedIdx + 1
				continue
			}
		}

		allBOS = append(allBOS, models.BOSLevelBullish{
			SwingIdx:   firstSwingIdx,
			SwingLow:   currentSwingLow,
			BreakIdx:   extendedIdx,
			BreakLow:   extendedLow,
			BreakClose: candles[extendedIdx].Close,
		})
		bosLevels = append(bosLevels, models.BOSLevel{
			Index:     extendedIdx,
			Price:     currentSwingLow,
			BOSPrice:  candles[extendedIdx].Close,
			Timestamp: candles[extendedIdx].Timestamp.Unix(),
		})

		debug(cfg, "Liquidity Sweep (Bullish): BOS found", map[string]any{
			"bos_idx": bosIdx, "extended_idx": extendedIdx, "bos_num": len(allBOS),
			"swing_low": currentSwingLow, "extended_low": extendedLow,
		})

		// The new swing low to break is the extended low
		currentSwingLow = extendedLow
		searchFrom = extendedIdx + 1
	}

	if len(allBOS) == 0 {
		debug(cfg, "Liquidity Sweep (Bullish): no BOS found", nil)
		return result
	}

	// Calculate internal levels between each consecutive BOS pair
	// For bullish structure (bearish BOS chain), internal level is the HIGH between BOS candles
	var internalLevels []models.InternalLevel
	for i := 0; i < len(allBOS)-1; i++ {
		priorIdx := allBOS[i].BreakIdx
		nextIdx := allBOS[i+1].BreakIdx

		// Find internal HIGH between this BOS and next BOS (excluding both BOS candles)
		if nextIdx-priorIdx >= 2 {
			internalHigh := candles[priorIdx+1].High
			internalHighIdx := priorIdx + 1
			for j := priorIdx + 1; j < nextIdx; j++ {
				if candles[j].High > internalHigh {
					internalHigh = candles[j].High
					internalHighIdx = j
				}
			}
			internalLevels = append(internalLevels, models.InternalLevel{
				Price:     internalHigh,
				Index:     internalHighIdx,
				Timestamp: candles[internalHighIdx].Timestamp.Unix(),
				FromBOS:   i,
				ToBOS:     i + 1,
			})
		}
	}
	_ = internalLevels // TODO: use for future internal level analysis

	// Step 4: Take the LAST BOS
	lastBOS := allBOS[len(allBOS)-1]
	sweepLevel := lastBOS.BreakLow // The LOW level to check for sweep
	bosClose := lastBOS.BreakClose // The CLOSE of the BOS candle for stricter validation

	debug(cfg, "Liquidity Sweep (Bullish): LAST BOS", map[string]any{
		"bos_idx": lastBOS.BreakIdx, "sweep_level": sweepLevel, "bos_close": bosClose, "total_bos": len(allBOS),
	})

	// Step 5: Find the MOST RECENT sweep candle AFTER the last BOS
	// STRICT SWEEP RULE:
	// - LOW < BOS LOW (wick swept below)
	// - CLOSE > BOS CLOSE (rejected back above the BOS candle's close)
	var lastValidSweep struct {
		idx    int
		candle models.Candle
		found  bool
	}

	for i := lastBOS.BreakIdx + 1; i <= currentCandleIdx; i++ {
		candle := candles[i]

		// LOW must go BELOW the BOS LOW (sweep level)
		if candle.Low >= sweepLevel {
			continue
		}

		// STRICT: CLOSE must be ABOVE the BOS CLOSE (not just above the low)
		if candle.Close <= bosClose {
			debug(cfg, "Liquidity Sweep (Bullish): REJECTED - close not above BOS close", map[string]any{
				"idx": i, "close": candle.Close, "bos_close": bosClose,
			})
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
			"sweep_level": sweepLevel, "bos_close": bosClose, "wick_pct": lowerWickPct,
		})

		if lowerWickPct < minWickPct {
			continue
		}

		// Check age - sweep must be between minAge and maxAge candles old (range-bound)
		candlesAgo := currentCandleIdx - i
		if candlesAgo < minAge {
			debug(cfg, "Liquidity Sweep (Bullish): REJECTED - sweep too recent", map[string]any{
				"idx": i, "candles_ago": candlesAgo, "min_age": minAge,
			})
			continue
		}
		if candlesAgo > maxAge {
			debug(cfg, "Liquidity Sweep (Bullish): REJECTED - sweep too old", map[string]any{
				"idx": i, "candles_ago": candlesAgo, "max_age": maxAge,
			})
			continue
		}

		// CRITICAL: Sweep candle must be the LOWEST point from last BOS to current
		// This ensures it's a true liquidity sweep at the extreme
		isLowestPoint := true
		for j := lastBOS.BreakIdx + 1; j <= currentCandleIdx; j++ {
			if j != i && candles[j].Low < candle.Low {
				isLowestPoint = false
				break
			}
		}
		if !isLowestPoint {
			debug(cfg, "Liquidity Sweep (Bullish): REJECTED - not the lowest point", map[string]any{
				"idx": i, "low": candle.Low,
			})
			continue
		}

		// This is a valid sweep - record it (we want the most recent one)
		lastValidSweep.idx = i
		lastValidSweep.candle = candle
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
