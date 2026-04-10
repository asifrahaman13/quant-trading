package watchlist

import (
	"context"

	"github.com/asifr/quant-trading/internal/core"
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

// findMatchingLTFSwingIndex finds the LTF candle index that matches an HTF swing price
func findMatchingLTFSwingIndex(candles models.CandleSlice, htfSwingPrice float64, isLow bool) int {
	tolerance := htfSwingPrice * 0.0001 // 0.01% tolerance
	for i := len(candles) - 1; i >= 0; i-- {
		var price float64
		if isLow {
			price = candles[i].Low
		} else {
			price = candles[i].High
		}
		if price >= htfSwingPrice-tolerance && price <= htfSwingPrice+tolerance {
			return i
		}
	}
	return -1
}

// calculateRawBOSResult computes the raw BOS result using HTF swing points as starting point
func (s *Service) calculateRawBOSResult(
	ctx context.Context,
	symbol string,
	closedCandlesForBOS models.CandleSlice,
	bosDirection string,
	log *logger.Logger,
) models.CHOCHResult {
	pcfg := s.config.PatternConfig
	directionData, _ := s.getDirectionData(ctx, symbol)
	htfSwingHighs, htfSwingLows := splitHTFSwings(directionData)

	if len(htfSwingLows) == 0 || len(htfSwingHighs) == 0 {
		log.Debug().Msg("No HTF direction data available, using default BOS detection")
		return core.DetectCHOCH(closedCandlesForBOS, bosDirection, pcfg, symbol, 0)
	}

	switch bosDirection {
	case models.DirectionBearish:
		return s.calculateBearishBOS(closedCandlesForBOS, bosDirection, htfSwingLows, directionData, log)
	case models.DirectionBullish:
		return s.calculateBullishBOS(closedCandlesForBOS, bosDirection, htfSwingHighs, directionData, log)
	}

	// Ranged market - use default detection
	return core.DetectCHOCH(closedCandlesForBOS, bosDirection, pcfg, symbol, 0)
}

func (s *Service) calculateBearishBOS(
	closedCandlesForBOS models.CandleSlice,
	bosDirection string,
	htfSwingLows []models.SwingPointCacheData,
	directionData *models.DirectionCacheData,
	log *logger.Logger,
) models.CHOCHResult {
	pcfg := s.config.PatternConfig
	latestLow := htfSwingLows[len(htfSwingLows)-1]
	htfSwingPrice := latestLow.Price
	ltfSwingIdx := findMatchingLTFSwingIndex(closedCandlesForBOS, htfSwingPrice, true)

	if ltfSwingIdx >= 0 && ltfSwingIdx < len(closedCandlesForBOS)-10 {
		htfSwingTimestamp := closedCandlesForBOS[ltfSwingIdx].Timestamp.Unix()
		log.Debug().
			Float64("htf_swing_price", htfSwingPrice).
			Int("ltf_swing_idx", ltfSwingIdx).
			Str("htf_timeframe", directionData.Timeframe).
			Msg("Using HTF swing LOW for BOS chain start (price matched)")
		return core.DetectCHOCH(closedCandlesForBOS, bosDirection, pcfg, "", htfSwingTimestamp)
	}

	log.Debug().
		Float64("htf_swing_price", htfSwingPrice).
		Int("ltf_swing_idx", ltfSwingIdx).
		Msg("HTF swing LOW not found in LTF candles, using default BOS detection")
	return core.DetectCHOCH(closedCandlesForBOS, bosDirection, pcfg, "", 0)
}

func (s *Service) calculateBullishBOS(
	closedCandlesForBOS models.CandleSlice,
	bosDirection string,
	htfSwingHighs []models.SwingPointCacheData,
	directionData *models.DirectionCacheData,
	log *logger.Logger,
) models.CHOCHResult {
	pcfg := s.config.PatternConfig
	latestHigh := htfSwingHighs[len(htfSwingHighs)-1]
	htfSwingPrice := latestHigh.Price
	ltfSwingIdx := findMatchingLTFSwingIndex(closedCandlesForBOS, htfSwingPrice, false)

	if ltfSwingIdx >= 0 && ltfSwingIdx < len(closedCandlesForBOS)-10 {
		htfSwingTimestamp := closedCandlesForBOS[ltfSwingIdx].Timestamp.Unix()
		log.Debug().
			Float64("htf_swing_price", htfSwingPrice).
			Int("ltf_swing_idx", ltfSwingIdx).
			Str("htf_timeframe", directionData.Timeframe).
			Msg("Using HTF swing HIGH for BOS chain start (price matched)")
		return core.DetectCHOCH(closedCandlesForBOS, bosDirection, pcfg, "", htfSwingTimestamp)
	}

	log.Debug().
		Float64("htf_swing_price", htfSwingPrice).
		Int("ltf_swing_idx", ltfSwingIdx).
		Msg("HTF swing HIGH not found in LTF candles, using default BOS detection")
	return core.DetectCHOCH(closedCandlesForBOS, bosDirection, pcfg, "", 0)
}

// shouldSkipMarket checks if trading is disabled for the given market direction
func (s *Service) shouldSkipMarket(marketStructure string) bool {
	return (marketStructure == models.DirectionBullish && !s.config.TradeBullishMarkets) ||
		(marketStructure == models.DirectionBearish && !s.config.TradeBearishMarkets) ||
		(marketStructure == models.DirectionRanged && !s.config.TradeRangedMarkets)
}

// determinePatternBias returns the pattern bias for a zone based on market structure
func determinePatternBias(marketStructure, zoneType string) (string, bool) {
	if marketStructure != models.DirectionRanged {
		return marketStructure, true
	}
	switch zoneType {
	case models.ZoneTypeSupport, models.ZoneTypeDemand:
		return models.DirectionBullish, true
	case models.ZoneTypeResistance, models.ZoneTypeSupply:
		return models.DirectionBearish, true
	default:
		return "", false
	}
}
