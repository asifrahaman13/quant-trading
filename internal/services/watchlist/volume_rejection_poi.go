package watchlist

import (
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// attachVolumeRejectionFibPOIZone sets the same refined POI as CHOCH / volume profile:
// premium/discount slice from the last BOS using choch_poi_zone_fib_level (e.g. 0.618).
// This is not the full rejection candle range or HTF liquidation band.
func attachVolumeRejectionFibPOIZone(
	vr *models.VolumeRejectionResult,
	closedCandles models.CandleSlice,
	bosLevels []models.BOSLevel,
	fibLevel float64,
	log *logger.Logger,
) {
	if vr == nil || !vr.Found || len(bosLevels) == 0 || len(closedCandles) < 3 {
		return
	}

	lastBOSIdx := bosLevels[len(bosLevels)-1].Index
	if lastBOSIdx < 0 || lastBOSIdx >= len(closedCandles) {
		return
	}

	fibDir := models.DirectionBullish
	if vr.Direction == models.DirectionBearish || vr.Direction == models.TradeSideShort {
		fibDir = models.DirectionBearish
	}

	poiLow, poiHigh, poiStartIdx, poiEndIdx := core.CalculateFibPOIZoneFromLastBOS(
		closedCandles, lastBOSIdx, fibDir, fibLevel,
	)
	if poiLow <= 0 || poiHigh <= 0 || poiStartIdx < 0 || poiEndIdx < 0 {
		return
	}
	if poiLow > poiHigh {
		poiLow, poiHigh = poiHigh, poiLow
	}

	var startTimestamp, endTimestamp string
	if poiStartIdx >= 0 && poiStartIdx < len(closedCandles) {
		startTimestamp = closedCandles[poiStartIdx].Timestamp.Format(time.RFC3339)
	}
	if poiEndIdx >= 0 && poiEndIdx < len(closedCandles) {
		endTimestamp = closedCandles[poiEndIdx].Timestamp.Format(time.RFC3339)
	}

	vr.POIZone = &models.WatchlistPOIZoneData{
		Low:            poiLow,
		High:           poiHigh,
		StartIdx:       poiStartIdx,
		EndIdx:         poiEndIdx,
		StartTimestamp: startTimestamp,
		EndTimestamp:   endTimestamp,
		Algorithm:      string(models.PatternVolumeRejection),
	}

	if log != nil {
		log.Debug().
			Float64("poi_low", poiLow).
			Float64("poi_high", poiHigh).
			Int("fib_start_idx", poiStartIdx).
			Int("fib_end_idx", poiEndIdx).
			Float64("fib_level", fibLevel).
			Msg("Volume rejection: fib POI zone from last BOS (watchlist)")
	}
}
