package order_manager

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/pkg/logger"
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
	if interval <= 0 {
		interval = 5 * time.Minute
	}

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
	if cancelAfter <= 0 {
		cancelAfter = 90 * time.Minute
	}

	maxPages := s.cfg.MaxPages
	if maxPages <= 0 {
		maxPages = 5
	}
	pageSize := s.cfg.PageSize
	if pageSize <= 0 {
		pageSize = 100
	}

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
		Symbol       string
		Side         string
		AvgPrice     float64
		CurrentPrice float64
		ProgressPct  float64
		OldSL        float64
		NewSL        float64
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

		// Fetch candles for this symbol
		symbol := s.api.ConvertPairToSymbol(pair)
		timeframe := cfg.Timeframe
		if timeframe == "" {
			timeframe = "5m"
		}
		lookback := cfg.CandleLookback
		if lookback <= 0 {
			lookback = 100
		}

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

		// Calculate progress towards TP (distance moved / total distance to TP)
		// Entry=100, TP=200, Current=150 → moved 50% of the way to TP
		var progressPct float64
		if currentTP > 0 {
			if side == "buy" || side == "long" {
				// Long: TP is above entry
				totalDistance := currentTP - avgPrice
				if totalDistance > 0 {
					movedDistance := currentPrice - avgPrice
					progressPct = movedDistance / totalDistance
				}
			} else {
				// Short: TP is below entry
				totalDistance := avgPrice - currentTP
				if totalDistance > 0 {
					movedDistance := avgPrice - currentPrice
					progressPct = movedDistance / totalDistance
				}
			}
		} else {
			// No TP set, fall back to simple profit percentage
			if side == "buy" || side == "long" {
				progressPct = (currentPrice - avgPrice) / avgPrice
			} else {
				progressPct = (avgPrice - currentPrice) / avgPrice
			}
			s.log.Debug().
				Str("symbol", symbol).
				Msg("No TP set, using simple profit percentage")
		}

		// Check if activation threshold is met
		activationPct := cfg.ActivationProfitPct
		if activationPct <= 0 {
			activationPct = 0.3 // Default 30%
		}

		if progressPct < activationPct {
			s.log.Debug().
				Str("symbol", symbol).
				Str("side", side).
				Float64("avg_price", avgPrice).
				Float64("current_price", currentPrice).
				Float64("tp_price", currentTP).
				Float64("progress_pct", progressPct*100).
				Float64("activation_pct", activationPct*100).
				Msg("Position not yet at activation threshold for trailing SL")
			continue
		}

		s.log.Debug().
			Str("symbol", symbol).
			Str("side", side).
			Float64("avg_price", avgPrice).
			Float64("current_price", currentPrice).
			Float64("tp_price", currentTP).
			Float64("progress_pct", progressPct*100).
			Msg("Position reached activation threshold for trailing SL")

		// Find swing points for trailing SL calculation
		swingLookback := cfg.SwingLookback
		if swingLookback <= 0 {
			swingLookback = 5
		}

		swingCfg := core.SwingConfig{
			Lookback:           swingLookback,
			FilterManipulation: false, // Use raw swings for trailing
		}

		swingHighs, swingLows := core.FindSwingPoints(core.CandleSlice(candles), swingCfg)

		// Calculate new SL based on position side
		var newSL float64
		slBuffer := cfg.SLBufferPct
		if slBuffer <= 0 {
			slBuffer = 0.002 // Default 0.2%
		}

		if side == "buy" || side == "long" {
			// Long position: SL below latest swing low
			// Find the most recent swing low
			if len(swingLows) > 0 {
				latestSwingLow := swingLows[len(swingLows)-1]
				newSL = latestSwingLow.Price * (1 - slBuffer)

				s.log.Debug().
					Str("symbol", symbol).
					Float64("latest_swing_low", latestSwingLow.Price).
					Float64("new_sl", newSL).
					Float64("current_sl", currentSL).
					Msg("Calculated trailing SL for long position")
			}
		} else {
			// Short position: SL above latest swing high
			// Find the most recent swing high
			if len(swingHighs) > 0 {
				latestSwingHigh := swingHighs[len(swingHighs)-1]
				newSL = latestSwingHigh.Price * (1 + slBuffer)

				s.log.Debug().
					Str("symbol", symbol).
					Float64("latest_swing_high", latestSwingHigh.Price).
					Float64("new_sl", newSL).
					Float64("current_sl", currentSL).
					Msg("Calculated trailing SL for short position")
			}
		}

		if newSL == 0 {
			s.log.Debug().Str("symbol", symbol).Msg("No valid swing point found for trailing SL")
			continue
		}

		// Check if new SL is an improvement (only if configured)
		if cfg.OnlyImprove && currentSL > 0 {
			if side == "buy" || side == "long" {
				// For long: new SL should be higher than current SL (tighter)
				if newSL <= currentSL {
					s.log.Debug().
						Str("symbol", symbol).
						Float64("new_sl", newSL).
						Float64("current_sl", currentSL).
						Msg("New SL not better than current for long position")
					continue
				}
			} else {
				// For short: new SL should be lower than current SL (tighter)
				if newSL >= currentSL {
					s.log.Debug().
						Str("symbol", symbol).
						Float64("new_sl", newSL).
						Float64("current_sl", currentSL).
						Msg("New SL not better than current for short position")
					continue
				}
			}
		}

		// Ensure new SL is still in profit territory
		if side == "buy" || side == "long" {
			if newSL <= avgPrice {
				s.log.Debug().
					Str("symbol", symbol).
					Float64("new_sl", newSL).
					Float64("avg_price", avgPrice).
					Msg("New SL would be at loss for long position, skipping")
				continue
			}
		} else {
			if newSL >= avgPrice {
				s.log.Debug().
					Str("symbol", symbol).
					Float64("new_sl", newSL).
					Float64("avg_price", avgPrice).
					Msg("New SL would be at loss for short position, skipping")
				continue
			}
		}

		// Log the trailing SL update attempt
		s.log.Debug().
			Str("symbol", symbol).
			Str("position_id", positionID).
			Str("side", side).
			Float64("avg_price", avgPrice).
			Float64("current_price", currentPrice).
			Float64("tp_price", currentTP).
			Float64("progress_to_tp_pct", progressPct*100).
			Float64("current_sl", currentSL).
			Float64("new_sl", newSL).
			Msg("Updating trailing SL")

		// Track for summary
		updates = append(updates, trailUpdate{
			Symbol:       symbol,
			Side:         side,
			AvgPrice:     avgPrice,
			CurrentPrice: currentPrice,
			ProgressPct:  progressPct * 100,
			OldSL:        currentSL,
			NewSL:        newSL,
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
				Float64("progress_pct", progressPct*100).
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
		s.log.Info().Msg("╔══════════════════════════════════════════════════════════════════════════════════════════════════════╗")
		s.log.Info().Msg("║                                   TRAILING SL UPDATES SUMMARY                                        ║")
		s.log.Info().Msg("╠════════════════╦════════╦══════════════╦══════════════╦═══════════╦══════════════╦══════════════════╣")
		s.log.Info().Msg("║ SYMBOL         ║ SIDE   ║ AVG PRICE    ║ CURRENT      ║ PROGRESS  ║ OLD SL       ║ NEW SL           ║")
		s.log.Info().Msg("╠════════════════╬════════╬══════════════╬══════════════╬═══════════╬══════════════╬══════════════════╣")

		for _, u := range updates {
			s.log.Info().Msgf("║ %-14s ║ %-6s ║ %12.8f ║ %12.8f ║ %7.2f%% ║ %12.8f ║ %16.8f ║",
				u.Symbol, u.Side, u.AvgPrice, u.CurrentPrice, u.ProgressPct, u.OldSL, u.NewSL)
		}

		s.log.Info().Msg("╚════════════════╩════════╩══════════════╩══════════════╩═══════════╩══════════════╩══════════════════╝")
		s.log.Info().Msgf("Total positions that would be updated: %d", len(updates))
	}

	return trailed
}
