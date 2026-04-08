package execution

import (
	"fmt"

	"github.com/asifr/quant-trading/internal/models"
)

func (s *Service) validateTPAndSLPositions(entry, sl, tp float64, direction string) error {
	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		if tp >= entry {
			return fmt.Errorf("tp must be below entry for short (entry=%f tp=%f)", entry, tp)
		}
		if sl <= entry {
			return fmt.Errorf("sl must be above entry for short (entry=%f sl=%f)", entry, sl)
		}
		return nil
	}

	if tp <= entry {
		return fmt.Errorf("tp must be above entry for long (entry=%f tp=%f)", entry, tp)
	}
	if sl >= entry {
		return fmt.Errorf("sl must be below entry for long (entry=%f sl=%f)", entry, sl)
	}
	return nil
}

func (s *Service) validateRiskConstraints(slDistancePct float64, riskReward float64) error {
	if slDistancePct < s.config.MinSLDistancePct {
		return fmt.Errorf("sl too tight (sl_dist_pct=%f min=%f)", slDistancePct, s.config.MinSLDistancePct)
	}
	if riskReward < s.config.MinRiskRewardRatio {
		return fmt.Errorf("rr too low (rr=%f min=%f)", riskReward, s.config.MinRiskRewardRatio)
	}
	return nil
}
