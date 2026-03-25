package core

import (
	"sort"

	"github.com/asifr/quant-trading/internal/models"
)

// CreatePOIZonesFromSwings creates POI zones from swing candles.
//
// Zone logic by market direction:
// - Bullish/Bearish: Full candle range (low to high) for broader zones
// - Ranged: Wick ranges only for tighter, more precise zones
//   - Resistance: Upper wick [max(open, close), high] - seller rejection
//   - Support: Lower wick [low, min(open, close)] - buyer rejection
func CreatePOIZonesFromSwings(
	candles models.CandleSlice,
	swingHighs, swingLows []models.SwingPoint,
	maxResistanceZones, maxSupportZones int,
	direction string,
) []models.POIZone {
	var poiZones []models.POIZone
	useWickZones := direction == models.DirectionRanged

	// Select top N swing highs (highest prices) for resistance zones
	if len(swingHighs) > 0 {
		// Sort by price descending
		sortedHighs := make([]models.SwingPoint, len(swingHighs))
		copy(sortedHighs, swingHighs)
		sort.Slice(sortedHighs, func(i, j int) bool {
			return sortedHighs[i].Price > sortedHighs[j].Price
		})

		limit := maxResistanceZones
		if limit > len(sortedHighs) {
			limit = len(sortedHighs)
		}
		topHighs := sortedHighs[:limit]

		for _, sh := range topHighs {
			if sh.Index >= len(candles) {
				continue
			}
			swingCandle := &candles[sh.Index]

			var zoneLow, zoneHigh float64
			if useWickZones {
				// Ranged: Upper wick range [max(open, close), high]
				bodyTop := swingCandle.BodyHigh()
				zoneLow = bodyTop
				zoneHigh = swingCandle.High
			} else {
				// Bullish/Bearish: Full candle range
				zoneLow = swingCandle.Low
				zoneHigh = swingCandle.High
			}

			poiZones = append(poiZones, models.POIZone{
				SwingIdx:   sh.Index,
				SwingPrice: sh.Price,
				POICandle:  swingCandle,
				ZoneType:   models.ZoneTypeResistance,
				ZoneLow:    zoneLow,
				ZoneHigh:   zoneHigh,
				RawLow:     zoneLow,
				RawHigh:    zoneHigh,
				Direction:  direction,
			})
		}
	}

	// Select bottom N swing lows (lowest prices) for support zones
	if len(swingLows) > 0 {
		// Sort by price ascending
		sortedLows := make([]models.SwingPoint, len(swingLows))
		copy(sortedLows, swingLows)
		sort.Slice(sortedLows, func(i, j int) bool {
			return sortedLows[i].Price < sortedLows[j].Price
		})

		limit := maxSupportZones
		if limit > len(sortedLows) {
			limit = len(sortedLows)
		}
		bottomLows := sortedLows[:limit]

		for _, sl := range bottomLows {
			if sl.Index >= len(candles) {
				continue
			}
			swingCandle := &candles[sl.Index]

			var zoneLow, zoneHigh float64
			if useWickZones {
				// Ranged: Lower wick range [low, min(open, close)]
				bodyBottom := swingCandle.BodyLow()
				zoneLow = swingCandle.Low
				zoneHigh = bodyBottom
			} else {
				// Bullish/Bearish: Full candle range
				zoneLow = swingCandle.Low
				zoneHigh = swingCandle.High
			}

			poiZones = append(poiZones, models.POIZone{
				SwingIdx:   sl.Index,
				SwingPrice: sl.Price,
				POICandle:  swingCandle,
				ZoneType:   models.ZoneTypeSupport,
				ZoneLow:    zoneLow,
				ZoneHigh:   zoneHigh,
				RawLow:     zoneLow,
				RawHigh:    zoneHigh,
				Direction:  direction,
			})
		}
	}

	return poiZones
}
