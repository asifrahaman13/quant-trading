// Package core provides FVG (Fair Value Gap) pattern detection implementations.
package core

import (
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
)

// Compile-time interface verification
var (
	_ interfaces.FVGFilter             = (*TimingFilter)(nil)
	_ interfaces.FVGFilter             = (*DirectionFilter)(nil)
	_ interfaces.FVGFilter             = (*ZoneOverlapFilter)(nil)
	_ interfaces.FVGSelector           = (*FirstFVGSelector)(nil)
	_ interfaces.FVGSelector           = (*LastFVGSelector)(nil)
	_ interfaces.FVGEntryCalculator    = (*DefaultEntryCalculator)(nil)
	_ interfaces.FVGEntryValidator     = (*OptimalZoneEntryValidator)(nil)
	_ interfaces.FVGStopLossCalculator = (*SwingBasedStopLossCalculator)(nil)
)

// --- Filter Implementations ---

// TimingFilter filters FVGs based on timing window (after extreme swing).
type TimingFilter struct {
	ExtremeSwingIdx     int
	LastClosedCandleIdx int
}

func (f *TimingFilter) Filter(zones []models.FVGZone) []models.FVGZone {
	var valid []models.FVGZone
	for _, fvg := range zones {
		if fvg.FVGCandleIdx >= f.ExtremeSwingIdx && fvg.FVGCandleIdx <= f.LastClosedCandleIdx {
			valid = append(valid, fvg)
		}
	}
	return valid
}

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

// ZoneOverlapFilter filters FVGs that overlap with the liquidation zone.
type ZoneOverlapFilter struct {
	ZoneLow  float64
	ZoneHigh float64
	Required bool
}

func (f *ZoneOverlapFilter) Filter(zones []models.FVGZone) []models.FVGZone {
	if !f.Required {
		return zones
	}
	var valid []models.FVGZone
	for _, fvg := range zones {
		if fvg.GapBottom <= f.ZoneHigh && fvg.GapTop >= f.ZoneLow {
			valid = append(valid, fvg)
		}
	}
	return valid
}

// --- Selector Implementations ---

// FirstFVGSelector selects the oldest (first) FVG.
type FirstFVGSelector struct{}

func (s *FirstFVGSelector) Select(zones []models.FVGZone) *models.FVGZone {
	if len(zones) == 0 {
		return nil
	}
	return &zones[0]
}

// LastFVGSelector selects the newest (last) FVG.
type LastFVGSelector struct{}

func (s *LastFVGSelector) Select(zones []models.FVGZone) *models.FVGZone {
	if len(zones) == 0 {
		return nil
	}
	return &zones[len(zones)-1]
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
	Candles  CandleSlice
	Lookback int
}

func (c *SwingBasedStopLossCalculator) Calculate(fvg models.FVGZone, direction string, entryPrice float64, buffer float64) float64 {
	// Find the latest valid swing point BEFORE the FVG candle
	beforeIdx := fvg.FVGCandleIdx - 1
	if beforeIdx < c.Lookback {
		return 0 // Not enough candles before FVG
	}

	switch direction {
	case models.DirectionBullish, models.TradeSideLong:
		// For long: find latest swing LOW that is BELOW entry price
		swing, found := findLatestValidSwingLow(c.Candles, beforeIdx, c.Lookback, entryPrice)
		if !found {
			return 0 // No valid swing found - reject pattern
		}
		return swing.Price * (1 - buffer)
	default:
		// For short: find latest swing HIGH that is ABOVE entry price
		swing, found := findLatestValidSwingHigh(c.Candles, beforeIdx, c.Lookback, entryPrice)
		if !found {
			return 0 // No valid swing found - reject pattern
		}
		return swing.Price * (1 + buffer)
	}
}

// findLatestValidSwingLow finds the most recent swing low that is BELOW the entry price
func findLatestValidSwingLow(candles CandleSlice, beforeOrAtIdx, lookback int, entryPrice float64) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingLow(candles, i, lookback) {
			swingPrice := candles[i].Low
			// Validate: swing low must be BELOW entry price for a valid long SL
			if swingPrice < entryPrice {
				return SwingPoint{Index: i, Price: swingPrice, Type: "low"}, true
			}
		}
	}
	return SwingPoint{}, false
}

// findLatestValidSwingHigh finds the most recent swing high that is ABOVE the entry price
func findLatestValidSwingHigh(candles CandleSlice, beforeOrAtIdx, lookback int, entryPrice float64) (SwingPoint, bool) {
	for i := beforeOrAtIdx; i >= lookback; i-- {
		if i+lookback >= len(candles) {
			continue
		}
		if IsSwingHigh(candles, i, lookback) {
			swingPrice := candles[i].High
			// Validate: swing high must be ABOVE entry price for a valid short SL
			if swingPrice > entryPrice {
				return SwingPoint{Index: i, Price: swingPrice, Type: "high"}, true
			}
		}
	}
	return SwingPoint{}, false
}

// --- Pipeline ---

// FVGDetectionPipeline orchestrates FVG detection with filters and validators.
type FVGDetectionPipeline struct {
	Filters         []interfaces.FVGFilter
	Selector        interfaces.FVGSelector
	EntryCalculator interfaces.FVGEntryCalculator
	EntryValidator  interfaces.FVGEntryValidator
	SLCalculator    interfaces.FVGStopLossCalculator
}

// NewFVGDetectionPipeline creates a pipeline with default implementations.
func NewFVGDetectionPipeline(cfg PatternConfig, chochResult *CHOCHResult, candles CandleSlice, direction string, zoneLow, zoneHigh float64) *FVGDetectionPipeline {
	pipeline := &FVGDetectionPipeline{
		EntryCalculator: &DefaultEntryCalculator{},
		EntryValidator:  &OptimalZoneEntryValidator{},
		SLCalculator: &SwingBasedStopLossCalculator{
			Candles:  candles,
			Lookback: cfg.CHOCHSwingLookback,
		},
	}

	// Add timing filter if CHOCH exists
	if chochResult != nil && chochResult.HasCHOCH {
		lastClosedIdx := len(candles) - 2
		if lastClosedIdx < 0 {
			lastClosedIdx = 0
		}
		pipeline.Filters = append(pipeline.Filters, &TimingFilter{
			ExtremeSwingIdx:     chochResult.SwingIndex,
			LastClosedCandleIdx: lastClosedIdx,
		})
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

	// Add zone overlap filter
	pipeline.Filters = append(pipeline.Filters, &ZoneOverlapFilter{
		ZoneLow:  zoneLow,
		ZoneHigh: zoneHigh,
		Required: cfg.FVGRequireLiquidationZoneTouch,
	})

	// Set selector based on strategy
	if cfg.FVGSelectionStrategy == "first" {
		pipeline.Selector = &FirstFVGSelector{}
	} else {
		pipeline.Selector = &LastFVGSelector{}
	}

	return pipeline
}

// Run executes the pipeline and returns a valid FVG with entry details.
func (p *FVGDetectionPipeline) Run(zones []models.FVGZone, direction string, zoneLow, zoneHigh float64, cfg PatternConfig, chochResult *CHOCHResult) *models.FVGEntryResult {
	// Apply all filters
	filtered := zones
	for _, filter := range p.Filters {
		filtered = filter.Filter(filtered)
		if len(filtered) == 0 {
			return nil
		}
	}

	// Try to find a valid FVG with valid entry AND valid SL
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

		return &models.FVGEntryResult{
			FVG:        fvg,
			EntryPrice: entryPrice,
			StopLoss:   slPrice,
		}
	}

	return nil
}
