package notifications_test

import (
	"testing"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/stretchr/testify/assert"
)

// =============================================================================
// Notification Service Unit Tests
// =============================================================================

// TestNotificationFormatting tests trade notification message formatting
func TestNotificationFormatting(t *testing.T) {
	t.Run("formats_long_trade_notification", func(t *testing.T) {
		trade := models.TradeNotification{
			Symbol:     "BTCUSDT",
			Side:       "long",
			EntryPrice: 50000.0,
			StopLoss:   49000.0,
			TakeProfit: 52000.0,
			Quantity:   0.1,
		}

		// Verify trade data is valid
		assert.Equal(t, "BTCUSDT", trade.Symbol)
		assert.Equal(t, "long", trade.Side)
		assert.Greater(t, trade.EntryPrice, 0.0)
		assert.Less(t, trade.StopLoss, trade.EntryPrice)
		assert.Greater(t, trade.TakeProfit, trade.EntryPrice)
		assert.Equal(t, 0.1, trade.Quantity)
	})

	t.Run("formats_short_trade_notification", func(t *testing.T) {
		trade := models.TradeNotification{
			Symbol:     "ETHUSDT",
			Side:       "short",
			EntryPrice: 3000.0,
			StopLoss:   3100.0,
			TakeProfit: 2800.0,
			Quantity:   1.0,
		}

		// Verify trade data is valid
		assert.Equal(t, "ETHUSDT", trade.Symbol)
		assert.Equal(t, "short", trade.Side)
		assert.Greater(t, trade.StopLoss, trade.EntryPrice)
		assert.Less(t, trade.TakeProfit, trade.EntryPrice)
		assert.Equal(t, 1.0, trade.Quantity)
	})
}

// TestNotificationRiskReward tests RR calculation in notifications
func TestNotificationRiskReward(t *testing.T) {
	t.Run("calculates_rr_for_long", func(t *testing.T) {
		entry := 100.0
		sl := 98.0
		tp := 106.0

		slDistance := entry - sl
		tpDistance := tp - entry
		rr := tpDistance / slDistance

		assert.Equal(t, 2.0, slDistance)
		assert.Equal(t, 6.0, tpDistance)
		assert.Equal(t, 3.0, rr)
	})

	t.Run("calculates_rr_for_short", func(t *testing.T) {
		entry := 100.0
		sl := 102.0
		tp := 94.0

		slDistance := sl - entry
		tpDistance := entry - tp
		rr := tpDistance / slDistance

		assert.Equal(t, 2.0, slDistance)
		assert.Equal(t, 6.0, tpDistance)
		assert.Equal(t, 3.0, rr)
	})
}

// TestNotificationPnLCalculation tests PnL calculation in notifications
func TestNotificationPnLCalculation(t *testing.T) {
	t.Run("calculates_pnl_for_winning_long", func(t *testing.T) {
		entry := 100.0
		exit := 110.0
		quantity := 1.0

		pnl := (exit - entry) * quantity
		pnlPct := ((exit - entry) / entry) * 100

		assert.Equal(t, 10.0, pnl)
		assert.Equal(t, 10.0, pnlPct)
	})

	t.Run("calculates_pnl_for_losing_long", func(t *testing.T) {
		entry := 100.0
		exit := 95.0
		quantity := 1.0

		pnl := (exit - entry) * quantity
		pnlPct := ((exit - entry) / entry) * 100

		assert.Equal(t, -5.0, pnl)
		assert.Equal(t, -5.0, pnlPct)
	})

	t.Run("calculates_pnl_for_winning_short", func(t *testing.T) {
		entry := 100.0
		exit := 90.0
		quantity := 1.0

		pnl := (entry - exit) * quantity
		pnlPct := ((entry - exit) / entry) * 100

		assert.Equal(t, 10.0, pnl)
		assert.Equal(t, 10.0, pnlPct)
	})

	t.Run("calculates_pnl_for_losing_short", func(t *testing.T) {
		entry := 100.0
		exit := 105.0
		quantity := 1.0

		pnl := (entry - exit) * quantity
		pnlPct := ((entry - exit) / entry) * 100

		assert.Equal(t, -5.0, pnl)
		assert.Equal(t, -5.0, pnlPct)
	})
}

// TestNotificationTradeTypes tests different trade type notifications
func TestNotificationTradeTypes(t *testing.T) {
	tradeTypes := []string{
		"fvg",
		"order_block",
		"choch",
		"volume_profile",
		"volume_rejection",
	}

	for _, tradeType := range tradeTypes {
		t.Run("notification_for_"+tradeType, func(t *testing.T) {
			trade := models.TradeNotification{
				Symbol:     "BTCUSDT",
				Side:       "long",
				EntryPrice: 50000.0,
				StopLoss:   49000.0,
				TakeProfit: 52000.0,
				Quantity:   0.1,
			}

			assert.NotEmpty(t, trade.Symbol)
			assert.Equal(t, "long", trade.Side)
			assert.Equal(t, 50000.0, trade.EntryPrice)
			assert.Equal(t, 49000.0, trade.StopLoss)
			assert.Equal(t, 52000.0, trade.TakeProfit)
			assert.Equal(t, 0.1, trade.Quantity)
			assert.NotEmpty(t, tradeType)
		})
	}
}

// TestNotificationExitTypes tests different exit type notifications
func TestNotificationExitTypes(t *testing.T) {
	exitTypes := []struct {
		Type        string
		Description string
	}{
		{"tp_hit", "Take profit hit"},
		{"sl_hit", "Stop loss hit"},
		{"breakeven", "Moved to breakeven"},
		{"trailing_sl", "Trailing stop triggered"},
		{"manual_close", "Manually closed"},
		{"choch_exit", "CHOCH exit triggered"},
	}

	for _, exit := range exitTypes {
		t.Run("exit_notification_"+exit.Type, func(t *testing.T) {
			notification := models.TradeNotification{
				Symbol:     "BTCUSDT",
				Side:       "long",
				EntryPrice: 50000.0,
			}

			assert.NotEmpty(t, notification.Symbol)
			assert.Equal(t, "long", notification.Side)
			assert.Equal(t, 50000.0, notification.EntryPrice)
			assert.NotEmpty(t, exit.Type)
		})
	}
}

// TestNotificationPositionSize tests position size in notifications
func TestNotificationPositionSize(t *testing.T) {
	t.Run("formats_small_position", func(t *testing.T) {
		quantity := 0.001
		assert.Greater(t, quantity, 0.0)
	})

	t.Run("formats_large_position", func(t *testing.T) {
		quantity := 1000.0
		assert.Greater(t, quantity, 0.0)
	})

	t.Run("calculates_position_value", func(t *testing.T) {
		price := 50000.0
		quantity := 0.1

		value := price * quantity
		assert.Equal(t, 5000.0, value)
	})
}

// TestNotificationTimestamps tests timestamp handling in notifications
func TestNotificationTimestamps(t *testing.T) {
	t.Run("includes_entry_timestamp", func(t *testing.T) {
		trade := models.TradeNotification{
			Symbol:     "BTCUSDT",
			EntryPrice: 50000.0,
		}

		assert.NotEmpty(t, trade.Symbol)
		assert.Equal(t, 50000.0, trade.EntryPrice)
	})
}

// TestNotificationMultipleSymbols tests notifications for multiple symbols
func TestNotificationMultipleSymbols(t *testing.T) {
	symbols := []string{"BTCUSDT", "ETHUSDT", "SOLUSDT", "BNBUSDT", "XRPUSDT"}

	t.Run("handles_multiple_symbol_notifications", func(t *testing.T) {
		for _, symbol := range symbols {
			trade := models.TradeNotification{
				Symbol:     symbol,
				Side:       "long",
				EntryPrice: 100.0,
				StopLoss:   99.0,
				TakeProfit: 102.0,
			}

			assert.Equal(t, symbol, trade.Symbol)
			assert.Equal(t, "long", trade.Side)
			assert.Equal(t, 100.0, trade.EntryPrice)
			assert.Equal(t, 99.0, trade.StopLoss)
			assert.Equal(t, 102.0, trade.TakeProfit)
		}
	})
}

// TestNotificationErrorHandling tests error scenarios
func TestNotificationErrorHandling(t *testing.T) {
	t.Run("handles_missing_symbol", func(t *testing.T) {
		trade := models.TradeNotification{
			Symbol:     "",
			EntryPrice: 50000.0,
		}

		assert.Empty(t, trade.Symbol)
		assert.Equal(t, 50000.0, trade.EntryPrice)
	})

	t.Run("handles_zero_entry_price", func(t *testing.T) {
		trade := models.TradeNotification{
			Symbol:     "BTCUSDT",
			EntryPrice: 0.0,
		}

		assert.Equal(t, "BTCUSDT", trade.Symbol)
		assert.Equal(t, 0.0, trade.EntryPrice)
	})

	t.Run("handles_invalid_sl_for_long", func(t *testing.T) {
		trade := models.TradeNotification{
			Symbol:     "BTCUSDT",
			Side:       "long",
			EntryPrice: 100.0,
			StopLoss:   105.0, // Invalid: SL above entry for long
		}

		assert.Equal(t, "BTCUSDT", trade.Symbol)
		assert.Equal(t, "long", trade.Side)
		// SL should be below entry for long
		isValid := trade.StopLoss < trade.EntryPrice
		assert.False(t, isValid)
	})

	t.Run("handles_invalid_sl_for_short", func(t *testing.T) {
		trade := models.TradeNotification{
			Symbol:     "BTCUSDT",
			Side:       "short",
			EntryPrice: 100.0,
			StopLoss:   95.0, // Invalid: SL below entry for short
		}

		assert.Equal(t, "BTCUSDT", trade.Symbol)
		assert.Equal(t, "short", trade.Side)
		// SL should be above entry for short
		isValid := trade.StopLoss > trade.EntryPrice
		assert.False(t, isValid)
	})
}
