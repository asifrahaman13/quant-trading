package order_manager

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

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
