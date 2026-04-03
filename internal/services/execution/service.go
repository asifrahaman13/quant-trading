// Package execution implements the Execution Service.
// It monitors symbols from the watchlist and places market orders on orderflow confirmation.
package execution

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/common"
)

// NotificationService defines the interface for trade notifications.
type NotificationService interface {
	NotifyTradeExecution(ctx context.Context, trade models.TradeNotification) error
	IsEnabled() bool
}

// ExecutionConfig holds configuration for the execution service.
type ExecutionConfig struct {
	Enabled          bool
	ExecutionEnabled bool

	// Timeframe settings
	HTFTimeframe       string // Higher timeframe for liquidation zones (e.g., "4h")
	WatchlistTimeframe string // Watchlist/POI timeframe (e.g., "5m")
	LTFTimeframe       string // Entry/execution timeframe (e.g., "1m")
	LTFCandles         int    // Number of candles to fetch for CHOCH detection

	// CHOCH detection settings
	CHOCHSwingLookback          int     // Swing lookback for BOS validation
	CHOCHInternalRetracementPct float64 // Min retracement % for valid internal level (0.5 = 50%)
	CHOCHMaxAgeCandles          int     // Max age of CHOCH to be valid
	CHOCHPOIZoneFibLevel        float64 // POI Zone Fibonacci level (0.382 = 38.2%)

	// Order execution
	OrderType            string
	TradeCooldownEnabled bool
	TradeCooldownMinutes int

	// SL/TP
	SLBufferPercent float64
	UseWatchlistTP  bool

	// Risk management
	Leverage           int
	MaxRiskPerTradePct float64 // Max risk per trade as % of account equity (e.g., 1.0 = 1%)
	MaxPositionPct     float64 // Max position size as % of equity (e.g., 0.95 = 95%)
	MinRiskRewardRatio float64
	MinSLDistancePct   float64
	MaxTPDistancePct   float64
	TradingFeePercent  float64

	// Worker pool configuration
	MaxWorkers int
}

// Service implements the execution service.
type Service struct {
	config               ExecutionConfig
	exchangeName         string
	redis                *repository.RedisRepository
	api                  interfaces.ExchangeAPI
	logger               *logger.Logger
	positionLimitChecker *common.PositionLimitChecker
	notificationService  NotificationService
}

// NewServiceForExchange creates a new watcher service for a specific exchange.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.ExchangeAPI,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Setup Redis with exchange-specific key prefix
	keyPrefix := cfg.Redis.KeyPrefix
	if exchangeName != "" {
		keyPrefix = fmt.Sprintf("%s:%s", cfg.Redis.KeyPrefix, strings.ToLower(exchangeName))
	}

	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: keyPrefix,
		TLS:       cfg.Redis.TLS,
	}
	if cfg.Redis.Username != nil {
		redisCfg.Username = *cfg.Redis.Username
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}

	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	// Build execution config from strategy.watcher (using same config section)
	watcher := cfg.Strategy.Watcher
	execCfg := ExecutionConfig{
		Enabled:                     watcher.Enabled,
		ExecutionEnabled:            watcher.ExecutionEnabled,
		HTFTimeframe:                cfg.Redis.AnalysisTimeframe,                   // From direction service config
		WatchlistTimeframe:          cfg.Strategy.StrategyExecution.CHOCHTimeframe, // From watchlist service config
		LTFTimeframe:                watcher.LTFTimeframe,
		LTFCandles:                  watcher.LTFCandles,
		CHOCHSwingLookback:          watcher.CHOCHSwingLookback,
		CHOCHInternalRetracementPct: watcher.CHOCHInternalRetracementPct,
		CHOCHMaxAgeCandles:          watcher.CHOCHMaxAgeCandles,
		CHOCHPOIZoneFibLevel:        watcher.CHOCHPOIZoneFibLevel,
		OrderType:                   watcher.OrderType,
		TradeCooldownEnabled:        watcher.TradeCooldownEnabled,
		TradeCooldownMinutes:        watcher.TradeCooldownMinutes,
		SLBufferPercent:             watcher.SLBufferPercent,
		UseWatchlistTP:              watcher.UseWatchlistTP,
		Leverage:                    cfg.RiskManagement.Leverage,
		MaxRiskPerTradePct:          cfg.RiskManagement.MaxRiskPerTradePct,
		MaxPositionPct:              cfg.RiskManagement.MaxPositionPct,
		MinRiskRewardRatio:          cfg.RiskManagement.MinRiskRewardRatio,
		MinSLDistancePct:            cfg.RiskManagement.MinSLDistancePct,
		MaxTPDistancePct:            cfg.RiskManagement.MaxTPDistancePct,
		TradingFeePercent:           cfg.RiskManagement.TradingFeePercent,
		MaxWorkers:                  watcher.MaxWorkers,
	}

	// Create position limit checker using shared config
	positionLimitChecker := common.NewPositionLimitChecker(api, cfg.PositionLimits.MaxOpenPositions, log)

	return &Service{
		config:               execCfg,
		exchangeName:         exchangeName,
		redis:                redis,
		api:                  api,
		logger:               log,
		positionLimitChecker: positionLimitChecker,
	}, nil
}

// SetNotificationService sets the notification service for trade alerts.
func (s *Service) SetNotificationService(ns NotificationService) {
	s.notificationService = ns
}

// Run executes the watcher service in a loop with the specified interval.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if !s.config.Enabled {
		s.logger.Debug().Msg("Watcher service disabled")
		return nil
	}

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	s.logger.Info().Int("interval_seconds", intervalSeconds).Msg("🚀 Execution service started (running in loop)")

	// Run immediately on start
	s.runCycle(ctx)

	// Then run on each tick
	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("Execution service shutting down...")
			return ctx.Err()
		case <-ticker.C:
			s.runCycle(ctx)
		}
	}
}

// runCycle executes one cycle of the watcher service.
func (s *Service) runCycle(ctx context.Context) {
	startTime := time.Now()
	cycleID := startTime.Unix()

	// Start trace span for the execution cycle
	tracer := otel.Tracer("execution-service")
	ctx, span := tracer.Start(ctx, "execution.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	s.logger.Info().Msg("🔍 Execution cycle starting...")

	// Check max open positions limit early to avoid unnecessary processing
	if s.positionLimitChecker.ShouldSkipCycle(ctx, span) {
		return
	}

	// Get all symbols on watchlist
	watchlistSymbols, err := s.getWatchlistSymbols(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to get watchlist symbols")
		span.RecordError(err)
		return
	}

	if len(watchlistSymbols) == 0 {
		s.logger.Info().Msg("No symbols on watchlist")
		span.SetAttributes(attribute.Int("symbols.count", 0))
		return
	}

	span.SetAttributes(attribute.Int("symbols.count", len(watchlistSymbols)))
	s.logger.Info().Int("symbols", len(watchlistSymbols)).Msg("Processing watchlist symbols")

	// Process symbols using worker pool for controlled concurrency
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan string, len(watchlistSymbols))
	var wg sync.WaitGroup

	// Start workers
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sym := range jobs {
				s.processSymbol(ctx, sym)
			}
		}()
	}

	// Send jobs
	for _, symbol := range watchlistSymbols {
		jobs <- symbol
	}
	close(jobs)

	// Wait for all workers to finish
	wg.Wait()

	cycleTime := time.Since(startTime)
	span.SetAttributes(attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()))

	s.logger.Info().Msg("✅ Execution cycle complete")
	s.logCycleComplete(cycleID, cycleTime, len(watchlistSymbols))
}

// logCycleComplete logs the final cycle completion with total time prominently.
func (s *Service) logCycleComplete(cycleID int64, cycleTime time.Duration, symbolCount int) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().
		Int64("cycle_id", cycleID).
		Int("symbols_processed", symbolCount).
		Str("total_time", cycleTime.String()).
		Float64("total_seconds", cycleTime.Seconds()).
		Msg("✅ CYCLE COMPLETE")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().Msg("")
}

// Close closes the service resources.
func (s *Service) Close() error {
	return s.redis.Close()
}

// calculatePositionSize calculates position size based on account equity and risk management.
// This implements professional risk management: position size is determined by max risk per trade.
//
// Formula:
//   - Risk Amount = Account Equity × Max Risk Per Trade %
//   - Position Size (in base currency) = Risk Amount / (SL Distance % × Entry Price)
//   - Position Size (in USDT) = Position Size × Entry Price
//
// Example with 1% max risk:
//   - Account Equity: $10,000
//   - Max Risk: 1% = $100
//   - Entry: $50,000, SL: $49,000 (2% SL distance)
//   - Position Size = $100 / (0.02 × $50,000) = $100 / $1,000 = 0.1 BTC
//   - Position Value = 0.1 × $50,000 = $5,000 USDT
func (s *Service) calculatePositionSize(ctx context.Context, entry, slDistance float64, log *logger.Logger) (float64, error) {
	// Get account equity from cross margin details
	accountDetails, err := s.api.GetCrossMarginDetails(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to get account details: %w", err)
	}

	// Extract base account equity from the map
	baseEquity := 0.0
	if equity, ok := accountDetails["total_account_equity"]; ok {
		switch v := equity.(type) {
		case float64:
			baseEquity = v
		case int:
			baseEquity = float64(v)
		case int64:
			baseEquity = float64(v)
		}
	}

	if baseEquity <= 0 {
		return 0, fmt.Errorf("invalid account equity: %.2f", baseEquity)
	}

	// Calculate unrealized PnL from open positions using live ticker prices
	// This matches how the frontend calculates total equity
	unrealizedPnL := 0.0
	positions, err := s.api.GetOpenPositions(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to fetch open positions for PnL calculation, using base equity only")
	} else if len(positions) > 0 {
		// Fetch live ticker prices for accurate PnL calculation
		tickerPrices, tickerErr := s.api.GetAllTickers(ctx)
		if tickerErr != nil {
			log.Warn().Err(tickerErr).Msg("Failed to fetch ticker prices, using mark_price from positions")
		}

		for _, pos := range positions {
			// Get position details
			activePos := 0.0
			if v, ok := pos["active_pos"].(float64); ok {
				activePos = v
			}
			if activePos == 0 {
				continue
			}

			entryPrice := 0.0
			if v, ok := pos["avg_price"].(float64); ok {
				entryPrice = v
			}

			// Get symbol from pair (e.g., "B-ETHFI_USDT" -> "ETHFIUSDT")
			pair := ""
			if v, ok := pos["pair"].(string); ok {
				pair = v
			}
			symbol := s.api.ConvertPairToSymbol(pair)

			// Get current price: prefer ticker price, fallback to mark_price
			currentPrice := 0.0
			if tickerPrices != nil {
				if price, ok := tickerPrices[symbol]; ok && price > 0 {
					currentPrice = price
				}
			}
			if currentPrice == 0 {
				if v, ok := pos["mark_price"].(float64); ok {
					currentPrice = v
				}
			}

			if entryPrice > 0 && currentPrice > 0 {
				size := math.Abs(activePos)
				var pnl float64
				if activePos > 0 {
					pnl = (currentPrice - entryPrice) * size
				} else {
					pnl = (entryPrice - currentPrice) * size
				}
				unrealizedPnL += pnl

				log.Debug().
					Str("symbol", symbol).
					Float64("active_pos", activePos).
					Float64("entry_price", entryPrice).
					Float64("current_price", currentPrice).
					Float64("pnl", pnl).
					Msg("Position PnL calculated")
			}
		}
	}

	// Total account equity = base equity + unrealized PnL
	accountEquity := baseEquity + unrealizedPnL

	log.Info().
		Float64("base_equity", baseEquity).
		Float64("unrealized_pnl", unrealizedPnL).
		Float64("total_equity", accountEquity).
		Msg("📊 Account equity calculated with unrealized PnL")

	// Get max risk percentage (default 1%)
	maxRiskPct := s.config.MaxRiskPerTradePct
	if maxRiskPct <= 0 {
		maxRiskPct = 1.0
	}

	// Calculate SL distance as percentage of entry price
	slDistancePct := (slDistance / entry) * 100.0

	// Position sizing formula:
	// - If SL distance <= maxRiskPct: Use full account equity
	// - If SL distance > maxRiskPct: Scale down proportionally
	//
	// Formula: Position Size (USDT) = Account Equity × min(1, maxRiskPct / slDistancePct)
	//
	// Examples (with maxRiskPct = 1%):
	// - SL 0.5% → scaleFactor = min(1, 1/0.5) = min(1, 2) = 1 → 100% of equity
	// - SL 1.0% → scaleFactor = min(1, 1/1.0) = min(1, 1) = 1 → 100% of equity
	// - SL 2.0% → scaleFactor = min(1, 1/2.0) = min(1, 0.5) = 0.5 → 50% of equity
	// - SL 5.0% → scaleFactor = min(1, 1/5.0) = min(1, 0.2) = 0.2 → 20% of equity

	scaleFactor := 1.0
	if slDistancePct > maxRiskPct {
		scaleFactor = maxRiskPct / slDistancePct
	}

	// Position size in USDT (before margin cap)
	positionSizeUSDT := accountEquity * scaleFactor

	// Cap position size to configured percentage of equity to leave room for fees and margin
	// This prevents "Insufficient funds" errors
	maxPositionPct := s.config.MaxPositionPct
	if maxPositionPct <= 0 {
		maxPositionPct = 0.95 // Default to 95%
	}
	maxPositionUSDT := accountEquity * maxPositionPct
	if positionSizeUSDT > maxPositionUSDT {
		log.Debug().
			Float64("original_position_usdt", positionSizeUSDT).
			Float64("max_position_usdt", maxPositionUSDT).
			Float64("max_position_pct", maxPositionPct*100).
			Msg("Position size capped to max position %")
		positionSizeUSDT = maxPositionUSDT
	}

	// Convert to base currency (e.g., BTC, ETH)
	positionSizeBase := positionSizeUSDT / entry

	log.Info().
		Float64("account_equity", accountEquity).
		Float64("max_risk_pct", maxRiskPct).
		Float64("sl_distance_pct", slDistancePct).
		Float64("scale_factor", scaleFactor).
		Float64("position_size_usdt", positionSizeUSDT).
		Float64("position_size_base", positionSizeBase).
		Float64("entry_price", entry).
		Msg("💰 Position size calculated (risk-based)")

	return positionSizeBase, nil
}

// getLTFCandlesCount returns the number of LTF candles to fetch for CHOCH detection.
func (s *Service) getLTFCandlesCount() int {
	return s.config.LTFCandles
}

// parseTimeframeDuration converts a timeframe string (e.g., "5m", "1h") to a time.Duration.
func (s *Service) parseTimeframeDuration(tf string) time.Duration {
	if len(tf) < 2 {
		return 0
	}

	unit := tf[len(tf)-1]
	valueStr := tf[:len(tf)-1]
	value := 1
	if v, err := strconv.Atoi(valueStr); err == nil {
		value = v
	}

	switch unit {
	case 'm':
		return time.Duration(value) * time.Minute
	case 'h':
		return time.Duration(value) * time.Hour
	case 'd':
		return time.Duration(value) * 24 * time.Hour
	default:
		return 0
	}
}

// processSymbol processes a single symbol from the watchlist.
// Entry logic: Wait for CHOCH on LTF in the direction of HTF, then enter.
func (s *Service) processSymbol(ctx context.Context, symbol string) {
	log := s.logger.WithSymbol(symbol)

	// Check if there's already an open position for this symbol - skip if so
	hasPosition, err := s.hasOpenPosition(ctx, symbol)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to check open positions, skipping symbol")
		return
	}
	if hasPosition {
		log.Debug().Msg("Already have open position for this symbol, skipping")
		return
	}

	// Get watchlist data
	watchlistData, err := s.getWatchlist(ctx, symbol)
	if err != nil || watchlistData == nil {
		log.Debug().Msg("No watchlist data found")
		return
	}

	// Check trade cooldown
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		active, err := s.isTradeCooldownActive(ctx, symbol)
		if err != nil {
			log.Warn().Err(err).Msg("Failed to check trade cooldown")
		} else if active {
			log.Debug().Msg("Trade cooldown active, skipping")
			return
		}
	}

	// ============================================================================
	// ORDERFLOW ENTRY
	// ============================================================================
	// Check if there's an orderflow signal
	if watchlistData.Orderflow != nil {
		s.processOrderflowEntry(ctx, symbol, watchlistData, log)
		return
	}

	log.Debug().Msg("No orderflow signal in watchlist, skipping")
}

// processOrderflowEntry handles entry based on orderflow signals.
func (s *Service) processOrderflowEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	ofData := watchlistData.Orderflow
	htfDirection := watchlistData.Direction

	log.Info().
		Str("direction", htfDirection).
		Str("pattern", ofData.PatternName).
		Float64("score", ofData.Score).
		Strs("signals", ofData.Signals).
		Msg("🎯 Orderflow entry signal detected")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade direction
	var tradeSide string
	if htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong || ofData.Direction == models.TradeSideLong {
		tradeSide = models.TradeSideLong
	} else {
		tradeSide = models.TradeSideShort
	}

	// Use orderflow entry/SL levels
	entryPrice := ofData.EntryPrice
	if entryPrice <= 0 {
		entryPrice = currentPrice
	}
	stopLoss := ofData.StopLoss

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("entry_price", entryPrice).
		Float64("stop_loss", stopLoss).
		Msg("✅ ORDERFLOW ENTRY - executing trade")

	// Execute trade
	s.executeOrderflowTrade(ctx, symbol, watchlistData, currentPrice, stopLoss, tradeSide, log)
}

// executeOrderflowTrade executes a trade based on orderflow signals.
func (s *Service) executeOrderflowTrade(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, currentPrice, stopLoss float64, tradeSide string, log *logger.Logger) {
	// Calculate SL distance
	slDistance := math.Abs(currentPrice - stopLoss)
	slDistancePct := (slDistance / currentPrice) * 100

	// Validate SL distance
	if slDistancePct <= 0 {
		log.Warn().
			Float64("sl_distance_pct", slDistancePct).
			Msg("Invalid SL distance, skipping trade")
		return
	}

	// Calculate TP based on R:R
	var takeProfit float64
	tpMultiplier := s.config.MinRiskRewardRatio
	if tpMultiplier <= 0 {
		tpMultiplier = 2.0
	}
	if tradeSide == models.TradeSideLong {
		takeProfit = currentPrice + (slDistance * tpMultiplier)
	} else {
		takeProfit = currentPrice - (slDistance * tpMultiplier)
	}

	// Calculate position size
	quantity, err := s.calculatePositionSize(ctx, currentPrice, slDistance, log)
	if err != nil || quantity <= 0 {
		log.Warn().Err(err).Msg("Invalid position size, skipping trade")
		return
	}

	// Check if execution is enabled
	if !s.config.ExecutionEnabled {
		log.Info().
			Str("direction", tradeSide).
			Float64("entry", currentPrice).
			Float64("sl", stopLoss).
			Float64("tp", takeProfit).
			Msg("🔄 DRY RUN: Would place orderflow trade")
		return
	}

	// Convert direction to side for API
	side := "buy"
	if tradeSide == models.TradeSideShort || tradeSide == models.DirectionBearish {
		side = "sell"
	}

	// Execute order
	price := 0.0
	if s.config.OrderType != "market" {
		price = currentPrice
	}
	orderResp, err := s.api.PlaceOrder(ctx, symbol, price, side, s.config.OrderType, quantity, stopLoss, takeProfit, s.config.Leverage)
	if err != nil {
		log.Error().Err(err).Msg("Failed to execute orderflow trade")
		return
	}

	pair := s.api.ConvertSymbolToPair(symbol)
	orderID := orderResp.GetOrderID()

	// Save trade to Redis
	entryZoneType := models.EntryZoneTypeOrderflow
	s.saveTradeToRedis(ctx, pair, symbol, orderID, tradeSide, currentPrice, stopLoss, takeProfit, slDistancePct, quantity, entryZoneType, "orderflow", log)

	log.Info().
		Str("order_id", orderID).
		Str("side", tradeSide).
		Float64("entry", currentPrice).
		Float64("sl", stopLoss).
		Float64("tp", takeProfit).
		Float64("quantity", quantity).
		Msg("✅ Orderflow trade executed successfully")
}

// processDirectWatchlistEntry is deprecated - no longer used.
func (s *Service) processDirectWatchlistEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	log.Debug().Msg("processDirectWatchlistEntry deprecated - use orderflow entry")
}

// processVolumeRejectionEntry is deprecated - no longer used.
func (s *Service) processVolumeRejectionEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	log.Debug().Msg("processVolumeRejectionEntry deprecated - use orderflow entry")
}

// Redis helper functions

func (s *Service) getWatchlistSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey("watchlist", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("watchlist") + ":"
	var symbols []string
	for _, key := range keys {
		symbol := strings.TrimPrefix(key, prefix)
		if symbol != "" {
			symbols = append(symbols, symbol)
		}
	}
	return symbols, nil
}

func (s *Service) getWatchlist(ctx context.Context, symbol string) (*models.WatchlistCacheData, error) {
	key := s.redis.BuildKey("watchlist", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.WatchlistCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

func (s *Service) isTradeCooldownActive(ctx context.Context, symbol string) (bool, error) {
	key := s.redis.BuildKey("watcher_cooldown", symbol)
	return s.redis.Exists(ctx, key)
}

func (s *Service) setTradeCooldown(ctx context.Context, symbol string, ttl time.Duration) error {
	if ttl <= 0 {
		return nil
	}
	key := s.redis.BuildKey("watcher_cooldown", symbol)
	return s.redis.Set(ctx, key, time.Now().UTC().Format(time.RFC3339), ttl)
}

// saveTradeToRedis saves trade data to Redis for trailing SL calculations.
// Keyed by pair - upserts (replaces) existing data for the same pair.
// No TTL - data persists until replaced by a new trade on the same pair.
func (s *Service) saveTradeToRedis(ctx context.Context, pair, symbol, orderID, direction string, entry, sl, tp, slDistancePct, quantity float64, entryZoneType, confirmationType string, log *logger.Logger) {
	trade := models.Trade{
		Pair:                  pair,
		Symbol:                symbol,
		Exchange:              s.exchangeName,
		OrderID:               orderID,
		Side:                  direction,
		Direction:             direction,
		Entry:                 entry,
		Quantity:              quantity,
		OriginalSL:            sl,
		OriginalTP:            tp,
		OriginalSLDistancePct: slDistancePct,
		EntryZoneType:         entryZoneType,
		ConfirmationType:      confirmationType,
		CreatedAt:             time.Now().UTC(),
	}

	data, err := json.Marshal(trade)
	if err != nil {
		log.Warn().Err(err).Str("pair", pair).Msg("⚠️ Failed to marshal trade data")
		return
	}

	// Store with no TTL (0 = no expiration)
	key := s.redis.BuildKey("trade", pair)
	if err := s.redis.Set(ctx, key, string(data), 0); err != nil {
		log.Warn().Err(err).Str("pair", pair).Msg("⚠️ Failed to save trade to Redis")
		return
	}

	log.Info().
		Str("pair", pair).
		Str("order_id", orderID).
		Float64("entry", entry).
		Float64("original_sl", sl).
		Float64("sl_distance_pct", slDistancePct).
		Msg("💾 Trade saved to Redis")
}

// sendTradeNotification sends a trade notification via Telegram.
func (s *Service) sendTradeNotification(symbol, direction string, entry, sl, tp, slDistancePct, tpDistancePct, riskReward, quantity float64, watchlist *models.WatchlistCacheData, confirmation *models.ConfirmationResult, log *logger.Logger) {
	if s.notificationService == nil {
		log.Debug().Str("symbol", symbol).Msg("Notification service is nil, skipping notification")
		return
	}
	if !s.notificationService.IsEnabled() {
		log.Debug().Str("symbol", symbol).Msg("Notification service is disabled, skipping notification")
		return
	}

	// Calculate amounts
	amountUSDT := quantity * entry
	riskAmountUSDT := quantity * (entry * slDistancePct / 100)
	potentialProfit := quantity * (entry * tpDistancePct / 100)

	// Build notification
	notification := models.TradeNotification{
		Symbol:             symbol,
		Exchange:           s.exchangeName,
		Timestamp:          time.Now().UTC(),
		Side:               direction,
		OrderType:          s.config.OrderType,
		EntryPrice:         entry,
		StopLoss:           sl,
		TakeProfit:         tp,
		CurrentPrice:       entry,
		Quantity:           quantity,
		AmountUSDT:         amountUSDT,
		Leverage:           s.config.Leverage,
		SLDistancePct:      slDistancePct,
		TPDistancePct:      tpDistancePct,
		RiskRewardRatio:    riskReward,
		RiskAmountUSDT:     riskAmountUSDT,
		PotentialProfit:    potentialProfit,
		PatternType:        "CHOCH",
		HTFTimeframe:       s.config.HTFTimeframe,       // 4h for liquidation
		WatchlistTimeframe: s.config.WatchlistTimeframe, // 5m for POI zones
		LTFTimeframe:       s.config.LTFTimeframe,       // 1m for entry
	}

	// Add market structure from watchlist
	if watchlist.Direction != "" {
		notification.MarketStructure = watchlist.Direction
	}

	// Add algorithm info from confirmation
	if confirmation != nil {
		notification.Algorithm = confirmation.Type
	}

	// Add POI zone info if available (from watchlist Zone)
	if watchlist.Zone.Low > 0 || watchlist.Zone.High > 0 {
		notification.POIZoneLow = watchlist.Zone.Low
		notification.POIZoneHigh = watchlist.Zone.High
	}

	// Add liquidity target if available
	if watchlist.LiquidityTargets != nil {
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			if len(watchlist.LiquidityTargets.BuySideLiquidity) > 0 {
				notification.LiquidityTarget = watchlist.LiquidityTargets.BuySideLiquidity[0].Price
				notification.LiquidityTargetType = watchlist.LiquidityTargets.BuySideLiquidity[0].Type
			}
		} else {
			if len(watchlist.LiquidityTargets.SellSideLiquidity) > 0 {
				notification.LiquidityTarget = watchlist.LiquidityTargets.SellSideLiquidity[0].Price
				notification.LiquidityTargetType = watchlist.LiquidityTargets.SellSideLiquidity[0].Type
			}
		}
	}

	// Send notification in background to not block execution
	go func() {
		notifyCtx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		if err := s.notificationService.NotifyTradeExecution(notifyCtx, notification); err != nil {
			log.Warn().Err(err).Str("symbol", symbol).Msg("⚠️ Failed to send trade notification")
		}
	}()
}

// hasOpenPosition checks if there's already an open position for the given symbol.
func (s *Service) hasOpenPosition(ctx context.Context, symbol string) (bool, error) {
	positions, err := s.api.GetOpenPositions(ctx)
	if err != nil {
		return false, fmt.Errorf("failed to get open positions: %w", err)
	}

	// Convert symbol to pair format for comparison (e.g., BTCUSDT -> B-BTC_USDT)
	pair := s.api.ConvertSymbolToPair(symbol)

	for _, pos := range positions {
		// Check by pair
		posPair, _ := pos["pair"].(string)
		if posPair == pair {
			// Check if there's an active position (non-zero)
			activePos := 0.0
			if v, ok := pos["active_pos"].(float64); ok {
				activePos = v
			}
			if activePos != 0 {
				return true, nil
			}
		}
	}

	return false, nil
}
