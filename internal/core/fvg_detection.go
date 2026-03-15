// Package core provides FVG (Fair Value Gap) pattern detection implementations.
package core

import (
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
)

// Compile-time interface verification
var (
	_ interfaces.FVGFilter             = (*DirectionFilter)(nil)
	_ interfaces.FVGEntryCalculator    = (*DefaultEntryCalculator)(nil)
	_ interfaces.FVGEntryValidator     = (*OptimalZoneEntryValidator)(nil)
	_ interfaces.FVGStopLossCalculator = (*SwingBasedStopLossCalculator)(nil)
)

// --- Filter Implementations ---

// DirectionFilter filters FVGs that match the trade direction.
type DirectionFilter struct {
	Direction string
}

func (f *DirectionFilter) Filter(zones []models.FVGZone) []models.FVGZone {
	var valid []models.FVGZone
	for _, fvg := range zones {
		if (f.Direction == models.DirectionBullish && fvg.FVGType == models.DirectionBullish) ||
			(f.Direction == models.DirectionBearish && fvg.FVGType == models.DirectionBearish) {
			valid = append(valid, fvg)
		}
	}
	return valid
}

// BOSRangeFilter keeps only FVGs within the price range defined by the two most
// recent BOS and the extreme candle between them.
//
// Bearish (BOS tracks swing highs broken upward):
//
//	Range = [lowest low between the two BOS] to [last BOS price]
//
// Bullish (BOS tracks swing lows broken downward):
//
//	Range = [last BOS price] to [highest high between the two BOS]
//
// If fewer than 2 BOS levels are available the filter is a no-op.
type BOSRangeFilter struct {
	models.BOSRangeFilterConfig
}

func (f *BOSRangeFilter) Filter(zones []models.FVGZone) []models.FVGZone {
	if len(f.BOSLevels) < 2 || len(f.Candles) == 0 {
		return zones
	}
	priorBOS := f.BOSLevels[len(f.BOSLevels)-2]
	lastBOS := f.BOSLevels[len(f.BOSLevels)-1]

	startIdx, endIdx := priorBOS.Index, lastBOS.Index
	if startIdx > endIdx {
		startIdx, endIdx = endIdx, startIdx
	}
	if endIdx >= len(f.Candles) {
		endIdx = len(f.Candles) - 1
	}
	if startIdx < 0 {
		startIdx = 0
	}

	var lo, hi float64

	switch f.Direction {
	case models.DirectionBearish, models.TradeSideShort:
		// Find lowest low between the two BOS
		lowestLow := f.Candles[startIdx].Low
		for i := startIdx + 1; i <= endIdx; i++ {
			if f.Candles[i].Low < lowestLow {
				lowestLow = f.Candles[i].Low
			}
		}
		lo = lowestLow
		hi = lastBOS.Price
	default:
		// Bullish: find highest high between the two BOS
		highestHigh := f.Candles[startIdx].High
		for i := startIdx + 1; i <= endIdx; i++ {
			if f.Candles[i].High > highestHigh {
				highestHigh = f.Candles[i].High
			}
		}
		lo = lastBOS.Price
		hi = highestHigh
	}

	if lo > hi {
		lo, hi = hi, lo
	}

	var valid []models.FVGZone
	for _, fvg := range zones {
		if fvg.GapTop >= lo && fvg.GapBottom <= hi {
			valid = append(valid, fvg)
		}
	}
	return valid
}

// --- Calculator Implementations ---

// DefaultEntryCalculator calculates entry at a percentage of the FVG gap.
type DefaultEntryCalculator struct{}

func (c *DefaultEntryCalculator) Calculate(fvg models.FVGZone, entryLevelPct float64) float64 {
	return fvg.GapBottom + (fvg.GapTop-fvg.GapBottom)*entryLevelPct
}

// --- Validator Implementations ---

// OptimalZoneEntryValidator validates entry is in optimal zone.
// Long: entry <= zoneHigh (buying at discount)
// Short: entry >= zoneLow (selling at premium)
type OptimalZoneEntryValidator struct{}

func (v *OptimalZoneEntryValidator) IsValid(entryPrice float64, direction string, zoneLow, zoneHigh float64) bool {
	switch direction {
	case models.DirectionBullish, models.TradeSideLong:
		return entryPrice <= zoneHigh
	default:
		return entryPrice >= zoneLow
	}
}

// --- Stop Loss Implementations ---

// SwingBasedStopLossCalculator calculates SL based on the latest valid swing point before the FVG candle.
// For Long: finds latest swing LOW that is BELOW entry price
// For Short: finds latest swing HIGH that is ABOVE entry price
// No fallbacks - if no valid swing point exists, returns 0 (pattern should be rejected).
type SwingBasedStopLossCalculator struct {
	Candles      CandleSlice // FVG detection candles (for timing reference)
	SwingCandles CandleSlice // Swing detection candles (for SL calculation)
	Lookback     int
}

func (c *SwingBasedStopLossCalculator) Calculate(fvg models.FVGZone, direction string, entryPrice float64, buffer float64) float64 {
	// Get the timestamp of the FVG candle to find corresponding swing in SwingCandles
	fvgTime := c.Candles[fvg.FVGCandleIdx].Timestamp

	// Find the index in SwingCandles that corresponds to the FVG time
	beforeIdx := -1
	for i := len(c.SwingCandles) - 1; i >= 0; i-- {
		if c.SwingCandles[i].Timestamp.Before(fvgTime) {
			beforeIdx = i
			break
		}
	}

	if beforeIdx < c.Lookback {
		return 0 // Not enough candles before FVG
	}

	switch direction {
	case models.DirectionBullish, models.TradeSideLong:
		// For long: find latest swing LOW that is BELOW entry price
		swing, found := FindLatestValidSwingLowForSL(c.SwingCandles, beforeIdx, c.Lookback, entryPrice)
		if !found {
			return 0 // No valid swing found - reject pattern
		}
		return swing.Price * (1 - buffer)
	default:
		// For short: find latest swing HIGH that is ABOVE entry price
		swing, found := FindLatestValidSwingHighForSL(c.SwingCandles, beforeIdx, c.Lookback, entryPrice)
		if !found {
			return 0 // No valid swing found - reject pattern
		}
		return swing.Price * (1 + buffer)
	}
}

// --- Pipeline ---

// FVGDetectionPipeline orchestrates FVG detection with filters and validators.
type FVGDetectionPipeline struct {
	Filters         []interfaces.FVGFilter
	EntryCalculator interfaces.FVGEntryCalculator
	EntryValidator  interfaces.FVGEntryValidator
	SLCalculator    interfaces.FVGStopLossCalculator
}

// NewFVGDetectionPipeline creates a pipeline with default implementations.
// candles: timeframe candles for FVG detection (e.g., 15m)
// swingCandles: timeframe candles for SL swing detection (e.g., 1m)
// bosLevels: BOS levels from CHOCH detection for range filtering (nil to skip)
func NewFVGDetectionPipeline(cfg models.PatternConfig, candles CandleSlice, swingCandles CandleSlice, direction string, zoneLow, zoneHigh float64, bosLevels []models.BOSLevel) *FVGDetectionPipeline {
	pipeline := &FVGDetectionPipeline{
		EntryCalculator: &DefaultEntryCalculator{},
		EntryValidator:  &OptimalZoneEntryValidator{},
		SLCalculator: &SwingBasedStopLossCalculator{
			Candles:      candles,
			SwingCandles: swingCandles,
			Lookback:     cfg.CHOCHSwingLookback,
		},
	}

	// Add direction filter
	var internalDir string
	switch direction {
	case models.TradeSideLong:
		internalDir = models.DirectionBullish
	case models.TradeSideShort:
		internalDir = models.DirectionBearish
	default:
		internalDir = direction
	}
	pipeline.Filters = append(pipeline.Filters, &DirectionFilter{Direction: internalDir})

	// Add BOS range filter: keep only FVGs in the range between the two most recent BOS
	if len(bosLevels) >= 2 {
		pipeline.Filters = append(pipeline.Filters, &BOSRangeFilter{
			BOSRangeFilterConfig: models.BOSRangeFilterConfig{
				BOSLevels: bosLevels,
				Candles:   candles,
				Direction: internalDir,
			},
		})
	}

	return pipeline
}

// RunAll executes the pipeline and returns ALL valid FVGs with entry details.
func (p *FVGDetectionPipeline) RunAll(zones []models.FVGZone, direction string, zoneLow, zoneHigh float64, cfg models.PatternConfig) []*models.FVGEntryResult {
	// Apply all filters
	filtered := zones
	for _, filter := range p.Filters {
		filtered = filter.Filter(filtered)
		if len(filtered) == 0 {
			return nil
		}
	}

	// Build list of valid FVGs (those with valid entry AND valid SL)
	var results []*models.FVGEntryResult

	for _, fvg := range filtered {
		entryPrice := p.EntryCalculator.Calculate(fvg, cfg.FVGEntryLevelPct)

		if !p.EntryValidator.IsValid(entryPrice, direction, zoneLow, zoneHigh) {
			continue
		}

		// Calculate SL using entry price to validate swing is on correct side
		slPrice := p.SLCalculator.Calculate(fvg, direction, entryPrice, cfg.SLBufferPercent)

		// Reject FVG if no valid swing point found for SL (no fallbacks)
		if slPrice == 0 {
			continue
		}

		results = append(results, &models.FVGEntryResult{
			FVG:        fvg,
			EntryPrice: entryPrice,
			StopLoss:   slPrice,
		})
	}

	return results
}
