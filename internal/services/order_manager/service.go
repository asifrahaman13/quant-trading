package order_manager

import (
	"context"
	"fmt"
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
)

// Service implements Service D: Order Manager (cancel stale open orders + trailing SL).
type Service struct {
	cfg          config.OrderManagerConfig
	exchangeName string // Name of the exchange this service is running for
	redis        *repository.RedisRepository
	api          interfaces.ExchangeAPI // Full exchange API for trading + market data
	log          *logger.Logger
}

// Compile-time interface verification
var _ interfaces.OrderManagerService = (*Service)(nil)

// NewServiceForExchange creates a new Order Manager Service for a specific exchange.
// This is the primary constructor for creating order manager services.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.ExchangeAPI,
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

	// Add exchange name to logger context
	serviceLog := log
	if exchangeName != "" {
		serviceLog = log.WithField("exchange", exchangeName)
	}

	return &Service{
		cfg:          cfg.OrderManager,
		exchangeName: exchangeName,
		redis:        redis,
		api:          api,
		log:          serviceLog,
	}, nil
}

// NewServiceWithDeps creates a new Order Manager Service with injected dependencies.
// This constructor enables testing and swapping exchange implementations.
func NewServiceWithDeps(cfg config.OrderManagerConfig, api interfaces.ExchangeAPI, redis *repository.RedisRepository, log *logger.Logger) *Service {
	return &Service{
		cfg:   cfg,
		redis: redis,
		api:   api,
		log:   log,
	}
}

func (s *Service) Close() error {
	return s.redis.Close()
}

func (s *Service) Run(ctx context.Context) error {
	if !s.cfg.Enabled {
		s.log.Info().Msg("Order Manager disabled (exiting)")
		return nil
	}

	interval := time.Duration(s.cfg.IntervalMinutes) * time.Minute

	s.log.Info().
		Int("interval_minutes", s.cfg.IntervalMinutes).
		Int("cancel_after_minutes", s.cfg.CancelAfterMinutes).
		Int("max_pages", s.cfg.MaxPages).
		Int("page_size", s.cfg.PageSize).
		Bool("trailing_sl_enabled", s.cfg.TrailingSL.Enabled).
		Msg("🚀 Order Manager (Service D) initialized")

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// run once immediately
	s.RunCycle(ctx)

	for {
		select {
		case <-ctx.Done():
			s.log.Info().Msg("🛑 Service stopped")
			return ctx.Err()
		case <-ticker.C:
			s.RunCycle(ctx)
		}
	}
}

// RunCycle runs a single order management cycle.
func (s *Service) RunCycle(ctx context.Context) {
	startTime := time.Now()
	cycleID := startTime.Unix()

	// Start trace span for the order manager cycle
	tracer := otel.Tracer("order-manager-service")
	ctx, span := tracer.Start(ctx, "order_manager.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	// Run stale order cancellation
	cancelled := s.cancelStaleOrders(ctx)

	// Run trailing stop loss if enabled
	trailedPositions := 0
	if s.cfg.TrailingSL.Enabled {
		trailedPositions = s.runTrailingStopLoss(ctx)
	}

	cycleTime := time.Since(startTime)
	span.SetAttributes(
		attribute.Int("orders.cancelled", cancelled),
		attribute.Int("positions.trailed", trailedPositions),
		attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()),
	)

	s.log.Info().
		Int("cancelled_orders", cancelled).
		Int("trailed_positions", trailedPositions).
		Str("duration", cycleTime.String()).
		Msg("✅ Order manager cycle completed")

	s.logCycleComplete(cycleID, cycleTime, cancelled, trailedPositions)
}

// logCycleComplete logs the final cycle completion with total time prominently.
func (s *Service) logCycleComplete(cycleID int64, cycleTime time.Duration, cancelled, trailed int) {
	s.log.Info().Msg("")
	s.log.Info().Msg("⏱️ ================================================================================")
	s.log.Info().
		Int64("cycle_id", cycleID).
		Int("orders_cancelled", cancelled).
		Int("positions_trailed", trailed).
		Str("total_time", cycleTime.String()).
		Float64("total_seconds", cycleTime.Seconds()).
		Msg("✅ CYCLE COMPLETE")
	s.log.Info().Msg("⏱️ ================================================================================")
	s.log.Info().Msg("")
}

// cancelStaleOrders cancels orders that have been open too long.
// Uses parallel processing for maximum performance.
func (s *Service) cancelStaleOrders(ctx context.Context) int {
	cancelAfter := time.Duration(s.cfg.CancelAfterMinutes) * time.Minute

	// Collect all stale orders
	staleOrders, checked := s.collectStaleOrders(ctx, cancelAfter)

	if len(staleOrders) == 0 {
		s.log.Debug().Int("checked", checked).Msg("No stale orders to cancel")
		return 0
	}

	// Cancel stale orders using worker pool
	cancelled := s.cancelOrdersWithWorkerPool(ctx, staleOrders)

	s.log.Debug().
		Int("checked", checked).
		Int("stale_found", len(staleOrders)).
		Int("cancelled", cancelled).
		Msg("Stale order check completed")

	return cancelled
}

// collectStaleOrders fetches and filters orders that exceed the age threshold.
func (s *Service) collectStaleOrders(ctx context.Context, cancelAfter time.Duration) ([]models.StaleOrder, int) {
	maxPages := s.cfg.MaxPages
	pageSize := s.cfg.PageSize

	var staleOrders []models.StaleOrder
	checked := 0

	for _, side := range []string{models.OrderSideBuy, models.OrderSideSell} {
		for page := 1; page <= maxPages; page++ {
			orders, err := s.api.GetFuturesOrders(ctx, "open", side, page, pageSize)
			if err != nil {
				s.log.Error().Err(err).Str("side", side).Int("page", page).Msg("Failed to fetch open orders")
				break
			}
			if len(orders) == 0 {
				break
			}

			now := time.Now().UTC()
			for _, o := range orders {
				checked++
				orderID := o.GetID()
				if orderID == "" {
					continue
				}
				if strings.ToLower(o.GetStatus()) != "open" {
					continue
				}
				createdAt, ok := o.GetCreatedAt().(time.Time)
				if !ok {
					continue
				}
				age := now.Sub(createdAt)
				if age < cancelAfter {
					continue
				}
				staleOrders = append(staleOrders, models.StaleOrder{
					OrderID:   orderID,
					Pair:      o.GetPair(),
					Side:      o.GetSide(),
					OrderType: o.GetOrderType(),
					Age:       age,
				})
			}

			if len(orders) < pageSize {
				break
			}
		}
	}

	return staleOrders, checked
}

// cancelOrdersWithWorkerPool cancels orders concurrently using a worker pool.
func (s *Service) cancelOrdersWithWorkerPool(ctx context.Context, staleOrders []models.StaleOrder) int {
	maxWorkers := s.cfg.MaxWorkers
	if maxWorkers == 0 {
		maxWorkers = 100
	}

	jobs := make(chan models.StaleOrder, len(staleOrders))
	var wg sync.WaitGroup
	var mu sync.Mutex
	cancelled := 0

	// Start workers
	for w := 0; w < maxWorkers && w < len(staleOrders); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for o := range jobs {
				if err := s.api.CancelFuturesOrder(ctx, o.OrderID); err != nil {
					s.log.Warn().
						Err(err).
						Str("id", o.OrderID).
						Str("pair", o.Pair).
						Str("side", o.Side).
						Str("order_type", o.OrderType).
						Dur("age", o.Age).
						Msg("Failed to cancel stale order")
					continue
				}
				mu.Lock()
				cancelled++
				mu.Unlock()
				s.log.Info().
					Str("id", o.OrderID).
					Str("pair", o.Pair).
					Str("side", o.Side).
					Str("order_type", o.OrderType).
					Dur("age", o.Age).
					Msg("Cancelled stale open order")
			}
		}()
	}

	// Send jobs
	for _, order := range staleOrders {
		jobs <- order
	}
	close(jobs)

	wg.Wait()

	return cancelled
}

// runTrailingStopLoss checks active positions and updates SL based on market structure.
// Uses worker pool for controlled parallel processing.
func (s *Service) runTrailingStopLoss(ctx context.Context) int {
	cfg := s.cfg.TrailingSL

	s.log.Debug().Msg("Starting trailing SL check...")

	// Get all open positions
	positions, err := s.api.GetOpenPositions(ctx)
	if err != nil {
		s.log.Error().Err(err).Msg("Failed to fetch open positions for trailing SL")
		return 0
	}

	s.log.Info().Int("positions_count", len(positions)).Msg("Fetched open positions for trailing SL")

	if len(positions) == 0 {
		s.log.Debug().Msg("No open positions for trailing SL")
		return 0
	}

	// Extract valid positions
	validPositions := s.extractValidPositions(positions)
	if len(validPositions) == 0 {
		s.log.Debug().Msg("No valid positions to process")
		return 0
	}

	// Process positions with worker pool
	updates := s.processPositionsWithWorkerPool(ctx, validPositions, cfg)

	// Print summary
	s.printTrailingSLSummary(updates)

	return len(updates)
}

// extractValidPositions filters and converts raw position data to PositionJob structs.
func (s *Service) extractValidPositions(positions []map[string]interface{}) []models.PositionJob {
	var validPositions []models.PositionJob

	for _, pos := range positions {
		positionID, _ := pos["id"].(string)
		pair, _ := pos["pair"].(string)
		side, _ := pos["side"].(string)
		quantity, _ := pos["quantity"].(float64)
		avgPrice, _ := pos["avg_price"].(float64)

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

		if activePos == 0 {
			continue
		}

		if side == "" {
			if activePos > 0 {
				side = "long"
			} else {
				side = "short"
			}
		}

		if positionID == "" || pair == "" || avgPrice == 0 {
			continue
		}

		currentTP, _ := pos["take_profit_trigger"].(float64)
		currentSL, _ := pos["stop_loss_trigger"].(float64)

		// Use activePos as quantity if quantity is 0 (activePos is the actual position size)
		positionQty := quantity
		if positionQty == 0 {
			positionQty = activePos
			if positionQty < 0 {
				positionQty = -positionQty // Make positive for short positions
			}
		}

		validPositions = append(validPositions, models.PositionJob{
			PositionID: positionID,
			Pair:       pair,
			Side:       side,
			Quantity:   positionQty,
			AvgPrice:   avgPrice,
			CurrentTP:  currentTP,
			CurrentSL:  currentSL,
		})
	}

	return validPositions
}

// processPositionsWithWorkerPool processes positions concurrently and returns updates.
func (s *Service) processPositionsWithWorkerPool(ctx context.Context, validPositions []models.PositionJob, cfg config.TrailingStopLossConfig) []models.TrailingSLUpdate {
	maxWorkers := s.cfg.MaxWorkers
	if maxWorkers == 0 {
		maxWorkers = 100
	}

	jobs := make(chan models.PositionJob, len(validPositions))
	resultsChan := make(chan models.PositionResult, len(validPositions))

	var wg sync.WaitGroup

	// Start workers
	for w := 0; w < maxWorkers && w < len(validPositions); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				result := s.processPositionForTrailingSL(ctx, job, cfg)
				if result != nil {
					resultsChan <- *result
				}
			}
		}()
	}

	// Send jobs
	for _, pos := range validPositions {
		jobs <- pos
	}
	close(jobs)

	// Wait for workers in separate goroutine
	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect results
	var updates []models.TrailingSLUpdate
	for result := range resultsChan {
		if result.Success && result.Update != nil {
			updates = append(updates, *result.Update)
		}
	}

	return updates
}

// processPositionForTrailingSL processes a single position for trailing SL.
func (s *Service) processPositionForTrailingSL(ctx context.Context, job models.PositionJob, cfg config.TrailingStopLossConfig) *models.PositionResult {
	symbol := s.api.ConvertPairToSymbol(job.Pair)
	timeframe := cfg.Timeframe
	lookback := cfg.CandleLookback

	candles, err := s.api.GetKlines(ctx, symbol, timeframe, lookback)
	if err != nil {
		s.log.Warn().Err(err).Str("symbol", symbol).Msg("Failed to fetch candles for trailing SL")
		return nil
	}

	if len(candles) < 20 {
		s.log.Debug().Str("symbol", symbol).Int("candles", len(candles)).Msg("Insufficient candles for trailing SL")
		return nil
	}

	currentPrice := candles[len(candles)-1].Close

	// Log position status
	s.logPositionStatus(symbol, job, currentPrice, cfg)

	// Check for partial profit first (if enabled)
	if cfg.PartialProfit.Enabled {
		partialResult := s.checkPartialProfit(ctx, job, symbol, currentPrice)
		if partialResult != nil {
			return partialResult
		}
	}

	// Check for max TP payout and breakeven (tier-based)
	calculator := NewTrailingSLCalculator(cfg, s.api, s.redis, s.log)
	profitMultiple, maxTPResult := calculator.CheckMaxTPAndBreakeven(
		ctx, job.Pair, symbol, job.Side, job.AvgPrice, currentPrice, job.CurrentSL,
	)

	// Handle max_tp_payout (close position to book profit)
	if maxTPResult != nil && maxTPResult.UpdateType == models.TSLUpdateTypeClosePosition {
		return s.closePositionForProfit(ctx, symbol, job, profitMultiple, currentPrice)
	}

	// Handle breakeven
	if maxTPResult != nil && maxTPResult.UpdateType == models.TSLUpdateTypeBreakeven {
		return s.updatePositionSL(ctx, symbol, job, maxTPResult.NewSL, profitMultiple, models.TSLUpdateTypeBreakeven, currentPrice)
	}

	// Check for CHOCH exit (SMC-based) - primary exit strategy
	if cfg.CHOCHExit.Enabled {
		chochResult := s.checkCHOCHExit(ctx, job, symbol, candles, currentPrice, cfg)
		if chochResult != nil {
			return chochResult
		}
	}

	return nil
}

// checkPartialProfit checks and executes partial profit taking if conditions are met.
func (s *Service) checkPartialProfit(ctx context.Context, job models.PositionJob, symbol string, currentPrice float64) *models.PositionResult {
	// Create partial profit calculator
	calculator := NewPartialProfitCalculator(s.cfg.TrailingSL.PartialProfit, s.api, s.redis, s.log)

	// Check and execute partial profit
	executed, tierIdx, quantityClosed, err := calculator.CheckAndExecutePartialProfit(
		ctx, job, symbol, currentPrice,
	)
	if err != nil {
		s.log.Warn().Err(err).Str("symbol", symbol).Msg("Partial profit check failed")
		return nil
	}

	if !executed {
		return nil
	}

	// Calculate profit multiple for logging
	var profitMultiple float64
	if job.Side == models.TradeSideLong {
		if job.CurrentSL > 0 && job.CurrentSL < job.AvgPrice {
			slDistance := job.AvgPrice - job.CurrentSL
			profitMultiple = (currentPrice - job.AvgPrice) / slDistance
		}
	} else {
		if job.CurrentSL > 0 && job.CurrentSL > job.AvgPrice {
			slDistance := job.CurrentSL - job.AvgPrice
			profitMultiple = (job.AvgPrice - currentPrice) / slDistance
		}
	}

	return &models.PositionResult{
		Update: &models.TrailingSLUpdate{
			Symbol:         symbol,
			Side:           job.Side,
			AvgPrice:       job.AvgPrice,
			CurrentPrice:   currentPrice,
			ProfitMultiple: profitMultiple,
			OldSL:          job.CurrentSL,
			NewSL:          job.CurrentSL, // SL unchanged for partial profit
			UpdateType:     fmt.Sprintf("%s_tier%d_%.2f", models.TSLUpdateTypePartialProfit, tierIdx+1, quantityClosed),
		},
		Success: true,
	}
}

// checkCHOCHExit checks for SMC-based CHOCH exit signal.
func (s *Service) checkCHOCHExit(ctx context.Context, job models.PositionJob, symbol string, candles []models.Candle, currentPrice float64, cfg config.TrailingStopLossConfig) *models.PositionResult {
	chochCfg := cfg.CHOCHExit

	// Check minimum profit multiple before activating CHOCH exit
	if chochCfg.MinProfitMultiple > 0 {
		var profitMultiple float64
		if job.CurrentSL > 0 && job.AvgPrice > 0 {
			if job.Side == models.TradeSideLong {
				if job.CurrentSL < job.AvgPrice {
					slDistance := job.AvgPrice - job.CurrentSL
					profitMultiple = (currentPrice - job.AvgPrice) / slDistance
				}
			} else {
				if job.CurrentSL > job.AvgPrice {
					slDistance := job.CurrentSL - job.AvgPrice
					profitMultiple = (job.AvgPrice - currentPrice) / slDistance
				}
			}
		}

		if profitMultiple < chochCfg.MinProfitMultiple {
			s.log.Debug().
				Str("symbol", symbol).
				Float64("profit_multiple", profitMultiple).
				Float64("min_required", chochCfg.MinProfitMultiple).
				Msg("CHOCH exit not active - below minimum profit multiple")
			return nil
		}
	}

	// Get trade entry info from Redis - REQUIRED for CHOCH exit
	calculator := NewCHOCHExitCalculator(chochCfg, s.api, s.redis, s.log)
	entryTime, entryPrice, found := calculator.GetTradeEntryInfo(ctx, job.Pair)
	if !found {
		// Cannot run CHOCH exit without actual entry data
		// Estimating entry time leads to false CHOCH signals
		s.log.Debug().
			Str("symbol", symbol).
			Str("pair", job.Pair).
			Msg("CHOCH exit skipped - no trade entry data in Redis")
		return nil
	}

	// Check for CHOCH exit
	result, err := calculator.CheckCHOCHExit(ctx, job.Pair, symbol, job.Side, entryPrice, entryTime, candles)
	if err != nil {
		s.log.Warn().Err(err).Str("symbol", symbol).Msg("CHOCH exit check failed")
		return nil
	}

	if !result.ShouldExit {
		s.log.Debug().
			Str("symbol", symbol).
			Int("bos_count", result.BOSCount).
			Float64("internal_level", result.InternalLevel).
			Msg("No CHOCH exit signal")
		return nil
	}

	// CHOCH detected - exit position immediately
	s.log.Info().
		Str("symbol", symbol).
		Str("side", job.Side).
		Str("reason", result.Reason).
		Float64("internal_level", result.InternalLevel).
		Float64("break_price", result.BreakPrice).
		Int("bos_count", result.BOSCount).
		Msg("🚨 CHOCH EXIT: Closing position due to structure change")

	return s.closePositionForCHOCH(ctx, symbol, job, result, currentPrice)
}

// closePositionForCHOCH closes a position due to CHOCH exit signal.
func (s *Service) closePositionForCHOCH(ctx context.Context, symbol string, job models.PositionJob, chochResult *CHOCHExitResult, currentPrice float64) *models.PositionResult {
	s.log.Info().
		Str("symbol", symbol).
		Str("position_id", job.PositionID).
		Str("side", job.Side).
		Float64("avg_price", job.AvgPrice).
		Float64("current_price", currentPrice).
		Float64("quantity", job.Quantity).
		Str("reason", chochResult.Reason).
		Msg("🚨 Closing position due to CHOCH exit")

	// Use the position exit API
	err := s.api.ExitPosition(ctx, job.PositionID)
	if err != nil {
		s.log.Error().
			Err(err).
			Str("symbol", symbol).
			Str("position_id", job.PositionID).
			Float64("quantity", job.Quantity).
			Msg("Failed to close position for CHOCH exit")
		return nil
	}

	// Calculate profit multiple for logging
	var profitMultiple float64
	if job.CurrentSL > 0 && job.AvgPrice > 0 {
		if job.Side == models.TradeSideLong {
			if job.CurrentSL < job.AvgPrice {
				slDistance := job.AvgPrice - job.CurrentSL
				profitMultiple = (currentPrice - job.AvgPrice) / slDistance
			}
		} else {
			if job.CurrentSL > job.AvgPrice {
				slDistance := job.CurrentSL - job.AvgPrice
				profitMultiple = (job.AvgPrice - currentPrice) / slDistance
			}
		}
	}

	s.log.Info().
		Str("symbol", symbol).
		Str("side", job.Side).
		Str("position_id", job.PositionID).
		Float64("avg_price", job.AvgPrice).
		Float64("current_price", currentPrice).
		Float64("quantity", job.Quantity).
		Float64("profit_multiple", profitMultiple).
		Float64("internal_level", chochResult.InternalLevel).
		Int("bos_count", chochResult.BOSCount).
		Msg("✅ Position closed due to CHOCH - structure changed")

	return &models.PositionResult{
		Update: &models.TrailingSLUpdate{
			Symbol:         symbol,
			Side:           job.Side,
			AvgPrice:       job.AvgPrice,
			CurrentPrice:   currentPrice,
			ProfitMultiple: profitMultiple,
			OldSL:          job.CurrentSL,
			NewSL:          0, // Position closed, no new SL
			UpdateType:     models.TSLUpdateTypeCHOCHExit,
		},
		Success: true,
	}
}

// logPositionStatus logs the current status of a position.
func (s *Service) logPositionStatus(symbol string, job models.PositionJob, currentPrice float64, cfg config.TrailingStopLossConfig) {
	var slDistancePct, profitDistancePct, currentMultiple float64
	if job.CurrentSL > 0 && job.AvgPrice > 0 {
		if job.Side == models.TradeSideLong {
			if job.CurrentSL < job.AvgPrice {
				slDistancePct = (job.AvgPrice - job.CurrentSL) / job.AvgPrice * 100
			}
			profitDistancePct = (currentPrice - job.AvgPrice) / job.AvgPrice * 100
		} else {
			if job.CurrentSL > job.AvgPrice {
				slDistancePct = (job.CurrentSL - job.AvgPrice) / job.AvgPrice * 100
			}
			profitDistancePct = (job.AvgPrice - currentPrice) / job.AvgPrice * 100
		}
		if slDistancePct > 0 {
			currentMultiple = profitDistancePct / slDistancePct
		}
	}

	// Get the appropriate tier for this position's SL distance
	tier := cfg.GetTierForSLDistance(slDistancePct)
	var breakevenMultiple, activationMultiple, maxTPPayout float64
	var tierMaxSL float64
	if tier != nil {
		breakevenMultiple = tier.BreakevenSLMultiple
		activationMultiple = tier.ActivationSLMultiple
		maxTPPayout = tier.MaxTPPayout
		tierMaxSL = tier.MaxSLDistancePct
	}

	s.log.Info().
		Str("symbol", symbol).
		Str("side", job.Side).
		Float64("entry", job.AvgPrice).
		Float64("current", currentPrice).
		Float64("sl", job.CurrentSL).
		Float64("profit_pct", profitDistancePct).
		Float64("sl_pct", slDistancePct).
		Float64("multiplier", currentMultiple).
		Float64("tier_max_sl", tierMaxSL).
		Float64("breakeven", breakevenMultiple).
		Float64("activation", activationMultiple).
		Float64("max_tp_payout", maxTPPayout).
		Msg("Position status")
}

// closePositionForProfit closes a position to book profit when max_tp_payout is reached.
func (s *Service) closePositionForProfit(ctx context.Context, symbol string, job models.PositionJob, profitMultiple float64, currentPrice float64) *models.PositionResult {
	s.log.Info().
		Str("symbol", symbol).
		Str("position_id", job.PositionID).
		Str("side", job.Side).
		Float64("avg_price", job.AvgPrice).
		Float64("current_price", currentPrice).
		Float64("quantity", job.Quantity).
		Float64("profit_multiple", profitMultiple).
		Msg("💰 Closing position to book profit (max_tp_payout reached)")

	// Use the position exit API - cleaner than placing opposite order
	err := s.api.ExitPosition(ctx, job.PositionID)
	if err != nil {
		s.log.Error().
			Err(err).
			Str("symbol", symbol).
			Str("position_id", job.PositionID).
			Float64("quantity", job.Quantity).
			Msg("Failed to close position for profit")
		return nil
	}

	s.log.Info().
		Str("symbol", symbol).
		Str("side", job.Side).
		Str("position_id", job.PositionID).
		Float64("avg_price", job.AvgPrice).
		Float64("current_price", currentPrice).
		Float64("quantity", job.Quantity).
		Float64("profit_multiple", profitMultiple).
		Msg("✅ Position closed successfully - profit booked")

	return &models.PositionResult{
		Update: &models.TrailingSLUpdate{
			Symbol:         symbol,
			Side:           job.Side,
			AvgPrice:       job.AvgPrice,
			CurrentPrice:   currentPrice,
			ProfitMultiple: profitMultiple,
			OldSL:          job.CurrentSL,
			NewSL:          0, // Position closed, no new SL
			UpdateType:     models.TSLUpdateTypeClosePosition,
		},
		Success: true,
	}
}

// updatePositionSL updates the stop loss for a position.
func (s *Service) updatePositionSL(ctx context.Context, symbol string, job models.PositionJob, newSL, profitMultiple float64, updateType string, currentPrice float64) *models.PositionResult {
	s.log.Info().
		Str("symbol", symbol).
		Str("position_id", job.PositionID).
		Str("side", job.Side).
		Str("update_type", updateType).
		Float64("avg_price", job.AvgPrice).
		Float64("current_price", currentPrice).
		Float64("tp_price", job.CurrentTP).
		Float64("current_sl", job.CurrentSL).
		Float64("new_sl", newSL).
		Float64("profit_sl_multiple", profitMultiple).
		Msg("Updating SL")

	result, err := s.api.CreatePositionTPSL(ctx, job.PositionID, job.Pair, 0, newSL)
	if err != nil {
		s.log.Error().
			Err(err).
			Str("symbol", symbol).
			Str("position_id", job.PositionID).
			Float64("new_sl", newSL).
			Msg("Failed to update trailing SL")
		return nil
	}

	if result.StopLoss != nil && result.StopLoss.Success {
		s.log.Info().
			Str("symbol", symbol).
			Str("side", job.Side).
			Float64("avg_price", job.AvgPrice).
			Float64("current_price", currentPrice).
			Float64("old_sl", job.CurrentSL).
			Float64("new_sl", newSL).
			Msg("Trailing SL updated")

		return &models.PositionResult{
			Update: &models.TrailingSLUpdate{
				Symbol:         symbol,
				Side:           job.Side,
				AvgPrice:       job.AvgPrice,
				CurrentPrice:   currentPrice,
				ProfitMultiple: profitMultiple,
				OldSL:          job.CurrentSL,
				NewSL:          newSL,
				UpdateType:     updateType,
			},
			Success: true,
		}
	} else if result.StopLoss != nil {
		s.log.Warn().
			Str("symbol", symbol).
			Str("error", result.StopLoss.Error).
			Msg("Failed to set trailing SL")
	}

	return nil
}

// printTrailingSLSummary prints a summary table of trailing SL updates.
func (s *Service) printTrailingSLSummary(updates []models.TrailingSLUpdate) {
	if len(updates) == 0 {
		return
	}

	s.log.Info().Msg("")
	s.log.Info().Msg("╔═══════════════════════════════════════════════════════════════════════════════════════════════════════════════════════╗")
	s.log.Info().Msg("║                                        TRAILING SL UPDATES SUMMARY                                                   ║")
	s.log.Info().Msg("╠════════════════╦════════╦════════════╦══════════════╦══════════════╦═══════════╦══════════════╦══════════════════╣")
	s.log.Info().Msg("║ SYMBOL         ║ SIDE   ║ TYPE       ║ AVG PRICE    ║ CURRENT      ║ SL MULT   ║ OLD SL       ║ NEW SL           ║")
	s.log.Info().Msg("╠════════════════╬════════╬════════════╬══════════════╬══════════════╬═══════════╬══════════════╬══════════════════╣")

	for _, u := range updates {
		s.log.Info().Msgf("║ %-14s ║ %-6s ║ %-10s ║ %12.8f ║ %12.8f ║ %7.2fx  ║ %12.8f ║ %16.8f ║",
			u.Symbol, u.Side, u.UpdateType, u.AvgPrice, u.CurrentPrice, u.ProfitMultiple, u.OldSL, u.NewSL)
	}

	s.log.Info().Msg("╚════════════════╩════════╩════════════╩══════════════╩══════════════╩═══════════╩══════════════╩══════════════════╝")
	s.log.Info().Msgf("Total positions updated: %d", len(updates))
}
