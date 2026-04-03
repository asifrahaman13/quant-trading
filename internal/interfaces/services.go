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
type VolumeProfileService interface {
	// GetVolumeProfile retrieves Volume Profile data for a symbol.
	GetVolumeProfile(ctx context.Context, symbol string) (*models.VolumeProfileCacheData, error)

	// GetAllVolumeProfiles retrieves all Volume Profile data.
	GetAllVolumeProfiles(ctx context.Context) (map[string]*models.VolumeProfileCacheData, error)

	// Run runs the volume profile service continuously.
	Run(ctx context.Context, intervalSeconds int) error
}

// ExecutionService defines the contract for execution service.
type ExecutionService interface {
	// RunAnalysisCycle runs one complete analysis cycle for all symbols.
	RunAnalysisCycle(ctx context.Context) error

	// Run runs the execution service continuously.
	Run(ctx context.Context, intervalSeconds int) error

	// Close closes all connections.
	Close() error
}

// OrderManagerService defines the contract for order manager service.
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
