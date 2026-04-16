package watchlist

import (
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

func isSwingLowAt(candles models.CandleSlice, idx, lookback int) bool {
	if lookback <= 0 {
		return true
	}
	if idx < lookback || idx >= len(candles) {
		return false
	}
	low := candles[idx].Low
	for j := idx - lookback; j < idx; j++ {
		if candles[j].Low < low {
			return false
		}
	}
	rightEnd := idx + lookback + 1
	if rightEnd > len(candles) {
		rightEnd = len(candles)
	}
	for j := idx + 1; j < rightEnd; j++ {
		if candles[j].Low < low {
			return false
		}
	}
	return true
}

func isSwingHighAt(candles models.CandleSlice, idx, lookback int) bool {
	if lookback <= 0 {
		return true
	}
	if idx < lookback || idx >= len(candles) {
		return false
	}
	high := candles[idx].High
	for j := idx - lookback; j < idx; j++ {
		if candles[j].High > high {
			return false
		}
	}
	rightEnd := idx + lookback + 1
	if rightEnd > len(candles) {
		rightEnd = len(candles)
	}
	for j := idx + 1; j < rightEnd; j++ {
		if candles[j].High > high {
			return false
		}
	}
	return true
}

// detectBOSChainAlignedPattern builds a continuation BOS chain (B1 -> B2 -> B3) starting from the
// latest watchlist BOS and checks if structure starts aligning with HTF direction.
//
// Bearish: B2 close < B1.low, B3 close < B2.low, POI computed from B1.high to B3.low (0.618 fib).
// Bullish: B2 close > B1.high, B3 close > B2.high, POI computed from B1.low to B3.high (0.618 fib).
func (s *Service) detectBOSChainAlignedPattern(
	closedCandlesForBOS models.CandleSlice,
	marketStructure string,
	rawBOSResult *models.CHOCHResult,
	zones []models.LiquidationZoneCacheData,
) *models.WatchlistBOSChainAligned {
	if rawBOSResult == nil || len(rawBOSResult.BOSLevels) == 0 || len(closedCandlesForBOS) < 10 {
		return nil
	}
	if marketStructure != models.DirectionBearish && marketStructure != models.DirectionBullish {
		return nil
	}
	if len(zones) == 0 {
		return nil
	}

	// Start from the latest LTF BOS from the raw BOS chain (end of the retracement BOS chain used by CHOCH).
	// This is the "last LTF BOS" the user refers to (not a pattern-generated BOS).
	b1 := rawBOSResult.BOSLevels[len(rawBOSResult.BOSLevels)-1].Index
	if b1 < 0 || b1 >= len(closedCandlesForBOS)-3 {
		return nil
	}

	// Non-negotiable: latest BOS candle must penetrate an HTF liquidation zone.
	// Bearish: BOS candle HIGH must be within any HTF zone.
	// Bullish: BOS candle LOW must be within any HTF zone.
	// We intentionally do NOT depend on the zone "type" (support/resistance) here.
	b1Candle := closedCandlesForBOS[b1]
	penetrates := false
	for _, z := range zones {
		switch marketStructure {
		case models.DirectionBearish:
			if b1Candle.High >= z.Low && b1Candle.High <= z.High {
				penetrates = true
			}
		case models.DirectionBullish:
			if b1Candle.Low >= z.Low && b1Candle.Low <= z.High {
				penetrates = true
			}
		}
		if penetrates {
			break
		}
	}
	if !penetrates {
		return nil
	}

	lookback := s.config.PatternConfig.CHOCHSwingLookback
	cfg := s.config.PatternConfig.Patterns.BOSChainAligned
	fibLevel := cfg.FibLevel
	if fibLevel <= 0 || fibLevel >= 1 {
		fibLevel = 0.618
	}
	maxAgeCandles := cfg.MaxAgeCandles
	if maxAgeCandles <= 0 {
		maxAgeCandles = 100
	}
	maxAfterB1 := cfg.MaxAgeAfterLastBOSCandles
	if maxAfterB1 <= 0 {
		maxAfterB1 = 100
	}
	searchEnd := len(closedCandlesForBOS)
	if b1+maxAfterB1+1 < searchEnd {
		searchEnd = b1 + maxAfterB1 + 1
	}

	if marketStructure == models.DirectionBearish {
		// B2: first close below B1 low (no swing validation required).
		b1Low := closedCandlesForBOS[b1].Low
		b2 := -1
		for i := b1 + 1; i < searchEnd; i++ {
			if closedCandlesForBOS[i].Close < b1Low {
				b2 = i
				break
			}
		}
		if b2 == -1 || b2 >= len(closedCandlesForBOS)-2 {
			return nil
		}

		// If subsequent candles extend lower while still closing below B1.low,
		// promote the deepest one to be A2 (mirrors BOS chaining's "pick the next if range below").
		b2Low := closedCandlesForBOS[b2].Low
		for i := b2 + 1; i < searchEnd; i++ {
			if closedCandlesForBOS[i].Close >= b1Low {
				break
			}
			if closedCandlesForBOS[i].Low < b2Low {
				b2 = i
				b2Low = closedCandlesForBOS[i].Low
			}
		}

		// B3: next close below B2 low (prefer swing low to reduce noise).
		b3 := -1
		for i := b2 + 1; i < searchEnd; i++ {
			if closedCandlesForBOS[i].Close < b2Low {
				// Break candle found; now require a LOWER low after the break, and that candle must be a valid swing low.
				breakIdx := i
				breakLow := closedCandlesForBOS[breakIdx].Low
				deepestIdx := -1
				deepestLow := breakLow

				for j := breakIdx + 1; j < searchEnd; j++ {
					if closedCandlesForBOS[j].Low < deepestLow {
						deepestLow = closedCandlesForBOS[j].Low
						deepestIdx = j
					}
					// First valid swing low that is also below the break candle low becomes A3.
					if deepestIdx != -1 && deepestLow < breakLow && isSwingLowAt(closedCandlesForBOS, deepestIdx, lookback) {
						b3 = deepestIdx
						break
					}
				}
				if b3 != -1 {
					break
				}
			}
		}
		if b3 == -1 {
			return nil
		}
		if b3-b1 > maxAfterB1 {
			return nil
		}
		// Ensure A3 is recent enough (max age from current candle).
		if (len(closedCandlesForBOS)-1)-b3 > maxAgeCandles {
			return nil
		}

		fibHigh := closedCandlesForBOS[b1].High
		fibLow := closedCandlesForBOS[b3].Low
		if fibHigh <= 0 || fibLow <= 0 || fibHigh <= fibLow {
			return nil
		}
		fullRange := fibHigh - fibLow
		poiLow := fibLow + fibLevel*fullRange
		poiHigh := fibHigh

		return &models.WatchlistBOSChainAligned{
			HasPattern:     true,
			Direction:      models.DirectionBearish,
			BOS1Idx:        b1,
			BOS2Idx:        b2,
			BOS3Idx:        b3,
			BOS1Time:       closedCandlesForBOS[b1].Timestamp.Unix(),
			BOS2Time:       closedCandlesForBOS[b2].Timestamp.Unix(),
			BOS3Time:       closedCandlesForBOS[b3].Timestamp.Unix(),
			BOS1High:       closedCandlesForBOS[b1].High,
			BOS1Low:        closedCandlesForBOS[b1].Low,
			BOS2High:       closedCandlesForBOS[b2].High,
			BOS2Low:        closedCandlesForBOS[b2].Low,
			BOS3High:       closedCandlesForBOS[b3].High,
			BOS3Low:        closedCandlesForBOS[b3].Low,
			ProtectedLevel: closedCandlesForBOS[b1].High,
			POIZone: &models.WatchlistPOIZoneData{
				High:           poiHigh,
				Low:            poiLow,
				StartIdx:       b1,
				EndIdx:         b3,
				StartTimestamp: closedCandlesForBOS[b1].Timestamp.Format(time.RFC3339),
				EndTimestamp:   closedCandlesForBOS[b3].Timestamp.Format(time.RFC3339),
				Algorithm:      "bos_chain_aligned",
			},
			PatternName:     cfg.Name,
			PatternPriority: cfg.Priority,
			EntryType:       cfg.EntryType,
			MaxAgeCandles:   cfg.MaxAgeCandles,
			TotalCandles:    len(closedCandlesForBOS),
			Timeframe:       s.config.PatternConfig.CHOCHTimeframe,
		}
	}

	// Bullish market structure
	b1High := closedCandlesForBOS[b1].High
	b2 := -1
	for i := b1 + 1; i < searchEnd; i++ {
		if closedCandlesForBOS[i].Close > b1High {
			b2 = i
			break
		}
	}
	if b2 == -1 || b2 >= len(closedCandlesForBOS)-2 {
		return nil
	}

	// Promote A2 to the highest extension candle while still closing above B1.high.
	b2High := closedCandlesForBOS[b2].High
	for i := b2 + 1; i < searchEnd; i++ {
		if closedCandlesForBOS[i].Close <= b1High {
			break
		}
		if closedCandlesForBOS[i].High > b2High {
			b2 = i
			b2High = closedCandlesForBOS[i].High
		}
	}

	b3 := -1
	for i := b2 + 1; i < searchEnd; i++ {
		if closedCandlesForBOS[i].Close > b2High {
			// Break candle found; now require a HIGHER high after the break, and that candle must be a valid swing high.
			breakIdx := i
			breakHigh := closedCandlesForBOS[breakIdx].High
			highestIdx := -1
			highestHigh := breakHigh

			for j := breakIdx + 1; j < searchEnd; j++ {
				if closedCandlesForBOS[j].High > highestHigh {
					highestHigh = closedCandlesForBOS[j].High
					highestIdx = j
				}
				// First valid swing high that is also above the break candle high becomes A3.
				if highestIdx != -1 && highestHigh > breakHigh && isSwingHighAt(closedCandlesForBOS, highestIdx, lookback) {
					b3 = highestIdx
					break
				}
			}
			if b3 != -1 {
				break
			}
		}
	}
	if b3 == -1 {
		return nil
	}
	if b3-b1 > maxAfterB1 {
		return nil
	}
	// Ensure A3 is recent enough (max age from current candle).
	if (len(closedCandlesForBOS)-1)-b3 > maxAgeCandles {
		return nil
	}

	fibLow := closedCandlesForBOS[b1].Low
	fibHigh := closedCandlesForBOS[b3].High
	if fibHigh <= 0 || fibLow <= 0 || fibHigh <= fibLow {
		return nil
	}
	fullRange := fibHigh - fibLow
	poiLow := fibLow
	poiHigh := fibHigh - fibLevel*fullRange

	return &models.WatchlistBOSChainAligned{
		HasPattern:     true,
		Direction:      models.DirectionBullish,
		BOS1Idx:        b1,
		BOS2Idx:        b2,
		BOS3Idx:        b3,
		BOS1Time:       closedCandlesForBOS[b1].Timestamp.Unix(),
		BOS2Time:       closedCandlesForBOS[b2].Timestamp.Unix(),
		BOS3Time:       closedCandlesForBOS[b3].Timestamp.Unix(),
		BOS1High:       closedCandlesForBOS[b1].High,
		BOS1Low:        closedCandlesForBOS[b1].Low,
		BOS2High:       closedCandlesForBOS[b2].High,
		BOS2Low:        closedCandlesForBOS[b2].Low,
		BOS3High:       closedCandlesForBOS[b3].High,
		BOS3Low:        closedCandlesForBOS[b3].Low,
		ProtectedLevel: closedCandlesForBOS[b1].Low,
		POIZone: &models.WatchlistPOIZoneData{
			High:           poiHigh,
			Low:            poiLow,
			StartIdx:       b1,
			EndIdx:         b3,
			StartTimestamp: closedCandlesForBOS[b1].Timestamp.Format(time.RFC3339),
			EndTimestamp:   closedCandlesForBOS[b3].Timestamp.Format(time.RFC3339),
			Algorithm:      "bos_chain_aligned",
		},
		PatternName:     cfg.Name,
		PatternPriority: cfg.Priority,
		EntryType:       cfg.EntryType,
		MaxAgeCandles:   cfg.MaxAgeCandles,
		TotalCandles:    len(closedCandlesForBOS),
		Timeframe:       s.config.PatternConfig.CHOCHTimeframe,
	}
}
