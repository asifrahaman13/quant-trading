// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"

	"github.com/asifr/quant-trading/internal/models"
)

// DirectionService defines the contract for direction analysis service (Service A).
type DirectionService interface {
	// AnalyzeSymbol analyzes market direction for a single symbol.
	// Returns symbol, direction, hasCHOCH, chochFrom, chochBrokenLevel, and any error.
	AnalyzeSymbol(ctx context.Context, symbol string) (string, string, bool, string, float64, error)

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
	// AnalyzeSymbol analyzes and potentially executes trades for a single symbol.
	AnalyzeSymbol(ctx context.Context, symbol string) *models.TradeResult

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

// TrailingSLCalculator defines the contract for trailing stop loss calculations.
type TrailingSLCalculator interface {
	// CalculateTrailingSL calculates a new trailing stop loss based on swing points.
	// Returns the new SL price, progress percentage toward TP, and whether an update should be made.
	CalculateTrailingSL(
		ctx context.Context,
		symbol string,
		side string,
		avgPrice float64,
		currentPrice float64,
		currentSL float64,
		currentTP float64,
	) (newSL float64, progressPct float64, shouldUpdate bool, err error)
}

// PositionTracker defines the contract for tracking and managing positions.
type PositionTracker interface {
	// GetActivePositions returns all active positions (non-zero active_pos).
	GetActivePositions(ctx context.Context) ([]Position, error)

	// UpdatePositionSL updates the stop loss for a position.
	UpdatePositionSL(ctx context.Context, positionID string, pair string, newSL float64) error
}

// Position represents an active trading position.
type Position struct {
	ID               string
	Pair             string
	Symbol           string
	Side             string  // "long" or "short"
	ActivePos        float64 // Positive for long, negative for short
	AvgPrice         float64
	CurrentSL        float64 // stop_loss_trigger
	CurrentTP        float64 // take_profit_trigger
	Leverage         float64
	MarkPrice        float64
	LiquidationPrice float64
}

// PatternDetector defines the contract for pattern detection algorithms.
type PatternDetector interface {
	// DetectPatterns detects trading patterns in the given candle data.
	DetectPatterns(candles models.CandleSlice, direction string, config PatternConfig) []PatternResult
}

// PatternConfig holds configuration for pattern detection.
type PatternConfig struct {
	CHOCHEnabled                          bool
	CHOCHTimeframe                        string
	CHOCHCandles                          int
	CHOCHAnalysisCandles                  int
	CHOCHSwingLookback                    int
	CHOCHRequireLiquidationZoneTouch      bool
	CHOCHAsDirectEntry                    bool
	CHOCHEntryLevelPct                    float64
	CHOCHMaxAgeCandles                    int
	CHOCHConfirmationEnabled              bool
	CHOCHConfirmationLookback             int
	CHOCHConfirmationRequiredCount        int
	OrderBlockEnabled                     bool
	OrderBlockRequireLiquidationZoneTouch bool
	OrderBlockMinCandles                  int
	OrderBlockMaxAgeCandles               int
	OrderBlockValidation                  bool
	OrderBlockMinStrength                 float64
	OrderBlockEntryLevelPct               float64
	FVGEnabled                            bool
	FVGRequireLiquidationZoneTouch        bool
	FVGEntryLevelPct                      float64
	FVGSelectionStrategy                  string
	FVGMinGapATRPct                       float64
	TouchAndGoEnabled                     bool
	TouchAndGoLookback                    int
	TouchAndGoMinWickPct                  float64
	TouchAndGoRespectLookback             int
	SLBufferPercent                       float64
}

// PatternResult represents a detected pattern.
type PatternResult struct {
	PatternType    string
	Direction      string
	EntryPrice     float64
	StopLoss       float64
	TakeProfit     float64
	Confidence     float64
	PatternCandle  *models.Candle
	AdditionalInfo map[string]interface{}
}

// SwingAnalyzer defines the contract for swing point analysis.
type SwingAnalyzer interface {
	// FindSwingPoints detects swing highs and swing lows in the candle data.
	FindSwingPoints(candles models.CandleSlice, config SwingConfig) (swingHighs, swingLows []models.SwingPoint)

	// FilterSwingsByDirection filters swing points based on market direction.
	FilterSwingsByDirection(candles models.CandleSlice, swingHighs, swingLows []models.SwingPoint, direction string) (filteredHighs, filteredLows []models.SwingPoint)
}

// SwingConfig holds configuration for swing point detection.
type SwingConfig struct {
	Lookback                  int
	FilterManipulation        bool
	ManipulationWickThreshold float64
	ManipulationATRMultiplier float64
}

// MarketStructureAnalyzer defines the contract for market structure analysis.
type MarketStructureAnalyzer interface {
	// AnalyzeMarketStructure analyzes market structure to determine direction.
	AnalyzeMarketStructure(candles models.CandleSlice, config MarketStructureConfig) *MarketStructureResult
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

// MarketStructureResult represents the result of market structure analysis.
type MarketStructureResult struct {
	Direction              string
	SwingHighs             []models.SwingPoint
	SwingLows              []models.SwingPoint
	TiebreakerInconclusive bool
}

// FVGFilter filters FVG zones based on specific criteria.
type FVGFilter interface {
	Filter(zones []models.FVGZone) []models.FVGZone
}

// FVGSelector selects the best FVG from a list based on strategy.
type FVGSelector interface {
	Select(zones []models.FVGZone) *models.FVGZone
}

// FVGEntryValidator validates if an entry price is valid for a given direction.
type FVGEntryValidator interface {
	IsValid(entryPrice float64, direction string, zoneLow, zoneHigh float64) bool
}

// FVGEntryCalculator calculates entry price for an FVG.
type FVGEntryCalculator interface {
	Calculate(fvg models.FVGZone, entryLevelPct float64) float64
}

// FVGStopLossCalculator calculates stop loss for an FVG entry.
type FVGStopLossCalculator interface {
	Calculate(fvg models.FVGZone, direction string, protectedSwing float64, buffer float64) float64
}

// =============================================================================
// Liquidation Zone Generator Interfaces
// =============================================================================

// ZoneGeneratorConfig holds configuration for zone generation.
type ZoneGeneratorConfig struct {
	// OTE (Fib retracement) settings
	FibRetracementLow  float64
	FibRetracementHigh float64

	// Order Block settings
	OrderBlockMinCandles    int
	OrderBlockMaxAgeCandles int
	OrderBlockMinStrength   float64

	// FVG settings
	FVGMinGapATRPct float64
}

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
