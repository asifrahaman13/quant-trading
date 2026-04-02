package orderflow

import (
	"fmt"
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
func DetectDeltaExhaustion(candles []FootprintCandle, atr float64, cfg DeltaExhaustionConfig) *Signal {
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

		strength := calculateExhaustionStrength(deltaPercent, cfg.MinDeltaThresholdPct, priceStall, smallBody)

		return &Signal{
			Direction:   DirectionLong,
			Algorithm:   AlgoDeltaExhaustion,
			Strength:    strength,
			Weight:      cfg.Weight,
			Description: fmt.Sprintf("Bullish delta exhaustion: delta=%.1f%%, sellers trapped", deltaPercent),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bearish exhaustion (buyers exhausted at top)
	if priceChange > 0 && // Price was going up
		deltaPercent > cfg.MinDeltaThresholdPct && // Strong positive delta (buyers aggressive)
		current.High < highestHigh && // Current candle didn't make new high
		(priceStall || smallBody) { // Price stalling

		strength := calculateExhaustionStrength(deltaPercent, cfg.MinDeltaThresholdPct, priceStall, smallBody)

		return &Signal{
			Direction:   DirectionShort,
			Algorithm:   AlgoDeltaExhaustion,
			Strength:    strength,
			Weight:      cfg.Weight,
			Description: fmt.Sprintf("Bearish delta exhaustion: delta=+%.1f%%, buyers trapped", deltaPercent),
			Timestamp:   current.Timestamp,
		}
	}

	return nil
}

func calculateExhaustionStrength(deltaPercent, threshold float64, priceStall, smallBody bool) float64 {
	// Base strength from delta intensity
	absDelta := deltaPercent
	if absDelta < 0 {
		absDelta = -absDelta
	}
	strength := (absDelta - threshold) / (100 - threshold) // Normalize to 0-1

	// Bonus for price stall
	if priceStall {
		strength += 0.2
	}

	// Bonus for small body
	if smallBody {
		strength += 0.1
	}

	// Clamp to 0-1
	if strength > 1.0 {
		strength = 1.0
	}
	if strength < 0.1 {
		strength = 0.1
	}

	return strength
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
func DetectAbsorption(candles []FootprintCandle, atr float64, cfg AbsorptionConfig) *Signal {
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

		strength := calculateAbsorptionStrength(currentVolume, avgVolume, cfg.MinVolumeMult, volumeAtHigh/currentVolume, cfg.MinAbsorptionRatio)

		return &Signal{
			Direction:   DirectionShort,
			Algorithm:   AlgoAbsorption,
			Strength:    strength,
			Weight:      cfg.Weight,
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

		strength := calculateAbsorptionStrength(currentVolume, avgVolume, cfg.MinVolumeMult, volumeAtLow/currentVolume, cfg.MinAbsorptionRatio)

		return &Signal{
			Direction:   DirectionLong,
			Algorithm:   AlgoAbsorption,
			Strength:    strength,
			Weight:      cfg.Weight,
			Description: fmt.Sprintf("Bullish absorption: %.0f%% vol at low, delta %.1f", (volumeAtLow/currentVolume)*100, current.Delta),
			Timestamp:   current.Timestamp,
		}
	}

	return nil
}

func calculateAbsorptionStrength(volume, avgVolume, volMult, absorptionRatio, minAbsorption float64) float64 {
	// Volume intensity
	volStrength := (volume/avgVolume - volMult) / volMult
	if volStrength > 1 {
		volStrength = 1
	}

	// Absorption intensity
	absStrength := (absorptionRatio - minAbsorption) / (1 - minAbsorption)
	if absStrength > 1 {
		absStrength = 1
	}

	strength := (volStrength + absStrength) / 2
	if strength < 0.1 {
		strength = 0.1
	}

	return strength
}

// DetectImbalanceFlip detects imbalance flip patterns.
// A flip from buy imbalances to sell imbalances (or vice versa) signals a trend change.
//
// Bearish flip (top reversal):
//   - Uptrend with buy imbalances
//   - At the top: sell imbalances appear
//   - Price reverses down
//
// Bullish flip (bottom reversal):
//   - Downtrend with sell imbalances
//   - At the bottom: buy imbalances appear
//   - Price reverses up
func DetectImbalanceFlip(candles []FootprintCandle, cfg ImbalanceFlipConfig) *Signal {
	if !cfg.Enabled || len(candles) < cfg.LookbackCandles+1 {
		return nil
	}

	current := candles[len(candles)-1]
	lookback := candles[len(candles)-cfg.LookbackCandles-1 : len(candles)-1]

	// Count imbalances in lookback period
	var buyImbalances, sellImbalances int
	for _, c := range lookback {
		for _, level := range c.Levels {
			isBuy, isSell := level.IsImbalance(cfg.ImbalanceRatio)
			if isBuy {
				buyImbalances++
			}
			if isSell {
				sellImbalances++
			}
		}
	}

	// Count imbalances in current candle
	var currentBuyImb, currentSellImb int
	for _, level := range current.Levels {
		isBuy, isSell := level.IsImbalance(cfg.ImbalanceRatio)
		if isBuy {
			currentBuyImb++
		}
		if isSell {
			currentSellImb++
		}
	}

	// Detect bullish flip (was sell imbalances, now buy imbalances)
	if sellImbalances >= cfg.MinImbalancesTrend && // Trend had sell imbalances
		currentBuyImb >= cfg.MinFlipImbalances { // Now buy imbalances appear

		strength := calculateImbalanceFlipStrength(sellImbalances, currentBuyImb, cfg.MinImbalancesTrend, cfg.MinFlipImbalances)

		return &Signal{
			Direction:   DirectionLong,
			Algorithm:   AlgoImbalanceFlip,
			Strength:    strength,
			Weight:      cfg.Weight,
			Description: fmt.Sprintf("Bullish imbalance flip: %d sell→%d buy imbalances", sellImbalances, currentBuyImb),
			Timestamp:   current.Timestamp,
		}
	}

	// Detect bearish flip (was buy imbalances, now sell imbalances)
	if buyImbalances >= cfg.MinImbalancesTrend && // Trend had buy imbalances
		currentSellImb >= cfg.MinFlipImbalances { // Now sell imbalances appear

		strength := calculateImbalanceFlipStrength(buyImbalances, currentSellImb, cfg.MinImbalancesTrend, cfg.MinFlipImbalances)

		return &Signal{
			Direction:   DirectionShort,
			Algorithm:   AlgoImbalanceFlip,
			Strength:    strength,
			Weight:      cfg.Weight,
			Description: fmt.Sprintf("Bearish imbalance flip: %d buy→%d sell imbalances", buyImbalances, currentSellImb),
			Timestamp:   current.Timestamp,
		}
	}

	return nil
}

func calculateImbalanceFlipStrength(trendImbalances, flipImbalances, minTrend, minFlip int) float64 {
	// More imbalances = stronger signal
	trendStrength := float64(trendImbalances-minTrend) / float64(minTrend*2)
	flipStrength := float64(flipImbalances-minFlip) / float64(minFlip*2)

	strength := (trendStrength + flipStrength) / 2
	if strength > 1 {
		strength = 1
	}
	if strength < 0.1 {
		strength = 0.1
	}

	return strength
}

// DetectVolumeSpikeNoProgress detects volume spike with no price progress.
// When there's a huge volume spike but price barely moves, it indicates absorption.
//
// Pattern:
//   - Huge volume (2x+ average)
//   - Small candle body
//   - Price doesn't progress
//   - Reversal imminent
func DetectVolumeSpikeNoProgress(candles []FootprintCandle, atr float64, cfg VolumeSpikeNoProgressConfig) *Signal {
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
	var direction Direction
	var desc string

	// If delta positive but small/bearish candle = bearish reversal
	// If delta negative but small/bullish candle = bullish reversal
	if current.Delta > 0 && (current.IsBearish() || current.BodyRatio() < 0.3) {
		direction = DirectionShort
		desc = fmt.Sprintf("Bearish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100)
	} else if current.Delta < 0 && (current.IsBullish() || current.BodyRatio() < 0.3) {
		direction = DirectionLong
		desc = fmt.Sprintf("Bullish vol spike no progress: %.1fx vol, body=%.1f%% ATR", currentVolume/avgVolume, (bodySize/atr)*100)
	} else {
		return nil // No clear signal
	}

	strength := calculateVolSpikeStrength(currentVolume, avgVolume, cfg.VolumeSpikeMult, bodySize, atr, cfg.MaxBodyATRRatio)

	return &Signal{
		Direction:   direction,
		Algorithm:   AlgoVolumeSpikeNoProgress,
		Strength:    strength,
		Weight:      cfg.Weight,
		Description: desc,
		Timestamp:   current.Timestamp,
	}
}

func calculateVolSpikeStrength(volume, avgVolume, volMult, bodySize, atr, maxBodyRatio float64) float64 {
	// Volume intensity (higher = stronger)
	volStrength := (volume/avgVolume - volMult) / volMult
	if volStrength > 1 {
		volStrength = 1
	}

	// Body smallness (smaller = stronger)
	bodyStrength := 1 - (bodySize / (atr * maxBodyRatio))
	if bodyStrength < 0 {
		bodyStrength = 0
	}

	strength := (volStrength + bodyStrength) / 2
	if strength < 0.1 {
		strength = 0.1
	}

	return strength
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
func DetectStackedImbalanceFailure(candles []FootprintCandle, atr float64, cfg StackedImbalanceFailureConfig) *Signal {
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
		strength := calculateStackedFailureStrength(priceMove, atr, cfg.FailureATRMult)

		return &Signal{
			Direction:   DirectionLong,
			Algorithm:   AlgoStackedImbalanceFailure,
			Strength:    strength,
			Weight:      cfg.Weight,
			Description: fmt.Sprintf("Bullish stacked imbalance failure: sellers trapped, price +%.2f", priceMove),
			Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp, // Use latest confirmation candle
		}
	}

	// Detect bearish failure (stacked buy imbalances but price went down)
	if stackedBuy && priceMove < -atr*cfg.FailureATRMult {
		strength := calculateStackedFailureStrength(-priceMove, atr, cfg.FailureATRMult)

		return &Signal{
			Direction:   DirectionShort,
			Algorithm:   AlgoStackedImbalanceFailure,
			Strength:    strength,
			Weight:      cfg.Weight,
			Description: fmt.Sprintf("Bearish stacked imbalance failure: buyers trapped, price %.2f", priceMove),
			Timestamp:   confirmationCandles[len(confirmationCandles)-1].Timestamp, // Use latest confirmation candle
		}
	}

	return nil
}

func findStackedImbalances(candle FootprintCandle, ratio float64, minLevels int) (stackedBuy, stackedSell bool) {
	if len(candle.Levels) < minLevels {
		return false, false
	}

	// Sort levels by price
	levels := make([]PriceLevel, len(candle.Levels))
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

func calculateStackedFailureStrength(priceMove, atr, failureMult float64) float64 {
	// Larger price move = stronger failure signal
	strength := (priceMove - atr*failureMult) / (atr * failureMult)
	if strength > 1 {
		strength = 1
	}
	if strength < 0.1 {
		strength = 0.1
	}
	return strength
}
