package order_manager

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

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
	start := time.Now()

	// Run stale order cancellation
	cancelled := s.cancelStaleOrders(ctx)

	// Run trailing stop loss if enabled
	trailedPositions := 0
	if s.cfg.TrailingSL.Enabled {
		trailedPositions = s.runTrailingStopLoss(ctx)
	}

	s.log.Info().
		Int("cancelled_orders", cancelled).
		Int("trailed_positions", trailedPositions).
		Str("duration", time.Since(start).String()).
		Msg("✅ Order manager cycle completed")
}

// cancelStaleOrders cancels orders that have been open too long.
func (s *Service) cancelStaleOrders(ctx context.Context) int {
	cancelAfter := time.Duration(s.cfg.CancelAfterMinutes) * time.Minute
	maxPages := s.cfg.MaxPages
	pageSize := s.cfg.PageSize

	cancelled := 0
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
				// Only cancel if the exchange still reports it as open.
				if strings.ToLower(o.GetStatus()) != "open" {
					continue
				}
				// Get created time - interface returns interface{} so we need type assertion
				createdAt, ok := o.GetCreatedAt().(time.Time)
				if !ok {
					continue
				}
				age := now.Sub(createdAt)
				if age < cancelAfter {
					continue
				}
				if err := s.api.CancelFuturesOrder(ctx, orderID); err != nil {
					s.log.Warn().
						Err(err).
						Str("id", orderID).
						Str("pair", o.GetPair()).
						Str("side", o.GetSide()).
						Str("order_type", o.GetOrderType()).
						Dur("age", age).
						Msg("Failed to cancel stale order")
					continue
				}
				cancelled++
				s.log.Info().
					Str("id", orderID).
					Str("pair", o.GetPair()).
					Str("side", o.GetSide()).
					Str("order_type", o.GetOrderType()).
					Dur("age", age).
					Msg("🧹 Cancelled stale open order")
			}

			// Pagination heuristic: if less than a full page, stop.
			if len(orders) < pageSize {
				break
			}
		}
	}

	s.log.Debug().
		Int("checked", checked).
		Int("cancelled", cancelled).
		Msg("Stale order check completed")

	return cancelled
}

// runTrailingStopLoss checks active positions and updates SL based on market structure.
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

	// Track updates for summary
	type trailUpdate struct {
		Symbol         string
		Side           string
		AvgPrice       float64
		CurrentPrice   float64
		ProfitMultiple float64 // How many times SL distance we've moved in profit
		OldSL          float64
		NewSL          float64
		UpdateType     string // "breakeven" or "trailing"
	}
	var updates []trailUpdate

	trailed := 0

	for _, pos := range positions {
		// Extract position details
		positionID, _ := pos["id"].(string)
		pair, _ := pos["pair"].(string)
		side, _ := pos["side"].(string)
		quantity, _ := pos["quantity"].(float64)
		avgPrice, _ := pos["avg_price"].(float64)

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

		// Only process positions with active_pos != 0 (actual open positions)
		if activePos == 0 {
			continue
		}

		// Derive side from active_pos if not set
		// Positive active_pos = long, Negative active_pos = short
		if side == "" {
			if activePos > 0 {
				side = "long"
			} else {
				side = "short"
			}
		}

		s.log.Debug().
			Str("position_id", positionID).
			Str("pair", pair).
			Str("side", side).
			Float64("quantity", quantity).
			Float64("avg_price", avgPrice).
			Float64("active_pos", activePos).
			Msg("Processing active position")

		if positionID == "" || pair == "" || avgPrice == 0 {
			s.log.Debug().
				Str("position_id", positionID).
				Str("pair", pair).
				Msg("Skipping position - missing required fields")
			continue
		}

		// Fetch candles for this symbol - NO defaults, must be set in config
		symbol := s.api.ConvertPairToSymbol(pair)
		timeframe := cfg.Timeframe
		lookback := cfg.CandleLookback

		candles, err := s.api.GetKlines(ctx, symbol, timeframe, lookback)
		if err != nil {
			s.log.Warn().Err(err).Str("symbol", symbol).Msg("Failed to fetch candles for trailing SL")
			continue
		}

		if len(candles) < 20 {
			s.log.Debug().Str("symbol", symbol).Int("candles", len(candles)).Msg("Insufficient candles for trailing SL")
			continue
		}

		// Get current price (last candle close)
		currentPrice := candles[len(candles)-1].Close

		// Get TP and SL from position data (take_profit_trigger, stop_loss_trigger)
		currentTP, _ := pos["take_profit_trigger"].(float64)
		currentSL, _ := pos["stop_loss_trigger"].(float64)

		// Calculate SL distance and profit multiple for logging
		var slDistancePct, profitDistancePct, currentMultiple float64
		if currentSL > 0 && avgPrice > 0 {
			if side == "long" {
				if currentSL < avgPrice {
					slDistancePct = (avgPrice - currentSL) / avgPrice * 100
				}
				profitDistancePct = (currentPrice - avgPrice) / avgPrice * 100
			} else {
				if currentSL > avgPrice {
					slDistancePct = (currentSL - avgPrice) / avgPrice * 100
				}
				profitDistancePct = (avgPrice - currentPrice) / avgPrice * 100
			}
			if slDistancePct > 0 {
				currentMultiple = profitDistancePct / slDistancePct
			}
		}

		// Log current position status
		s.log.Info().
			Str("symbol", symbol).
			Str("side", side).
			Float64("entry", avgPrice).
			Float64("current", currentPrice).
			Float64("sl", currentSL).
			Float64("profit_pct", profitDistancePct).
			Float64("sl_pct", slDistancePct).
			Float64("multiplier", currentMultiple).
			Float64("breakeven", cfg.BreakevenSLMultiple).
			Float64("activation", cfg.ActivationSLMultiple).
			Msg("📊 Position status")

		// Use TrailingSLCalculator for the calculation
		calculator := NewTrailingSLCalculator(cfg, s.api, s.log)
		newSL, profitMultiple, shouldUpdate, updateType, err := calculator.CalculateTrailingSL(
			ctx, symbol, side, avgPrice, currentPrice, currentSL, currentTP,
		)
		if err != nil {
			s.log.Warn().Err(err).Str("symbol", symbol).Msg("Failed to calculate trailing SL")
			continue
		}
		if !shouldUpdate || newSL == 0 {
			continue
		}

		// Log the trailing SL update attempt
		s.log.Info().
			Str("symbol", symbol).
			Str("position_id", positionID).
			Str("side", side).
			Str("update_type", updateType).
			Float64("avg_price", avgPrice).
			Float64("current_price", currentPrice).
			Float64("tp_price", currentTP).
			Float64("current_sl", currentSL).
			Float64("new_sl", newSL).
			Float64("profit_sl_multiple", profitMultiple).
			Msg("🔄 Updating SL")

		// Track for summary
		updates = append(updates, trailUpdate{
			Symbol:         symbol,
			Side:           side,
			AvgPrice:       avgPrice,
			CurrentPrice:   currentPrice,
			ProfitMultiple: profitMultiple,
			OldSL:          currentSL,
			NewSL:          newSL,
			UpdateType:     updateType,
		})

		// Update the SL via API
		result, err := s.api.CreatePositionTPSL(ctx, positionID, pair, 0, newSL)
		if err != nil {
			s.log.Error().
				Err(err).
				Str("symbol", symbol).
				Str("position_id", positionID).
				Float64("new_sl", newSL).
				Msg("Failed to update trailing SL")
			continue
		}

		// Check result
		if result.StopLoss != nil && result.StopLoss.Success {
			trailed++
			s.log.Info().
				Str("symbol", symbol).
				Str("side", side).
				Float64("avg_price", avgPrice).
				Float64("current_price", currentPrice).
				Float64("old_sl", currentSL).
				Float64("new_sl", newSL).
				Msg("📈 Trailing SL updated")
		} else if result.StopLoss != nil {
			s.log.Warn().
				Str("symbol", symbol).
				Str("error", result.StopLoss.Error).
				Msg("Failed to set trailing SL")
		}
	}

	// Print summary table if there were updates
	if len(updates) > 0 {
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

	return trailed
}
