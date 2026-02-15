package order_manager

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/models"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
)

// Service implements Service D: Order Manager (cancel stale open orders).
type Service struct {
	cfg   config.OrderManagerConfig
	redis *repository.RedisRepository
	api   *exchange.CoinDCXAPI
	log   *logger.Logger
}

func NewService(cfg *config.Config, creds *config.APICredentials, log *logger.Logger) (*Service, error) {
	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: cfg.Redis.KeyPrefix,
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}
	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	api := exchange.NewCoinDCXAPI(
		creds.APIKey,
		creds.APISecret,
		cfg.Exchange.BaseURL,
		log,
		true, // futures
	)

	return &Service{
		cfg:   cfg.OrderManager,
		redis: redis,
		api:   api,
		log:   log,
	}, nil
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
				if o.ID == "" {
					continue
				}
				// Only cancel if the exchange still reports it as open.
				if strings.ToLower(o.Status) != "open" {
					continue
				}
				age := now.Sub(o.CreatedAt)
				if age < cancelAfter {
					continue
				}
				if err := s.api.CancelFuturesOrder(ctx, o.ID); err != nil {
					s.log.Warn().
						Err(err).
						Str("id", o.ID).
						Str("pair", o.Pair).
						Str("side", o.Side).
						Str("order_type", o.OrderType).
						Dur("age", age).
						Msg("Failed to cancel stale order")
					continue
				}
				cancelled++
				s.log.Info().
					Str("id", o.ID).
					Str("pair", o.Pair).
					Str("side", o.Side).
					Str("order_type", o.OrderType).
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
