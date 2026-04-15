package watchlist

import (
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"time"
)

// detectVolumeProfileCHOCH detects Volume Profile based CHOCH.
// It calculates VP from the BOS structure start to the last BOS,
// finds HVN clusters, and detects CHOCH when price breaks above/below the most recent HVN.
func detectVolumeProfileCHOCH(
	candles models.CandleSlice,
	bosLevels []models.BOSLevel,
	direction string,
	vpCfg models.VolumeProfilePatternEntry,
	poiFibLevel float64,
	log *logger.Logger,
) *models.WatchlistVolumeProfileData {
	if !vpCfg.Enabled || len(candles) < 10 || len(bosLevels) < 2 {
		return nil
	}

	// Get BOS range indices - these are relative to the candles slice passed in
	startIdx := bosLevels[0].Index
	lastBOSIdx := bosLevels[len(bosLevels)-1].Index

	if startIdx < 0 || lastBOSIdx >= len(candles) || startIdx >= lastBOSIdx {
		log.Debug().
			Int("start_idx", startIdx).
			Int("last_bos_idx", lastBOSIdx).
			Int("candles", len(candles)).
			Msg("Volume Profile: invalid BOS range")
		return nil
	}

	// Log the exact candle range being used
	log.Debug().
		Int("start_idx", startIdx).
		Int("end_idx", lastBOSIdx).
		Int("total_candles", len(candles)).
		Int64("start_time", candles[startIdx].Timestamp.Unix()).
		Int64("end_time", candles[lastBOSIdx].Timestamp.Unix()).
		Float64("start_price", candles[startIdx].Close).
		Float64("end_price", candles[lastBOSIdx].Close).
		Msg("Volume Profile: candle range for histogram")

	// Build VP config from pattern config
	coreCfg := core.VolumeProfileCHOCHConfig{
		VPConfig: core.VolumeProfileConfig{
			NumLevels:          vpCfg.NumLevels,
			BandwidthFactor:    vpCfg.BandwidthFactor,
			MinProminenceRatio: vpCfg.MinProminenceRatio,
			HVNBoundaryRatio:   vpCfg.HVNBoundaryRatio,
		},
		MinHVNs:        vpCfg.MinHVNs,
		HVNBreakoutPct: vpCfg.HVNBreakoutPct,
	}

	// Apply defaults if not set
	if coreCfg.VPConfig.NumLevels <= 0 {
		coreCfg.VPConfig.NumLevels = 500
	}
	// KDE defaults
	if coreCfg.VPConfig.BandwidthFactor <= 0 {
		coreCfg.VPConfig.BandwidthFactor = 1.0
	}
	if coreCfg.VPConfig.MinProminenceRatio <= 0 {
		coreCfg.VPConfig.MinProminenceRatio = 0.15
	}
	if coreCfg.VPConfig.HVNBoundaryRatio <= 0 {
		coreCfg.VPConfig.HVNBoundaryRatio = 0.5
	}
	if coreCfg.MinHVNs <= 0 {
		coreCfg.MinHVNs = 1
	}
	if coreCfg.HVNBreakoutPct <= 0 {
		coreCfg.HVNBreakoutPct = 0.001
	}

	// Detect VP CHOCH
	vpResult := core.DetectVolumeProfileCHOCH(candles, startIdx, lastBOSIdx, direction, coreCfg)
	if vpResult == nil {
		log.Debug().
			Int("start_idx", startIdx).
			Int("last_bos_idx", lastBOSIdx).
			Str("direction", direction).
			Msg("Volume Profile: no result")
		return nil
	}

	// Enforce max age: CHOCH break candle must be within max_age_candles from the end
	if vpResult.HasCHOCH && vpCfg.MaxAgeCandles > 0 {
		candlesFromEnd := len(candles) - 1 - vpResult.BreakCandleIdx
		log.Debug().
			Int("break_candle_idx", vpResult.BreakCandleIdx).
			Int("candles_len", len(candles)).
			Int("candles_from_end", candlesFromEnd).
			Int("max_age_candles", vpCfg.MaxAgeCandles).
			Bool("is_too_old", candlesFromEnd > vpCfg.MaxAgeCandles).
			Msg("Volume Profile: checking max age")
		if candlesFromEnd > vpCfg.MaxAgeCandles {
			log.Debug().
				Int("break_candle_idx", vpResult.BreakCandleIdx).
				Int("candles_from_end", candlesFromEnd).
				Int("max_age_candles", vpCfg.MaxAgeCandles).
				Msg("Volume Profile: CHOCH too old, skipping")
			vpResult.HasCHOCH = false
		}
	}

	// Enforce max age after BOS: CHOCH break must not be too far from the last BOS
	if vpResult.HasCHOCH && vpCfg.MaxAgeAfterBOS > 0 {
		ageAfterBOS := vpResult.BreakCandleIdx - lastBOSIdx
		if ageAfterBOS > vpCfg.MaxAgeAfterBOS {
			log.Debug().
				Int("break_candle_idx", vpResult.BreakCandleIdx).
				Int("last_bos_idx", lastBOSIdx).
				Int("age_after_bos", ageAfterBOS).
				Int("max_age_after_bos", vpCfg.MaxAgeAfterBOS).
				Msg("Volume Profile: CHOCH too far from last BOS, skipping")
			vpResult.HasCHOCH = false
		}
	}

	// Convert to watchlist data
	watchlistVP := &models.WatchlistVolumeProfileData{
		HasCHOCH:        vpResult.HasCHOCH,
		Direction:       vpResult.Direction,
		BreakPrice:      vpResult.BreakPrice,
		BreakCandleIdx:  vpResult.BreakCandleIdx,
		POC:             vpResult.POC,
		VAH:             vpResult.VAH,
		VAL:             vpResult.VAL,
		StartIdx:        startIdx,
		EndIdx:          lastBOSIdx,
		StartTime:       candles[startIdx].Timestamp.Unix(),
		EndTime:         candles[lastBOSIdx].Timestamp.Unix(),
		TotalCandles:    len(candles),
		PatternName:     vpCfg.Name,
		PatternPriority: vpCfg.Priority,
		EntryType:       vpCfg.EntryType,
		MaxAgeCandles:   vpCfg.MaxAgeCandles,
	}

	// Add break candle time if CHOCH detected
	if vpResult.HasCHOCH && vpResult.BreakCandleIdx >= 0 && vpResult.BreakCandleIdx < len(candles) {
		watchlistVP.BreakCandleTime = candles[vpResult.BreakCandleIdx].Timestamp.Unix()
	}

	// Convert HVNs
	if len(vpResult.HVNs) > 0 {
		watchlistVP.HVNs = make([]models.WatchlistHVNData, len(vpResult.HVNs))
		for i, hvn := range vpResult.HVNs {
			watchlistVP.HVNs[i] = models.WatchlistHVNData{
				Price:      hvn.Price,
				Low:        hvn.Low,
				High:       hvn.High,
				Volume:     hvn.Volume,
				VolumePct:  hvn.VolumePct,
				LevelCount: hvn.LevelCount,
			}
		}
	}

	// Add broken HVN if CHOCH detected
	if vpResult.HasCHOCH {
		watchlistVP.BrokenHVN = &models.WatchlistHVNData{
			Price:      vpResult.HVNBroken.Price,
			Low:        vpResult.HVNBroken.Low,
			High:       vpResult.HVNBroken.High,
			Volume:     vpResult.HVNBroken.Volume,
			VolumePct:  vpResult.HVNBroken.VolumePct,
			LevelCount: vpResult.HVNBroken.LevelCount,
		}
	}

	// Fib POI zone: always publish when VP analysis ran (same as CHOCH / liquidity patterns).
	// Previously this was only set when HasCHOCH was true, so price_reached and the chart
	// had no volume_profile.poi_zone until after an HVN breakout.
	poiLow, poiHigh, poiStartIdx, poiEndIdx := core.CalculateFibPOIZoneFromLastBOS(
		candles,
		lastBOSIdx,
		direction,
		poiFibLevel,
	)

	var startTimestamp, endTimestamp string
	if poiStartIdx >= 0 && poiStartIdx < len(candles) {
		startTimestamp = candles[poiStartIdx].Timestamp.Format(time.RFC3339)
	}
	if poiEndIdx >= 0 && poiEndIdx < len(candles) {
		endTimestamp = candles[poiEndIdx].Timestamp.Format(time.RFC3339)
	}

	if poiLow > 0 && poiHigh > 0 && poiStartIdx >= 0 && poiEndIdx >= 0 {
		watchlistVP.POIZone = &models.WatchlistPOIZoneData{
			Low:            poiLow,
			High:           poiHigh,
			StartIdx:       poiStartIdx,
			EndIdx:         poiEndIdx,
			StartTimestamp: startTimestamp,
			EndTimestamp:   endTimestamp,
			Algorithm:      string(models.PatternVolumeProfile),
		}

		log.Debug().
			Bool("has_choch", vpResult.HasCHOCH).
			Float64("poi_low", poiLow).
			Float64("poi_high", poiHigh).
			Int("poi_start_idx", poiStartIdx).
			Int("poi_end_idx", poiEndIdx).
			Str("start_timestamp", startTimestamp).
			Str("end_timestamp", endTimestamp).
			Msg("Volume Profile: fib POI zone published")
	}

	// Convert price levels for histogram display
	if vpResult.VolumeProfile != nil {
		watchlistVP.TotalVolume = vpResult.VolumeProfile.TotalVolume
		if len(vpResult.VolumeProfile.PriceLevels) > 0 {
			watchlistVP.PriceLevels = make([]models.WatchlistVPPriceLevel, len(vpResult.VolumeProfile.PriceLevels))
			for i, level := range vpResult.VolumeProfile.PriceLevels {
				watchlistVP.PriceLevels[i] = models.WatchlistVPPriceLevel{
					Price:     level.Price,
					Volume:    level.Volume,
					VolumePct: level.VolumePct,
					IsPOC:     level.Price == vpResult.POC,
					InVA:      level.Price >= vpResult.VAL && level.Price <= vpResult.VAH,
				}
			}
		}
	}

	log.Debug().
		Bool("has_choch", vpResult.HasCHOCH).
		Float64("poc", vpResult.POC).
		Float64("vah", vpResult.VAH).
		Float64("val", vpResult.VAL).
		Int("hvns", len(vpResult.HVNs)).
		Float64("break_price", vpResult.BreakPrice).
		Msg("Volume Profile analysis complete")

	return watchlistVP
}
