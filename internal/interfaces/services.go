// Package interfaces defines contracts for exchange APIs, repositories, and services.
package interfaces

import (
	"context"

	"github.com/asifr/quant-trading/internal/models"
)

// =============================================================================
// Service Interfaces
// =============================================================================

// VolumeProfileService defines the contract for volume profile analysis service.
// This replaces the old DirectionService and LiquidationService.
type VolumeProfileService interface {
	// GetVolumeProfile retrieves Volume Profile data for a symbol.
	GetVolumeProfile(ctx context.Context, symbol string) (*models.VolumeProfileCacheData, error)

	// GetAllVolumeProfiles retrieves all Volume Profile data.
	GetAllVolumeProfiles(ctx context.Context) (map[string]*models.VolumeProfileCacheData, error)

	// Run runs the volume profile service continuously.
	Run(ctx context.Context, intervalSeconds int) error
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

// TrailingSLCalculator defines the contract for trade management calculations.
// Note: Swing-based trailing has been replaced by CHOCH exit strategy.
// This interface now handles max TP payout and breakeven logic.
type TrailingSLCalculator interface {
	// CalculateTrailingSL checks for max TP payout and breakeven conditions.
	// Returns the new SL price, profit multiple, whether to update, update type, and error.
	// updateType is "breakeven" or "close_position"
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

// =============================================================================
// FVG (Fair Value Gap) Interfaces
// =============================================================================

// FVGFilter filters FVG zones based on specific criteria.
type FVGFilter interface {
	// Filter filters FVG zones based on implementation-specific criteria.
	Filter(zones []models.FVGZone) []models.FVGZone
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
