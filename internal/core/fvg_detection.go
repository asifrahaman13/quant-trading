// Package core provides FVG (Fair Value Gap) pattern detection implementations.
package core

import (
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
)

// Filter implementations wrap models types and implement interfaces.
// The data structs are in models, behavior is defined here.

type (
	// DirectionFilter wraps models.DirectionFilter and implements FVGFilter.
	DirectionFilter models.DirectionFilter

	// BOSRangeFilter wraps models.BOSRangeFilter and implements FVGFilter.
	BOSRangeFilter models.BOSRangeFilter

	// BOSLeadsToFilter wraps models.BOSLeadsToFilter and implements FVGFilter.
	BOSLeadsToFilter models.BOSLeadsToFilter

	// DefaultEntryCalculator wraps models.DefaultEntryCalculator and implements FVGEntryCalculator.
	DefaultEntryCalculator models.DefaultEntryCalculator

	// ZoneBasedStopLossCalculator wraps models.ZoneBasedStopLossCalculator and implements FVGStopLossCalculator.
	ZoneBasedStopLossCalculator models.ZoneBasedStopLossCalculator
)

// Compile-time interface verification
var (
	_ interfaces.FVGFilter             = (*DirectionFilter)(nil)
	_ interfaces.FVGFilter             = (*BOSLeadsToFilter)(nil)
	_ interfaces.FVGEntryCalculator    = (*DefaultEntryCalculator)(nil)
	_ interfaces.FVGStopLossCalculator = (*ZoneBasedStopLossCalculator)(nil)
)

// --- Filter Implementations ---

// Filter implements FVGFilter for DirectionFilter.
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

// Filter implements FVGFilter for BOSRangeFilter.
// Keeps only FVGs within the price range defined by the two most recent BOS levels.
// The range is [lowest low between BOS candles] to [highest high between BOS candles]
// EXCLUDING the BOS candles themselves.
// If fewer than 2 BOS levels are available or no candles between them, the filter is a no-op.
func (f *BOSRangeFilter) Filter(zones []models.FVGZone) []models.FVGZone {
	if len(f.BOSLevels) < 2 || len(f.Candles) == 0 {
		return zones
	}
	priorBOS := f.BOSLevels[len(f.BOSLevels)-2]
	lastBOS := f.BOSLevels[len(f.BOSLevels)-1]

	// Validate indices
	priorIdx := priorBOS.Index
	lastIdx := lastBOS.Index
	if priorIdx < 0 || priorIdx >= len(f.Candles) || lastIdx < 0 || lastIdx >= len(f.Candles) {
		return zones
	}

	// Ensure startIdx < endIdx for iteration
	startIdx, endIdx := priorIdx, lastIdx
	if startIdx > endIdx {
		startIdx, endIdx = endIdx, startIdx
	}

	// Check if there are candles between the two BOS (excluding both BOS candles)
	if endIdx-startIdx < 2 {
		// No candles between BOS, skip filter
		return zones
	}

	// Find lowest low and highest high BETWEEN the two BOS candles (EXCLUDING the BOS candles)
	lowestLow := f.Candles[startIdx+1].Low
	highestHigh := f.Candles[startIdx+1].High
	for i := startIdx + 1; i < endIdx; i++ {
		if f.Candles[i].Low < lowestLow {
			lowestLow = f.Candles[i].Low
		}
		if f.Candles[i].High > highestHigh {
			highestHigh = f.Candles[i].High
		}
	}

	lo := lowestLow
	hi := highestHigh

	var valid []models.FVGZone
	for _, fvg := range zones {
		// FVG must overlap with the BOS range (not be completely outside)
		if fvg.GapTop >= lo && fvg.GapBottom <= hi {
			valid = append(valid, fvg)
		}
	}
	return valid
}

// Filter implements FVGFilter for BOSLeadsToFilter.
// Validates that an FVG is part of valid market structure.
// FVGs that form AFTER the last BOS are valid (retracement opportunities after structure break).
// The age limit is handled separately by the age filter.
func (f *BOSLeadsToFilter) Filter(zones []models.FVGZone) []models.FVGZone {
	if len(f.BOSLevels) == 0 {
		return nil // No BOS levels means no valid FVGs
	}

	// Find the last BOS index
	lastBOSIdx := f.BOSLevels[len(f.BOSLevels)-1].Index

	var valid []models.FVGZone
	for _, fvg := range zones {
		// FVGs AFTER the last BOS are valid (retracement FVGs after structure change)
		// Age limit is handled by the separate age filter
		if fvg.FVGCandleIdx >= lastBOSIdx {
			valid = append(valid, fvg)
		}
	}
	return valid
}

// --- Calculator Implementations ---

// Calculate implements FVGEntryCalculator for DefaultEntryCalculator.
// Calculates entry at a percentage of the FVG gap.
func (c *DefaultEntryCalculator) Calculate(fvg models.FVGZone, entryLevelPct float64) float64 {
	return fvg.GapBottom + (fvg.GapTop-fvg.GapBottom)*entryLevelPct
}

// --- Stop Loss Implementations ---

// Calculate implements FVGStopLossCalculator for ZoneBasedStopLossCalculator.
// Calculates SL at the opposite side of the FVG zone (exact zone edge; no buffer here).
// Execution must not apply sl_buffer_percent again — that caused double-buffering.
// For Long: SL at GapBottom; for Short: SL at GapTop.
func (c *ZoneBasedStopLossCalculator) Calculate(fvg models.FVGZone, direction string, entryPrice float64, buffer float64) float64 {
	_ = buffer // retained for interface compatibility; SL is not buffered in detection
	switch direction {
	case models.DirectionBullish, models.TradeSideLong:
		return fvg.GapBottom
	default:
		return fvg.GapTop
	}
}

// --- Pipeline ---

// FVGDetectionPipeline orchestrates FVG detection with filters and validators.
type FVGDetectionPipeline struct {
	Filters         []interfaces.FVGFilter
	EntryCalculator interfaces.FVGEntryCalculator
	SLCalculator    interfaces.FVGStopLossCalculator
	DebugLog        func(msg string, fields map[string]any)
}

// NewFVGDetectionPipeline creates a pipeline with default implementations.
// candles: timeframe candles for FVG detection (e.g., 15m)
// swingCandles: timeframe candles for SL swing detection (e.g., 1m) - not used with zone-based SL
// bosLevels: BOS levels from CHOCH detection for range filtering (nil to skip)
func NewFVGDetectionPipeline(cfg models.PatternConfig, candles models.CandleSlice, swingCandles models.CandleSlice, direction string, zoneLow, zoneHigh float64, bosLevels []models.BOSLevel) *FVGDetectionPipeline {
	pipeline := &FVGDetectionPipeline{
		EntryCalculator: &DefaultEntryCalculator{},
		// Use zone-based SL: SL is placed at the opposite side of the FVG zone
		SLCalculator: &ZoneBasedStopLossCalculator{},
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

	// Add BOS leads-to filter: FVG must have led to a BOS (impulsive move broke structure)
	// This is the most important filter - ensures FVG was part of a valid structure break
	if len(bosLevels) > 0 {
		pipeline.Filters = append(pipeline.Filters, &BOSLeadsToFilter{
			BOSLevels: bosLevels,
			Candles:   candles,
			Direction: internalDir,
		})
	}

	// Add BOS range filter: keep only FVGs formed between the last two BOS levels
	if len(bosLevels) >= 2 {
		pipeline.Filters = append(pipeline.Filters, &BOSRangeFilter{
			BOSLevels: bosLevels,
			Candles:   candles,
			Direction: internalDir,
		})
	}

	return pipeline
}

// RunAll executes the pipeline and returns ALL valid FVGs with entry details.
func (p *FVGDetectionPipeline) RunAll(zones []models.FVGZone, direction string, zoneLow, zoneHigh float64, cfg models.PatternConfig) []*models.FVGEntryResult {
	debugLog := func(msg string, fields map[string]any) {
		if p.DebugLog != nil {
			p.DebugLog(msg, fields)
		}
	}

	// Apply all filters
	filtered := zones
	for i, filter := range p.Filters {
		beforeCount := len(filtered)
		filtered = filter.Filter(filtered)
		if beforeCount > len(filtered) {
			debugLog("FVG: filter reduced zones", map[string]any{
				"filter_idx":   i,
				"before_count": beforeCount,
				"after_count":  len(filtered),
			})
		}
		if len(filtered) == 0 {
			debugLog("FVG: all zones filtered out", map[string]any{"filter_idx": i})
			return nil
		}
	}

	debugLog("FVG: after filters", map[string]any{"remaining": len(filtered)})

	// Build list of valid FVGs (those with valid SL)
	var results []*models.FVGEntryResult

	for idx, fvg := range filtered {
		entryPrice := p.EntryCalculator.Calculate(fvg, cfg.FVGEntryLevelPct)

		// Calculate SL using entry price to validate swing is on correct side (no buffer at watchlist level)
		slPrice := p.SLCalculator.Calculate(fvg, direction, entryPrice, 0)

		// Reject FVG if no valid swing point found for SL (no fallbacks)
		if slPrice == 0 {
			debugLog("FVG: no valid swing for SL", map[string]any{
				"fvg_idx":     idx,
				"entry_price": entryPrice,
				"direction":   direction,
				"gap_top":     fvg.GapTop,
				"gap_bottom":  fvg.GapBottom,
			})
			continue
		}

		debugLog("FVG: valid pattern found", map[string]any{
			"fvg_idx":     idx,
			"entry_price": entryPrice,
			"sl_price":    slPrice,
			"gap_top":     fvg.GapTop,
			"gap_bottom":  fvg.GapBottom,
		})

		results = append(results, &models.FVGEntryResult{
			FVG:        fvg,
			EntryPrice: entryPrice,
			StopLoss:   slPrice,
		})
	}

	return results
}
