// Package orderflow provides algorithms for analyzing orderflow data.
package orderflow

import (
	"fmt"

	"github.com/asifr/quant-trading/internal/models"
)

// DetectDeltaExhaustion detects delta exhaustion patterns.
// Delta exhaustion occurs when aggressive traders push hard but price stops responding.
//
// Bullish reversal (bottom):
//   - Price trending DOWN (lower lows)
//   - Delta strongly NEGATIVE (sellers aggressive)
//   - Price STOPS making new lows (stalls)
//   - Candle closes with small body or bullish
//
// Bearish reversal (top):
//   - Price trending UP (higher highs)
//   - Delta strongly POSITIVE (buyers aggressive)
//   - Price STOPS making new highs (stalls)
//   - Candle closes with small body or bearish
func DetectDeltaExhaustion(candles []models.FootprintCandle, atr float64, cfg DeltaExhaustionConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles+1 {
		return nil
	}

	// Get the most recent candle (signal candle)
	current := candles[len(candles)-1]
	lookback := candles[len(candles)-cfg.LookbackCandles-1 : len(candles)-1]

	// Calculate cumulative delta and price trend over lookback
	var cumulativeDelta float64
	var priceChange float64
	var lowestLow, highestHigh float64

	lowestLow = lookback[0].Low
	highestHigh = lookback[0].High

	for _, c := range lookback {
		cumulativeDelta += c.Delta
		if c.Low < lowestLow {
			lowestLow = c.Low
		}
		if c.High > highestHigh {
			highestHigh = c.High
		}
	}

	priceChange = lookback[len(lookback)-1].Close - lookback[0].Open

	// Calculate total volume for threshold
	var totalVolume float64
	for _, c := range lookback {
		totalVolume += c.TotalVolume()
	}

	// Check delta threshold (as percentage of total volume)
	deltaPercent := 0.0
	if totalVolume > 0 {
		deltaPercent = (cumulativeDelta / totalVolume) * 100
	}

	// Check for price stall (current candle range < ATR * multiplier)
	priceStall := current.Range() < atr*cfg.PriceStallATRMult

	// Check body ratio (small body = indecision)
	smallBody := current.BodyRatio() < cfg.BodyRatioMax

	// Detect bullish exhaustion (sellers exhausted at bottom)
	if priceChange < 0 && // Price was going down
		deltaPercent < -cfg.MinDeltaThresholdPct && // Strong negative delta (sellers aggressive)
		current.Low > lowestLow && // Current candle didn't make new low
		(priceStall || smallBody) { // Price stalling

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoDeltaExhaustion,
			Description: fmt.Sprintf("Bullish delta exhaustion: delta=%.1f%%, sellers trapped", deltaPercent),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bearish exhaustion (buyers exhausted at top)
	if priceChange > 0 && // Price was going up
		deltaPercent > cfg.MinDeltaThresholdPct && // Strong positive delta (buyers aggressive)
		current.High < highestHigh && // Current candle didn't make new high
		(priceStall || smallBody) { // Price stalling

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoDeltaExhaustion,
			Description: fmt.Sprintf("Bearish delta exhaustion: delta=+%.1f%%, buyers trapped", deltaPercent),
			Timestamp:   current.Timestamp,
		}
	}

	return nil
}

// DetectAbsorption detects absorption patterns.
// Absorption is one of the strongest reversal signals - large limit orders absorb aggressive market orders.
//
// Bearish absorption (at resistance):
//   - High buy volume (aggressive buyers)
//   - Delta POSITIVE (more buying)
//   - But candle closes BEARISH
//   - Large volume at the high of candle
//
// Bullish absorption (at support):
//   - High sell volume (aggressive sellers)
//   - Delta NEGATIVE (more selling)
//   - But candle closes BULLISH
//   - Large volume at the low of candle
func DetectAbsorption(candles []models.FootprintCandle, atr float64, cfg AbsorptionConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles+1 {
		return nil
	}

	current := candles[len(candles)-1]
	lookback := candles[len(candles)-cfg.LookbackCandles-1:]

	// Calculate average volume
	var avgVolume float64
	for _, c := range lookback[:len(lookback)-1] {
		avgVolume += c.TotalVolume()
	}
	avgVolume /= float64(len(lookback) - 1)

	// Check for volume spike
	currentVolume := current.TotalVolume()
	if currentVolume < avgVolume*cfg.MinVolumeMult {
		return nil // Not enough volume
	}

	// Calculate volume at extremes
	highLevels := current.GetLevelsInRange(current.High-atr*0.1, current.High)
	lowLevels := current.GetLevelsInRange(current.Low, current.Low+atr*0.1)

	var volumeAtHigh, volumeAtLow float64
	for _, l := range highLevels {
		volumeAtHigh += l.TotalVolume()
	}
	for _, l := range lowLevels {
		volumeAtLow += l.TotalVolume()
	}

	// Detect bearish absorption (at top)
	if current.Delta > 0 && // Positive delta (buyers aggressive)
		current.IsBearish() && // But closed bearish
		volumeAtHigh/currentVolume >= cfg.MinAbsorptionRatio { // Volume concentrated at high

		if cfg.OppositeCloseRequired && !current.IsBearish() {
			return nil
		}

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoAbsorption,
			Description: fmt.Sprintf("Bearish absorption: %.0f%% vol at high, delta +%.1f", (volumeAtHigh/currentVolume)*100, current.Delta),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bullish absorption (at bottom)
	if current.Delta < 0 && // Negative delta (sellers aggressive)
		current.IsBullish() && // But closed bullish
		volumeAtLow/currentVolume >= cfg.MinAbsorptionRatio { // Volume concentrated at low

		if cfg.OppositeCloseRequired && !current.IsBullish() {
			return nil
		}

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoAbsorption,
			Description: fmt.Sprintf("Bullish absorption: %.0f%% vol at low, delta %.1f", (volumeAtLow/currentVolume)*100, current.Delta),
			Timestamp:   current.Timestamp,
		}
	}

	return nil
}

// DetectImbalanceFlip detects diagonal imbalance flip patterns at the liquidation zone.
// Uses professional footprint diagonal imbalance method:
// - Buy Imbalance: BuyVol[N] vs SellVol[N+1] (buyers overwhelming sellers above)
// - Sell Imbalance: SellVol[N] vs BuyVol[N-1] (sellers overwhelming buyers below)
//
// Bearish flip (at resistance zone):
//   - Previous candles had buy imbalances (buyers aggressive)
//   - Current candle shows DOMINANT sell imbalances (more sell than buy imbalances)
//   - Delta confirms (negative delta for bearish flip)
//   - Sellers stepping in = reversal down
//
// Bullish flip (at support zone):
//   - Previous candles had sell imbalances (sellers aggressive)
//   - Current candle shows DOMINANT buy imbalances (more buy than sell imbalances)
//   - Delta confirms (positive delta for bullish flip)
//   - Buyers stepping in = reversal up
func DetectImbalanceFlip(candles []models.FootprintCandle, cfg ImbalanceFlipConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < 2 {
		return nil
	}

	// Only check last 2 candles (max age = 2)
	current := candles[len(candles)-1]
	previous := candles[len(candles)-2]

	// Minimum volume threshold for imbalance (avoid noise)
	minVolume := current.TotalVolume() * 0.01 // 1% of candle volume

	// Count diagonal imbalances in previous candle (establishes the trend)
	prevBuyImb, prevSellImb := previous.CountDiagonalImbalances(cfg.ImbalanceRatio, minVolume)

	// Count diagonal imbalances in current candle (the flip)
	currBuyImb, currSellImb := current.CountDiagonalImbalances(cfg.ImbalanceRatio, minVolume)

	// Detect bullish flip: previous had sell imbalances, now buy imbalances DOMINATE
	// Requirements:
	// 1. Previous candle had enough sell imbalances (trend)
	// 2. Current candle has enough buy imbalances (flip)
	// 3. Current buy imbalances > current sell imbalances (dominance)
	// 4. Current delta is positive (buyers winning)
	if prevSellImb >= cfg.MinImbalancesTrend &&
		currBuyImb >= cfg.MinFlipImbalances &&
		currBuyImb > currSellImb && // Buy imbalances must dominate
		current.Delta > 0 { // Delta must confirm

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoImbalanceFlip,
			Description: fmt.Sprintf("Bullish diagonal imbalance flip: %d sell→%d buy (delta +%.0f)", prevSellImb, currBuyImb, current.Delta),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bearish flip: previous had buy imbalances, now sell imbalances DOMINATE
	// Requirements:
	// 1. Previous candle had enough buy imbalances (trend)
	// 2. Current candle has enough sell imbalances (flip)
	// 3. Current sell imbalances > current buy imbalances (dominance)
	// 4. Current delta is negative (sellers winning)
	if prevBuyImb >= cfg.MinImbalancesTrend &&
		currSellImb >= cfg.MinFlipImbalances &&
		currSellImb > currBuyImb && // Sell imbalances must dominate
		current.Delta < 0 { // Delta must confirm

		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoImbalanceFlip,
			Description: fmt.Sprintf("Bearish diagonal imbalance flip: %d buy→%d sell (delta %.0f)", prevBuyImb, currSellImb, current.Delta),
			Timestamp:   current.Timestamp,
		}
	}

	return nil
}

// DetectVolumeSpikeNoProgress detects volume spike with no price progress.
// When there's a huge volume spike but price barely moves, it indicates absorption.
//
// Pattern:
//   - Huge volume (2x+ average)
//   - Small candle body
//   - Price doesn't progress
//   - Reversal imminent
func DetectVolumeSpikeNoProgress(candles []models.FootprintCandle, atr float64, cfg VolumeSpikeNoProgressConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles+1 {
		return nil
	}

	current := candles[len(candles)-1]
	lookback := candles[len(candles)-cfg.LookbackCandles-1 : len(candles)-1]

	// Calculate average volume
	var avgVolume float64
	for _, c := range lookback {
		avgVolume += c.TotalVolume()
	}
	avgVolume /= float64(len(lookback))

	currentVolume := current.TotalVolume()

	// Check for volume spike
	if currentVolume < avgVolume*cfg.VolumeSpikeMult {
		return nil // Not a volume spike
	}

	// Check for small body (no progress)
	bodySize := current.BodySize()
	candleRange := current.Range()

	if bodySize > atr*cfg.MaxBodyATRRatio {
		return nil // Body too large
	}

	if candleRange > atr*cfg.MaxRangeATRRatio {
		return nil // Range too large
	}

	// Determine direction based on candle close and delta
	// If delta positive but small/bearish candle = bearish reversal
	// If delta negative but small/bullish candle = bullish reversal
	if current.Delta > 0 && (current.IsBearish() || current.BodyRatio() < 0.3) {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoVolumeSpikeNoProgress,
			Description: fmt.Sprintf("Bearish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100),
			Timestamp:   current.Timestamp,
		}
	}

	if current.Delta < 0 && (current.IsBullish() || current.BodyRatio() < 0.3) {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoVolumeSpikeNoProgress,
			Description: fmt.Sprintf("Bullish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100),
			Timestamp:   current.Timestamp,
		}
	}

	return nil // No clear signal
}

// DetectStackedImbalanceFailure detects stacked imbalance failure patterns.
// Stacked imbalances (3+ consecutive levels) are strong signals.
// When price fails to follow through, it's a powerful reversal signal.
//
// Bearish failure:
//   - Stacked BUY imbalances appear (bullish signal)
//   - Price does NOT go up
//   - Price goes DOWN instead
//   - Trapped buyers = reversal down
//
// Bullish failure:
//   - Stacked SELL imbalances appear (bearish signal)
//   - Price does NOT go down
//   - Price goes UP instead
//   - Trapped sellers = reversal up
func DetectStackedImbalanceFailure(candles []models.FootprintCandle, atr float64, cfg StackedImbalanceFailureConfig) *models.OrderflowSignal {
	if !cfg.Enabled || len(candles) < cfg.FailureCandles+2 {
		return nil
	}

	// Look at the candle where stacked imbalances appeared
	signalCandle := candles[len(candles)-cfg.FailureCandles-1]
	confirmationCandles := candles[len(candles)-cfg.FailureCandles:]

	// Find stacked imbalances in signal candle
	stackedBuy, stackedSell := findStackedImbalances(signalCandle, cfg.ImbalanceRatio, cfg.MinStackedLevels)

	if !stackedBuy && !stackedSell {
		return nil // No stacked imbalances
	}

	// Calculate price movement after stacked imbalances
	var priceMove float64
	for _, c := range confirmationCandles {
		priceMove += c.Close - c.Open
	}

	// Detect bullish failure (stacked sell imbalances but price went up)
	if stackedSell && priceMove > atr*cfg.FailureATRMult {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionLong,
			Algorithm:   models.AlgoStackedImbalanceFailure,
			Description: fmt.Sprintf("Bullish stacked imbalance failure: sellers trapped, price +%.2f", priceMove),
			Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp,
		}
	}

	// Detect bearish failure (stacked buy imbalances but price went down)
	if stackedBuy && priceMove < -atr*cfg.FailureATRMult {
		return &models.OrderflowSignal{
			Direction:   models.OrderflowDirectionShort,
			Algorithm:   models.AlgoStackedImbalanceFailure,
			Description: fmt.Sprintf("Bearish stacked imbalance failure: buyers trapped, price %.2f", priceMove),
			Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp,
		}
	}

	return nil
}

func findStackedImbalances(candle models.FootprintCandle, ratio float64, minLevels int) (stackedBuy, stackedSell bool) {
	if len(candle.Levels) < minLevels {
		return false, false
	}

	// Sort levels by price
	levels := make([]models.PriceLevel, len(candle.Levels))
	copy(levels, candle.Levels)

	// Check for consecutive buy imbalances
	consecutiveBuy := 0
	consecutiveSell := 0
	maxConsecutiveBuy := 0
	maxConsecutiveSell := 0

	for _, level := range levels {
		isBuy, isSell := level.IsImbalance(ratio)

		if isBuy {
			consecutiveBuy++
			consecutiveSell = 0
			if consecutiveBuy > maxConsecutiveBuy {
				maxConsecutiveBuy = consecutiveBuy
			}
		} else if isSell {
			consecutiveSell++
			consecutiveBuy = 0
			if consecutiveSell > maxConsecutiveSell {
				maxConsecutiveSell = consecutiveSell
			}
		} else {
			consecutiveBuy = 0
			consecutiveSell = 0
		}
	}

	return maxConsecutiveBuy >= minLevels, maxConsecutiveSell >= minLevels
}
