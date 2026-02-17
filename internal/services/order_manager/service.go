package order_manager

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/pkg/logger"
)

// Service implements Service D: Order Manager (cancel stale open orders).
type Service struct {
	cfg          config.OrderManagerConfig
	exchangeName string // Name of the exchange this service is running for
	redis        *repository.RedisRepository
	api          interfaces.TradingOperations // Use centralized interface
	log          *logger.Logger
}

// Compile-time interface verification
var _ interfaces.OrderManagerService = (*Service)(nil)

// NewServiceForExchange creates a new Order Manager Service for a specific exchange.
// This is the primary constructor for creating order manager services.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.TradingOperations,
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
func NewServiceWithDeps(cfg config.OrderManagerConfig, api interfaces.TradingOperations, redis *repository.RedisRepository, log *logger.Logger) *Service {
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
		Msg("🚀 Order Manager (Service D) initialized")

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	// run once immediately
	s.runOnce(ctx)

	for {
		select {
		case <-ctx.Done():
			s.log.Info().Msg("🛑 Service stopped")
			return ctx.Err()
		case <-ticker.C:
			s.runOnce(ctx)
		}
	}
}

func (s *Service) runOnce(ctx context.Context) {
	start := time.Now()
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

	s.log.Info().
		Int("checked", checked).
		Int("cancelled", cancelled).
		Str("duration", time.Since(start).String()).
		Msg("✅ Order manager cycle completed")
}
