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

	// VP visualization is now calculated during LTF CHOCH detection flow
	// using the actual LTF BOS data (not HTF BOS from watchlist)

	if s.hasOpenPosition(symbol, openPairs) {
		log.Debug().Msg("Already have open position for this symbol, skipping")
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

	if s.tryVolumeProfileEntry(ctx, symbol, watchlistData, log) {
		return
	}

	if s.tryCHOCHEntry(ctx, symbol, watchlistData, log) {
		return
	}

	log.Debug().Msg("No valid entry patterns found in watchlist")
}

// calculateAndPublishVPFromLTFBOS calculates Volume Profile using LTF BOS data from CHOCH detection.
// This is the correct approach: VP is built from the latest LTF BOS to the current candle.
// IMPORTANT: The bosLevels have indices relative to sliced candles (from POI start), but timestamps are absolute.
func (s *Service) calculateAndPublishVPFromLTFBOS(ctx context.Context, symbol string, direction string, bosLevels []models.BOSLevel, candles models.CandleSlice, log *logger.Logger) {
	if !s.config.VPSLEnabled || len(bosLevels) == 0 || len(candles) < 20 {
		return
	}

	// Get the latest LTF BOS
	lastBOS := bosLevels[len(bosLevels)-1]

	log.Debug().
		Float64("last_bos_price", lastBOS.Price).
		Int64("last_bos_timestamp", lastBOS.Timestamp).
		Int("last_bos_index", lastBOS.Index).
		Int("total_candles", len(candles)).
		Int64("first_candle_time", candles[0].Timestamp.Unix()).
		Int64("last_candle_time", candles[len(candles)-1].Timestamp.Unix()).
		Msg("VP from LTF BOS: searching for start candle")

	// Find the candle index for the last BOS by timestamp
	startIdx := -1
	for i := range candles {
		if candles[i].Timestamp.Unix() == lastBOS.Timestamp {
			startIdx = i
			log.Debug().Int("found_at_idx", i).Int64("candle_time", candles[i].Timestamp.Unix()).Msg("VP from LTF BOS: found by exact timestamp")
			break
		}
	}

	// If we couldn't find the exact timestamp, find the candle that contains the BOS time
	if startIdx == -1 {
		timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
		for i := range candles {
			candleTime := candles[i].Timestamp.Unix()
			// Check if BOS timestamp falls within this candle's time range
			// (candle time to candle time + timeframe duration)
			candleEndTime := candleTime + int64(timeframeDuration.Seconds())
			if lastBOS.Timestamp >= candleTime && lastBOS.Timestamp < candleEndTime {
				startIdx = i
				log.Debug().Int("found_at_idx", i).Int64("candle_time", candleTime).Msg("VP from LTF BOS: found by time range")
				break
			}
		}
	}

	// If still not found, find by price (last resort)
	if startIdx == -1 {
		bosPrice := lastBOS.Price
		for i := 0; i < len(candles); i++ {
			if candles[i].High >= bosPrice && candles[i].Low <= bosPrice {
				startIdx = i
				log.Debug().Int("found_at_idx", i).Float64("candle_high", candles[i].High).Float64("candle_low", candles[i].Low).Msg("VP from LTF BOS: found by price")
				break
			}
		}
	}

	if startIdx == -1 {
		log.Warn().
			Float64("bos_price", lastBOS.Price).
			Int64("bos_timestamp", lastBOS.Timestamp).
			Int("bos_index", lastBOS.Index).
			Msg("VP from LTF BOS: could not find start candle, BOS may be outside candle range")
		return
	}

	endIdx := len(candles) - 1
	if endIdx <= startIdx {
		log.Debug().Int("start", startIdx).Int("end", endIdx).Msg("Invalid candle range for VP from LTF BOS")
		return
	}

	log.Debug().
		Int("start_idx", startIdx).
		Int("end_idx", endIdx).
		Int("vp_candles", endIdx-startIdx+1).
		Int64("start_time", candles[startIdx].Timestamp.Unix()).
		Int64("end_time", candles[endIdx].Timestamp.Unix()).
		Msg("VP from LTF BOS: candle range determined")

	// Calculate Volume Profile from last BOS to current candle
	vpCandles := candles[startIdx : endIdx+1]
	vpConfig := core.VolumeProfileConfig{
		NumLevels:       s.config.VPSLNumLevels,
		HVNMinVolumePct: s.config.VPSLHVNMinVolumePct,
		MinNodeLevels:   s.config.VPSLMinNodeLevels,
	}

	vp := core.CalculateVolumeProfile(vpCandles, vpConfig)
	if vp == nil {
		log.Debug().Msg("Failed to calculate VP from LTF BOS")
		return
	}

	// Get BOS high/low from all BOS levels
	bosHigh := lastBOS.Price
	bosLow := lastBOS.Price
	for _, bos := range bosLevels {
		if bos.Price > bosHigh {
			bosHigh = bos.Price
		}
		if bos.Price < bosLow {
			bosLow = bos.Price
		}
	}

	// Build VP data for Redis storage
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
		Direction:   direction,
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

	// Convert price levels for histogram display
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

	// Save to Redis
	s.saveExecutionVPToRedis(ctx, symbol, vpData, log)

	log.Debug().
		Int("hvns", len(vp.HVNs)).
		Int("price_levels", len(vp.PriceLevels)).
		Float64("poc", vp.POC).
		Float64("last_bos_price", lastBOS.Price).
		Int64("last_bos_time", lastBOS.Timestamp).
		Msg("📊 VP calculated from LTF BOS and published for visualization")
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
		// For direct entry, also detect LTF BOS and publish VP for visualization
		s.detectAndPublishLTFVPForDirectEntry(ctx, symbol, watchlistData, log)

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
		// For direct entry, also detect LTF BOS and publish VP for visualization
		s.detectAndPublishLTFVPForDirectEntry(ctx, symbol, watchlistData, log)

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

func (s *Service) tryVolumeProfileEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) bool {
	if watchlistData.VolumeProfile == nil || !watchlistData.VolumeProfile.HasCHOCH {
		return false
	}

	vp := watchlistData.VolumeProfile
	if vp.EntryType == models.EntryTypeDirect {
		// Direct entry on Volume Profile broken HVN zone
		entryPrice := vp.BreakPrice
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

		// For direct entry, also detect LTF BOS and publish VP for visualization
		// Use the VP break candle time as the starting point for LTF analysis
		s.detectAndPublishLTFVPForDirectEntry(ctx, symbol, watchlistData, log)

		confirmation := &models.ConfirmationResult{
			Type:      models.ConfirmationTypeWatchlistVP,
			CandleIdx: vp.BreakCandleIdx,
			StopLoss:  stopLoss,
		}
		log.Info().
			Float64("entry", entryPrice).
			Float64("sl", stopLoss).
			Float64("poc", vp.POC).
			Float64("vah", vp.VAH).
			Float64("val", vp.VAL).
			Str("entry_type", vp.EntryType).
			Msg("🎯 Direct entry on Volume Profile CHOCH")
		s.executeCHOCHTrade(ctx, symbol, watchlistData, entryPrice, confirmation, watchlistData.Direction, log)
		return true
	}

	// entry_on_choch: wait for LTF CHOCH confirmation within the POI zone
	if vp.POIZone != nil {
		s.processVolumeProfileLTFConfirmationFlow(ctx, symbol, watchlistData, log)
		return true
	}

	return false
}

// detectAndPublishLTFVPForDirectEntry detects LTF BOS and publishes VP for visualization
// for direct entry patterns (Volume Profile, FVG, Order Block, etc.)
func (s *Service) detectAndPublishLTFVPForDirectEntry(ctx context.Context, symbol string, watchlistData *models.WatchlistCacheData, log *logger.Logger) {
	if !s.config.VPSLEnabled {
		return
	}

	// Get the start timestamp from various sources
	var startTimestamp int64

	// 1. Try Volume Profile break candle time
	if watchlistData.VolumeProfile != nil && watchlistData.VolumeProfile.BreakCandleTime > 0 {
		startTimestamp = watchlistData.VolumeProfile.BreakCandleTime
	}

	// 2. Try FVG timestamp
	if startTimestamp == 0 && len(watchlistData.FVGs) > 0 && watchlistData.FVGs[0].Timestamp != "" {
		fvgTimestamp, err := time.Parse(time.RFC3339, watchlistData.FVGs[0].Timestamp)
		if err == nil {
			startTimestamp = fvgTimestamp.Unix()
		}
	}

	// 3. Try Order Block timestamp
	if startTimestamp == 0 && len(watchlistData.OrderBlocks) > 0 && watchlistData.OrderBlocks[0].Timestamp != "" {
		obTimestamp, err := time.Parse(time.RFC3339, watchlistData.OrderBlocks[0].Timestamp)
		if err == nil {
			startTimestamp = obTimestamp.Unix()
		}
	}

	// 4. Fallback to CHOCH POI zone start
	if startTimestamp == 0 && watchlistData.CHOCH != nil && watchlistData.CHOCH.POIZone != nil {
		poiStartTimestamp, err := time.Parse(time.RFC3339, watchlistData.CHOCH.POIZone.StartTimestamp)
		if err == nil {
			startTimestamp = poiStartTimestamp.Unix()
		}
	}

	if startTimestamp == 0 {
		log.Debug().Msg("No start timestamp for LTF VP detection, skipping")
		return
	}

	// Calculate how many candles we need
	timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
	timeSinceStart := time.Since(time.Unix(startTimestamp, 0))
	candlesNeeded := int(timeSinceStart/timeframeDuration) + 10

	candlesToFetch := s.getLTFCandlesCount()
	if candlesNeeded > candlesToFetch {
		candlesToFetch = candlesNeeded
	}
	if candlesToFetch > 1000 {
		candlesToFetch = 1000
	}

	candles, err := s.api.GetKlines(ctx, symbol, s.config.LTFTimeframe, candlesToFetch, true)
	if err != nil {
		log.Debug().Err(err).Msg("Failed to fetch LTF candles for VP visualization")
		return
	}
	if len(candles) < 20 {
		return
	}

	// Detect LTF CHOCH to get BOS levels
	htfDirection := watchlistData.Direction
	chochResult := s.detectLTFCHOCHFromTimestamp(candles, htfDirection, startTimestamp, symbol, log)

	// Publish VP for visualization using LTF BOS data
	if len(chochResult.BOSLevels) > 0 {
		s.calculateAndPublishVPFromLTFBOS(ctx, symbol, htfDirection, chochResult.BOSLevels, candles, log)
	}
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

	// Always calculate and publish VP for visualization using LTF BOS data
	if len(chochResult.BOSLevels) > 0 {
		s.calculateAndPublishVPFromLTFBOS(ctx, symbol, htfDirection, chochResult.BOSLevels, candles, log)
	}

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

	// Always calculate and publish VP for visualization using LTF BOS data
	// This runs regardless of whether CHOCH is detected, so frontend can see the VP
	if len(chochResult.BOSLevels) > 0 {
		s.calculateAndPublishVPFromLTFBOS(ctx, symbol, watchlistData.Direction, chochResult.BOSLevels, candles, log)
	}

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
