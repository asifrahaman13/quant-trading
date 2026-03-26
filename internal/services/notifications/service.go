// Package notifications provides trade notification services.
package notifications

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/screenshots"
)

// Service handles trade notifications via Telegram.
type Service struct {
	telegram           *repository.TelegramRepository
	config             config.TelegramConfig
	logger             *logger.Logger
	screenshotCapturer *screenshots.Capturer
	mu                 sync.Mutex
}

// NewService creates a new notification service.
func NewService(cfg config.TelegramConfig, log *logger.Logger) (*Service, error) {
	if !cfg.Enabled {
		return nil, fmt.Errorf("telegram notifications not enabled")
	}

	telegramRepo, err := repository.NewTelegramRepository(cfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create telegram repository: %w", err)
	}

	return &Service{
		telegram:           telegramRepo,
		config:             cfg,
		logger:             log,
		screenshotCapturer: screenshots.NewCapturer(cfg.ChartBaseURL),
	}, nil
}

// Start initializes the notification service (connects to Telegram).
func (s *Service) Start(ctx context.Context) error {
	// Start screenshot capturer
	if err := s.screenshotCapturer.Start(ctx); err != nil {
		s.logger.Warn().Err(err).Msg("Failed to start screenshot capturer")
	}

	// Start Telegram connection in background
	go func() {
		if err := s.telegram.Connect(ctx); err != nil {
			s.logger.Error().Err(err).Msg("Telegram connection error")
		}
	}()

	// Wait a bit for connection
	time.Sleep(2 * time.Second)

	s.logger.Info().Msg("📱 Notification service started")
	return nil
}

// Stop shuts down the notification service.
func (s *Service) Stop() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.screenshotCapturer != nil {
		s.screenshotCapturer.Stop()
	}

	if s.telegram != nil {
		s.telegram.Close()
	}

	s.logger.Info().Msg("📱 Notification service stopped")
	return nil
}

// NotifyTradeExecution sends a trade execution notification with charts.
func (s *Service) NotifyTradeExecution(ctx context.Context, trade models.TradeNotification) error {
	s.logger.Info().
		Str("symbol", trade.Symbol).
		Str("side", trade.Side).
		Float64("entry", trade.EntryPrice).
		Msg("📤 Sending trade notification")

	// Format the trade message
	message := s.formatTradeMessage(trade)

	// Send message first
	_, err := s.telegram.SendMessage(ctx, message)
	if err != nil {
		return fmt.Errorf("failed to send message: %w", err)
	}

	// Generate and send chart images
	chartScreenshots := s.generateCharts(ctx, trade)
	if len(chartScreenshots) > 0 {
		photos := make([]repository.PhotoInput, len(chartScreenshots))
		for i, ss := range chartScreenshots {
			photos[i] = repository.PhotoInput{
				Data:     ss.Data,
				Filename: ss.Filename,
				Caption:  ss.Caption,
			}
		}

		_, err = s.telegram.SendMediaGroup(ctx, photos)
		if err != nil {
			s.logger.Warn().Err(err).Msg("Failed to send chart images")
		}
	}

	s.logger.Info().
		Str("symbol", trade.Symbol).
		Int("charts_sent", len(chartScreenshots)).
		Msg("✅ Trade notification sent")

	return nil
}

// generateCharts captures chart screenshots using headless Chrome.
func (s *Service) generateCharts(ctx context.Context, trade models.TradeNotification) []models.ChartScreenshot {
	var result []models.ChartScreenshot

	if s.screenshotCapturer == nil {
		s.logger.Debug().Msg("Screenshot capturer not available")
		return result
	}

	// Use candle counts from config
	candles := screenshots.ChartCandleCounts{
		HTF:       s.config.HTFChartCandles,
		Watchlist: s.config.WatchlistChartCandles,
		LTF:       s.config.LTFChartCandles,
	}

	// Capture all three chart types with correct timeframes
	htf, watchlist, execution, err := s.screenshotCapturer.CaptureTradeCharts(
		ctx,
		trade.Symbol,
		trade.HTFTimeframe,
		trade.WatchlistTimeframe,
		trade.LTFTimeframe,
		candles,
	)

	if err != nil {
		s.logger.Warn().Err(err).Msg("Chart capture had errors")
	}

	timestamp := time.Now().Format("20060102_150405")

	if len(htf) > 0 {
		result = append(result, models.ChartScreenshot{
			Type:     "htf",
			Symbol:   trade.Symbol,
			Data:     htf,
			Filename: fmt.Sprintf("%s_htf_%s.png", trade.Symbol, timestamp),
			Caption:  fmt.Sprintf("📊 %s - %s (Liquidation Zones)", trade.Symbol, trade.HTFTimeframe),
		})
	}

	if len(watchlist) > 0 {
		result = append(result, models.ChartScreenshot{
			Type:     "watchlist",
			Symbol:   trade.Symbol,
			Data:     watchlist,
			Filename: fmt.Sprintf("%s_watchlist_%s.png", trade.Symbol, timestamp),
			Caption:  fmt.Sprintf("📍 %s - %s (POI Zones)", trade.Symbol, trade.WatchlistTimeframe),
		})
	}

	if len(execution) > 0 {
		result = append(result, models.ChartScreenshot{
			Type:     "execution",
			Symbol:   trade.Symbol,
			Data:     execution,
			Filename: fmt.Sprintf("%s_execution_%s.png", trade.Symbol, timestamp),
			Caption:  fmt.Sprintf("🎯 %s - %s (BOS & Entry)", trade.Symbol, trade.LTFTimeframe),
		})
	}

	return result
}

// formatTradeMessage formats the trade notification message.
func (s *Service) formatTradeMessage(trade models.TradeNotification) string {
	var sb strings.Builder

	// Header with emoji based on side
	if strings.ToLower(trade.Side) == "long" {
		sb.WriteString("🟢 LONG TRADE EXECUTED\n")
	} else {
		sb.WriteString("🔴 SHORT TRADE EXECUTED\n")
	}
	sb.WriteString("━━━━━━━━━━━━━━━━━━━━━\n\n")

	// Symbol and exchange
	sb.WriteString(fmt.Sprintf("📊 Symbol: %s\n", trade.Symbol))
	sb.WriteString(fmt.Sprintf("🏦 Exchange: %s\n", trade.Exchange))
	sb.WriteString(fmt.Sprintf("⏰ Time: %s\n\n", trade.Timestamp.Format("2006-01-02 15:04:05 UTC")))

	// Entry details
	sb.WriteString("📍 ENTRY DETAILS\n")
	sb.WriteString(fmt.Sprintf("   Entry: %.4f\n", trade.EntryPrice))
	sb.WriteString(fmt.Sprintf("   Stop Loss: %.4f (%.2f%%)\n", trade.StopLoss, trade.SLDistancePct))
	sb.WriteString(fmt.Sprintf("   Take Profit: %.4f (%.2f%%)\n", trade.TakeProfit, trade.TPDistancePct))
	sb.WriteString("\n")

	// Position sizing
	sb.WriteString("💰 POSITION\n")
	sb.WriteString(fmt.Sprintf("   Quantity: %.4f\n", trade.Quantity))
	sb.WriteString(fmt.Sprintf("   Amount: $%.2f\n", trade.AmountUSDT))
	sb.WriteString(fmt.Sprintf("   Leverage: %dx\n", trade.Leverage))
	sb.WriteString("\n")

	// Risk metrics
	sb.WriteString("📈 RISK METRICS\n")
	sb.WriteString(fmt.Sprintf("   Risk/Reward: 1:%.2f\n", trade.RiskRewardRatio))
	sb.WriteString(fmt.Sprintf("   Risk Amount: $%.2f\n", trade.RiskAmountUSDT))
	sb.WriteString(fmt.Sprintf("   Potential Profit: $%.2f\n", trade.PotentialProfit))
	sb.WriteString("\n")

	// Market context
	sb.WriteString("🔍 CONTEXT\n")
	sb.WriteString(fmt.Sprintf("   Structure: %s\n", trade.MarketStructure))
	sb.WriteString(fmt.Sprintf("   Pattern: %s\n", trade.PatternType))
	if trade.Algorithm != "" {
		sb.WriteString(fmt.Sprintf("   Algorithm: %s\n", trade.Algorithm))
	}
	sb.WriteString(fmt.Sprintf("   HTF: %s | Watchlist: %s | LTF: %s\n", trade.HTFTimeframe, trade.WatchlistTimeframe, trade.LTFTimeframe))

	// Liquidity target if present
	if trade.LiquidityTarget > 0 {
		sb.WriteString(fmt.Sprintf("\n🎯 Liquidity Target: %.4f (%s)\n",
			trade.LiquidityTarget, trade.LiquidityTargetType))
	}

	return sb.String()
}

// IsEnabled returns whether notifications are enabled.
func (s *Service) IsEnabled() bool {
	return s.config.Enabled && s.telegram != nil && s.telegram.IsConnected()
}
