package mocks

import (
	"time"

	"github.com/asifr/quant-trading/internal/models"
)

// TestDataBuilder provides fluent API for building test data.
type TestDataBuilder struct{}

func NewTestDataBuilder() *TestDataBuilder {
	return &TestDataBuilder{}
}

// CreateBullishTrendCandles creates candles with a clear bullish trend.
func (b *TestDataBuilder) CreateBullishTrendCandles(count int, startPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	price := startPrice

	for i := 0; i < count; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price,
			High:      price + 1.5,
			Low:       price - 0.5,
			Close:     price + 1.0,
			Volume:    1000 + float64(i*10),
		}
		price += 0.8
	}
	return candles
}

// CreateBearishTrendCandles creates candles with a clear bearish trend.
func (b *TestDataBuilder) CreateBearishTrendCandles(count int, startPrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	price := startPrice

	for i := 0; i < count; i++ {
		candles[i] = models.Candle{
			Timestamp: baseTime.Add(time.Duration(i) * time.Minute),
			Open:      price,
			High:      price + 0.5,
			Low:       price - 1.5,
			Close:     price - 1.0,
			Volume:    1000 + float64(i*10),
		}
		price -= 0.8
	}
	return candles
}

// CreateCHOCHPattern creates candles with a clear CHOCH pattern.
func (b *TestDataBuilder) CreateCHOCHPattern(direction string) models.CandleSlice {
	candles := make(models.CandleSlice, 80)
	baseTime := time.Now().Add(-80 * time.Minute)
	price := 100.0

	if direction == models.DirectionBullish {
		// Bearish structure followed by bullish CHOCH
		for i := 0; i < 80; i++ {
			candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
			candles[i].Volume = 1000

			switch {
			case i < 30:
				// Bearish structure with lower lows
				if i%7 == 0 {
					price -= 3.0
					candles[i].Open = price + 2
					candles[i].High = price + 3
					candles[i].Low = price - 0.5
					candles[i].Close = price
				} else if i%7 == 3 {
					price += 1.5
					candles[i].Open = price - 1
					candles[i].High = price + 0.5
					candles[i].Low = price - 1.5
					candles[i].Close = price
				} else {
					price -= 0.3
					candles[i].Open = price + 0.2
					candles[i].High = price + 0.5
					candles[i].Low = price - 0.5
					candles[i].Close = price
				}
			case i < 50:
				// Bullish CHOCH - breaking above previous swing high
				price += 2.0
				candles[i].Open = price - 1.5
				candles[i].High = price + 0.5
				candles[i].Low = price - 2.0
				candles[i].Close = price
			default:
				// Continuation
				price += 0.5
				candles[i].Open = price - 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			}
		}
	} else {
		// Bullish structure followed by bearish CHOCH
		for i := 0; i < 80; i++ {
			candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
			candles[i].Volume = 1000

			switch {
			case i < 30:
				// Bullish structure with higher highs
				if i%7 == 0 {
					price += 3.0
					candles[i].Open = price - 2
					candles[i].High = price + 0.5
					candles[i].Low = price - 3
					candles[i].Close = price
				} else if i%7 == 3 {
					price -= 1.5
					candles[i].Open = price + 1
					candles[i].High = price + 1.5
					candles[i].Low = price - 0.5
					candles[i].Close = price
				} else {
					price += 0.3
					candles[i].Open = price - 0.2
					candles[i].High = price + 0.5
					candles[i].Low = price - 0.5
					candles[i].Close = price
				}
			case i < 50:
				// Bearish CHOCH - breaking below previous swing low
				price -= 2.0
				candles[i].Open = price + 1.5
				candles[i].High = price + 2.0
				candles[i].Low = price - 0.5
				candles[i].Close = price
			default:
				// Continuation
				price -= 0.5
				candles[i].Open = price + 0.3
				candles[i].High = price + 0.5
				candles[i].Low = price - 0.5
				candles[i].Close = price
			}
		}
	}
	return candles
}

// CreateFVGPattern creates candles with a clear FVG pattern.
func (b *TestDataBuilder) CreateFVGPattern(direction string, basePrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, 50)
	baseTime := time.Now().Add(-50 * time.Minute)
	price := basePrice

	for i := 0; i < 50; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)
		candles[i].Volume = 1000

		if direction == models.DirectionBullish {
			switch {
			case i < 20:
				price += 0.3
			case i == 20:
				// C1: Normal candle
				candles[i].Open = price
				candles[i].High = price + 1
				candles[i].Low = price - 1
				candles[i].Close = price + 0.5
				continue
			case i == 21:
				// C2: Strong bullish impulse
				price += 6
				candles[i].Open = price - 5
				candles[i].High = price + 1
				candles[i].Low = price - 6
				candles[i].Close = price
				continue
			case i == 22:
				// C3: Gap candle (low > C1 high = FVG)
				candles[i].Open = price
				candles[i].High = price + 2
				candles[i].Low = price - 0.5
				candles[i].Close = price + 1
				continue
			default:
				price += 0.5
			}
		} else {
			switch {
			case i < 20:
				price -= 0.3
			case i == 20:
				// C1: Normal candle
				candles[i].Open = price
				candles[i].High = price + 1
				candles[i].Low = price - 1
				candles[i].Close = price - 0.5
				continue
			case i == 21:
				// C2: Strong bearish impulse
				price -= 6
				candles[i].Open = price + 5
				candles[i].High = price + 6
				candles[i].Low = price - 1
				candles[i].Close = price
				continue
			case i == 22:
				// C3: Gap candle (high < C1 low = FVG)
				candles[i].Open = price
				candles[i].High = price + 0.5
				candles[i].Low = price - 2
				candles[i].Close = price - 1
				continue
			default:
				price -= 0.5
			}
		}

		candles[i].Open = price - 0.3
		candles[i].High = price + 0.5
		candles[i].Low = price - 0.5
		candles[i].Close = price
	}
	return candles
}

// CreateVolumeProfileCandles creates candles suitable for Volume Profile analysis.
func (b *TestDataBuilder) CreateVolumeProfileCandles(count int, basePrice float64) models.CandleSlice {
	candles := make(models.CandleSlice, count)
	baseTime := time.Now().Add(-time.Duration(count) * time.Minute)
	price := basePrice

	for i := 0; i < count; i++ {
		candles[i].Timestamp = baseTime.Add(time.Duration(i) * time.Minute)

		// Create varying volume to simulate HVN/LVN
		switch {
		case i >= 20 && i <= 30:
			// High volume node area
			candles[i].Volume = 5000 + float64(i*100)
			price += 0.1
		case i >= 40 && i <= 50:
			// Another high volume node
			candles[i].Volume = 4500 + float64(i*80)
			price -= 0.1
		default:
			// Low volume areas
			candles[i].Volume = 1000 + float64(i*10)
			if i%2 == 0 {
				price += 0.5
			} else {
				price -= 0.3
			}
		}

		candles[i].Open = price - 0.3
		candles[i].High = price + 0.5
		candles[i].Low = price - 0.5
		candles[i].Close = price
	}
	return candles
}

// CreateWatchlistData creates mock watchlist data for testing.
func (b *TestDataBuilder) CreateWatchlistData(symbol, direction string) *models.WatchlistCacheData {
	now := time.Now()

	watchlist := &models.WatchlistCacheData{
		Symbol:          symbol,
		Direction:       direction,
		MarketStructure: string(models.DirectionBullish),
		Zone: models.WatchlistZoneData{
			Low:     99.0,
			High:    101.0,
			Type:    models.ZoneTypeSupport,
			ZoneIdx: 0,
		},
		Timestamp: now.Format(time.RFC3339),
		ExpiresAt: now.Add(6 * time.Minute).Format(time.RFC3339),
		Timeframe: "4h",
	}

	if direction == string(models.DirectionLong) {
		watchlist.MarketStructure = string(models.DirectionBullish)
		watchlist.Zone.Type = models.ZoneTypeSupport
		watchlist.LiquidityTargets = &models.LiquidityTargetsCacheData{
			SellSideLiquidity: []models.LiquidityTargetData{
				{Price: 110.0, Index: 10, Type: "swing_high", Distance: 10.0, DistancePct: 10.0},
				{Price: 115.0, Index: 20, Type: "swing_high", Distance: 15.0, DistancePct: 15.0},
			},
		}
	} else {
		watchlist.MarketStructure = string(models.DirectionBearish)
		watchlist.Zone.Type = models.ZoneTypeResistance
		watchlist.LiquidityTargets = &models.LiquidityTargetsCacheData{
			BuySideLiquidity: []models.LiquidityTargetData{
				{Price: 90.0, Index: 10, Type: "swing_low", Distance: 10.0, DistancePct: 10.0},
				{Price: 85.0, Index: 20, Type: "swing_low", Distance: 15.0, DistancePct: 15.0},
			},
		}
	}

	return watchlist
}

// CreateDirectionData creates mock direction data for testing.
func (b *TestDataBuilder) CreateDirectionData(symbol, direction string) *models.DirectionCacheData {
	return &models.DirectionCacheData{
		Symbol:          symbol,
		Direction:       direction,
		Timestamp:       time.Now().Format(time.RFC3339),
		Timeframe:       "4h",
		CandlesAnalyzed: 100,
		MarketStructure: &models.MarketStructureCacheData{
			CurrentTrend: direction,
			SwingPoints: []models.SwingPointCacheData{
				{Index: 10, Price: 95.0, Type: "low", Label: "HL"},
				{Index: 20, Price: 105.0, Type: "high", Label: "HH"},
				{Index: 30, Price: 98.0, Type: "low", Label: "HL"},
			},
		},
	}
}

// CreateLiquidationData creates mock liquidation data for testing.
func (b *TestDataBuilder) CreateLiquidationData(symbol, direction string, currentPrice float64) *models.LiquidationCacheData {
	zones := []models.LiquidationZoneCacheData{
		{
			Low:       currentPrice - 5,
			High:      currentPrice - 3,
			Type:      models.ZoneTypeSupport,
			Direction: string(models.DirectionLong),
			Origin:    "order_block",
		},
		{
			Low:       currentPrice + 3,
			High:      currentPrice + 5,
			Type:      models.ZoneTypeResistance,
			Direction: string(models.DirectionShort),
			Origin:    "fvg",
		},
	}

	return &models.LiquidationCacheData{
		Symbol:       symbol,
		Direction:    direction,
		Timestamp:    time.Now().Format(time.RFC3339),
		Timeframe:    "4h",
		POIZones:     zones,
		CurrentPrice: currentPrice,
		LiquidityTargets: &models.LiquidityTargetsCacheData{
			SellSideLiquidity: []models.LiquidityTargetData{
				{Price: currentPrice + 10, Type: "swing_high"},
			},
			BuySideLiquidity: []models.LiquidityTargetData{
				{Price: currentPrice - 10, Type: "swing_low"},
			},
		},
	}
}

// CreateBOSChain creates a chain of BOS levels for testing.
func (b *TestDataBuilder) CreateBOSChain(direction string, count int, startPrice float64) []models.BOSLevelData {
	bosLevels := make([]models.BOSLevelData, count)
	price := startPrice

	for i := 0; i < count; i++ {
		bosLevels[i] = models.BOSLevelData{
			Index:     i * 10,
			Price:     price,
			BOSPrice:  price + 0.5,
			Timestamp: time.Now().Add(-time.Duration(count-i) * time.Hour).Unix(),
			IsValid:   true,
		}

		if direction == string(models.DirectionBullish) {
			price += 5.0
		} else {
			price -= 5.0
		}
	}

	return bosLevels
}

// CreateTradeCacheData creates mock trade data for testing.
func (b *TestDataBuilder) CreateTradeCacheData(pair, symbol, side string, entryPrice, sl, tp float64) *models.Trade {
	return &models.Trade{
		Pair:       pair,
		Symbol:     symbol,
		Side:       side,
		Entry:      entryPrice,
		OriginalSL: sl,
		OriginalTP: tp,
		Quantity:   1.0,
		CreatedAt:  time.Now(),
	}
}
