package execution

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// processSymbol processes a single symbol from the watchlist.
// Entry logic is determined by the entry_type field published by the watchlist service:
// - direct_entry: Enter immediately when price touches the zone
// - entry_on_choch: Wait for LTF CHOCH confirmation before entering
func (s *Service) processSymbol(ctx context.Context, symbol string, openPairs map[string]struct{}) {
	log := s.logger.WithSymbol(symbol)

	if s.hasOpenPosition(symbol, openPairs) {
		log.Debug().Msg("Already have open position for this symbol, skipping")
		return
	}

	watchlistData, ok := s.loadWatchlist(ctx, symbol, log)
	if !ok {
		return
	}

	if s.isInCooldown(ctx, symbol, log) {
		return
	}

	// Process entries based on entry_type from watchlist
	// Priority order: Volume Rejection > FVG > Order Block > CHOCH
	if s.tryVolumeRejection(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryFVGEntry(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryOrderBlockEntry(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryCHOCHEntry(ctx, symbol, watchlistData, log) {
		return
	}

	log.Debug().Msg("No valid entry patterns found in watchlist")
}

func (s *Service) hasOpenPosition(symbol string, openPairs map[string]struct{}) bool {
	pair := s.api.ConvertSymbolToPair(symbol)
	_, ok := openPairs[pair]
	return ok
}

func (s *Service) loadWatchlist(ctx context.Context, symbol string, log *logger.Logger) (*models.WatchlistCacheData, bool) {
	watchlistData, err := s.getWatchlist(ctx, symbol)
	if err != nil || watchlistData == nil {
		log.Debug().Msg("No watchlist data found")
		return nil, false
	}
	return watchlistData, true
}

func (s *Service) isInCooldown(ctx context.Context, symbol string, log *logger.Logger) bool {
	if !s.config.TradeCooldownEnabled || s.config.TradeCooldownMinutes <= 0 {
		return false
	}
	active, err := s.isTradeCooldownActive(ctx, symbol)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to check trade cooldown")
		return false
	}
	if active {
		log.Debug().Msg("Trade cooldown active, skipping")
		return true
	}
	return false
}

func (s *Service) tryVolumeRejection(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if watchlistData.VolumeRejection == nil {
		return false
	}

	vr := watchlistData.VolumeRejection
	if vr.EntryType != models.EntryTypeDirect {
		log.Debug().Str("entry_type", vr.EntryType).Msg("Volume rejection requires CHOCH confirmation, skipping direct entry")
		return false
	}

	s.processVolumeRejectionEntry(ctx, symbol, watchlistData, log)
	return true
}

func (s *Service) tryFVGEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if len(watchlistData.FVGs) == 0 {
		return false
	}

	fvg := watchlistData.FVGs[0]
	if fvg.EntryType == models.EntryTypeDirect {
		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistFVG,
			CandleIdx: fvg.FVGCandleIdx,
			StopLoss:  fvg.StopLoss,
		}
		log.Info().
			Float64("entry", fvg.EntryPrice).
			Float64("sl", fvg.StopLoss).
			Float64("gap_top", fvg.GapTop).
			Float64("gap_bottom", fvg.GapBottom).
			Str("entry_type", fvg.EntryType).
			Msg("🎯 Direct entry on FVG")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, fvg.EntryPrice, confirmation, watchlistData.Direction, log)
		return true
	}

	// entry_on_choch: will be handled by LTF confirmation flow
	return false
}

func (s *Service) tryOrderBlockEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if len(watchlistData.OrderBlocks) == 0 {
		return false
	}

	ob := watchlistData.OrderBlocks[0]
	if ob.EntryType == models.EntryTypeDirect {
		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistOB,
			CandleIdx: ob.CandleIdx,
			StopLoss:  ob.StopLoss,
		}
		log.Info().
			Float64("entry", ob.EntryPrice).
			Float64("sl", ob.StopLoss).
			Float64("ob_high", ob.High).
			Float64("ob_low", ob.Low).
			Str("entry_type", ob.EntryType).
			Msg("🎯 Direct entry on Order Block")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, ob.EntryPrice, confirmation, watchlistData.Direction, log)
		return true
	}

	// entry_on_choch: will be handled by LTF confirmation flow
	return false
}

func (s *Service) tryCHOCHEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if watchlistData.CHOCH == nil || watchlistData.CHOCH.POIZone == nil {
		return false
	}

	choch := watchlistData.CHOCH
	if choch.EntryType == models.EntryTypeDirect {
		// Direct entry on CHOCH POI zone
		s.processDirectWatchlistEntry(ctx, symbol, watchlistData, log)
		return true
	}

	// entry_on_choch: wait for LTF CHOCH confirmation
	s.processLTFConfirmationFlow(ctx, symbol, watchlistData, log)
	return true
}

func (s *Service) processLTFConfirmationFlow(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	if watchlistData.CHOCH == nil || watchlistData.CHOCH.POIZone == nil {
		log.Debug().Msg("No CHOCH data for LTF confirmation flow, skipping")
		return
	}

	poiStartTimestamp, err := time.Parse(time.RFC3339, watchlistData.CHOCH.POIZone.StartTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", watchlistData.CHOCH.POIZone.StartTimestamp).Msg("Failed to parse POI start timestamp")
		return
	}

	timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
	timeSinceStart := time.Since(poiStartTimestamp)
	candlesNeeded := int(timeSinceStart/timeframeDuration) + 10

	candlesToFetch := s.getLTFCandlesCount()
	if candlesNeeded > candlesToFetch {
		candlesToFetch = candlesNeeded
	}
	if candlesToFetch > 1000 {
		candlesToFetch = 1000
	}

	log.Debug().
		Time("poi_start_time", poiStartTimestamp).
		Int64("poi_start_timestamp", poiStartTimestamp.Unix()).
		Int("candles_to_fetch", candlesToFetch).
		Msg("Starting execution CHOCH detection from watchlist POI start (B1 location)")

	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch, true)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch LTF candles")
		return
	}
	if len(candles) < 10 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles for CHOCH detection")
		return
	}

	htfDirection := watchlistData.Direction
	chochResult := s.detectLTFCHOCHFromTimestamp(candles, htfDirection, poiStartTimestamp.Unix(), symbol, log)
	s.saveLTFCHOCHToRedis(ctx, symbol, htfDirection, chochResult, candles, log)

	if !chochResult.HasCHOCH {
		log.Debug().
			Str("htf_direction", htfDirection).
			Str("ltf_timeframe", s.config.LTFTimeframe).
			Int("bos_count", len(chochResult.BOSLevels)).
			Msg("No LTF CHOCH detected in HTF direction")
		return
	}

	if !s.lastBOSCandleOverlapsPOI(candles, chochResult, watchlistData, log) {
		return
	}

	s.executeLTFCHOCHEntry(ctx, symbol, watchlistData, candles, chochResult, htfDirection, log)
}

func (s *Service) lastBOSCandleOverlapsPOI(candles models.CandleSlice, chochResult models.CHOCHResult, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if len(chochResult.BOSLevels) == 0 || watchlistData.CHOCH == nil || watchlistData.CHOCH.POIZone == nil {
		return true
	}

	lastBOS := chochResult.BOSLevels[len(chochResult.BOSLevels)-1]
	poiZone := watchlistData.CHOCH.POIZone

	var lastBOSCandle *models.Candle
	for i := range candles {
		if candles[i].Timestamp.Unix() == lastBOS.Timestamp {
			lastBOSCandle = &candles[i]
			break
		}
	}
	if lastBOSCandle == nil {
		return true
	}

	candleOverlapsPOI := lastBOSCandle.Low <= poiZone.High && lastBOSCandle.High >= poiZone.Low
	if !candleOverlapsPOI {
		log.Debug().
			Float64("candle_high", lastBOSCandle.High).
			Float64("candle_low", lastBOSCandle.Low).
			Float64("poi_low", poiZone.Low).
			Float64("poi_high", poiZone.High).
			Msg("Last BOS candle range not within POI zone, skipping entry")
		return false
	}

	log.Debug().
		Float64("candle_high", lastBOSCandle.High).
		Float64("candle_low", lastBOSCandle.Low).
		Float64("poi_low", poiZone.Low).
		Float64("poi_high", poiZone.High).
		Msg("✅ Last BOS candle range overlaps POI zone")
	return true
}

func (s *Service) executeLTFCHOCHEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, candles models.CandleSlice, chochResult models.CHOCHResult, htfDirection string, log *logger.Logger) {
	log.Info().
		Str("htf_direction", htfDirection).
		Str("new_structure", chochResult.NewStructure).
		Float64("break_price", chochResult.BreakPrice).
		Int("break_candle_idx", chochResult.BreakCandleIdx).
		Float64("protected_swing", chochResult.ProtectedSwing).
		Msg("🔄 LTF CHOCH detected in HTF direction!")

	ticker, err := s.api.GetTicker(ctx, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch ticker price")
		return
	}
	currentPrice := ticker.GetLastPrice()

	tradeSide := models.TradeSideShort
	if htfDirection == models.DirectionBullish || htfDirection == models.TradeSideLong {
		tradeSide = models.TradeSideLong
	}
	stopLoss := chochResult.ProtectedSwing

	breakCandle := &candles[chochResult.BreakCandleIdx]
	confirmation := &models.ConfirmationResult{
		Type:      models.ConfirmationTypeLTFCHOCH,
		CandleIdx: chochResult.BreakCandleIdx,
		Candle:    breakCandle,
		StopLoss:  stopLoss,
	}

	log.Info().
		Str("trade_side", tradeSide).
		Float64("current_price", currentPrice).
		Float64("stop_loss", stopLoss).
		Float64("protected_swing", chochResult.ProtectedSwing).
		Msg("✅ LTF CHOCH ENTRY - executing trade")

	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
}
