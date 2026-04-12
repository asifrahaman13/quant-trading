package core

import (
	"math"
	"sort"

	"github.com/asifr/quant-trading/internal/models"
)

// Direction constants for VP SL calculation
const (
	DirectionLong  = "long"
	DirectionShort = "short"
)

// SL source constants for VP SL calculation
const (
	SLSourceHVNBoundary = "hvn_boundary"
	SLSourceVAH         = "vah"
	SLSourceVAL         = "val"
)

// VolumeProfileConfig holds configuration for Volume Profile calculation.
type VolumeProfileConfig struct {
	NumLevels       int     // Number of price levels to divide the range into (default: 50)
	HVNMinVolumePct float64 // Minimum volume percentage for HVN detection (default: 0.02 = 2%)
	MinNodeLevels   int     // Minimum consecutive levels to form a node (default: 3)
}

// DefaultVolumeProfileConfig returns default configuration.
func DefaultVolumeProfileConfig() VolumeProfileConfig {
	return VolumeProfileConfig{
		NumLevels:       50,
		HVNMinVolumePct: 0.02,
		MinNodeLevels:   3,
	}
}

// VolumeProfileResult represents the result of volume profile calculation.
type VolumeProfileResult struct {
	POC         float64          // Point of Control - price with highest volume
	VAH         float64          // Value Area High
	VAL         float64          // Value Area Low
	HVNs        []HighVolumeNode // High Volume Nodes (clusters)
	PriceLevels []VPPriceLevel   // All price levels with volume
	TotalVolume float64          // Total volume in the range
	PriceRange  float64          // High - Low
	TickSize    float64          // Price increment per level
	StartIdx    int              // Start candle index
	EndIdx      int              // End candle index
}

// HighVolumeNode represents a cluster of high volume levels.
type HighVolumeNode struct {
	Price      float64 // Center price of the node
	Low        float64 // Lower boundary
	High       float64 // Upper boundary
	Volume     float64 // Total volume in this node
	VolumePct  float64 // Percentage of total volume
	LevelCount int     // Number of price levels in this node
}

// VPPriceLevel represents volume at a specific price level.
type VPPriceLevel struct {
	Price     float64
	Volume    float64
	VolumePct float64 // Percentage of total volume
}

// CalculateVolumeProfile computes Volume Profile from candle data.
// Uses TPO (Time Price Opportunity) style calculation where each candle
// contributes volume to all price levels it touches.
func CalculateVolumeProfile(candles models.CandleSlice, cfg VolumeProfileConfig) *VolumeProfileResult {
	if len(candles) < 3 {
		return nil
	}

	// Find price range
	high, low := candles[0].High, candles[0].Low
	for _, c := range candles {
		if c.High > high {
			high = c.High
		}
		if c.Low < low {
			low = c.Low
		}
	}

	priceRange := high - low
	if priceRange <= 0 {
		return nil
	}

	// Calculate tick size based on number of levels
	numLevels := cfg.NumLevels
	if numLevels <= 0 {
		numLevels = 50
	}
	tickSize := priceRange / float64(numLevels)
	if tickSize <= 0 {
		tickSize = priceRange / 50
	}

	// Initialize price levels
	levels := make(map[float64]*VPPriceLevel)
	for i := 0; i <= numLevels; i++ {
		price := low + float64(i)*tickSize
		levels[price] = &VPPriceLevel{Price: price}
	}

	// Distribute volume from each candle to price levels it touches
	var totalVolume float64
	for _, c := range candles {
		candleVolume := c.Volume
		totalVolume += candleVolume

		candleLow := c.Low
		candleHigh := c.High
		candleRange := candleHigh - candleLow
		if candleRange <= 0 {
			candleRange = tickSize // Doji candle
		}

		// Distribute volume proportionally to levels touched
		for price, level := range levels {
			if price >= candleLow && price <= candleHigh {
				contribution := tickSize / candleRange
				if contribution > 1 {
					contribution = 1
				}
				level.Volume += candleVolume * contribution
			}
		}
	}

	// Convert map to sorted slice and calculate percentages
	priceLevels := make([]VPPriceLevel, 0, len(levels))
	for _, level := range levels {
		if level.Volume > 0 {
			level.VolumePct = level.Volume / totalVolume
			priceLevels = append(priceLevels, *level)
		}
	}

	// Sort by price ascending
	sort.Slice(priceLevels, func(i, j int) bool {
		return priceLevels[i].Price < priceLevels[j].Price
	})

	if len(priceLevels) == 0 {
		return nil
	}

	// Find POC (Point of Control) - price with highest volume
	poc := findVPPOC(priceLevels)

	// Calculate Value Area (VAH and VAL) - 70% of volume
	vah, val := calculateVPValueArea(priceLevels, poc, 0.70, totalVolume)

	// Find HVNs (High Volume Nodes)
	hvns := findVPHVNs(priceLevels, totalVolume, cfg)

	return &VolumeProfileResult{
		POC:         poc,
		VAH:         vah,
		VAL:         val,
		HVNs:        hvns,
		PriceLevels: priceLevels,
		TotalVolume: totalVolume,
		PriceRange:  priceRange,
		TickSize:    tickSize,
		StartIdx:    0,
		EndIdx:      len(candles) - 1,
	}
}

// findVPPOC finds the Point of Control (price with highest volume).
func findVPPOC(levels []VPPriceLevel) float64 {
	var maxVolume float64
	var poc float64

	for _, level := range levels {
		if level.Volume > maxVolume {
			maxVolume = level.Volume
			poc = level.Price
		}
	}

	return poc
}

// calculateVPValueArea calculates VAH and VAL using the standard algorithm:
// Starting from POC, alternately add the level above or below with higher volume
// until 70% of total volume is included.
func calculateVPValueArea(levels []VPPriceLevel, poc float64, targetPct float64, totalVolume float64) (vah, val float64) {
	if len(levels) == 0 {
		return poc, poc
	}

	// Find POC index
	pocIdx := 0
	for i, level := range levels {
		if level.Price == poc {
			pocIdx = i
			break
		}
	}

	// Start with POC
	includedVolume := levels[pocIdx].Volume
	lowIdx := pocIdx
	highIdx := pocIdx

	targetVolume := totalVolume * targetPct

	// Expand outward until we reach target volume
	for includedVolume < targetVolume && (lowIdx > 0 || highIdx < len(levels)-1) {
		var aboveVol, belowVol float64
		if highIdx < len(levels)-1 {
			aboveVol = levels[highIdx+1].Volume
		}
		if lowIdx > 0 {
			belowVol = levels[lowIdx-1].Volume
		}

		if aboveVol >= belowVol && highIdx < len(levels)-1 {
			highIdx++
			includedVolume += levels[highIdx].Volume
		} else if lowIdx > 0 {
			lowIdx--
			includedVolume += levels[lowIdx].Volume
		} else if highIdx < len(levels)-1 {
			highIdx++
			includedVolume += levels[highIdx].Volume
		}
	}

	return levels[highIdx].Price, levels[lowIdx].Price
}

// findVPHVNs finds High Volume Nodes - clusters of significant volume.
// HVNs are areas where a lot of trading activity occurred, acting as support/resistance.
func findVPHVNs(levels []VPPriceLevel, totalVolume float64, cfg VolumeProfileConfig) []HighVolumeNode {
	if len(levels) == 0 {
		return nil
	}

	// Calculate average volume per level
	avgVolume := totalVolume / float64(len(levels))

	// HVN threshold: levels with volume significantly above average
	// Use 1.3x average as threshold (more sensitive to find more clusters)
	threshold := avgVolume * 1.3

	var hvns []HighVolumeNode
	var currentNode *HighVolumeNode
	consecutiveHigh := 0

	minNodeLevels := cfg.MinNodeLevels
	if minNodeLevels <= 0 {
		minNodeLevels = 2 // Reduced from 3 to find more HVNs
	}

	for i, level := range levels {
		isHigh := level.Volume >= threshold

		if isHigh {
			consecutiveHigh++
			if currentNode == nil {
				currentNode = &HighVolumeNode{
					Low:    level.Price,
					High:   level.Price,
					Volume: level.Volume,
				}
			} else {
				currentNode.High = level.Price
				currentNode.Volume += level.Volume
			}
		}

		// End of HVN or end of levels
		if (!isHigh || i == len(levels)-1) && currentNode != nil {
			if consecutiveHigh >= minNodeLevels {
				currentNode.Price = (currentNode.Low + currentNode.High) / 2
				currentNode.VolumePct = currentNode.Volume / totalVolume
				currentNode.LevelCount = consecutiveHigh
				hvns = append(hvns, *currentNode)
			}
			currentNode = nil
			consecutiveHigh = 0
		}
	}

	// Sort by price (low to high) for easier selection of "most recent" based on price action
	sort.Slice(hvns, func(i, j int) bool {
		return hvns[i].Price < hvns[j].Price
	})

	return hvns
}

// VolumeProfileCHOCHConfig holds configuration for VP-based CHOCH detection.
type VolumeProfileCHOCHConfig struct {
	VPConfig       VolumeProfileConfig
	MinHVNs        int     // Minimum HVNs required (default: 1)
	HVNBreakoutPct float64 // Percentage above/below HVN to confirm breakout (default: 0.001 = 0.1%)
}

// DefaultVolumeProfileCHOCHConfig returns default configuration.
func DefaultVolumeProfileCHOCHConfig() VolumeProfileCHOCHConfig {
	return VolumeProfileCHOCHConfig{
		VPConfig:       DefaultVolumeProfileConfig(),
		MinHVNs:        1,
		HVNBreakoutPct: 0.001, // 0.1% beyond HVN boundary
	}
}

// VolumeProfileCHOCHResult represents the result of VP-based CHOCH detection.
type VolumeProfileCHOCHResult struct {
	HasCHOCH       bool
	Direction      string               // "bullish" or "bearish"
	BreakPrice     float64              // Price at which CHOCH occurred
	BreakCandleIdx int                  // Index of the break candle
	HVNBroken      HighVolumeNode       // The HVN that was broken
	VolumeProfile  *VolumeProfileResult // The calculated volume profile

	// For watchlist display
	POC  float64
	VAH  float64
	VAL  float64
	HVNs []HighVolumeNode
}

// DetectVolumeProfileCHOCH detects CHOCH based on Volume Profile HVN breakout.
//
// Algorithm:
// 1. Calculate Volume Profile from BOS start to last BOS
// 2. Find High Volume Node clusters
// 3. For bullish CHOCH: candle closes above the HIGH of the most recent HVN
// 4. For bearish CHOCH: candle closes below the LOW of the most recent HVN
//
// Parameters:
// - candles: Full candle slice
// - bosStartIdx: Index where BOS structure starts (HTF swing point)
// - lastBOSIdx: Index of the last BOS
// - direction: Expected CHOCH direction ("bullish" or "bearish")
// - cfg: Configuration
func DetectVolumeProfileCHOCH(
	candles models.CandleSlice,
	bosStartIdx int,
	lastBOSIdx int,
	direction string,
	cfg VolumeProfileCHOCHConfig,
) *VolumeProfileCHOCHResult {
	if len(candles) < 10 || bosStartIdx < 0 || lastBOSIdx <= bosStartIdx {
		return nil
	}

	// Ensure indices are within bounds
	if bosStartIdx >= len(candles) || lastBOSIdx >= len(candles) {
		return nil
	}

	// Calculate Volume Profile from BOS start to last BOS
	vpCandles := candles[bosStartIdx : lastBOSIdx+1]
	if len(vpCandles) < 5 {
		return nil
	}

	vp := CalculateVolumeProfile(vpCandles, cfg.VPConfig)
	if vp == nil {
		return nil
	}

	// Need at least one HVN
	minHVNs := cfg.MinHVNs
	if minHVNs <= 0 {
		minHVNs = 1
	}
	if len(vp.HVNs) < minHVNs {
		return nil
	}

	// Get the most recent HVN relative to the last BOS
	// Simple logic: Find the HVN closest to the last BOS price
	// This is the HVN that price needs to break through for CHOCH
	//
	// For bullish: price needs to break ABOVE this HVN's high
	// For bearish: price needs to break BELOW this HVN's low

	lastBOSPrice := candles[lastBOSIdx].Close

	// Find the HVN closest to the last BOS price
	var targetHVN *HighVolumeNode
	minDistance := math.MaxFloat64

	for i := range vp.HVNs {
		hvn := &vp.HVNs[i]
		// Calculate distance from HVN center to last BOS price
		distance := math.Abs(hvn.Price - lastBOSPrice)
		if distance < minDistance {
			minDistance = distance
			targetHVN = hvn
		}
	}

	if targetHVN == nil {
		return nil
	}

	// Look for CHOCH after the last BOS
	breakoutPct := cfg.HVNBreakoutPct
	if breakoutPct <= 0 {
		breakoutPct = 0.001
	}

	result := &VolumeProfileCHOCHResult{
		HasCHOCH:      false,
		Direction:     direction,
		VolumeProfile: vp,
		POC:           vp.POC,
		VAH:           vp.VAH,
		VAL:           vp.VAL,
		HVNs:          vp.HVNs,
	}

	// Check candles after last BOS for breakout
	for i := lastBOSIdx + 1; i < len(candles); i++ {
		c := candles[i]

		if direction == models.DirectionBullish {
			// Bullish CHOCH: close above HVN high
			breakLevel := targetHVN.High * (1 + breakoutPct)
			if c.Close > breakLevel {
				result.HasCHOCH = true
				result.BreakPrice = c.Close
				result.BreakCandleIdx = i
				result.HVNBroken = *targetHVN
				return result
			}
		} else {
			// Bearish CHOCH: close below HVN low
			breakLevel := targetHVN.Low * (1 - breakoutPct)
			if c.Close < breakLevel {
				result.HasCHOCH = true
				result.BreakPrice = c.Close
				result.BreakCandleIdx = i
				result.HVNBroken = *targetHVN
				return result
			}
		}
	}

	return result
}

// GetMostRecentHVN returns the most recent HVN based on direction.
// For bullish: returns HVN with highest price (resistance)
// For bearish: returns HVN with lowest price (support)
func GetMostRecentHVN(hvns []HighVolumeNode, direction string) *HighVolumeNode {
	if len(hvns) == 0 {
		return nil
	}

	var result *HighVolumeNode
	for i := range hvns {
		hvn := &hvns[i]
		if result == nil {
			result = hvn
			continue
		}

		if direction == models.DirectionBullish {
			// For bullish, we want the highest HVN (resistance to break)
			if hvn.High > result.High {
				result = hvn
			}
		} else {
			// For bearish, we want the lowest HVN (support to break)
			if hvn.Low < result.Low {
				result = hvn
			}
		}
	}

	return result
}

// CalculateVolumeProfileForBOSRange calculates VP for the range between BOS levels.
// This is useful for watchlist display.
func CalculateVolumeProfileForBOSRange(
	candles models.CandleSlice,
	bosLevels []models.BOSLevel,
	cfg VolumeProfileConfig,
) *VolumeProfileResult {
	if len(candles) < 5 || len(bosLevels) < 2 {
		return nil
	}

	// Find the range from first BOS to last BOS
	startIdx := bosLevels[0].Index
	endIdx := bosLevels[len(bosLevels)-1].Index

	if startIdx < 0 || endIdx >= len(candles) || startIdx >= endIdx {
		return nil
	}

	vpCandles := candles[startIdx : endIdx+1]
	if len(vpCandles) < 5 {
		return nil
	}

	vp := CalculateVolumeProfile(vpCandles, cfg)
	if vp != nil {
		vp.StartIdx = startIdx
		vp.EndIdx = endIdx
	}

	return vp
}

// IsHVNBreakout checks if the current candle breaks out of an HVN.
func IsHVNBreakout(candle models.Candle, hvn HighVolumeNode, direction string, breakoutPct float64) bool {
	if breakoutPct <= 0 {
		breakoutPct = 0.001
	}

	if direction == models.DirectionBullish {
		breakLevel := hvn.High * (1 + breakoutPct)
		return candle.Close > breakLevel
	}

	breakLevel := hvn.Low * (1 - breakoutPct)
	return candle.Close < breakLevel
}

// FindNearestHVN finds the HVN nearest to the given price.
func FindNearestHVN(hvns []HighVolumeNode, price float64) *HighVolumeNode {
	if len(hvns) == 0 {
		return nil
	}

	var nearest *HighVolumeNode
	minDistance := math.MaxFloat64

	for i := range hvns {
		hvn := &hvns[i]
		distance := math.Abs(hvn.Price - price)
		if distance < minDistance {
			minDistance = distance
			nearest = hvn
		}
	}

	return nearest
}

// FindHVNContainingPrice finds the HVN that contains the given price.
// Returns the HVN index and the HVN itself, or -1 and nil if no HVN contains the price.
func FindHVNContainingPrice(hvns []HighVolumeNode, price float64) (int, *HighVolumeNode) {
	for i := range hvns {
		hvn := &hvns[i]
		if price >= hvn.Low && price <= hvn.High {
			return i, hvn
		}
	}
	return -1, nil
}

// FindHVNAbovePrice finds the nearest HVN above the given price.
// Used for short entries to find SL HVN.
func FindHVNAbovePrice(hvns []HighVolumeNode, price float64) (int, *HighVolumeNode) {
	var nearest *HighVolumeNode
	nearestIdx := -1
	minDistance := math.MaxFloat64

	for i := range hvns {
		hvn := &hvns[i]
		// HVN must be above the price
		if hvn.Low > price {
			distance := hvn.Low - price
			if distance < minDistance {
				minDistance = distance
				nearest = hvn
				nearestIdx = i
			}
		}
	}
	return nearestIdx, nearest
}

// FindHVNBelowPrice finds the nearest HVN below the given price.
// Used for long entries to find SL HVN.
func FindHVNBelowPrice(hvns []HighVolumeNode, price float64) (int, *HighVolumeNode) {
	var nearest *HighVolumeNode
	nearestIdx := -1
	minDistance := math.MaxFloat64

	for i := range hvns {
		hvn := &hvns[i]
		// HVN must be below the price
		if hvn.High < price {
			distance := price - hvn.High
			if distance < minDistance {
				minDistance = distance
				nearest = hvn
				nearestIdx = i
			}
		}
	}
	return nearestIdx, nearest
}

// VPSLResult holds the result of Volume Profile based SL calculation.
type VPSLResult struct {
	CalculatedSL float64         // The VP-based SL price
	EntryHVNIdx  int             // Index of HVN containing entry zone (-1 if none)
	SLHVNIdx     int             // Index of HVN used for SL (-1 if none found)
	SLSource     string          // "hvn_boundary", "vah", "val"
	EntryHVN     *HighVolumeNode // HVN containing entry zone (nil if none)
	SLHVN        *HighVolumeNode // HVN used for SL (nil if using VAH/VAL)
	Valid        bool            // Whether a valid VP-based SL was found
}

// CalculateVPBasedSL calculates Stop Loss based on Volume Profile HVN boundaries.
// entryPrice: the actual entry price to find nearest HVN
// direction: "long" or "short"
// bufferPct: buffer to add beyond HVN boundary (e.g., 0.001 = 0.1%)
// vp: the calculated volume profile
// Returns Valid=false if no suitable VP-based SL could be determined.
func CalculateVPBasedSL(entryPrice float64, direction string, bufferPct float64, vp *VolumeProfileResult) VPSLResult {
	result := VPSLResult{
		CalculatedSL: 0,
		EntryHVNIdx:  -1,
		SLHVNIdx:     -1,
		SLSource:     "",
		Valid:        false,
	}

	if vp == nil || len(vp.HVNs) == 0 {
		return result
	}

	// Step 1: Find HVN containing the entry price
	entryHVNIdx, entryHVN := FindHVNContainingPrice(vp.HVNs, entryPrice)
	result.EntryHVNIdx = entryHVNIdx
	result.EntryHVN = entryHVN

	isLong := direction == DirectionLong || direction == models.DirectionBullish || direction == models.TradeSideLong

	if entryHVN != nil {
		// Entry price is within an HVN - place SL beyond this HVN
		if isLong {
			// Long: SL below the HVN
			result.CalculatedSL = entryHVN.Low * (1 - bufferPct)
			result.SLHVNIdx = entryHVNIdx
			result.SLHVN = entryHVN
			result.SLSource = SLSourceHVNBoundary
			result.Valid = true
		} else {
			// Short: SL above the HVN
			result.CalculatedSL = entryHVN.High * (1 + bufferPct)
			result.SLHVNIdx = entryHVNIdx
			result.SLHVN = entryHVN
			result.SLSource = SLSourceHVNBoundary
			result.Valid = true
		}
		return result
	}

	// Step 2: Entry price not in any HVN - find nearest HVN in the correct direction
	if isLong {
		// Long: find nearest HVN below entry price (closest one)
		slHVNIdx, slHVN := FindHVNBelowPrice(vp.HVNs, entryPrice)
		if slHVN != nil {
			result.CalculatedSL = slHVN.Low * (1 - bufferPct)
			result.SLHVNIdx = slHVNIdx
			result.SLHVN = slHVN
			result.SLSource = SLSourceHVNBoundary
			result.Valid = true
			return result
		}
		// No HVN below - use VAL if it's below entry price
		if vp.VAL > 0 && vp.VAL < entryPrice {
			result.CalculatedSL = vp.VAL * (1 - bufferPct)
			result.SLSource = SLSourceVAL
			result.Valid = true
			return result
		}
	} else {
		// Short: find nearest HVN above entry price (closest one)
		slHVNIdx, slHVN := FindHVNAbovePrice(vp.HVNs, entryPrice)
		if slHVN != nil {
			result.CalculatedSL = slHVN.High * (1 + bufferPct)
			result.SLHVNIdx = slHVNIdx
			result.SLHVN = slHVN
			result.SLSource = SLSourceHVNBoundary
			result.Valid = true
			return result
		}
		// No HVN above entry price - use VAH only if it's above entry price
		if vp.VAH > 0 && vp.VAH > entryPrice {
			result.CalculatedSL = vp.VAH * (1 + bufferPct)
			result.SLSource = SLSourceVAH
			result.Valid = true
			return result
		}
	}

	// No valid VP-based SL found
	return result
}
