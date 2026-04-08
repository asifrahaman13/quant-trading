package liquidation

import (
	"context"
	"encoding/json"
	"math"

	"github.com/asifr/quant-trading/internal/models"
)

// getLiquidationFull retrieves liquidation data from Redis.
func (s *Service) getLiquidationFull(ctx context.Context, symbol string) (*models.LiquidationCacheDataFull, error) {
	key := s.redis.BuildKey(models.RedisNSLiquidation, symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.LiquidationCacheDataFull
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// calculateZoneDistances calculates distance from current price to nearest support and resistance zones.
func (s *Service) calculateZoneDistances(currentPrice float64, zones []models.LiquidationZoneCacheData) (*models.ZoneDistanceData, *models.ZoneDistanceData) {
	if currentPrice <= 0 || len(zones) == 0 {
		return nil, nil
	}

	var nearestSupport *models.ZoneDistanceData
	var nearestResistance *models.ZoneDistanceData
	var minSupportDistance = math.Inf(1)
	var minResistanceDistance = math.Inf(1)

	for _, zone := range zones {
		var distance float64
		var distancePct float64

		switch zone.Type {
		case models.ZoneTypeSupport:
			if currentPrice >= zone.High {
				distance = currentPrice - zone.High
			} else {
				distance = zone.Low - currentPrice
			}
			distancePct = (distance / currentPrice) * 100

			if distance < minSupportDistance {
				minSupportDistance = distance
				nearestSupport = &models.ZoneDistanceData{
					Type:            models.ZoneTypeSupport,
					Distance:        distance,
					DistancePercent: distancePct,
					ZoneLow:         zone.Low,
					ZoneHigh:        zone.High,
				}
			}
		case models.ZoneTypeResistance:
			if currentPrice <= zone.Low {
				distance = zone.Low - currentPrice
			} else {
				distance = currentPrice - zone.High
			}
			distancePct = (distance / currentPrice) * 100

			if distance < minResistanceDistance {
				minResistanceDistance = distance
				nearestResistance = &models.ZoneDistanceData{
					Type:            models.ZoneTypeResistance,
					Distance:        distance,
					DistancePercent: distancePct,
					ZoneLow:         zone.Low,
					ZoneHigh:        zone.High,
				}
			}
		}
	}

	return nearestSupport, nearestResistance
}
