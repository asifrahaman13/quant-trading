package execution

import (
	"context"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// processSymbol processes a single symbol from the watchlist.
// Entry logic is determined by the entry_type field published by the watchlist service:
// - direct_entry: Enter immediately when price touches the zone
// - entry_on_choch: Wait for LTF CHOCH confirmation before entering
func (s *Service) processSymbol(ctx context.Context, symbol string, openPairs map[string]struct{}) {
	log := s.logger.WithSymbol(symbol)

	watchlistData, ok := s.loadWatchlist(ctx, symbol, log)
	if !ok {
		return
	}

	if !watchlistData.HasWatchlistTableSignal() {
		log.Debug().Msg("Skipping: no watchlist table signal for this key")
		return
	}

	// Always publish VP visualization from watchlist BOS for eligible symbols
	// This ensures frontend can display VP even when no trade is executed
	s.publishVPVisualizationFromWatchlistBOS(ctx, symbol, watchlistData, log)

	if s.hasOpenPosition(symbol, openPairs) {
		log.Info().Str("pair", s.api.ConvertSymbolToPair(symbol)).Msg("⏭️ Skipping: already have open position for this symbol")
		return
	}

	if s.isInCooldown(ctx, symbol, log) {
		return
	}

	// Process entries based on entry_type from watchlist
	// Priority order: Volume Rejection > FVG > Order Block > Volume Profile > CHOCH
	if s.tryVolumeRejection(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryFVGEntry(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryOrderBlockEntry(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryBOSChainAlignedEntry(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryVolumeProfileEntry(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryCHOCHEntry(ctx, symbol, watchlistData, log) {
		return
	}

	log.Debug().Msg("No valid entry patterns found in watchlist")
}

func (s *Service) tryBOSChainAlignedEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if watchlistData.BOSChainAligned == nil || watchlistData.BOSChainAligned.POIZone == nil || !watchlistData.BOSChainAligned.HasPattern {
		return false
	}

	aligned := watchlistData.BOSChainAligned

	switch aligned.EntryType {
	case models.EntryTypeOnCHOCH:
		s.processLTFConfirmationFlowWithPOI(ctx, symbol, watchlistData, aligned.POIZone, log)
		return true
	default:
		// Keep initial implementation conservative: this pattern is intended for entry_on_choch.
		log.Debug().Str("entry_type", aligned.EntryType).Msg("BOS-chain-aligned: unsupported entry_type for this pattern")
		return false
	}
}

func (s *Service) processLTFConfirmationFlowWithPOI(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, poiZone *models.WatchlistPOIZoneData, log *logger.Logger) {
	if poiZone == nil {
		return
	}
	poiStartTimestamp, err := time.Parse(time.RFC3339, poiZone.StartTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", poiZone.StartTimestamp).Msg("Failed to parse POI start timestamp")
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
		Str("poi_algorithm", poiZone.Algorithm).
		Msg("Starting execution CHOCH detection from watchlist POI start")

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

	if !s.lastBOSCandleOverlapsPOIZone(candles, chochResult, poiZone, log) {
		return
	}

	s.executeLTFCHOCHEntry(ctx, symbol, watchlistData, candles, chochResult, htfDirection, log)
}

func (s *Service) lastBOSCandleOverlapsPOIZone(candles models.CandleSlice, chochResult models.CHOCHResult, poiZone *models.WatchlistPOIZoneData, log *logger.Logger) bool {
	if len(chochResult.BOSLevels) == 0 || poiZone == nil {
		return true
	}

	lastBOS := chochResult.BOSLevels[len(chochResult.BOSLevels)-1]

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
			Str("poi_algorithm", poiZone.Algorithm).
			Msg("Last BOS candle range not within POI zone, skipping entry")
		return false
	}

	log.Debug().
		Float64("candle_high", lastBOSCandle.High).
		Float64("candle_low", lastBOSCandle.Low).
		Float64("poi_low", poiZone.Low).
		Float64("poi_high", poiZone.High).
		Str("poi_algorithm", poiZone.Algorithm).
		Msg("✅ Last BOS candle range overlaps POI zone")
	return true
}

func (s *Service) hasOpenPosition(symbol string, openPairs map[string]struct{}) bool {
	pair := s.api.ConvertSymbolToPair(symbol)
	_, ok := openPairs[pair]
	return ok
}

// publishVPVisualizationFromWatchlistBOS calculates and publishes VP from watchlist BOS for visualization.
// This runs for all symbols regardless of whether a trade is executed.
func (s *Service) publishVPVisualizationFromWatchlistBOS(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	if !s.config.VPSLEnabled {
		return
	}

	// Get BOS range from watchlist
	bosHigh, bosLow, bosTimestamp := s.getBOSRangeFromWatchlist(watchlistData)
	if bosTimestamp == 0 {
		log.Debug().Msg("No BOS timestamp in watchlist, skipping VP visualization")
		return
	}

	// Fetch LTF candles - need enough to cover from BOS to now
	candlesToFetch := 500
	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch, true)
	if err != nil {
		log.Debug().Err(err).Msg("Failed to fetch candles for VP visualization")
		return
	}
	if len(candles) < 20 {
		return
	}

	// Find start candle by BOS timestamp
	startIdx := -1
	for i := range candles {
		if candles[i].Timestamp.Unix() == bosTimestamp {
			startIdx = i
			break
		}
	}

	// If not found by exact timestamp, try time range
	if startIdx == -1 {
		timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
		for i := range candles {
			candleTime := candles[i].Timestamp.Unix()
			candleEndTime := candleTime + int64(timeframeDuration.Seconds())
			if bosTimestamp >= candleTime && bosTimestamp < candleEndTime {
				startIdx = i
				break
			}
		}
	}

	// If still not found, BOS is outside our candle range - fetch more
	if startIdx == -1 {
		candlesToFetch = 1500
		candles, err = s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch, true)
		if err != nil || len(candles) < 20 {
			return
		}

		// Try again with more candles
		for i := range candles {
			if candles[i].Timestamp.Unix() == bosTimestamp {
				startIdx = i
				break
			}
		}
		if startIdx == -1 {
			timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
			for i := range candles {
				candleTime := candles[i].Timestamp.Unix()
				candleEndTime := candleTime + int64(timeframeDuration.Seconds())
				if bosTimestamp >= candleTime && bosTimestamp < candleEndTime {
					startIdx = i
					break
				}
			}
		}
	}

	if startIdx == -1 {
		log.Debug().
			Int64("bos_timestamp", bosTimestamp).
			Int64("first_candle", candles[0].Timestamp.Unix()).
			Int64("last_candle", candles[len(candles)-1].Timestamp.Unix()).
			Msg("BOS timestamp outside candle range for VP visualization")
		return
	}

	endIdx := len(candles) - 1
	if endIdx <= startIdx {
		return
	}

	// Calculate Volume Profile
	vpCandles := candles[startIdx : endIdx+1]
	vpConfig := core.VolumeProfileConfig{
		NumLevels:          s.config.VPSLNumLevels,
		BandwidthFactor:    0.1,  // Very low smoothing to detect distinct peaks
		MinProminenceRatio: 0.10, // Detect more peaks
		HVNBoundaryRatio:   0.75, // Tight boundaries (75% of peak density)
	}

	vp := core.CalculateVolumeProfile(vpCandles, vpConfig)
	if vp == nil {
		return
	}

	// Build VP data for Redis
	vpData := &models.ExecutionVolumeProfileData{
		Symbol:      symbol,
		Timeframe:   s.config.LTFTimeframe,
		StartIdx:    startIdx,
		EndIdx:      endIdx,
		StartTime:   candles[startIdx].Timestamp.Format(time.RFC3339),
		EndTime:     candles[endIdx].Timestamp.Format(time.RFC3339),
		BOSHigh:     bosHigh,
		BOSLow:      bosLow,
		POC:         vp.POC,
		VAH:         vp.VAH,
		VAL:         vp.VAL,
		TotalVolume: vp.TotalVolume,
		Direction:   watchlistData.Direction,
		Timestamp:   time.Now().Format(time.RFC3339),
	}

	// Convert HVNs
	vpData.HVNs = make([]models.WatchlistHVNData, len(vp.HVNs))
	for i, hvn := range vp.HVNs {
		vpData.HVNs[i] = models.WatchlistHVNData{
			Price:      hvn.Price,
			Low:        hvn.Low,
			High:       hvn.High,
			Volume:     hvn.Volume,
			VolumePct:  hvn.VolumePct,
			LevelCount: hvn.LevelCount,
		}
	}

	// Convert price levels for histogram
	vpData.PriceLevels = make([]models.WatchlistVPPriceLevel, len(vp.PriceLevels))
	for i, level := range vp.PriceLevels {
		vpData.PriceLevels[i] = models.WatchlistVPPriceLevel{
			Price:     level.Price,
			Volume:    level.Volume,
			VolumePct: level.Volume / vp.TotalVolume,
			IsPOC:     level.Price == vp.POC,
			InVA:      level.Price >= vp.VAL && level.Price <= vp.VAH,
		}
	}

	s.saveExecutionVPToRedis(ctx, symbol, vpData, log)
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
	switch vr.EntryType {
	case models.EntryTypeDirect:
		s.processVolumeRejectionEntry(ctx, symbol, watchlistData, log)
		return true
	case models.EntryTypePriceReached:
		// Gate until price reaches fib-refined POI from last BOS (same as watchlist CHOCH/VP); fallback to rejection range.
		ticker, err := s.api.GetTicker(ctx, symbol)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to get ticker for volume rejection price_reached")
			return true
		}
		currentPrice := ticker.GetLastPrice()
		zoneLow, zoneHigh := vr.RejectionLow, vr.RejectionHigh
		if zoneLow > zoneHigh {
			zoneLow, zoneHigh = zoneHigh, zoneLow
		}
		if vr.POIZone != nil && vr.POIZone.Low > 0 && vr.POIZone.High > vr.POIZone.Low {
			zoneLow, zoneHigh = vr.POIZone.Low, vr.POIZone.High
		}
		inZone := currentPrice >= zoneLow && currentPrice <= zoneHigh
		if !inZone {
			log.Debug().
				Float64("current_price", currentPrice).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Bool("using_fib_poi", vr.POIZone != nil).
				Msg("Volume rejection price_reached: price not in zone yet")
			return true
		}
		s.processVolumeRejectionEntry(ctx, symbol, watchlistData, log)
		return true
	default:
		log.Debug().Str("entry_type", vr.EntryType).Msg("Volume rejection: unsupported entry_type for this pattern")
		return false
	}
}

func (s *Service) tryFVGEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if len(watchlistData.FVGs) == 0 {
		return false
	}

	fvg := watchlistData.FVGs[0]
	if fvg.EntryType == models.EntryTypePriceReached {
		// Wait until price reaches the FVG zone (gap boundaries), then execute immediately.
		ticker, err := s.api.GetTicker(ctx, symbol)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to get ticker for FVG price_reached")
			return true
		}
		currentPrice := ticker.GetLastPrice()
		zoneLow := fvg.GapBottom
		zoneHigh := fvg.GapTop
		if zoneLow > zoneHigh {
			zoneLow, zoneHigh = zoneHigh, zoneLow
		}
		if currentPrice < zoneLow || currentPrice > zoneHigh {
			log.Debug().
				Float64("current_price", currentPrice).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Msg("FVG price_reached: price not in zone yet")
			return true
		}

		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistFVG,
			CandleIdx: fvg.FVGCandleIdx,
			StopLoss:  fvg.StopLoss,
		}
		log.Info().
			Float64("entry", currentPrice).
			Float64("gap_top", fvg.GapTop).
			Float64("gap_bottom", fvg.GapBottom).
			Str("entry_type", fvg.EntryType).
			Msg("🎯 FVG price_reached: price entered zone, executing trade")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, watchlistData.Direction, log)
		return true
	}
	if fvg.EntryType == models.EntryTypeDirect {
		// For direct entry (market order), get the current market price
		ticker, err := s.api.GetTicker(ctx, symbol)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to get ticker for FVG direct entry")
			return false
		}
		currentPrice := ticker.GetLastPrice()

		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistFVG,
			CandleIdx: fvg.FVGCandleIdx,
			StopLoss:  fvg.StopLoss,
		}
		log.Info().
			Float64("entry", currentPrice).
			Float64("fvg_midpoint", fvg.EntryPrice).
			Float64("sl", fvg.StopLoss).
			Float64("gap_top", fvg.GapTop).
			Float64("gap_bottom", fvg.GapBottom).
			Str("entry_type", fvg.EntryType).
			Msg("🎯 Direct entry on FVG")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, watchlistData.Direction, log)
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
	if ob.EntryType == models.EntryTypePriceReached {
		// Wait until price reaches the OB zone, then execute immediately.
		ticker, err := s.api.GetTicker(ctx, symbol)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to get ticker for OB price_reached")
			return true
		}
		currentPrice := ticker.GetLastPrice()
		zoneLow := ob.Low
		zoneHigh := ob.High
		if zoneLow > zoneHigh {
			zoneLow, zoneHigh = zoneHigh, zoneLow
		}
		if currentPrice < zoneLow || currentPrice > zoneHigh {
			log.Debug().
				Float64("current_price", currentPrice).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Msg("OB price_reached: price not in zone yet")
			return true
		}

		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistOB,
			CandleIdx: ob.CandleIdx,
			StopLoss:  ob.StopLoss,
		}
		log.Info().
			Float64("entry", currentPrice).
			Float64("ob_high", ob.High).
			Float64("ob_low", ob.Low).
			Str("entry_type", ob.EntryType).
			Msg("🎯 OB price_reached: price entered zone, executing trade")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, watchlistData.Direction, log)
		return true
	}
	if ob.EntryType == models.EntryTypeDirect {
		// For direct entry (market order), get the current market price
		ticker, err := s.api.GetTicker(ctx, symbol)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to get ticker for OB direct entry")
			return false
		}
		currentPrice := ticker.GetLastPrice()

		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistOB,
			CandleIdx: ob.CandleIdx,
			StopLoss:  ob.StopLoss,
		}
		log.Info().
			Float64("entry", currentPrice).
			Float64("ob_midpoint", ob.EntryPrice).
			Float64("sl", ob.StopLoss).
			Float64("ob_high", ob.High).
			Float64("ob_low", ob.Low).
			Str("entry_type", ob.EntryType).
			Msg("🎯 Direct entry on Order Block")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, watchlistData.Direction, log)
		return true
	}

	// entry_on_choch: will be handled by LTF confirmation flow
	return false
}

func (s *Service) tryVolumeProfileEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if watchlistData.VolumeProfile == nil {
		return false
	}

	vp := watchlistData.VolumeProfile

	// price_reached only needs the fib POI zone (watchlist publishes it even when HasCHOCH is false).
	if vp.EntryType == models.EntryTypePriceReached {
		// Wait until price reaches the watchlist POI zone, then enter immediately (market order).
		if vp.POIZone == nil {
			log.Debug().Msg("VP price_reached entry requested but POI zone is missing, skipping")
			return false
		}

		ticker, err := s.api.GetTicker(ctx, symbol)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to get ticker for VP price_reached entry")
			return true
		}
		currentPrice := ticker.GetLastPrice()

		inPOI := currentPrice >= vp.POIZone.Low && currentPrice <= vp.POIZone.High
		if !inPOI {
			log.Debug().
				Float64("current_price", currentPrice).
				Float64("poi_low", vp.POIZone.Low).
				Float64("poi_high", vp.POIZone.High).
				Msg("VP price_reached: price not in POI zone yet")
			return true
		}

		// Use the same SL seed as direct VP entry (VP-based SL will be used by executeCHOCHTrade anyway).
		stopLoss := vp.VAH // For shorts, SL above VAH
		if watchlistData.Direction == models.TradeSideLong || watchlistData.Direction == models.DirectionBullish {
			stopLoss = vp.VAL // For longs, SL below VAL
		}
		if vp.BrokenHVN != nil {
			if watchlistData.Direction == models.TradeSideShort || watchlistData.Direction == models.DirectionBearish {
				stopLoss = vp.BrokenHVN.High
			} else {
				stopLoss = vp.BrokenHVN.Low
			}
		}

		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistVP,
			CandleIdx: vp.BreakCandleIdx,
			StopLoss:  stopLoss,
		}

		log.Info().
			Float64("entry", currentPrice).
			Float64("poi_low", vp.POIZone.Low).
			Float64("poi_high", vp.POIZone.High).
			Str("entry_type", vp.EntryType).
			Msg("🎯 VP price_reached: price entered POI zone, executing trade")

		s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, watchlistData.Direction, log)
		return true
	}

	if !vp.HasCHOCH {
		return false
	}

	if vp.EntryType == models.EntryTypeDirect {
		// For direct entry (market order), get the current market price
		ticker, err := s.api.GetTicker(ctx, symbol)
		if err != nil {
			log.Debug().Err(err).Msg("Failed to get ticker for VP direct entry")
			return false
		}
		currentPrice := ticker.GetLastPrice()

		stopLoss := vp.VAH // For shorts, SL above VAH
		if watchlistData.Direction == models.TradeSideLong || watchlistData.Direction == models.DirectionBullish {
			stopLoss = vp.VAL // For longs, SL below VAL
		}
		if vp.BrokenHVN != nil {
			// Use broken HVN boundaries for more precise SL
			if watchlistData.Direction == models.TradeSideShort || watchlistData.Direction == models.DirectionBearish {
				stopLoss = vp.BrokenHVN.High
			} else {
				stopLoss = vp.BrokenHVN.Low
			}
		}

		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistVP,
			CandleIdx: vp.BreakCandleIdx,
			StopLoss:  stopLoss,
		}
		log.Info().
			Float64("entry", currentPrice).
			Float64("vp_break_price", vp.BreakPrice).
			Float64("sl", stopLoss).
			Float64("poc", vp.POC).
			Float64("vah", vp.VAH).
			Float64("val", vp.VAL).
			Str("entry_type", vp.EntryType).
			Msg("🎯 Direct entry on Volume Profile CHOCH")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, watchlistData.Direction, log)
		return true
	}

	// entry_on_choch: wait for LTF CHOCH confirmation within the POI zone
	if vp.POIZone != nil {
		s.processVolumeProfileLTFConfirmationFlow(ctx, symbol, watchlistData, log)
		return true
	}

	return false
}

// processVolumeProfileLTFConfirmationFlow handles LTF confirmation for Volume Profile entries.
// Similar to CHOCH LTF confirmation, but uses the VP's POI zone (broken HVN).
func (s *Service) processVolumeProfileLTFConfirmationFlow(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	vp := watchlistData.VolumeProfile
	if vp == nil || vp.POIZone == nil {
		log.Debug().Msg("No Volume Profile POI zone for LTF confirmation flow, skipping")
		return
	}

	poiStartTimestamp, err := time.Parse(time.RFC3339, vp.POIZone.StartTimestamp)
	if err != nil {
		log.Error().Err(err).Str("timestamp", vp.POIZone.StartTimestamp).Msg("Failed to parse VP POI start timestamp")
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
		Int("candles_to_fetch", candlesToFetch).
		Msg("Starting VP LTF CHOCH detection from POI start")

	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch, true)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch LTF candles for VP confirmation")
		return
	}
	if len(candles) < 10 {
		log.Debug().Int("candles", len(candles)).Msg("Insufficient candles for VP LTF CHOCH detection")
		return
	}

	htfDirection := watchlistData.Direction
	chochResult := s.detectLTFCHOCHFromTimestamp(candles, htfDirection, poiStartTimestamp.Unix(), symbol, log)
	s.saveLTFCHOCHToRedis(ctx, symbol, htfDirection, chochResult, candles, log)

	// VP for visualization is now saved by calculateVolumeProfileSL in executeCHOCHTrade
	// which uses the watchlist BOS timestamp (not LTF BOS)

	if !chochResult.HasCHOCH {
		log.Debug().
			Str("htf_direction", htfDirection).
			Str("ltf_timeframe", s.config.LTFTimeframe).
			Int("bos_count", len(chochResult.BOSLevels)).
			Msg("No LTF CHOCH detected for VP entry")
		return
	}

	// Check if last BOS candle overlaps the VP POI zone
	if !s.lastBOSCandleOverlapsVPPOI(candles, chochResult, vp, log) {
		return
	}

	s.executeVPLTFCHOCHEntry(ctx, symbol, watchlistData, candles, chochResult, htfDirection, log)
}

func (s *Service) lastBOSCandleOverlapsVPPOI(candles models.CandleSlice, chochResult models.CHOCHResult, vp *models.WatchlistVolumeProfileData, log *logger.Logger) bool {
	if len(chochResult.BOSLevels) == 0 || vp.POIZone == nil {
		return true
	}

	lastBOS := chochResult.BOSLevels[len(chochResult.BOSLevels)-1]
	poiZone := vp.POIZone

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
			Msg("Last BOS candle not within VP POI zone, skipping entry")
		return false
	}

	log.Debug().
		Float64("candle_high", lastBOSCandle.High).
		Float64("candle_low", lastBOSCandle.Low).
		Float64("poi_low", poiZone.Low).
		Float64("poi_high", poiZone.High).
		Msg("✅ Last BOS candle overlaps VP POI zone")
	return true
}

func (s *Service) executeVPLTFCHOCHEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, candles models.CandleSlice, chochResult models.CHOCHResult, htfDirection string, log *logger.Logger) {
	vp := watchlistData.VolumeProfile

	log.Info().
		Str("htf_direction", htfDirection).
		Str("new_structure", chochResult.NewStructure).
		Float64("break_price", chochResult.BreakPrice).
		Float64("protected_swing", chochResult.ProtectedSwing).
		Float64("vp_poc", vp.POC).
		Msg("🔄 LTF CHOCH detected for VP entry!")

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
		Msg("✅ VP LTF CHOCH ENTRY - executing trade")

	s.executeCHOCHTrade(ctx, symbol, watchlistData, currentPrice, confirmation, tradeSide, log)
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
	if choch.EntryType == models.EntryTypePriceReached {
		// Wait until price reaches the watchlist POI zone, then enter immediately (market order).
		s.processPriceReachedWatchlistEntry(ctx, symbol, watchlistData, log)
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

	// VP for visualization is now saved by calculateVolumeProfileSL in executeCHOCHTrade
	// which uses the watchlist BOS timestamp (not LTF BOS)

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
