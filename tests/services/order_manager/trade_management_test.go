package order_manager_test

import (
	"context"
	"testing"
	"time"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/tests/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// =============================================================================
// Trade Management Tests
// =============================================================================

// TradeManagementConfig represents configuration for trade management
type TradeManagementConfig struct {
	BreakevenTriggerPct float64 // Profit % to trigger breakeven
	BreakevenBufferPct  float64 // Buffer above entry for breakeven SL
	MaxTPPayoutPct      float64 // Max TP payout percentage
	PartialClosePct     float64 // Percentage to close at partial TP
}

// DefaultTradeManagementConfig returns default configuration
func DefaultTradeManagementConfig() TradeManagementConfig {
	return TradeManagementConfig{
		BreakevenTriggerPct: 1.0,  // Move to breakeven at 1% profit
		BreakevenBufferPct:  0.1,  // 0.1% buffer above entry
		MaxTPPayoutPct:      5.5,  // Max 5.5% TP
		PartialClosePct:     50.0, // Close 50% at partial TP
	}
}

// TradeState represents the current state of a trade
type TradeState struct {
	Symbol       string
	Side         string
	EntryPrice   float64
	CurrentPrice float64
	CurrentSL    float64
	CurrentTP    float64
	Quantity     float64
	OpenedAt     time.Time
}

// TradeManagementResult represents the result of trade management check
type TradeManagementResult struct {
	ShouldUpdateSL  bool
	NewSL           float64
	ShouldClose     bool
	CloseReason     string
	ProfitPct       float64
	ShouldPartial   bool
	PartialQuantity float64
}

// CheckTradeManagement checks if trade needs management actions
func CheckTradeManagement(state TradeState, cfg TradeManagementConfig) TradeManagementResult {
	result := TradeManagementResult{}

	isLong := state.Side == models.TradeSideLong || state.Side == string(models.DirectionLong)

	// Calculate current profit percentage
	if isLong {
		result.ProfitPct = ((state.CurrentPrice - state.EntryPrice) / state.EntryPrice) * 100
	} else {
		result.ProfitPct = ((state.EntryPrice - state.CurrentPrice) / state.EntryPrice) * 100
	}

	// Check for breakeven trigger
	if result.ProfitPct >= cfg.BreakevenTriggerPct {
		var breakevenSL float64
		if isLong {
			breakevenSL = state.EntryPrice * (1 + cfg.BreakevenBufferPct/100)
			// Only update if new SL is better (higher for long)
			if breakevenSL > state.CurrentSL {
				result.ShouldUpdateSL = true
				result.NewSL = breakevenSL
			}
		} else {
			breakevenSL = state.EntryPrice * (1 - cfg.BreakevenBufferPct/100)
			// Only update if new SL is better (lower for short)
			if breakevenSL < state.CurrentSL {
				result.ShouldUpdateSL = true
				result.NewSL = breakevenSL
			}
		}
	}

	// Check for max TP payout
	if result.ProfitPct >= cfg.MaxTPPayoutPct {
		result.ShouldClose = true
		result.CloseReason = "max_tp_payout"
	}

	return result
}

// =============================================================================
// Breakeven Tests
// =============================================================================

func TestTradeManagement_Breakeven_Long(t *testing.T) {
	cfg := DefaultTradeManagementConfig()

	t.Run("moves_to_breakeven_at_trigger", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 101.5, // 1.5% profit
			CurrentSL:    98.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.True(t, result.ShouldUpdateSL)
		assert.Greater(t, result.NewSL, state.EntryPrice)
		assert.InDelta(t, 100.1, result.NewSL, 0.01) // Entry + 0.1% buffer
	})

	t.Run("no_breakeven_before_trigger", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 100.5, // 0.5% profit - below trigger
			CurrentSL:    98.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.False(t, result.ShouldUpdateSL)
	})

	t.Run("no_update_if_sl_already_better", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 102.0, // 2% profit
			CurrentSL:    101.0, // SL already above breakeven
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		// Should not update since current SL is already better
		assert.False(t, result.ShouldUpdateSL)
	})
}

func TestTradeManagement_Breakeven_Short(t *testing.T) {
	cfg := DefaultTradeManagementConfig()

	t.Run("moves_to_breakeven_at_trigger", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideShort,
			EntryPrice:   100.0,
			CurrentPrice: 98.5, // 1.5% profit
			CurrentSL:    102.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.True(t, result.ShouldUpdateSL)
		assert.Less(t, result.NewSL, state.EntryPrice)
		assert.InDelta(t, 99.9, result.NewSL, 0.01) // Entry - 0.1% buffer
	})

	t.Run("no_breakeven_before_trigger", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideShort,
			EntryPrice:   100.0,
			CurrentPrice: 99.5, // 0.5% profit - below trigger
			CurrentSL:    102.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.False(t, result.ShouldUpdateSL)
	})
}

// =============================================================================
// Max TP Payout Tests
// =============================================================================

func TestTradeManagement_MaxTPPayout(t *testing.T) {
	cfg := DefaultTradeManagementConfig()

	t.Run("closes_at_max_tp_long", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 106.0, // 6% profit - exceeds 5.5% max
			CurrentSL:    98.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.True(t, result.ShouldClose)
		assert.Equal(t, "max_tp_payout", result.CloseReason)
	})

	t.Run("closes_at_max_tp_short", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideShort,
			EntryPrice:   100.0,
			CurrentPrice: 94.0, // 6% profit - exceeds 5.5% max
			CurrentSL:    102.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.True(t, result.ShouldClose)
		assert.Equal(t, "max_tp_payout", result.CloseReason)
	})

	t.Run("no_close_below_max_tp", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 104.0, // 4% profit - below 5.5% max
			CurrentSL:    98.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.False(t, result.ShouldClose)
	})
}

// =============================================================================
// Trade State Persistence Tests
// =============================================================================

func TestTradeManagement_StatePersistence(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("trade_state_persists_correctly", func(t *testing.T) {
		pair := "B-BTC_USDT"
		symbol := "BTCUSDT"

		tradeData := builder.CreateTradeCacheData(pair, symbol, models.TradeSideLong, 50000.0, 49000.0, 55000.0)
		err := redis.SetTrade(ctx, pair, tradeData, 24*time.Hour)
		require.NoError(t, err)

		retrieved, err := redis.GetTrade(ctx, pair)
		require.NoError(t, err)

		assert.Equal(t, pair, retrieved.Pair)
		assert.Equal(t, symbol, retrieved.Symbol)
		assert.Equal(t, models.TradeSideLong, retrieved.Side)
		assert.Equal(t, 50000.0, retrieved.Entry)
		assert.Equal(t, 49000.0, retrieved.OriginalSL)
		assert.Equal(t, 55000.0, retrieved.OriginalTP)
	})

	t.Run("trade_state_updates_correctly", func(t *testing.T) {
		pair := "B-ETH_USDT"
		symbol := "ETHUSDT"

		// Initial trade
		tradeData := builder.CreateTradeCacheData(pair, symbol, models.TradeSideShort, 3000.0, 3100.0, 2700.0)
		err := redis.SetTrade(ctx, pair, tradeData, 24*time.Hour)
		require.NoError(t, err)

		// Update SL (breakeven)
		tradeData.OriginalSL = 2990.0 // Moved to breakeven
		err = redis.SetTrade(ctx, pair, tradeData, 24*time.Hour)
		require.NoError(t, err)

		retrieved, err := redis.GetTrade(ctx, pair)
		require.NoError(t, err)

		assert.Equal(t, 2990.0, retrieved.OriginalSL)
	})
}

// =============================================================================
// Position Tracking Tests
// =============================================================================

func TestTradeManagement_PositionTracking(t *testing.T) {
	t.Run("calculates_unrealized_pnl_long", func(t *testing.T) {
		entryPrice := 50000.0
		currentPrice := 52000.0
		quantity := 0.1

		unrealizedPnL := (currentPrice - entryPrice) * quantity
		unrealizedPnLPct := ((currentPrice - entryPrice) / entryPrice) * 100

		assert.Equal(t, 200.0, unrealizedPnL)
		assert.Equal(t, 4.0, unrealizedPnLPct)
	})

	t.Run("calculates_unrealized_pnl_short", func(t *testing.T) {
		entryPrice := 3000.0
		currentPrice := 2850.0
		quantity := 1.0

		unrealizedPnL := (entryPrice - currentPrice) * quantity
		unrealizedPnLPct := ((entryPrice - currentPrice) / entryPrice) * 100

		assert.Equal(t, 150.0, unrealizedPnL)
		assert.Equal(t, 5.0, unrealizedPnLPct)
	})

	t.Run("calculates_loss_correctly", func(t *testing.T) {
		entryPrice := 100.0
		currentPrice := 98.0
		quantity := 10.0

		unrealizedPnL := (currentPrice - entryPrice) * quantity
		unrealizedPnLPct := ((currentPrice - entryPrice) / entryPrice) * 100

		assert.Equal(t, -20.0, unrealizedPnL)
		assert.Equal(t, -2.0, unrealizedPnLPct)
	})
}

// =============================================================================
// Multiple Position Tests
// =============================================================================

func TestTradeManagement_MultiplePositions(t *testing.T) {
	ctx := context.Background()
	redis := mocks.NewEnhancedMockRedis("test")
	builder := mocks.NewTestDataBuilder()

	t.Run("tracks_multiple_positions", func(t *testing.T) {
		positions := []struct {
			pair   string
			symbol string
			side   string
			entry  float64
		}{
			{"B-BTC_USDT", "BTCUSDT", models.TradeSideLong, 50000.0},
			{"B-ETH_USDT", "ETHUSDT", models.TradeSideShort, 3000.0},
			{"B-SOL_USDT", "SOLUSDT", models.TradeSideLong, 150.0},
		}

		// Create all positions
		for _, pos := range positions {
			tradeData := builder.CreateTradeCacheData(pos.pair, pos.symbol, pos.side, pos.entry, pos.entry*0.98, pos.entry*1.05)
			err := redis.SetTrade(ctx, pos.pair, tradeData, 24*time.Hour)
			require.NoError(t, err)
		}

		// Verify all positions exist
		for _, pos := range positions {
			retrieved, err := redis.GetTrade(ctx, pos.pair)
			require.NoError(t, err)
			assert.Equal(t, pos.symbol, retrieved.Symbol)
			assert.Equal(t, pos.side, retrieved.Side)
		}
	})
}

// =============================================================================
// Edge Cases
// =============================================================================

func TestTradeManagement_EdgeCases(t *testing.T) {
	cfg := DefaultTradeManagementConfig()

	t.Run("handles_zero_profit", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 100.0, // No profit
			CurrentSL:    98.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.False(t, result.ShouldUpdateSL)
		assert.False(t, result.ShouldClose)
		assert.Equal(t, 0.0, result.ProfitPct)
	})

	t.Run("handles_negative_profit", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 98.0, // -2% loss
			CurrentSL:    97.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.False(t, result.ShouldUpdateSL)
		assert.False(t, result.ShouldClose)
		assert.Equal(t, -2.0, result.ProfitPct)
	})

	t.Run("handles_exactly_at_trigger", func(t *testing.T) {
		state := TradeState{
			Side:         models.TradeSideLong,
			EntryPrice:   100.0,
			CurrentPrice: 101.0, // Exactly 1% profit
			CurrentSL:    98.0,
			Quantity:     1.0,
		}

		result := CheckTradeManagement(state, cfg)

		assert.True(t, result.ShouldUpdateSL)
	})
}

// =============================================================================
// Benchmark Tests
// =============================================================================

func BenchmarkTradeManagement(b *testing.B) {
	cfg := DefaultTradeManagementConfig()
	state := TradeState{
		Side:         models.TradeSideLong,
		EntryPrice:   50000.0,
		CurrentPrice: 52000.0,
		CurrentSL:    49000.0,
		Quantity:     0.1,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		CheckTradeManagement(state, cfg)
	}
}
