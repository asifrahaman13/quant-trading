package core

import (
	"math"
)

// SwingPoint represents a detected swing point with its index and price.
type SwingPoint struct {
	Index int
	Price float64
	Type  string // "high" or "low" - added for SMC Order Block detection
}

// SwingConfig holds configuration for swing point detection.
type SwingConfig struct {
	Lookback                  int
	FilterManipulation        bool
	ManipulationWickThreshold float64
	ManipulationATRMultiplier float64
}

// DefaultSwingConfig returns the default swing detection configuration.
func DefaultSwingConfig() SwingConfig {
	return SwingConfig{
		Lookback:                  3,
		FilterManipulation:        true,
		ManipulationWickThreshold: 0.65,
		ManipulationATRMultiplier: 3.0,
	}
}

// FindSwingPoints detects swing highs and swing lows in the candle data.
// A swing high is a candle whose high is greater than all candles within lookback on both sides.
// A swing low is a candle whose low is less than all candles within lookback on both sides.
func FindSwingPoints(candles CandleSlice, cfg SwingConfig) (swingHighs, swingLows []SwingPoint) {
	n := len(candles)

	// Need at least lookback*2 + 1 candles for swing detection
	minCandles := cfg.Lookback*2 + 1
	if n < minCandles {
		return nil, nil
	}

	// Calculate ATR for manipulation detection
	var atr []float64
	if cfg.FilterManipulation {
		atr = CalculateATR(candles, 14)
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

	// Find swing points
	for i := cfg.Lookback; i < n-cfg.Lookback; i++ {
		currentHigh := effectiveHighs[i]
		currentLow := effectiveLows[i]

		// Check for swing high
		isSwingHigh := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 && currentHigh <= effectiveHighs[i+j] {
				isSwingHigh = false
				break
			}
		}
		if isSwingHigh {
			swingHighs = append(swingHighs, SwingPoint{Index: i, Price: currentHigh})
		}

		// Check for swing low
		isSwingLow := true
		for j := -cfg.Lookback; j <= cfg.Lookback; j++ {
			if j != 0 && currentLow >= effectiveLows[i+j] {
				isSwingLow = false
				break
			}
		}
		if isSwingLow {
			swingLows = append(swingLows, SwingPoint{Index: i, Price: currentLow})
		}
	}

	return swingHighs, swingLows
}

// ApplyBullishCriteria filters swings for bullish market structure.
// Bullish highs: each high must be higher than ALL previous swing highs.
// Bullish lows: must not be broken by any subsequent candle.
func ApplyBullishCriteria(candles CandleSlice, swingHighs, swingLows []SwingPoint) (bullishHighs, bullishLows []SwingPoint) {
	// Filter swing highs: each must be higher than ALL previous swing highs
	for i, sh := range swingHighs {
		isValid := true
		for j := 0; j < i; j++ {
			if swingHighs[j].Price > sh.Price {
				isValid = false
				break
			}
		}
		if isValid {
			bullishHighs = append(bullishHighs, sh)
		}
	}

	// Filter swing lows: must not be broken by subsequent candles
	for _, sl := range swingLows {
		unbroken := true
		for checkIdx := sl.Index + 1; checkIdx < len(candles); checkIdx++ {
			if candles[checkIdx].Low < sl.Price {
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
// Bearish highs: must not be broken by any subsequent candle.
// Bearish lows: each low must be lower than ALL previous swing lows.
func ApplyBearishCriteria(candles CandleSlice, swingHighs, swingLows []SwingPoint) (bearishHighs, bearishLows []SwingPoint) {
	// Filter swing highs: must not be broken by subsequent candles
	for _, sh := range swingHighs {
		unbroken := true
		for checkIdx := sh.Index + 1; checkIdx < len(candles); checkIdx++ {
			if candles[checkIdx].High > sh.Price {
				unbroken = false
				break
			}
		}
		if unbroken {
			bearishHighs = append(bearishHighs, sh)
		}
	}

	// Filter swing lows: each must be lower than ALL previous swing lows
	for i, sl := range swingLows {
		isValid := true
		for j := 0; j < i; j++ {
			if swingLows[j].Price < sl.Price {
				isValid = false
				break
			}
		}
		if isValid {
			bearishLows = append(bearishLows, sl)
		}
	}

	return bearishHighs, bearishLows
}

// FilterSwingsByDirection filters swings based on market direction.
func FilterSwingsByDirection(candles CandleSlice, swingHighs, swingLows []SwingPoint, direction string) (filteredHighs, filteredLows []SwingPoint) {
	switch direction {
	case "bullish":
		return ApplyBullishCriteria(candles, swingHighs, swingLows)
	case "bearish":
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

// MarketStructureResult holds the result of market structure analysis.
type MarketStructureResult struct {
	Direction              string
	SwingHighs             []SwingPoint
	SwingLows              []SwingPoint
	LISHighsLength         int
	LDSHighsLength         int
	LISLowsLength          int
	LDSLowsLength          int
	LISHighsIndices        []int
	LDSHighsIndices        []int
	LISLowsIndices         []int
	LDSLowsIndices         []int
	HighsThreshold         int
	LowsThreshold          int
	DeltaHighs             float64
	DeltaLows              float64
	UsedTiebreaker         bool
	TiebreakerInconclusive bool
	Reason                 string
}

// MarketStructureConfig holds configuration for market structure analysis.
type MarketStructureConfig struct {
	Lookback                    int
	SubsequenceThresholdPct     float64
	MinSwingsRequired           int
	TiebreakerDeltaThresholdPct float64
	FilterManipulation          bool
	ManipulationWickThreshold   float64
	ManipulationATRMultiplier   float64
}

// DefaultMarketStructureConfig returns the default configuration.
func DefaultMarketStructureConfig() MarketStructureConfig {
	return MarketStructureConfig{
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
func AnalyzeMarketStructure(candles CandleSlice, cfg MarketStructureConfig) MarketStructureResult {
	result := MarketStructureResult{
		Direction: "ranged",
	}

	// Step 1: Detect raw swing points
	swingCfg := SwingConfig{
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
		result.Direction = "bullish"
		result.Reason = "LIS pattern detected in both highs and lows"

	case isBearish && !isBullish:
		result.Direction = "bearish"
		result.Reason = "LDS pattern detected in both highs and lows"

	case isBullish && isBearish:
		// CONFLICT: Both patterns valid -> Use tiebreaker
		result.UsedTiebreaker = true

		highsMeetsThreshold := math.Abs(deltaHighs) >= cfg.TiebreakerDeltaThresholdPct
		lowsMeetsThreshold := math.Abs(deltaLows) >= cfg.TiebreakerDeltaThresholdPct

		if !highsMeetsThreshold || !lowsMeetsThreshold {
			// Tiebreaker inconclusive
			result.TiebreakerInconclusive = true
			result.Direction = "ranged"
			result.Reason = "Tiebreaker inconclusive: deltas below threshold"
		} else {
			// Both deltas meet threshold - check direction
			highsIncreasing := deltaHighs > 0
			lowsIncreasing := deltaLows > 0
			highsDecreasing := deltaHighs < 0
			lowsDecreasing := deltaLows < 0

			if highsIncreasing && lowsIncreasing {
				result.Direction = "bullish"
				result.Reason = "Tiebreaker: both deltas positive"
			} else if highsDecreasing && lowsDecreasing {
				result.Direction = "bearish"
				result.Reason = "Tiebreaker: both deltas negative"
			} else {
				result.Direction = "ranged"
				result.Reason = "Tiebreaker: conflicting deltas"
			}
		}

	default:
		result.Direction = "ranged"
		result.Reason = "No clear trend pattern detected"
	}

	return result
}
