package watchlist

import (
	"context"

	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

func (s *Service) fetchCHOCHCandles(ctx context.Context, symbol string, zones []models.LiquidationZoneCacheData, zoneHTFTimeframe string, log *logger.Logger) (models.CandleSlice, models.CandleSlice, models.CandleSlice, bool) {
	pcfg := s.config.PatternConfig
	chochCandlesToFetch := s.calculateCHOCHCandles(zones, zoneHTFTimeframe, pcfg.CHOCHTimeframe, log)

	if s.rateLimiter != nil {
		if err := s.rateLimiter.Wait(ctx); err != nil {
			log.Debug().Err(err).Msg("Rate limiter wait failed")
		}
	}

	chochCandles, err := s.api.GetKlines(ctx, symbol, pcfg.CHOCHTimeframe, chochCandlesToFetch, true)
	if err != nil {
		log.Debug().
			Err(err).
			Str("choch_timeframe", pcfg.CHOCHTimeframe).
			Int("choch_candles", chochCandlesToFetch).
			Msg("CHOCH API call failed for symbol")
		return nil, nil, nil, false
	}

	candles := chochCandles
	if len(candles) < 10 {
		log.Debug().Int("available", len(candles)).Msg("Insufficient candles")
		return nil, nil, nil, false
	}

	closedCandlesForBOS := chochCandles[:len(chochCandles)-1]
	return chochCandles, candles, closedCandlesForBOS, true
}

func deriveBOSBias(marketStructure string, zones []models.LiquidationZoneCacheData) (bosPatternBias string, bosDirection string) {
	bosPatternBias = marketStructure
	if marketStructure == models.DirectionRanged && len(zones) > 0 {
		switch zones[0].Type {
		case models.ZoneTypeSupport, models.ZoneTypeDemand:
			bosPatternBias = models.DirectionBullish
		case models.ZoneTypeResistance, models.ZoneTypeSupply:
			bosPatternBias = models.DirectionBearish
		}
	}
	bosDirection = marketStructure
	if marketStructure == models.DirectionRanged {
		bosDirection = bosPatternBias
	}
	return bosPatternBias, bosDirection
}

func splitHTFSwings(directionData *models.DirectionCacheData) (htfSwingHighs, htfSwingLows []models.SwingPointCacheData) {
	if directionData == nil || directionData.MarketStructure == nil {
		return nil, nil
	}
	for _, sp := range directionData.MarketStructure.SwingPoints {
		if sp.Type == models.SwingTypeHigh {
			htfSwingHighs = append(htfSwingHighs, sp)
		} else {
			htfSwingLows = append(htfSwingLows, sp)
		}
	}
	return htfSwingHighs, htfSwingLows
}
