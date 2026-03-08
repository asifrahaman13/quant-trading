package core

import (
	"math"

	"github.com/asifr/quant-trading/internal/models"
)

// SwingPoint is an alias for models.SwingPoint.
// This alias is kept because SwingPoint is used extensively throughout the core package.
type SwingPoint = models.SwingPoint

// DefaultSwingConfig returns the default swing detection configuration.
func DefaultSwingConfig() models.SwingConfig {
	return models.SwingConfig{
		Lookback:                  3,
		FilterManipulation:        true,
		ManipulationWickThreshold: 0.65,
		ManipulationATRMultiplier: 3.0,
	}
}

// FindSwingPoints detects swing highs and swing lows in the candle data.
// A swing high is a candle whose high is greater than all candles within lookback on both sides.
// A swing low is a candle whose low is less than all candles within lookback on both sides.
// Optional ATR validation: requires price movement of ATRSwingMultiplier * ATR from swing candle.
func FindSwingPoints(candles CandleSlice, cfg models.SwingConfig) (swingHighs, swingLows []SwingPoint) {
	n := len(candles)

	// Need at least lookback*2 + 1 candles for swing detection
	minCandles := cfg.Lookback*2 + 1
	if n < minCandles {
		return nil, nil
	}

	// Calculate ATR for manipulation detection and/or swing validation
	var atr []float64
	if cfg.FilterManipulation || cfg.ATRSwingValidation {
		atrPeriod := cfg.ATRSwingPeriod
		if atrPeriod <= 0 {
			atrPeriod = 14 // Default ATR period for manipulation detection
		}
		atr = CalculateATR(candles, atrPeriod)
	}

	// Pre-compute effective highs and lows for all candles
	effectiveHighs := make([]float64, n)
	effectiveLows := make([]float64, n)

	for i := 0; i < n; i++ {
		candle := &candles[i]
		if cfg.FilterManipulation && atr != nil && !math.IsNaN(atr[i]) {
			effectiveHighs[i], effectiveLows[i] = GetEffectiveHighLow(
				candle,
				atr[i],
				cfg.ManipulationWickThreshold,
				cfg.ManipulationATRMultiplier,
			)
		} else {
			effectiveHighs[i] = candle.High
			effectiveLows[i] = candle.Low
		}
	}

	// ATR swing multiplier from config (no default - must be configured)
	atrSwingMult := cfg.ATRSwingMultiplier

	// Find swing points
	for i := cfg.Lookback; i < n-cfg.Lookback; i++ {
		currentHigh := effectiveHighs[i]
		currentLow := effectiveLows[i]
		currentATR := 0.0
		if atr != nil && i < len(atr) && !math.IsNaN(atr[i]) {
			currentATR = atr[i]
		}

		// Check for swing high
		// A swing high is the highest point in the lookback window
		// If equal highs exist, the FIRST one (leftmost) in the window is the swing high
		isSwingHigh := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 {
				neighborHigh := effectiveHighs[i+j]
				// Fail if neighbor is strictly higher, OR if neighbor is equal but comes before (j < 0)
				if neighborHigh > currentHigh || (neighborHigh == currentHigh && j < 0) {
					isSwingHigh = false
					break
				}
			}
		}

		// ATR validation for swing high: check price movement on both sides
		if isSwingHigh && cfg.ATRSwingValidation && currentATR > 0 {
			requiredMove := currentATR * atrSwingMult
			swingCandleLow := candles[i].Low

			// Check left side: find lowest low in lookback range to the left
			leftLowest := swingCandleLow
			for j := i - cfg.Lookback; j < i; j++ {
				if candles[j].Low < leftLowest {
					leftLowest = candles[j].Low
				}
			}
			leftMove := currentHigh - leftLowest

			// Check right side: find lowest low in lookback range to the right
			rightLowest := swingCandleLow
			for j := i + 1; j <= i+cfg.Lookback; j++ {
				if candles[j].Low < rightLowest {
					rightLowest = candles[j].Low
				}
			}
			rightMove := currentHigh - rightLowest

			// Both sides must have at least requiredMove
			if leftMove < requiredMove || rightMove < requiredMove {
				isSwingHigh = false
			}
		}

		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{Index: i, Price: currentHigh})
		}

		// Check for swing low
		// A swing low is the lowest point in the lookback window
		// If equal lows exist, the FIRST one (leftmost) in the window is the swing low
		isSwingLow := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 {
				neighborLow := effectiveLows[i+j]
				// Fail if neighbor is strictly lower, OR if neighbor is equal but comes before (j < 0)
				if neighborLow < currentLow || (neighborLow == currentLow && j < 0) {
					isSwingLow = false
					break
				}
			}
		}

		// ATR validation for swing low: check price movement on both sides
		if isSwingLow && cfg.ATRSwingValidation && currentATR > 0 {
			requiredMove := currentATR * atrSwingMult
			swingCandleHigh := candles[i].High

			// Check left side: find highest high in lookback range to the left
			leftHighest := swingCandleHigh
			for j := i - cfg.Lookback; j < i; j++ {
				if candles[j].High > leftHighest {
					leftHighest = candles[j].High
				}
			}
			leftMove := leftHighest - currentLow

			// Check right side: find highest high in lookback range to the right
			rightHighest := swingCandleHigh
			for j := i + 1; j <= i+cfg.Lookback; j++ {
				if candles[j].High > rightHighest {
					rightHighest = candles[j].High
				}
			}
			rightMove := rightHighest - currentLow

			// Both sides must have at least requiredMove
			if leftMove < requiredMove || rightMove < requiredMove {
				isSwingLow = false
			}
		}

		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{Index: i, Price: currentLow})
		}
	}

	return swingHighs, swingLows
}

// FindSwingPointsSimple finds swing points without ATR filtering or manipulation detection.
// This is a simpler version for cases where filtering is not needed.
// Uses strict comparison: equal values do NOT qualify as swing points.
func FindSwingPointsSimple(candles CandleSlice, lookback int) (swingHighs, swingLows []SwingPoint) {
	n := len(candles)
	if n < lookback*2+1 {
		return nil, nil
	}

	for i := lookback; i < n-lookback; i++ {
		currentHigh := candles[i].High
		currentLow := candles[i].Low

		// Check for swing high (must be strictly higher than all neighbors)
		isSwingHigh := true
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && candles[j].High >= currentHigh {
				isSwingHigh = false
				break
			}
		}
		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{Index: i, Price: currentHigh, Type: "high"})
		}

		// Check for swing low (must be strictly lower than all neighbors)
		isSwingLow := true
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && candles[j].Low <= currentLow {
				isSwingLow = false
				break
			}
		}
		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{Index: i, Price: currentLow, Type: "low"})
		}
	}

	return swingHighs, swingLows
}

// FindSwingPointsInRange finds swing points within a specific index range.
// startIdx and endIdx define the search range (inclusive start, exclusive end).
func FindSwingPointsInRange(candles CandleSlice, startIdx, endIdx, lookback int) (swingHighs, swingLows []SwingPoint) {
	n := len(candles)
	if n < lookback*2+1 || startIdx < 0 || endIdx > n {
		return nil, nil
	}

	// Adjust search bounds to ensure we have enough lookback on both sides
	searchStart := startIdx + lookback
	if searchStart < lookback {
		searchStart = lookback
	}
	searchEnd := endIdx - lookback
	if searchEnd > n-lookback {
		searchEnd = n - lookback
	}

	for i := searchStart; i < searchEnd; i++ {
		currentHigh := candles[i].High
		currentLow := candles[i].Low

		// Check for swing high
		isSwingHigh := true
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && candles[j].High >= currentHigh {
				isSwingHigh = false
				break
			}
		}
		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{Index: i, Price: currentHigh, Type: "high"})
		}

		// Check for swing low
		isSwingLow := true
		for j := i - lookback; j <= i+lookback; j++ {
			if j != i && candles[j].Low <= currentLow {
				isSwingLow = false
				break
			}
		}
		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{Index: i, Price: currentLow, Type: "low"})
		}
	}

	return swingHighs, swingLows
}

// IsSwingHigh checks if a specific candle index is a swing high.
// Returns true if the candle's high is greater than or equal to all neighbors within lookback.
func IsSwingHigh(candles CandleSlice, idx, lookback int) bool {
	n := len(candles)
	if idx < lookback || idx >= n-lookback {
		return false
	}

	currentHigh := candles[idx].High
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx && candles[j].High > currentHigh {
			return false
		}
	}
	return true
}

// IsSwingHighStrict checks if a specific candle index is a swing high (strict comparison).
// Returns true only if the candle's high is strictly greater than all neighbors.
func IsSwingHighStrict(candles CandleSlice, idx, lookback int) bool {
	n := len(candles)
	if idx < lookback || idx >= n-lookback {
		return false
	}

	currentHigh := candles[idx].High
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx && candles[j].High >= currentHigh {
			return false
		}
	}
	return true
}

// IsSwingLow checks if a specific candle index is a swing low.
// Returns true if the candle's low is less than or equal to all neighbors within lookback.
func IsSwingLow(candles CandleSlice, idx, lookback int) bool {
	n := len(candles)
	if idx < lookback || idx >= n-lookback {
		return false
	}

	currentLow := candles[idx].Low
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx && candles[j].Low < currentLow {
			return false
		}
	}
	return true
}

// IsSwingLowStrict checks if a specific candle index is a swing low (strict comparison).
// Returns true only if the candle's low is strictly less than all neighbors.
func IsSwingLowStrict(candles CandleSlice, idx, lookback int) bool {
	n := len(candles)
	if idx < lookback || idx >= n-lookback {
		return false
	}

	currentLow := candles[idx].Low
	for j := idx - lookback; j <= idx+lookback; j++ {
		if j != idx && candles[j].Low <= currentLow {
			return false
		}
	}
	return true
}

// FindHighestSwingHigh finds the highest swing high within a range.
// Returns the swing point and true if found, or empty swing point and false if not found.
func FindHighestSwingHigh(candles CandleSlice, startIdx, endIdx, lookback int) (SwingPoint, bool) {
	var highest SwingPoint
	var found bool

	searchStart := startIdx + lookback
	if searchStart < lookback {
		searchStart = lookback
	}
	searchEnd := endIdx - lookback
	if searchEnd > len(candles)-lookback {
		searchEnd = len(candles) - lookback
	}

	for i := searchStart; i < searchEnd; i++ {
		if IsSwingHigh(candles, i, lookback) {
			if !found || candles[i].High > highest.Price {
				highest = SwingPoint{Index: i, Price: candles[i].High, Type: "high"}
				found = true
			}
		}
	}

	return highest, found
}

// FindLowestSwingLow finds the lowest swing low within a range.
// Returns the swing point and true if found, or empty swing point and false if not found.
func FindLowestSwingLow(candles CandleSlice, startIdx, endIdx, lookback int) (SwingPoint, bool) {
	var lowest SwingPoint
	var found bool

	searchStart := startIdx + lookback
	if searchStart < lookback {
		searchStart = lookback
	}
	searchEnd := endIdx - lookback
	if searchEnd > len(candles)-lookback {
		searchEnd = len(candles) - lookback
	}

	for i := searchStart; i < searchEnd; i++ {
		if IsSwingLow(candles, i, lookback) {
			if !found || candles[i].Low < lowest.Price {
				lowest = SwingPoint{Index: i, Price: candles[i].Low, Type: "low"}
				found = true
			}
		}
	}

	return lowest, found
}

// FindFirstSwingHighBefore finds the first swing high before a given index (searching backwards).
func FindFirstSwingHighBefore(candles CandleSlice, beforeIdx, lookback int) (SwingPoint, bool) {
	for i := beforeIdx - 1; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingHigh(candles, i, lookback) {
			return SwingPoint{Index: i, Price: candles[i].High, Type: "high"}, true
		}
	}
	return SwingPoint{}, false
}

// FindFirstSwingLowBefore finds the first swing low before a given index (searching backwards).
func FindFirstSwingLowBefore(candles CandleSlice, beforeIdx, lookback int) (SwingPoint, bool) {
	for i := beforeIdx - 1; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingLow(candles, i, lookback) {
			return SwingPoint{Index: i, Price: candles[i].Low, Type: "low"}, true
		}
	}
	return SwingPoint{}, false
}

// FindLatestSwingHighBeforeOrAt finds the most recent swing high at or before the given index.
func FindLatestSwingHighBeforeOrAt(candles CandleSlice, beforeOrAtIdx, lookback int) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingHigh(candles, i, lookback) {
			return SwingPoint{Index: i, Price: candles[i].High, Type: "high"}, true
		}
	}
	return SwingPoint{}, false
}

// FindLatestSwingLowBeforeOrAt finds the most recent swing low at or before the given index.
func FindLatestSwingLowBeforeOrAt(candles CandleSlice, beforeOrAtIdx, lookback int) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingLow(candles, i, lookback) {
			return SwingPoint{Index: i, Price: candles[i].Low, Type: "low"}, true
		}
	}
	return SwingPoint{}, false
}

// FindLatestValidSwingLowForSL finds the most recent swing low that is BELOW the entry price.
// This ensures the SL is valid for a long position (SL must be below entry).
func FindLatestValidSwingLowForSL(candles CandleSlice, beforeOrAtIdx, lookback int, entryPrice float64) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingLow(candles, i, lookback) {
			swingPrice := candles[i].Low
			if swingPrice < entryPrice {
				return SwingPoint{Index: i, Price: swingPrice, Type: "low"}, true
			}
		}
	}
	return SwingPoint{}, false
}

// FindLatestValidSwingHighForSL finds the most recent swing high that is ABOVE the entry price.
// This ensures the SL is valid for a short position (SL must be above entry).
func FindLatestValidSwingHighForSL(candles CandleSlice, beforeOrAtIdx, lookback int, entryPrice float64) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingHigh(candles, i, lookback) {
			swingPrice := candles[i].High
			if swingPrice > entryPrice {
				return SwingPoint{Index: i, Price: swingPrice, Type: "high"}, true
			}
		}
	}
	return SwingPoint{}, false
}

// FindSwingLowInRange finds the lowest low price within a range (not necessarily a swing point).
// Used for FVG stop loss calculation.
func FindSwingLowInRange(candles CandleSlice, startIdx, endIdx int) float64 {
	if startIdx < 0 {
		startIdx = 0
	}
	if endIdx > len(candles) {
		endIdx = len(candles)
	}
	if startIdx >= endIdx {
		return 0
	}

	lowestLow := candles[startIdx].Low
	for i := startIdx + 1; i < endIdx; i++ {
		if candles[i].Low < lowestLow {
			lowestLow = candles[i].Low
		}
	}
	return lowestLow
}

// FindSwingHighInRange finds the highest high price within a range (not necessarily a swing point).
// Used for FVG stop loss calculation.
func FindSwingHighInRange(candles CandleSlice, startIdx, endIdx int) float64 {
	if startIdx < 0 {
		startIdx = 0
	}
	if endIdx > len(candles) {
		endIdx = len(candles)
	}
	if startIdx >= endIdx {
		return 0
	}

	highestHigh := candles[startIdx].High
	for i := startIdx + 1; i < endIdx; i++ {
		if candles[i].High > highestHigh {
			highestHigh = candles[i].High
		}
	}
	return highestHigh
}

// ApplyBullishCriteria filters swings for bullish market structure.
// Bullish highs: Higher Highs - start from lowest high, each subsequent must be higher.
// Bullish lows: must not be broken (closed below) by any subsequent candle.
func ApplyBullishCriteria(candles CandleSlice, swingHighs, swingLows []SwingPoint) (bullishHighs, bullishLows []SwingPoint) {
	// Filter swing highs: Higher Highs starting from the lowest high
	if len(swingHighs) > 0 {
		// Find the lowest high as starting point
		lowestIdx := 0
		for i := 1; i < len(swingHighs); i++ {
			if swingHighs[i].Price < swingHighs[lowestIdx].Price {
				lowestIdx = i
			}
		}

		// Start from lowest high and build HH sequence
		bullishHighs = append(bullishHighs, swingHighs[lowestIdx])
		lastPrice := swingHighs[lowestIdx].Price

		for i := lowestIdx + 1; i < len(swingHighs); i++ {
			if swingHighs[i].Price > lastPrice {
				bullishHighs = append(bullishHighs, swingHighs[i])
				lastPrice = swingHighs[i].Price
			}
		}
	}

	// Filter swing lows: must not be broken (closed below) by subsequent candles
	for _, sl := range swingLows {
		unbroken := true
		for checkIdx := sl.Index + 1; checkIdx < len(candles); checkIdx++ {
			// Use Close instead of Low - a break requires closing below the level
			if candles[checkIdx].Close < sl.Price {
				unbroken = false
				break
			}
		}
		if unbroken {
			bullishLows = append(bullishLows, sl)
		}
	}

	return bullishHighs, bullishLows
}

// ApplyBearishCriteria filters swings for bearish market structure.
// Bearish highs: must not be broken (closed above) by any subsequent candle.
// Bearish lows: Lower Lows - start from highest low, each subsequent must be lower.
func ApplyBearishCriteria(candles CandleSlice, swingHighs, swingLows []SwingPoint) (bearishHighs, bearishLows []SwingPoint) {
	// Filter swing highs: must not be broken (closed above) by subsequent candles
	for _, sh := range swingHighs {
		unbroken := true
		for checkIdx := sh.Index + 1; checkIdx < len(candles); checkIdx++ {
			// Use Close instead of High - a break requires closing above the level
			if candles[checkIdx].Close > sh.Price {
				unbroken = false
				break
			}
		}
		if unbroken {
			bearishHighs = append(bearishHighs, sh)
		}
	}

	// Filter swing lows: Lower Lows starting from the highest low
	if len(swingLows) > 0 {
		// Find the highest low as starting point
		highestIdx := 0
		for i := 1; i < len(swingLows); i++ {
			if swingLows[i].Price > swingLows[highestIdx].Price {
				highestIdx = i
			}
		}

		// Start from highest low and build LL sequence
		bearishLows = append(bearishLows, swingLows[highestIdx])
		lastPrice := swingLows[highestIdx].Price

		for i := highestIdx + 1; i < len(swingLows); i++ {
			if swingLows[i].Price < lastPrice {
				bearishLows = append(bearishLows, swingLows[i])
				lastPrice = swingLows[i].Price
			}
		}
	}

	return bearishHighs, bearishLows
}

// FilterSwingsByDirection filters swings based on market direction.
func FilterSwingsByDirection(candles CandleSlice, swingHighs, swingLows []SwingPoint, direction string) (filteredHighs, filteredLows []SwingPoint) {
	switch direction {
	case models.DirectionBullish:
		return ApplyBullishCriteria(candles, swingHighs, swingLows)
	case models.DirectionBearish:
		return ApplyBearishCriteria(candles, swingHighs, swingLows)
	default:
		// For ranged, return raw swings
		return swingHighs, swingLows
	}
}

// FindLongestIncreasingSubsequence finds the LIS in a list of values.
// Returns the indices that form the longest increasing subsequence.
func FindLongestIncreasingSubsequence(values []float64) []int {
	n := len(values)
	if n == 0 {
		return nil
	}

	// dp[i] = length of LIS ending at index i
	dp := make([]int, n)
	// parent[i] = previous index in the LIS ending at i
	parent := make([]int, n)

	for i := 0; i < n; i++ {
		dp[i] = 1
		parent[i] = -1
	}

	for i := 1; i < n; i++ {
		for j := 0; j < i; j++ {
			if values[j] < values[i] && dp[j]+1 > dp[i] {
				dp[i] = dp[j] + 1
				parent[i] = j
			}
		}
	}

	// Find index with maximum LIS length
	maxLength := 0
	maxIdx := 0
	for i, length := range dp {
		if length > maxLength {
			maxLength = length
			maxIdx = i
		}
	}

	// Reconstruct the subsequence indices
	var result []int
	for idx := maxIdx; idx != -1; idx = parent[idx] {
		result = append(result, idx)
	}

	// Reverse the result
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}

	return result
}

// FindLongestDecreasingSubsequence finds the LDS in a list of values.
// Returns the indices that form the longest decreasing subsequence.
func FindLongestDecreasingSubsequence(values []float64) []int {
	n := len(values)
	if n == 0 {
		return nil
	}

	// dp[i] = length of LDS ending at index i
	dp := make([]int, n)
	// parent[i] = previous index in the LDS ending at i
	parent := make([]int, n)

	for i := 0; i < n; i++ {
		dp[i] = 1
		parent[i] = -1
	}

	for i := 1; i < n; i++ {
		for j := 0; j < i; j++ {
			if values[j] > values[i] && dp[j]+1 > dp[i] {
				dp[i] = dp[j] + 1
				parent[i] = j
			}
		}
	}

	// Find index with maximum LDS length
	maxLength := 0
	maxIdx := 0
	for i, length := range dp {
		if length > maxLength {
			maxLength = length
			maxIdx = i
		}
	}

	// Reconstruct the subsequence indices
	var result []int
	for idx := maxIdx; idx != -1; idx = parent[idx] {
		result = append(result, idx)
	}

	// Reverse the result
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}

	return result
}

// DefaultMarketStructureConfig returns the default configuration.
func DefaultMarketStructureConfig() models.MarketStructureConfig {
	return models.MarketStructureConfig{
		Lookback:                    3,
		SubsequenceThresholdPct:     50.0,
		MinSwingsRequired:           3,
		TiebreakerDeltaThresholdPct: 3.0,
		FilterManipulation:          true,
		ManipulationWickThreshold:   0.65,
		ManipulationATRMultiplier:   3.0,
	}
}

// AnalyzeMarketStructure analyzes market structure using the Swing Subsequence algorithm.
func AnalyzeMarketStructure(candles CandleSlice, cfg models.MarketStructureConfig) models.MarketStructureResult {
	result := models.MarketStructureResult{
		Direction: models.DirectionRanged,
	}

	// Step 1: Detect raw swing points
	swingCfg := models.SwingConfig{
		Lookback:                  cfg.Lookback,
		FilterManipulation:        cfg.FilterManipulation,
		ManipulationWickThreshold: cfg.ManipulationWickThreshold,
		ManipulationATRMultiplier: cfg.ManipulationATRMultiplier,
	}
	swingHighs, swingLows := FindSwingPoints(candles, swingCfg)

	result.SwingHighs = swingHighs
	result.SwingLows = swingLows

	// Check if we have sufficient swings
	if len(swingHighs) < cfg.MinSwingsRequired || len(swingLows) < cfg.MinSwingsRequired {
		result.Reason = "Insufficient swings"
		return result
	}

	// Extract prices for subsequence analysis
	highPrices := make([]float64, len(swingHighs))
	for i, sh := range swingHighs {
		highPrices[i] = sh.Price
	}
	lowPrices := make([]float64, len(swingLows))
	for i, sl := range swingLows {
		lowPrices[i] = sl.Price
	}

	// Step 2: Find LIS and LDS for both highs and lows
	lisHighsIndices := FindLongestIncreasingSubsequence(highPrices)
	ldsHighsIndices := FindLongestDecreasingSubsequence(highPrices)
	lisLowsIndices := FindLongestIncreasingSubsequence(lowPrices)
	ldsLowsIndices := FindLongestDecreasingSubsequence(lowPrices)

	result.LISHighsIndices = lisHighsIndices
	result.LDSHighsIndices = ldsHighsIndices
	result.LISLowsIndices = lisLowsIndices
	result.LDSLowsIndices = ldsLowsIndices
	result.LISHighsLength = len(lisHighsIndices)
	result.LDSHighsLength = len(ldsHighsIndices)
	result.LISLowsLength = len(lisLowsIndices)
	result.LDSLowsLength = len(ldsLowsIndices)

	// Step 3: Calculate thresholds based on percentage
	highsThreshold := int(math.Max(2, float64(len(swingHighs))*cfg.SubsequenceThresholdPct/100))
	lowsThreshold := int(math.Max(2, float64(len(swingLows))*cfg.SubsequenceThresholdPct/100))

	result.HighsThreshold = highsThreshold
	result.LowsThreshold = lowsThreshold

	// Step 4: Determine direction
	// BULLISH: Higher Highs (LIS in highs) + Higher Lows (LIS in lows)
	isBullish := result.LISHighsLength >= highsThreshold && result.LISLowsLength >= lowsThreshold
	// BEARISH: Lower Highs (LDS in highs) + Lower Lows (LDS in lows)
	isBearish := result.LDSHighsLength >= highsThreshold && result.LDSLowsLength >= lowsThreshold

	// Step 5: Calculate first-to-last delta for tiebreaker
	firstHighPrice := swingHighs[0].Price
	lastHighPrice := swingHighs[len(swingHighs)-1].Price
	firstLowPrice := swingLows[0].Price
	lastLowPrice := swingLows[len(swingLows)-1].Price

	deltaHighs := 0.0
	if firstHighPrice != 0 {
		deltaHighs = (lastHighPrice - firstHighPrice) / firstHighPrice * 100
	}
	deltaLows := 0.0
	if firstLowPrice != 0 {
		deltaLows = (lastLowPrice - firstLowPrice) / firstLowPrice * 100
	}

	result.DeltaHighs = deltaHighs
	result.DeltaLows = deltaLows

	// Step 6: Determine direction with tiebreaker for conflicts
	switch {
	case isBullish && !isBearish:
		result.Direction = models.DirectionBullish
		result.Reason = "LIS pattern detected in both highs and lows"

	case isBearish && !isBullish:
		result.Direction = models.DirectionBearish
		result.Reason = "LDS pattern detected in both highs and lows"

	case isBullish && isBearish:
		// CONFLICT: Both patterns valid -> Use tiebreaker
		result.UsedTiebreaker = true

		highsMeetsThreshold := math.Abs(deltaHighs) >= cfg.TiebreakerDeltaThresholdPct
		lowsMeetsThreshold := math.Abs(deltaLows) >= cfg.TiebreakerDeltaThresholdPct

		if !highsMeetsThreshold || !lowsMeetsThreshold {
			// Tiebreaker inconclusive
			result.TiebreakerInconclusive = true
			result.Direction = models.DirectionRanged
			result.Reason = "Tiebreaker inconclusive: deltas below threshold"
		} else {
			// Both deltas meet threshold - check direction
			highsIncreasing := deltaHighs > 0
			lowsIncreasing := deltaLows > 0
			highsDecreasing := deltaHighs < 0
			lowsDecreasing := deltaLows < 0

			if highsIncreasing && lowsIncreasing {
				result.Direction = models.DirectionBullish
				result.Reason = "Tiebreaker: both deltas positive"
			} else if highsDecreasing && lowsDecreasing {
				result.Direction = models.DirectionBearish
				result.Reason = "Tiebreaker: both deltas negative"
			} else {
				result.Direction = models.DirectionRanged
				result.Reason = "Tiebreaker: conflicting deltas"
			}
		}

	default:
		result.Direction = models.DirectionRanged
		result.Reason = "No clear trend pattern detected"
	}

	return result
}
