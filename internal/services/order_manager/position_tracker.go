package order_manager

import (
	"context"
	"strconv"

	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// PositionTracker implements interfaces.PositionTracker.
type PositionTracker struct {
	api interfaces.ExchangeAPI
	log *logger.Logger
}

// Compile-time interface verification
var _ interfaces.PositionTracker = (*PositionTracker)(nil)

// NewPositionTracker creates a new position tracker.
func NewPositionTracker(api interfaces.ExchangeAPI, log *logger.Logger) *PositionTracker {
	return &PositionTracker{
		api: api,
		log: log,
	}
}

// GetActivePositions returns all active positions (non-zero active_pos).
func (t *PositionTracker) GetActivePositions(ctx context.Context) ([]models.Position, error) {
	positions, err := t.api.GetOpenPositions(ctx)
	if err != nil {
		return nil, err
	}

	var activePositions []models.Position

	for _, pos := range positions {
		// Extract active_pos (can be float64 or int)
		var activePos float64
		switch v := pos["active_pos"].(type) {
		case float64:
			activePos = v
		case int:
			activePos = float64(v)
		case string:
			if f, err := strconv.ParseFloat(v, 64); err == nil {
				activePos = f
			}
		}

		// Skip positions with zero active_pos
		if activePos == 0 {
			continue
		}

		// Extract other fields
		positionID, _ := pos["id"].(string)
		pair, _ := pos["pair"].(string)
		side, _ := pos["side"].(string)
		avgPrice, _ := pos["avg_price"].(float64)
		leverage, _ := pos["leverage"].(float64)
		markPrice, _ := pos["mark_price"].(float64)
		liquidationPrice, _ := pos["liquidation_price"].(float64)
		tpTrigger, _ := pos["take_profit_trigger"].(float64)
		slTrigger, _ := pos["stop_loss_trigger"].(float64)

		// Derive side from active_pos if not set
		if side == "" {
			if activePos > 0 {
				side = "long"
			} else {
				side = "short"
			}
		}

		// Convert pair to symbol
		symbol := t.api.ConvertPairToSymbol(pair)

		activePositions = append(activePositions, models.Position{
			ID:               positionID,
			Pair:             pair,
			Symbol:           symbol,
			Side:             side,
			ActivePos:        activePos,
			AvgPrice:         avgPrice,
			CurrentSL:        slTrigger,
			CurrentTP:        tpTrigger,
			Leverage:         leverage,
			MarkPrice:        markPrice,
			LiquidationPrice: liquidationPrice,
		})
	}

	return activePositions, nil
}

// UpdatePositionSL updates the stop loss for a position.
func (t *PositionTracker) UpdatePositionSL(ctx context.Context, positionID string, pair string, newSL float64) error {
	_, err := t.api.CreatePositionTPSL(ctx, positionID, pair, 0, newSL)
	return err
}
