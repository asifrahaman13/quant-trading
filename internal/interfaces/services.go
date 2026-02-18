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

	// Close closes all connections.
	Close() error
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
