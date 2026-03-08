// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"

	"github.com/asifr/quant-trading/internal/models"
)

// =============================================================================
// Service Interfaces
// =============================================================================

// DirectionService defines the contract for direction analysis service (Service A).
type DirectionService interface {
	// AnalyzeSymbol analyzes market direction for a single symbol.
	// Returns symbol, direction, hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing, directionData, and any error.
	// The directionData is pre-built for bulk publishing (nil if error occurred).
	AnalyzeSymbol(ctx context.Context, symbol string) (string, string, bool, string, float64, float64, float64, *models.DirectionCacheData, error)

	// RunAnalysisCycle runs one complete analysis cycle for all symbols.
	RunAnalysisCycle(ctx context.Context) error

	// Run runs the direction service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// Close closes all connections.
	Close() error
}

// LiquidationService defines the contract for liquidation zone service (Service B).
type LiquidationService interface {
	// AnalyzeSymbol analyzes liquidation zones for a single symbol.
	AnalyzeSymbol(ctx context.Context, symbol string) models.LiquidationResult

	// RunAnalysisCycle runs one complete analysis cycle for all symbols.
	RunAnalysisCycle(ctx context.Context) error

	// Run runs the liquidation service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// Close closes all connections.
	Close() error
}

// ExecutionService defines the contract for execution service (Service C).
type ExecutionService interface {
	// RunAnalysisCycle runs one complete analysis cycle for all symbols.
	RunAnalysisCycle(ctx context.Context) error

	// Run runs the execution service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// Close closes all connections.
	Close() error
}

// OrderManagerService defines the contract for order manager service (Service D).
type OrderManagerService interface {
	// Run runs the order manager service continuously.
	Run(ctx context.Context) error

	// RunCycle runs a single order management cycle.
	RunCycle(ctx context.Context)

	// Close closes all connections.
	Close() error
}

// =============================================================================
// Trading & Position Interfaces
// =============================================================================

// TrailingSLCalculator defines the contract for trailing stop loss calculations.
type TrailingSLCalculator interface {
	// CalculateTrailingSL calculates a new trailing stop loss based on swing points.
	// Returns the new SL price, profit multiple (times SL distance), whether to update, update type, and error.
	// updateType is "breakeven" or "trailing"
	CalculateTrailingSL(
		ctx context.Context,
		pair string,
		symbol string,
		side string,
		avgPrice float64,
		currentPrice float64,
		currentSL float64,
		currentTP float64,
	) (newSL float64, profitMultiple float64, shouldUpdate bool, updateType string, err error)
}

// PositionTracker defines the contract for tracking and managing positions.
type PositionTracker interface {
	// GetActivePositions returns all active positions (non-zero active_pos).
	GetActivePositions(ctx context.Context) ([]models.Position, error)

	// UpdatePositionSL updates the stop loss for a position.
	UpdatePositionSL(ctx context.Context, positionID string, pair string, newSL float64) error
}

// =============================================================================
// Pattern Detection Interfaces
// =============================================================================

// PatternDetector defines the contract for pattern detection algorithms.
type PatternDetector interface {
	// DetectPatterns detects trading patterns in the given candle data.
	DetectPatterns(candles models.CandleSlice, direction string, config models.PatternConfig) []models.PatternResult
}

// SwingAnalyzer defines the contract for swing point analysis.
type SwingAnalyzer interface {
	// FindSwingPoints detects swing highs and swing lows in the candle data.
	FindSwingPoints(candles models.CandleSlice, config models.SwingConfig) (swingHighs, swingLows []models.SwingPoint)

	// FilterSwingsByDirection filters swing points based on market direction.
	FilterSwingsByDirection(candles models.CandleSlice, swingHighs, swingLows []models.SwingPoint, direction string) (filteredHighs, filteredLows []models.SwingPoint)
}

// MarketStructureAnalyzer defines the contract for market structure analysis.
type MarketStructureAnalyzer interface {
	// AnalyzeMarketStructure analyzes market structure to determine direction.
	AnalyzeMarketStructure(candles models.CandleSlice, config models.MarketStructureConfig) *models.MarketStructureResult
}

// CHOCHDetector defines the contract for CHOCH (Change of Character) detection.
type CHOCHDetector interface {
	// DetectCHOCH detects Change of Character patterns in the candle data.
	DetectCHOCH(candles models.CandleSlice, config models.PatternConfig) *models.CHOCHResult
}

// OrderBlockDetector defines the contract for Order Block detection.
type OrderBlockDetector interface {
	// DetectOrderBlocks detects Order Block patterns in the candle data.
	DetectOrderBlocks(candles models.CandleSlice, direction string) []models.OrderBlockResult

	// DetectMostRecentOrderBlock finds the most recent Order Block.
	DetectMostRecentOrderBlock(candles models.CandleSlice, direction string) *models.OrderBlockResult
}

// =============================================================================
// FVG (Fair Value Gap) Interfaces
// =============================================================================

// FVGDetector defines the contract for FVG detection.
type FVGDetector interface {
	// DetectFVGs detects Fair Value Gap patterns in the candle data.
	DetectFVGs(candles models.CandleSlice, direction string) []models.FVGZone
}

// FVGFilter filters FVG zones based on specific criteria.
type FVGFilter interface {
	// Filter filters FVG zones based on implementation-specific criteria.
	Filter(zones []models.FVGZone) []models.FVGZone
}

// FVGEntryValidator validates if an entry price is valid for a given direction.
type FVGEntryValidator interface {
	// IsValid checks if the entry price is valid for the given direction and zone.
	IsValid(entryPrice float64, direction string, zoneLow, zoneHigh float64) bool
}

// FVGEntryCalculator calculates entry price for an FVG.
type FVGEntryCalculator interface {
	// Calculate calculates the entry price for an FVG based on entry level percentage.
	Calculate(fvg models.FVGZone, entryLevelPct float64) float64
}

// FVGStopLossCalculator calculates stop loss for an FVG entry.
type FVGStopLossCalculator interface {
	// Calculate calculates the stop loss price for an FVG entry.
	Calculate(fvg models.FVGZone, direction string, entryPrice float64, buffer float64) float64
}

// =============================================================================
// Liquidation Zone Generator Interfaces
// =============================================================================

// ZoneGenerator generates liquidation zones from candle data.
type ZoneGenerator interface {
	// GenerateZones generates zones for the given direction.
	GenerateZones(candles models.CandleSlice, direction string, currentPrice float64) []models.LiquidationZone
}

// OTEZoneGenerator generates OTE (Optimal Trade Entry) zones using Fib retracement.
type OTEZoneGenerator interface {
	ZoneGenerator
}

// OrderBlockZoneGenerator generates Order Block zones on the HTF.
type OrderBlockZoneGenerator interface {
	ZoneGenerator
}

// FVGZoneGenerator generates Fair Value Gap zones on the HTF.
type FVGZoneGenerator interface {
	ZoneGenerator
}

// CompositeZoneGenerator combines multiple zone generators.
type CompositeZoneGenerator interface {
	// AddGenerator adds a zone generator to the composite.
	AddGenerator(name string, generator ZoneGenerator)

	// GenerateAllZones generates zones from all enabled generators.
	GenerateAllZones(candles models.CandleSlice, direction string, currentPrice float64) []models.LiquidationZone
}

// =============================================================================
// LTF Confirmation Detection Interfaces
// =============================================================================

// CandlestickPatternDetector defines the interface for candlestick pattern detection.
type CandlestickPatternDetector interface {
	// CheckEngulfingPair checks if a candle pair forms an engulfing pattern.
	CheckEngulfingPair(current, previous *models.Candle, direction string, candleIdx int) *models.ConfirmationResult

	// IsMorningStar checks if three candles form a Morning Star pattern.
	IsMorningStar(first, star, third *models.Candle) bool

	// IsEveningStar checks if three candles form an Evening Star pattern.
	IsEveningStar(first, star, third *models.Candle) bool

	// IsTweezerBottom checks if two candles form a Tweezer Bottom pattern.
	IsTweezerBottom(first, second *models.Candle) bool

	// IsTweezerTop checks if two candles form a Tweezer Top pattern.
	IsTweezerTop(first, second *models.Candle) bool

	// IsThreeWhiteSoldiers checks if three candles form Three White Soldiers pattern.
	IsThreeWhiteSoldiers(first, second, third *models.Candle) bool

	// IsThreeBlackCrows checks if three candles form Three Black Crows pattern.
	IsThreeBlackCrows(first, second, third *models.Candle) bool
}

// ConfirmationDetector defines the interface for LTF confirmation pattern detection.
type ConfirmationDetector interface {
	// DetectZoneRejection checks if a candle touched the zone and the next candle closed in trade direction.
	DetectZoneRejection(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64) *models.ConfirmationResult

	// DetectEngulfing checks for engulfing patterns in the candles.
	DetectEngulfing(candles models.CandleSlice, direction string) *models.ConfirmationResult
}

// ZoneRejectionDetector defines the interface for zone rejection pattern detection.
type ZoneRejectionDetector interface {
	// Detect checks if a candle touched the zone and the next candle closed in trade direction.
	Detect(candles models.CandleSlice, direction string, zoneLow, zoneHigh float64) *models.ConfirmationResult
}

// EngulfingDetector defines the interface for engulfing pattern detection.
type EngulfingDetector interface {
	// Detect checks for engulfing patterns in the candles.
	Detect(candles models.CandleSlice, direction string) *models.ConfirmationResult

	// CheckPair checks if a single candle pair forms an engulfing pattern.
	CheckPair(current, previous *models.Candle, direction string, candleIdx int) *models.ConfirmationResult
}

// EntryZoneFinder defines the interface for finding entry zones.
type EntryZoneFinder interface {
	// FindZoneTouchedByCandles finds an entry zone that was touched by any of the candles.
	FindZoneTouchedByCandles(watchlist *models.WatchlistCacheData, candles models.CandleSlice) *models.EntryZone

	// DidCandleTouchZone checks if a candle touched/penetrated the zone based on direction.
	DidCandleTouchZone(candle *models.Candle, zoneLow, zoneHigh float64, direction string) bool
}

// =============================================================================
// ATR Calculator Interface
// =============================================================================

// ATRCalculator defines the interface for ATR (Average True Range) calculation.
type ATRCalculator interface {
	// Calculate calculates the ATR for the given candles.
	Calculate(candles models.CandleSlice, period int) float64
}
