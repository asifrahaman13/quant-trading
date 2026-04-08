package execution

import (
	"fmt"
	"math"

	"github.com/asifr/quant-trading/internal/models"
)

// selectStructuralStopLoss chooses the base (structural) stop-loss to use for execution.
// Buffering is applied separately via applyStopLossBuffer().
func (s *Service) selectStructuralStopLoss(confirmation *models.ConfirmationResult) float64 {
	if confirmation == nil {
		return 0
	}
	return confirmation.StopLoss
}

func (s *Service) applyStopLossBuffer(structuralSL float64, direction string) float64 {
	sl := structuralSL
	if s.config.SLBufferPercent <= 0 || sl <= 0 {
		return sl
	}

	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		return sl * (1 + s.config.SLBufferPercent)
	}
	return sl * (1 - s.config.SLBufferPercent)
}

func (s *Service) selectTakeProfit(entry float64, slDistance float64, direction string, watchlist *models.WatchlistCacheData) (tp float64, source string) {
	if !s.config.UseWatchlistTP || watchlist == nil || watchlist.LiquidityTargets == nil {
		return 0, ""
	}

	minRR := s.config.MinRiskRewardRatio
	if slDistance <= 0 {
		return 0, ""
	}

	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		for _, target := range watchlist.LiquidityTargets.BuySideLiquidity {
			if target.Price >= entry {
				continue
			}
			tpDistance := entry - target.Price
			rr := tpDistance / slDistance
			if rr >= minRR {
				return target.Price, fmt.Sprintf("liquidity_%s", target.Type)
			}
		}
		return 0, ""
	}

	for _, target := range watchlist.LiquidityTargets.SellSideLiquidity {
		if target.Price <= entry {
			continue
		}
		tpDistance := target.Price - entry
		rr := tpDistance / slDistance
		if rr >= minRR {
			return target.Price, fmt.Sprintf("liquidity_%s", target.Type)
		}
	}
	return 0, ""
}

func computeRiskMetrics(entry, sl, tp float64) (slDistance, tpDistance, slDistancePct, tpDistancePct, riskReward float64) {
	slDistance = math.Abs(entry - sl)
	tpDistance = math.Abs(tp - entry)
	if entry > 0 {
		slDistancePct = (slDistance / entry) * 100
		tpDistancePct = (tpDistance / entry) * 100
	}
	if slDistance > 0 {
		riskReward = tpDistance / slDistance
	}
	return
}
