// Package execution implements the Execution Service.
// It monitors symbols from the watchlist and places market orders on LTF confirmation.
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
	"github.com/asifr/quant-trading/internal/core"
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

	// Log account balance/equity snapshot once per cycle (helps verify exchange integration).
	if details, err := s.api.GetCrossMarginDetails(ctx); err != nil {
		s.logger.Warn().Err(err).Msg("Failed to fetch account balance (cross margin details)")
	} else {
		totalEq := 0.0
		if v, ok := details["total_account_equity"]; ok {
			switch vv := v.(type) {
			case float64:
				totalEq = vv
			case int:
				totalEq = float64(vv)
			case int64:
				totalEq = float64(vv)
			}
		}
		avail := 0.0
		if v, ok := details["available_margin"]; ok {
			switch vv := v.(type) {
			case float64:
				avail = vv
			case int:
				avail = float64(vv)
			case int64:
				avail = float64(vv)
			}
		}
		s.logger.Info().
			Float64("total_account_equity", totalEq).
			Float64("available_margin", avail).
			Msg("💰 Account balance")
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

	// Fetch open positions once per cycle (shared across workers).
	// This avoids N× API calls and matches how CoinDCX behaves.
	openPairs := map[string]struct{}{}
	if positions, err := s.api.GetOpenPositions(ctx); err != nil {
		s.logger.Warn().Err(err).Msg("⚠️ Failed to fetch open positions for cycle; will not skip symbols by position")
	} else {
		for _, pos := range positions {
			posPair, _ := pos["pair"].(string)
			activePos := 0.0
			if v, ok := pos["active_pos"].(float64); ok {
				activePos = v
			}
			if posPair != "" && activePos != 0 {
				openPairs[posPair] = struct{}{}
			}
		}
	}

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
				s.processSymbol(ctx, sym, openPairs)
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
func (s *Service) processSymbol(ctx context.Context, symbol string, openPairs map[string]struct{}) {
	log := s.logger.WithSymbol(symbol)

	// Check if there's already an open position for this symbol - skip if so
	pair := s.api.ConvertSymbolToPair(symbol)
	if _, ok := openPairs[pair]; ok {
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
	// VOLUME REJECTION ENTRY (highest priority)
	// ============================================================================
	// Check if there's a volume rejection pattern - this takes priority over CHOCH
	if watchlistData.VolumeRejection != nil && watchlistData.VolumeRejection.AggressiveEntry {
		s.processVolumeRejectionEntry(ctx, symbol, watchlistData, log)
		return
	}

	// Get the CHOCH break candle timestamp from watchlist
	// This is the candle that led to the CHOCH in the watchlist service
	if watchlistData.CHOCH == nil || watchlistData.CHOCH.POIZone == nil {
		// Some watchlist entries are published without CHOCH (e.g., BOS-validated FVG/OB setups).
		// In that case, execute directly using the entry/SL from the first available zone.
		if len(watchlistData.FVGs) > 0 {
			fvg := watchlistData.FVGs[0]
			confirmation := &models.ConfirmationResult{
				Type:      "watchlist_fvg",
				CandleIdx: fvg.FVGCandleIdx,
				StopLoss:  fvg.StopLoss,
			}
			log.Info().
				Float64("entry", fvg.EntryPrice).
				Float64("sl", fvg.StopLoss).
				Float64("gap_top", fvg.GapTop).
				Float64("gap_bottom", fvg.GapBottom).
				Msg("🎯 Direct entry on watchlist FVG (no CHOCH)")
			s.executeCHOCHTrade(ctx, symbol, watchlistData, fvg.EntryPrice, confirmation, watchlistData.Direction, log)
			return
		}
		if len(watchlistData.OrderBlocks) > 0 {
			ob := watchlistData.OrderBlocks[0]
			confirmation := &models.ConfirmationResult{
				Type:      "watchlist_ob",
				CandleIdx: ob.CandleIdx,
				StopLoss:  ob.StopLoss,
			}
			log.Info().
				Float64("entry", ob.EntryPrice).
				Float64("sl", ob.StopLoss).
				Float64("ob_high", ob.High).
				Float64("ob_low", ob.Low).
				Msg("🎯 Direct entry on watchlist OB (no CHOCH)")
			s.executeCHOCHTrade(ctx, symbol, watchlistData, ob.EntryPrice, confirmation, watchlistData.Direction, log)
			return
		}

		log.Debug().Msg("No CHOCH/FVG/OB data in watchlist, skipping")
		return
	}

	// ============================================================================
	// DIRECT ENTRY ON WATCHLIST (skip LTF confirmation)
	// ============================================================================
	// Check if the pattern has aggressive_entry enabled in watchlist config
	if watchlistData.CHOCH.AggressiveEntry {
		s.processDirectWatchlistEntry(ctx, symbol, watchlistData, log)
		return
	}

	// ============================================================================
	// STANDARD FLOW: Wait for LTF CHOCH confirmation
	// ============================================================================

	// Parse the POI zone START timestamp - this is where the extreme swing (B1) is located
	// StartTimestamp = the swing/extreme candle (B1), EndTimestamp = the break candle
	poiStartTimestamp, err := time.Parse(time.RFC3339, watchlistData.CHOCH.POIZone.StartTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", watchlistData.CHOCH.POIZone.StartTimestamp).Msg("Failed to parse POI start timestamp")
		return
	}

	// Calculate how many candles we need to fetch to cover from POI start to now
	// Parse timeframe to get candle duration
	timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
	timeSinceStart := time.Since(poiStartTimestamp)
	candlesNeeded := int(timeSinceStart/timeframeDuration) + 10 // Add buffer

	// Use the larger of configured candles or calculated candles needed
	candlesToFetch := s.getLTFCandlesCount()
	if candlesNeeded > candlesToFetch {
		candlesToFetch = candlesNeeded
	}
	// Cap at reasonable maximum
	if candlesToFetch > 1000 {
		candlesToFetch = 1000
	}

	log.Debug().
		Time("poi_start_time", poiStartTimestamp).
		Int64("poi_start_timestamp", poiStartTimestamp.Unix()).
		Int("candles_to_fetch", candlesToFetch).
		Msg("Starting execution CHOCH detection from watchlist POI start (B1 location)")

	// Fetch LTF candles for CHOCH detection (exclude developing candle)
	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch, true)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch LTF candles")
		return
	}

	if len(candles) < 10 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles for CHOCH detection")
		return
	}

	// Determine HTF direction from watchlist
	htfDirection := watchlistData.Direction

	// Detect CHOCH on LTF starting from the watchlist POI start candle
	// The POI start is the extreme swing - that candle becomes B1
	chochResult := s.detectLTFCHOCHFromTimestamp(candles, htfDirection, poiStartTimestamp.Unix(), symbol, log)

	// Save execution data to Redis for frontend display (always save, even if no CHOCH)
	s.saveLTFCHOCHToRedis(ctx, symbol, htfDirection, chochResult, candles, log)

	if !chochResult.HasCHOCH {
		log.Debug().
			Str("htf_direction", htfDirection).
			Str("ltf_timeframe", s.config.LTFTimeframe).
			Int("bos_count", len(chochResult.BOSLevels)).
			Msg("No LTF CHOCH detected in HTF direction")
		return
	}

	// Validate: Last BOS candle must have its range overlap with the watchlist POI zone
	// This ensures we're entering in the correct area
	if len(chochResult.BOSLevels) > 0 {
		lastBOS := chochResult.BOSLevels[len(chochResult.BOSLevels)-1]
		poiZone := watchlistData.CHOCH.POIZone

		// Get the last BOS candle to check its full range (high/low)
		// lastBOS.Index is relative to the sliced candles, we need to find it in our candles array
		var lastBOSCandle *models.Candle
		for i := range candles {
			if candles[i].Timestamp.Unix() == lastBOS.Timestamp {
				lastBOSCandle = &candles[i]
				break
			}
		}

		if lastBOSCandle != nil {
			// Check if the candle's range overlaps with POI zone
			// Overlap exists if: candle.Low <= poiZone.High AND candle.High >= poiZone.Low
			candleOverlapsPOI := lastBOSCandle.Low <= poiZone.High && lastBOSCandle.High >= poiZone.Low

			if !candleOverlapsPOI {
				log.Debug().
					Float64("candle_high", lastBOSCandle.High).
					Float64("candle_low", lastBOSCandle.Low).
					Float64("poi_low", poiZone.Low).
					Float64("poi_high", poiZone.High).
					Msg("Last BOS candle range not within POI zone, skipping entry")
				return
			}

			log.Debug().
				Float64("candle_high", lastBOSCandle.High).
				Float64("candle_low", lastBOSCandle.Low).
				Float64("poi_low", poiZone.Low).
				Float64("poi_high", poiZone.High).
				Msg("✅ Last BOS candle range overlaps POI zone")
		}
	}

	log.Info().
		Str("htf_direction", htfDirection).
		Str("new_structure", chochResult.NewStructure).
		Float64("break_price", chochResult.BreakPrice).
		Int("break_candle_idx", chochResult.BreakCandleIdx).
		Float64("protected_swing", chochResult.ProtectedSwing).
		Msg("🔄 LTF CHOCH detected in HTF direction!")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade direction and stop loss
	var tradeSide string
	var stopLoss float64

	if htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
		// For long, SL below the protected swing (the low that was broken for CHOCH)
		stopLoss = chochResult.ProtectedSwing
	} else {
		tradeSide = models.TradeSideShort
		// For short, SL above the protected swing (the high that was broken for CHOCH)
		stopLoss = chochResult.ProtectedSwing
	}

	// Create confirmation result for trade execution
	breakCandle := &candles[chochResult.BreakCandleIdx]
	confirmation := &models.ConfirmationResult{
		Type:      "ltf_choch",
		CandleIdx: chochResult.BreakCandleIdx,
		Candle:    breakCandle,
		StopLoss:  stopLoss,
	}

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("stop_loss", stopLoss).
		Float64("protected_swing", chochResult.ProtectedSwing).
		Msg("✅ LTF CHOCH ENTRY - executing trade")

	// Execute trade using watchlist TP target
	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}

// processDirectWatchlistEntry enters a trade directly based on watchlist CHOCH data
// without waiting for LTF confirmation. Validates that the CHOCH is recent enough.
func (s *Service) processDirectWatchlistEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	chochData := watchlistData.CHOCH
	htfDirection := watchlistData.Direction

	// Parse the CHOCH break timestamp (EndTimestamp = when the CHOCH break happened)
	breakTimestamp, err := time.Parse(time.RFC3339, chochData.POIZone.EndTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", chochData.POIZone.EndTimestamp).Msg("Failed to parse CHOCH break timestamp")
		return
	}

	// Calculate how many HTF candles ago the CHOCH happened
	// Use the timeframe from watchlist data (more reliable than config)
	watchlistTimeframe := watchlistData.Timeframe
	if watchlistTimeframe == "" {
		watchlistTimeframe = s.config.WatchlistTimeframe
	}
	htfTimeframeDuration := s.parseTimeframeDuration(watchlistTimeframe)
	if htfTimeframeDuration == 0 {
		log.Error().Str("timeframe", watchlistTimeframe).Msg("Invalid watchlist timeframe")
		return
	}

	timeSinceBreak := time.Since(breakTimestamp)
	candlesAgo := int(timeSinceBreak / htfTimeframeDuration)

	// Check if CHOCH is too old - use max_age_candles from pattern config
	maxAge := chochData.MaxAgeCandles
	if maxAge <= 0 {
		maxAge = 5 // Default to 5 candles if not configured
	}
	if candlesAgo > maxAge {
		log.Debug().
			Int("candles_ago", candlesAgo).
			Int("max_age", maxAge).
			Time("break_time", breakTimestamp).
			Str("pattern", chochData.PatternName).
			Msg("⏭️ Watchlist CHOCH too old, skipping direct entry")
		return
	}

	log.Info().
		Int("candles_ago", candlesAgo).
		Int("max_age", maxAge).
		Time("break_time", breakTimestamp).
		Str("direction", htfDirection).
		Str("pattern", chochData.PatternName).
		Msg("🎯 Direct entry on watchlist CHOCH")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade direction and stop loss from watchlist data
	var tradeSide string
	var stopLoss float64

	// Use watchlist's swing price as SL (the level that was broken for CHOCH)
	if htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
		stopLoss = chochData.SwingPrice // SL below the swing low that was broken
	} else {
		tradeSide = models.TradeSideShort
		stopLoss = chochData.SwingPrice // SL above the swing high that was broken
	}

	// Create confirmation result for trade execution
	confirmation := &models.ConfirmationResult{
		Type:     "watchlist_direct",
		StopLoss: stopLoss,
	}

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("stop_loss", stopLoss).
		Float64("swing_price", chochData.SwingPrice).
		Msg("✅ DIRECT WATCHLIST ENTRY - executing trade")

	// Execute trade using watchlist TP target
	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}

// processVolumeRejectionEntry handles immediate entry based on volume rejection pattern.
// This is the highest priority entry type - enters immediately when detected.
func (s *Service) processVolumeRejectionEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	vrData := watchlistData.VolumeRejection
	htfDirection := watchlistData.Direction

	// Validate the pattern age
	confirmationTime := time.Unix(vrData.ConfirmationCandleTime, 0)
	timeframeDuration := s.parseTimeframeDuration(vrData.Timeframe)
	if timeframeDuration == 0 {
		log.Error().Str("timeframe", vrData.Timeframe).Msg("Invalid volume rejection timeframe")
		return
	}

	timeSinceConfirmation := time.Since(confirmationTime)
	candlesAgo := int(timeSinceConfirmation / timeframeDuration)

	// Check if pattern is too old
	maxAge := vrData.MaxAgeCandles
	if maxAge <= 0 {
		maxAge = 5 // Default to 5 candles
	}
	if candlesAgo > maxAge {
		log.Debug().
			Int("candles_ago", candlesAgo).
			Int("max_age", maxAge).
			Time("confirmation_time", confirmationTime).
			Str("pattern", vrData.PatternName).
			Msg("⏭️ Volume rejection too old, skipping")
		return
	}

	log.Info().
		Int("candles_ago", candlesAgo).
		Int("max_age", maxAge).
		Time("confirmation_time", confirmationTime).
		Str("direction", vrData.Direction).
		Str("pattern", vrData.PatternName).
		Float64("rejection_volume", vrData.RejectionVolume).
		Float64("avg_volume", vrData.AverageVolume).
		Msg("🔥 Volume Rejection entry")

	// Get current price
	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	// Determine trade direction and stop loss from volume rejection data
	var tradeSide string
	stopLoss := vrData.StopLoss

	if vrData.Direction == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
	} else {
		tradeSide = models.TradeSideShort
	}

	// Create confirmation result for trade execution
	confirmation := &models.ConfirmationResult{
		Type:     "volume_rejection",
		StopLoss: stopLoss,
	}

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("stop_loss", stopLoss).
		Float64("rejection_wick_pct", vrData.RejectionWickPct).
		Float64("confirmation_body_pct", vrData.ConfirmationBodyPct).
		Msg("✅ VOLUME REJECTION ENTRY - executing trade")

	// Execute trade using watchlist TP target
	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}

// detectLTFCHOCHFromTimestamp detects CHOCH on LTF candles starting from a specific timestamp.
// This is used to start CHOCH detection from the watchlist POI start candle (the extreme swing = B1).
// From that candle, it finds the extreme (lowest for bearish, highest for bullish) as B1.
// Tries Structure Break algorithm first, then Liquidity Sweep if no CHOCH found.
func (s *Service) detectLTFCHOCHFromTimestamp(candles models.CandleSlice, htfDirection string, startTimestamp int64, symbol string, log *logger.Logger) models.CHOCHResult {
	// Find the candle index at or after the start timestamp
	startIdx := 0
	for i, c := range candles {
		if c.Timestamp.Unix() >= startTimestamp {
			startIdx = i
			break
		}
	}

	// Slice candles from the start timestamp
	slicedCandles := candles[startIdx:]
	if len(slicedCandles) < 5 {
		log.Debug().
			Int("sliced_candles", len(slicedCandles)).
			Int64("start_timestamp", startTimestamp).
			Msg("Insufficient candles for CHOCH detection after start timestamp")
		return models.CHOCHResult{}
	}

	log.Debug().
		Int("sliced_candles", len(slicedCandles)).
		Int("start_idx", startIdx).
		Int64("start_timestamp", startTimestamp).
		Msg("Sliced candles from watchlist POI start (B1 location)")

	// Build pattern config for CHOCH detection
	cfg := models.PatternConfig{
		CHOCHAnalysisCandles:        len(slicedCandles),
		CHOCHSwingLookback:          s.config.CHOCHSwingLookback,
		CHOCHInternalRetracementPct: s.config.CHOCHInternalRetracementPct,
		CHOCHMaxAgeCandles:          s.config.CHOCHMaxAgeCandles,
		CHOCHPOIZoneFibLevel:        s.config.CHOCHPOIZoneFibLevel,
		DebugLog: func(msg string, fields map[string]any) {
			log.Debug().Fields(fields).Msg(msg)
		},
	}

	// For CHOCH detection direction:
	// - HTF bullish (long) → we look for bullish CHOCH (price breaking above internal high after bearish structure)
	// - HTF bearish (short) → we look for bearish CHOCH (price breaking below internal low after bullish structure)
	chochDirection := htfDirection
	switch htfDirection {
	case models.TradeSideLong:
		chochDirection = models.DirectionBullish
	case models.TradeSideShort:
		chochDirection = models.DirectionBearish
	}

	// Pass the first sliced candle's timestamp to ensure CHOCH detection starts from the beginning
	// of the sliced candles (i.e., from the watchlist CHOCH break candle)
	firstCandleTimestamp := slicedCandles[0].Timestamp.Unix()

	// Try Liquidity Sweep algorithm first (higher priority - more specific pattern)
	result := core.DetectLiquiditySweepCHOCH(slicedCandles, chochDirection, cfg, symbol, firstCandleTimestamp)

	// If Liquidity Sweep didn't find CHOCH, try Structure Break algorithm
	if !result.HasCHOCH {
		log.Debug().Msg("Liquidity Sweep: no CHOCH found, trying Structure Break")
		result = core.DetectCHOCHRawWithHTFSwing(slicedCandles, chochDirection, cfg, symbol, 0, firstCandleTimestamp)
		if result.HasCHOCH {
			log.Debug().
				Str("algorithm", "structure_break").
				Float64("break_price", result.BreakPrice).
				Msg("Structure Break CHOCH detected")
		} else {
			// Log why CHOCH wasn't found
			log.Debug().
				Int("bos_count", len(result.BOSLevels)).
				Int("internal_count", len(result.InternalLevels)).
				Float64("internal_level", result.InternalLevel).
				Int("candles_len", len(slicedCandles)).
				Msg("Structure Break: no CHOCH found")
		}
	} else {
		log.Info().
			Str("algorithm", "liquidity_sweep").
			Float64("break_price", result.BreakPrice).
			Int("sweep_candle_idx", result.SweepCandleIdx).
			Msg("🔄 Liquidity Sweep CHOCH detected")
	}

	return result
}

// saveLTFCHOCHToRedis saves the LTF CHOCH detection result to Redis for frontend display.
func (s *Service) saveLTFCHOCHToRedis(ctx context.Context, symbol, htfDirection string, result models.CHOCHResult, candles models.CandleSlice, log *logger.Logger) {
	// Convert BOS levels
	bosLevels := make([]models.BOSLevelData, 0, len(result.BOSLevels))
	for _, bos := range result.BOSLevels {
		bosLevels = append(bosLevels, models.BOSLevelData(bos))
	}

	// Determine CHOCH direction
	chochDirection := htfDirection
	switch htfDirection {
	case models.TradeSideLong:
		chochDirection = models.DirectionBullish
	case models.TradeSideShort:
		chochDirection = models.DirectionBearish
	}

	// Get break candle time
	var breakCandleTime int64
	if result.HasCHOCH && result.BreakCandleIdx >= 0 && result.BreakCandleIdx < len(candles) {
		breakCandleTime = candles[result.BreakCandleIdx].Timestamp.Unix()
	}

	// Get sweep candle time (for liquidity sweep)
	var sweepCandleTime int64
	if result.SweepCandleIdx >= 0 && result.SweepCandleIdx < len(candles) {
		sweepCandleTime = candles[result.SweepCandleIdx].Timestamp.Unix()
	}

	// Get internal level time (for liquidity sweep confirmation level)
	var internalLevelTime int64
	if result.InternalLevelIdx >= 0 && result.InternalLevelIdx < len(candles) {
		internalLevelTime = candles[result.InternalLevelIdx].Timestamp.Unix()
	}

	cacheData := models.LTFCHOCHCacheData{
		Symbol:          symbol,
		HTFDirection:    htfDirection,
		CHOCHDirection:  chochDirection,
		HasCHOCH:        result.HasCHOCH,
		Algorithm:       string(result.Algorithm),
		BreakPrice:      result.BreakPrice,
		BreakCandleIdx:  result.BreakCandleIdx,
		BreakCandleTime: breakCandleTime,
		ProtectedSwing:  result.ProtectedSwing,
		NewStructure:    result.NewStructure,
		BOSLevels:       bosLevels,
		InternalLevels:  result.InternalLevels,
		InternalLevel:   result.InternalLevel,
		Timeframe:       s.config.LTFTimeframe,
		CandlesAnalyzed: len(candles),
		Timestamp:       time.Now().Format(time.RFC3339),
		// Liquidity Sweep specific fields
		SweepCandleIdx:    result.SweepCandleIdx,
		SweepCandleTime:   sweepCandleTime,
		SweepHigh:         result.SweepHigh,
		SweepLow:          result.SweepLow,
		InternalLevelTime: internalLevelTime,
	}

	key := s.redis.BuildKey("execution", symbol)
	data, err := json.Marshal(cacheData)
	if err != nil {
		log.Error().Err(err).Msg("Failed to marshal execution CHOCH data")
		return
	}

	if err := s.redis.Set(ctx, key, string(data), 24*time.Hour); err != nil {
		log.Error().Err(err).Msg("Failed to save execution CHOCH data to Redis")
		return
	}

	log.Debug().
		Bool("has_choch", result.HasCHOCH).
		Int("bos_count", len(bosLevels)).
		Int("internal_count", len(result.InternalLevels)).
		Msg("💾 Execution data saved to Redis")
}

// executeCHOCHTrade executes a trade based on LTF CHOCH confirmation.
func (s *Service) executeCHOCHTrade(ctx context.Context, symbol string, watchlist *models.WatchlistCacheData, entry float64, confirmation *models.ConfirmationResult, direction string, log *logger.Logger) {
	// Apply SL buffer
	sl := confirmation.StopLoss
	if s.config.SLBufferPercent > 0 {
		buffer := sl * s.config.SLBufferPercent
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			sl = sl + buffer // For short, SL is above entry, add buffer
		} else {
			sl = sl - buffer // For long, SL is below entry, subtract buffer
		}
	}

	// Calculate TP from watchlist liquidity targets
	var tp float64
	var tpSource string
	minRR := s.config.MinRiskRewardRatio
	slDistance := math.Abs(entry - sl)

	// Try to get TP from watchlist liquidity targets
	if s.config.UseWatchlistTP && watchlist.LiquidityTargets != nil {
		if direction == models.TradeSideShort || direction == models.DirectionBearish {
			// For short: find nearest buy-side liquidity that meets min R:R
			for _, target := range watchlist.LiquidityTargets.BuySideLiquidity {
				if target.Price >= entry {
					continue // Must be below entry for short TP
				}
				tpDistance := entry - target.Price
				rr := tpDistance / slDistance
				if rr >= minRR {
					tp = target.Price
					tpSource = fmt.Sprintf("liquidity_%s", target.Type)
					break
				}
			}
		} else {
			// For long: find nearest sell-side liquidity that meets min R:R
			for _, target := range watchlist.LiquidityTargets.SellSideLiquidity {
				if target.Price <= entry {
					continue // Must be above entry for long TP
				}
				tpDistance := target.Price - entry
				rr := tpDistance / slDistance
				if rr >= minRR {
					tp = target.Price
					tpSource = fmt.Sprintf("liquidity_%s", target.Type)
					break
				}
			}
		}
	}

	// No liquidity target found - skip trade
	if tp == 0 {
		log.Info().Msg("❌ Trade rejected: No liquidity target found for TP")
		return
	}

	// Calculate risk metrics
	tpDistance := math.Abs(tp - entry)
	slDistancePct := (slDistance / entry) * 100
	riskReward := tpDistance / slDistance

	// Validate trade - only check min SL distance and R:R (position size handles risk)
	if slDistancePct < s.config.MinSLDistancePct {
		log.Info().
			Float64("sl_dist_pct", slDistancePct).
			Float64("min_sl_dist_pct", s.config.MinSLDistancePct).
			Msg("❌ Trade rejected: SL too tight")
		return
	}

	if riskReward < s.config.MinRiskRewardRatio {
		log.Info().
			Float64("rr", riskReward).
			Float64("min_rr", s.config.MinRiskRewardRatio).
			Msg("❌ Trade rejected: R:R too low")
		return
	}

	// Validate TP/SL positions
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		if tp >= entry {
			log.Error().Float64("entry", entry).Float64("tp", tp).Msg("❌ Trade rejected: TP must be below entry for short")
			return
		}
		if sl <= entry {
			log.Error().Float64("entry", entry).Float64("sl", sl).Msg("❌ Trade rejected: SL must be above entry for short")
			return
		}
	} else {
		if tp <= entry {
			log.Error().Float64("entry", entry).Float64("tp", tp).Msg("❌ Trade rejected: TP must be above entry for long")
			return
		}
		if sl >= entry {
			log.Error().Float64("entry", entry).Float64("sl", sl).Msg("❌ Trade rejected: SL must be below entry for long")
			return
		}
	}

	// Calculate position size based on risk management
	// Position size is dynamically calculated to risk exactly MaxRiskPerTradePct of account equity
	quantity, err := s.calculatePositionSize(ctx, entry, slDistance, log)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to calculate position size")
		return
	}

	log.Info().
		Str("side", direction).
		Float64("entry", entry).
		Float64("sl", sl).
		Float64("tp", tp).
		Str("tp_source", tpSource).
		Float64("sl_distance_pct", slDistancePct).
		Float64("risk_reward", riskReward).
		Float64("quantity", quantity).
		Msg("🚀 EXECUTING LTF CHOCH TRADE")

	// Check if execution is enabled
	if !s.config.ExecutionEnabled {
		log.Info().
			Str("direction", direction).
			Float64("entry", entry).
			Float64("sl", sl).
			Float64("tp", tp).
			Msg("🔄 DRY RUN: Would place market order")
		return
	}

	// Convert direction to side for API
	side := "buy"
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		side = "sell"
	}

	// Execute order (pass symbol, not pair - PlaceOrder converts internally)
	// For market orders, price is 0
	price := 0.0
	if s.config.OrderType != "market" {
		price = entry
	}
	orderResp, err := s.api.PlaceOrder(ctx, symbol, price, side, s.config.OrderType, quantity, sl, tp, s.config.Leverage)
	if err != nil {
		log.Error().Err(err).Msg("❌ Failed to place order")
		return
	}

	pair := s.api.ConvertSymbolToPair(symbol)
	orderID := orderResp.GetOrderID()
	log.Info().
		Str("order_id", orderID).
		Str("pair", pair).
		Str("side", direction).
		Float64("quantity", quantity).
		Msg("✅ ORDER PLACED SUCCESSFULLY")

	// Save trade to Redis
	s.saveTradeToRedis(ctx, pair, symbol, orderID, direction, entry, sl, tp, slDistancePct, quantity, "ltf_choch", confirmation.Type, log)

	// Send trade notification
	s.sendTradeNotification(symbol, direction, entry, sl, tp, slDistancePct, tpDistance/entry*100, riskReward, quantity, watchlist, confirmation, log)

	// Set trade cooldown
	if s.config.TradeCooldownEnabled && s.config.TradeCooldownMinutes > 0 {
		ttl := time.Duration(s.config.TradeCooldownMinutes) * time.Minute
		_ = s.setTradeCooldown(ctx, symbol, ttl)
	}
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
