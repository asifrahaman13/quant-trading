package core

import (
	"math"
	"time"
)

// PatternType represents the type of trading pattern.
type PatternType string

const (
	PatternSwingPoint     PatternType = "swing_point"
	PatternBreakoutCandle PatternType = "breakout_candle"
	PatternDisplacement   PatternType = "displacement"
	PatternSMCBlindLimit  PatternType = "smc_blind_limit"
)

// TradeDirection represents trade direction.
type TradeDirection string

const (
	DirectionLong  TradeDirection = "long"
	DirectionShort TradeDirection = "short"
)

// PatternResult holds the result of pattern detection.
type PatternResult struct {
	Direction      TradeDirection
	PatternType    PatternType
	PatternSLPrice float64
	PatternCandle  *Candle
	SwingCandle    *Candle
}

// PatternConfig holds configuration for pattern detection.
type PatternConfig struct {
	// Swing Point
	SwingPointEnabled             bool
	StrongWickRatio               float64
	WickRespectCandles            int
	WickRespectRatio              float64
	WickRespectRatioAfter         float64
	WickRespectTolerance          float64
	ZoneBreakoutConfirmationEnabled bool
	PatternDetectionLookback      int
	SwingPointConfirmationCandles int

	// Breakout Candle
	BreakoutCandleEnabled         bool
	BreakoutCandleScanCandles     int
	BreakoutCandleATRPeriod       int
	BreakoutCandleATRMultiplier   float64
	BreakoutCandleMinBodyRatio    float64
	BreakoutCandleRespectCandles  int
	BreakoutBodyInvalidationPct   float64

	// Displacement Entry
	DisplacementEntryEnabled      bool
	DisplacementLookbackCandles   int
	// Require the breakout/displacement candle to be at least N candles behind the
	// signal (forming) candle. 0 disables the filter.
	DisplacementMinCandlesAway    int
	DisplacementMaxWickPct        float64
	DisplacementATRPeriod         int
	DisplacementATRMultiplier     float64
	DisplacementRejectionEnabled  bool
	DisplacementRejectionPct      float64
	DisplacementSignalMinWickPct  float64
	DisplacementZonePenetrationPct float64
	// If enabled, require BOTH:
	// - breakout/displacement candle, and
	// - signal (forming) candle
	// to touch (overlap) the current liquidation zone [poiLow, poiHigh].
	DisplacementRequireLiquidationZoneTouch bool

	// SMC Blind Limit Entry
	SMCBlindLimitEnabled        bool
	SMCBlindLimitMaxDistancePct float64

	// Optional debug hook (for detailed Service C logs).
	// When set, core pattern detection can emit reason-level debug info
	// (e.g., why a breakout candle was invalidated).
	DebugLog func(msg string, fields map[string]any)
}

// DefaultPatternConfig returns the default pattern configuration.
func DefaultPatternConfig() PatternConfig {
	return PatternConfig{
		SwingPointEnabled:              true,
		StrongWickRatio:                0.3,
		WickRespectCandles:             10,
		WickRespectRatio:               0.5,
		WickRespectRatioAfter:          0.5,
		WickRespectTolerance:           0.002,
		ZoneBreakoutConfirmationEnabled: true,
		PatternDetectionLookback:       3,
		SwingPointConfirmationCandles:  0,

		BreakoutCandleEnabled:         false,
		BreakoutCandleScanCandles:     2,
		BreakoutCandleATRPeriod:       14,
		BreakoutCandleATRMultiplier:   0.3,
		BreakoutCandleMinBodyRatio:    0.2,
		BreakoutCandleRespectCandles:  5,
		BreakoutBodyInvalidationPct:   0.50,

		DisplacementEntryEnabled:       false,
		DisplacementLookbackCandles:    20,
		DisplacementMinCandlesAway:     0,
		DisplacementMaxWickPct:         0.20,
		DisplacementATRPeriod:          14,
		DisplacementATRMultiplier:      2.0,
		DisplacementRejectionEnabled:   false,
		DisplacementRejectionPct:       0.50,
		DisplacementSignalMinWickPct:   0.30,
		DisplacementZonePenetrationPct: 0.50,
		DisplacementRequireLiquidationZoneTouch: false,
		SMCBlindLimitEnabled:                    false,
		SMCBlindLimitMaxDistancePct:             1.0,
		DebugLog:                                nil,
	}
}

func debug(cfg PatternConfig, msg string, fields map[string]any) {
	if cfg.DebugLog == nil {
		return
	}
	cfg.DebugLog(msg, fields)
}

// DetectSwingPointPattern detects swing point patterns within a POI zone.
func DetectSwingPointPattern(
	candles CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	cfg PatternConfig,
) *PatternResult {
	if len(candles) < 8 || !cfg.SwingPointEnabled {
		debug(cfg, "SwingPoint skipped: disabled or insufficient candles", map[string]any{
			"enabled": cfg.SwingPointEnabled,
			"candles": len(candles),
		})
		return nil
	}

	// Get lookback candles (excluding last 2)
	lookbackStart := len(candles) - cfg.PatternDetectionLookback - 1
	if lookbackStart < 0 {
		lookbackStart = 0
	}
	lookbackEnd := len(candles) - 2

	for i := lookbackStart; i < lookbackEnd; i++ {
		candleA := &candles[i]

		// Check if candle touches zone
		candleInZone := (poiLow <= candleA.Low && candleA.Low <= poiHigh) ||
			(poiLow <= candleA.High && candleA.High <= poiHigh) ||
			(candleA.Low <= poiLow && candleA.High >= poiHigh)

		if !candleInZone {
			continue
		}

		debug(cfg, "SwingPoint candidate in zone", map[string]any{
			"candidate_idx": i,
			"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
			"dir":           direction,
			"poi_low":       poiLow,
			"poi_high":      poiHigh,
			"cand_low":      candleA.Low,
			"cand_high":     candleA.High,
			"cand_open":     candleA.Open,
			"cand_close":    candleA.Close,
		})

		var result *PatternResult
		if direction == "bullish" {
			result = checkBullishSwingPoint(candles, candleA, i, poiLow, poiHigh, cfg)
		} else if direction == "bearish" {
			result = checkBearishSwingPoint(candles, candleA, i, poiLow, poiHigh, cfg)
		}

		if result != nil {
			debug(cfg, "SwingPoint accepted", map[string]any{
				"candidate_idx": i,
				"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
			})
			return result
		}
	}

	debug(cfg, "SwingPoint: no valid pattern in lookback", map[string]any{
		"dir":          direction,
		"lookback_n":   cfg.PatternDetectionLookback,
		"candles":      len(candles),
		"poi_low":      poiLow,
		"poi_high":     poiHigh,
		"lookbackStart": lookbackStart,
		"lookbackEnd":   lookbackEnd,
	})
	return nil
}

func checkBullishSwingPoint(
	candles CandleSlice,
	candleA *Candle,
	candleAIdx int,
	poiLow, poiHigh float64,
	cfg PatternConfig,
) *PatternResult {
	candleRange := candleA.High - candleA.Low
	if candleRange == 0 {
		debug(cfg, "SwingPoint rejected: zero range (bullish)", map[string]any{
			"candidate_idx": candleAIdx,
			"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
		})
		return nil
	}

	// Step 1a: Strong wick validation
	lowerWick := candleA.BodyLow() - candleA.Low
	lowerWickRatio := lowerWick / candleRange

	if lowerWickRatio < cfg.StrongWickRatio {
		debug(cfg, "SwingPoint rejected: weak lower wick (bullish)", map[string]any{
			"candidate_idx": candleAIdx,
			"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
			"wick_ratio":    lowerWickRatio,
			"min_required":  cfg.StrongWickRatio,
		})
		return nil
	}

	// Step 1b: Zone overlap
	if !(candleA.Low <= poiHigh && candleA.High >= poiLow) {
		debug(cfg, "SwingPoint rejected: no zone overlap (bullish)", map[string]any{
			"candidate_idx": candleAIdx,
			"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
			"poi_low":       poiLow,
			"poi_high":      poiHigh,
			"cand_low":      candleA.Low,
			"cand_high":     candleA.High,
		})
		return nil
	}

	// Step 2: Previous candles respect
	wickRespectLevelPrev := candleA.Low + (lowerWick * cfg.WickRespectRatio)
	effectiveLevelPrev := wickRespectLevelPrev * (1 - cfg.WickRespectTolerance)

	lookbackStart := candleAIdx - cfg.WickRespectCandles
	if lookbackStart < 0 {
		lookbackStart = 0
	}

	for checkIdx := lookbackStart; checkIdx < candleAIdx; checkIdx++ {
		if candles[checkIdx].Low < effectiveLevelPrev {
			debug(cfg, "SwingPoint rejected: prior candle breached respect (bullish)", map[string]any{
				"candidate_idx":      candleAIdx,
				"candidate_ts":       candleA.Timestamp.Format(time.RFC3339),
				"prior_idx":          checkIdx,
				"prior_ts":           candles[checkIdx].Timestamp.Format(time.RFC3339),
				"prior_low":          candles[checkIdx].Low,
				"effective_level_prev": effectiveLevelPrev,
			})
			return nil
		}
	}

	// Step 3: Failed auction - subsequent candles respect
	wickRespectLevelAfter := candleA.Low + (lowerWick * cfg.WickRespectRatioAfter)
	effectiveLevelAfter := wickRespectLevelAfter * (1 - cfg.WickRespectTolerance)
	for checkIdx := candleAIdx + 1; checkIdx < len(candles); checkIdx++ {
		if candles[checkIdx].Low < effectiveLevelAfter {
			debug(cfg, "SwingPoint rejected: subsequent candle breached respect (bullish)", map[string]any{
				"candidate_idx":       candleAIdx,
				"candidate_ts":        candleA.Timestamp.Format(time.RFC3339),
				"after_idx":           checkIdx,
				"after_ts":            candles[checkIdx].Timestamp.Format(time.RFC3339),
				"after_low":           candles[checkIdx].Low,
				"effective_level_after": effectiveLevelAfter,
			})
			return nil
		}
	}

	// Step 3b: Additional confirmation within next P candles after Candle A
	if cfg.SwingPointConfirmationCandles > 0 {
		endIdx := candleAIdx + cfg.SwingPointConfirmationCandles
		if endIdx > len(candles)-1 {
			endIdx = len(candles) - 1
		}
		confirmed := false
		for checkIdx := candleAIdx + 1; checkIdx <= endIdx; checkIdx++ {
			if candles[checkIdx].Close > candleA.High {
				confirmed = true
				break
			}
		}
		if !confirmed {
			debug(cfg, "SwingPoint rejected: missing P-candle confirmation (bullish)", map[string]any{
				"candidate_idx": candleAIdx,
				"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
				"p":             cfg.SwingPointConfirmationCandles,
				"need_close_gt": candleA.High,
			})
			return nil
		}
	}

	// Step 4: Zone breakout confirmation
	latestCandle := &candles[len(candles)-1]
	if cfg.ZoneBreakoutConfirmationEnabled {
		if latestCandle.Close <= poiHigh {
			debug(cfg, "SwingPoint rejected: zone breakout confirmation failed (bullish)", map[string]any{
				"candidate_idx": candleAIdx,
				"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
				"latest_ts":     latestCandle.Timestamp.Format(time.RFC3339),
				"latest_close":  latestCandle.Close,
				"poi_high":      poiHigh,
			})
			return nil
		}
	}

	return &PatternResult{
		Direction:      DirectionLong,
		PatternType:    PatternSwingPoint,
		PatternSLPrice: candleA.Low,
		SwingCandle:    candleA,
		PatternCandle:  latestCandle,
	}
}

func checkBearishSwingPoint(
	candles CandleSlice,
	candleA *Candle,
	candleAIdx int,
	poiLow, poiHigh float64,
	cfg PatternConfig,
) *PatternResult {
	candleRange := candleA.High - candleA.Low
	if candleRange == 0 {
		debug(cfg, "SwingPoint rejected: zero range (bearish)", map[string]any{
			"candidate_idx": candleAIdx,
			"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
		})
		return nil
	}

	// Step 1a: Strong wick validation
	upperWick := candleA.High - candleA.BodyHigh()
	upperWickRatio := upperWick / candleRange

	if upperWickRatio < cfg.StrongWickRatio {
		debug(cfg, "SwingPoint rejected: weak upper wick (bearish)", map[string]any{
			"candidate_idx": candleAIdx,
			"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
			"wick_ratio":    upperWickRatio,
			"min_required":  cfg.StrongWickRatio,
		})
		return nil
	}

	// Step 1b: Zone overlap
	if !(candleA.Low <= poiHigh && candleA.High >= poiLow) {
		debug(cfg, "SwingPoint rejected: no zone overlap (bearish)", map[string]any{
			"candidate_idx": candleAIdx,
			"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
			"poi_low":       poiLow,
			"poi_high":      poiHigh,
			"cand_low":      candleA.Low,
			"cand_high":     candleA.High,
		})
		return nil
	}

	// Step 2: Previous candles respect
	wickRespectLevelPrev := candleA.High - (upperWick * cfg.WickRespectRatio)
	effectiveLevelPrev := wickRespectLevelPrev * (1 + cfg.WickRespectTolerance)

	lookbackStart := candleAIdx - cfg.WickRespectCandles
	if lookbackStart < 0 {
		lookbackStart = 0
	}

	for checkIdx := lookbackStart; checkIdx < candleAIdx; checkIdx++ {
		if candles[checkIdx].High > effectiveLevelPrev {
			debug(cfg, "SwingPoint rejected: prior candle breached respect (bearish)", map[string]any{
				"candidate_idx":      candleAIdx,
				"candidate_ts":       candleA.Timestamp.Format(time.RFC3339),
				"prior_idx":          checkIdx,
				"prior_ts":           candles[checkIdx].Timestamp.Format(time.RFC3339),
				"prior_high":         candles[checkIdx].High,
				"effective_level_prev": effectiveLevelPrev,
			})
			return nil
		}
	}

	// Step 3: Failed auction - subsequent candles respect
	wickRespectLevelAfter := candleA.High - (upperWick * cfg.WickRespectRatioAfter)
	effectiveLevelAfter := wickRespectLevelAfter * (1 + cfg.WickRespectTolerance)
	for checkIdx := candleAIdx + 1; checkIdx < len(candles); checkIdx++ {
		if candles[checkIdx].High > effectiveLevelAfter {
			debug(cfg, "SwingPoint rejected: subsequent candle breached respect (bearish)", map[string]any{
				"candidate_idx":       candleAIdx,
				"candidate_ts":        candleA.Timestamp.Format(time.RFC3339),
				"after_idx":           checkIdx,
				"after_ts":            candles[checkIdx].Timestamp.Format(time.RFC3339),
				"after_high":          candles[checkIdx].High,
				"effective_level_after": effectiveLevelAfter,
			})
			return nil
		}
	}

	// Step 3b: Additional confirmation within next P candles after Candle A
	if cfg.SwingPointConfirmationCandles > 0 {
		endIdx := candleAIdx + cfg.SwingPointConfirmationCandles
		if endIdx > len(candles)-1 {
			endIdx = len(candles) - 1
		}
		confirmed := false
		for checkIdx := candleAIdx + 1; checkIdx <= endIdx; checkIdx++ {
			if candles[checkIdx].Close < candleA.Low {
				confirmed = true
				break
			}
		}
		if !confirmed {
			debug(cfg, "SwingPoint rejected: missing P-candle confirmation (bearish)", map[string]any{
				"candidate_idx": candleAIdx,
				"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
				"p":             cfg.SwingPointConfirmationCandles,
				"need_close_lt": candleA.Low,
			})
			return nil
		}
	}

	// Step 4: Zone breakout confirmation
	latestCandle := &candles[len(candles)-1]
	if cfg.ZoneBreakoutConfirmationEnabled {
		if latestCandle.Close >= poiLow {
			debug(cfg, "SwingPoint rejected: zone breakout confirmation failed (bearish)", map[string]any{
				"candidate_idx": candleAIdx,
				"candidate_ts":  candleA.Timestamp.Format(time.RFC3339),
				"latest_ts":     latestCandle.Timestamp.Format(time.RFC3339),
				"latest_close":  latestCandle.Close,
				"poi_low":       poiLow,
			})
			return nil
		}
	}

	return &PatternResult{
		Direction:      DirectionShort,
		PatternType:    PatternSwingPoint,
		PatternSLPrice: candleA.High,
		SwingCandle:    candleA,
		PatternCandle:  latestCandle,
	}
}

// DetectBreakoutCandlePattern detects breakout candle patterns.
func DetectBreakoutCandlePattern(
	candles CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	cfg PatternConfig,
) *PatternResult {
	if !cfg.BreakoutCandleEnabled || len(candles) < 3 {
		return nil
	}

	closedCandles := candles[:len(candles)-1]
	if len(closedCandles) < 1 {
		return nil
	}

	scanN := cfg.BreakoutCandleScanCandles
	if scanN > len(closedCandles) {
		scanN = len(closedCandles)
	}

	startIdx := len(closedCandles) - scanN

	for i := len(closedCandles) - 1; i >= startIdx; i-- {
		candle := &closedCandles[i]
		result := checkBreakoutCandle(closedCandles, candle, i, direction, poiLow, poiHigh, cfg)
		if result != nil {
			return result
		}
	}

	return nil
}

func checkBreakoutCandle(
	closedCandles CandleSlice,
	candle *Candle,
	candleIdx int,
	direction string,
	poiLow, poiHigh float64,
	cfg PatternConfig,
) *PatternResult {
	candleRange := candle.Range()
	body := candle.BodySize()

	if candleRange <= 0 {
		return nil
	}

	// Validate ATR strength
	atr := CalculateATRSingle(closedCandles, cfg.BreakoutCandleATRPeriod)
	minRangeRequired := atr * cfg.BreakoutCandleATRMultiplier

	if atr > 0 && candleRange < minRangeRequired {
		return nil
	}

	// Validate body ratio
	bodyRatio := body / candleRange
	if bodyRatio < cfg.BreakoutCandleMinBodyRatio {
		return nil
	}

	// Validate respect filter
	if !validateBreakoutRespect(closedCandles, candleIdx, candle.Close, direction, cfg) {
		return nil
	}

	// Validate zone touch
	if !(candle.Low <= poiHigh && candle.High >= poiLow) {
		return nil
	}

	// Invalidate breakout if a subsequent candle retraces into the *unvisited* body zone
	if !validateBreakoutUnvisitedBodyNotInvalidated(closedCandles, candleIdx, direction, cfg) {
		return nil
	}

	// Get previous candle for SL
	if candleIdx <= 0 {
		return nil
	}
	prevCandle := &closedCandles[candleIdx-1]

	isBullish := candle.Close > candle.Open
	isBearish := candle.Close < candle.Open

	// Check for bearish breakout
	if direction == "bearish" && isBearish && candle.Close < poiLow {
		return &PatternResult{
			Direction:      DirectionShort,
			PatternType:    PatternBreakoutCandle,
			PatternSLPrice: prevCandle.High,
			PatternCandle:  candle,
		}
	}

	// Check for bullish breakout
	if direction == "bullish" && isBullish && candle.Close > poiHigh {
		return &PatternResult{
			Direction:      DirectionLong,
			PatternType:    PatternBreakoutCandle,
			PatternSLPrice: prevCandle.Low,
			PatternCandle:  candle,
		}
	}

	return nil
}

func validateBreakoutUnvisitedBodyNotInvalidated(
	closedCandles CandleSlice,
	breakoutIdx int,
	direction string,
	cfg PatternConfig,
) bool {
	invPct := cfg.BreakoutBodyInvalidationPct
	if invPct <= 0 {
		return true
	}
	if breakoutIdx+1 >= len(closedCandles) {
		return true // no next candle to cut the zone
	}

	breakout := &closedCandles[breakoutIdx]
	bodyTop := math.Max(breakout.Open, breakout.Close)
	bodyBottom := math.Min(breakout.Open, breakout.Close)

	next := &closedCandles[breakoutIdx+1]
	nextHigh := next.High
	nextLow := next.Low

	if direction == "bullish" {
		zoneBottom := bodyBottom
		zoneTop := math.Min(bodyTop, nextLow)
		zoneSize := zoneTop - zoneBottom
		if zoneSize <= 0 {
			debug(cfg, "Breakout invalidated: no unvisited body zone (bullish)", map[string]any{
				"breakout_idx": breakoutIdx,
				"breakout_ts":  breakout.Timestamp.Format(time.RFC3339),
				"body_bottom":  zoneBottom,
				"body_top":     bodyTop,
				"next_low":     nextLow,
			})
			return false
		}
		invalidateLevel := zoneTop - (zoneSize * invPct)
		for i := breakoutIdx + 1; i < len(closedCandles); i++ {
			if closedCandles[i].Low <= invalidateLevel {
				debug(cfg, "Breakout invalidated: retraced into unvisited body (bullish)", map[string]any{
					"breakout_idx":     breakoutIdx,
					"breakout_ts":      breakout.Timestamp.Format(time.RFC3339),
					"next_ts":          next.Timestamp.Format(time.RFC3339),
					"zone_bottom":      zoneBottom,
					"zone_top":         zoneTop,
					"invalidate_pct":   invPct,
					"invalidate_level": invalidateLevel,
					"violator_idx":     i,
					"violator_ts":      closedCandles[i].Timestamp.Format(time.RFC3339),
					"violator_low":     closedCandles[i].Low,
				})
				return false
			}
		}
		return true
	}

	if direction == "bearish" {
		zoneTop := bodyTop
		zoneBottom := math.Max(bodyBottom, nextHigh)
		zoneSize := zoneTop - zoneBottom
		if zoneSize <= 0 {
			debug(cfg, "Breakout invalidated: no unvisited body zone (bearish)", map[string]any{
				"breakout_idx": breakoutIdx,
				"breakout_ts":  breakout.Timestamp.Format(time.RFC3339),
				"body_top":     zoneTop,
				"body_bottom":  bodyBottom,
				"next_high":    nextHigh,
			})
			return false
		}
		invalidateLevel := zoneBottom + (zoneSize * invPct)
		for i := breakoutIdx + 1; i < len(closedCandles); i++ {
			if closedCandles[i].High >= invalidateLevel {
				debug(cfg, "Breakout invalidated: retraced into unvisited body (bearish)", map[string]any{
					"breakout_idx":     breakoutIdx,
					"breakout_ts":      breakout.Timestamp.Format(time.RFC3339),
					"next_ts":          next.Timestamp.Format(time.RFC3339),
					"zone_bottom":      zoneBottom,
					"zone_top":         zoneTop,
					"invalidate_pct":   invPct,
					"invalidate_level": invalidateLevel,
					"violator_idx":     i,
					"violator_ts":      closedCandles[i].Timestamp.Format(time.RFC3339),
					"violator_high":    closedCandles[i].High,
				})
				return false
			}
		}
		return true
	}

	return true
}

func validateBreakoutRespect(
	closedCandles CandleSlice,
	candleIdx int,
	candleClose float64,
	direction string,
	cfg PatternConfig,
) bool {
	respectN := cfg.BreakoutCandleRespectCandles
	if respectN <= 0 || candleIdx < respectN {
		return candleIdx >= respectN
	}

	priorStart := candleIdx - respectN

	for i := priorStart; i < candleIdx; i++ {
		if direction == "bullish" && closedCandles[i].High >= candleClose {
			debug(cfg, "Breakout rejected: respect filter failed (bullish)", map[string]any{
				"breakout_idx":  candleIdx,
				"breakout_ts":   closedCandles[candleIdx].Timestamp.Format(time.RFC3339),
				"respect_n":     respectN,
				"prior_idx":     i,
				"prior_ts":      closedCandles[i].Timestamp.Format(time.RFC3339),
				"prior_high":    closedCandles[i].High,
				"breakout_close": candleClose,
			})
			return false
		}
		if direction == "bearish" && closedCandles[i].Low <= candleClose {
			debug(cfg, "Breakout rejected: respect filter failed (bearish)", map[string]any{
				"breakout_idx":  candleIdx,
				"breakout_ts":   closedCandles[candleIdx].Timestamp.Format(time.RFC3339),
				"respect_n":     respectN,
				"prior_idx":     i,
				"prior_ts":      closedCandles[i].Timestamp.Format(time.RFC3339),
				"prior_low":     closedCandles[i].Low,
				"breakout_close": candleClose,
			})
			return false
		}
	}

	return true
}

// DetectDisplacementEntry detects displacement entry patterns.
func DetectDisplacementEntry(
	candles CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	cfg PatternConfig,
) *PatternResult {
	// Uses the forming candle (-1) as the signal candle.
	if !cfg.DisplacementEntryEnabled || len(candles) < 4 {
		return nil
	}

	// NEW:
	// - Breakout/displacement candle is searched in older CLOSED candles (excluding -2)
	// - Execution zone is the candle immediately BEFORE the breakout candle
	candidates := findDisplacementBreakoutCandidates(candles, direction, cfg)
	if len(candidates) == 0 {
		debug(cfg, "Displacement skipped: no breakout candidates", map[string]any{
			"dir":     direction,
			"candles": len(candles),
		})
		return nil
	}

	// Signal candle is the forming candle (-1).
	signalCandle := &candles[len(candles)-1]
	signalHigh := signalCandle.High
	signalLow := signalCandle.Low
	signalOpen := signalCandle.Open
	signalClose := signalCandle.Close

	signalRange := signalHigh - signalLow
	if signalRange <= 0 {
		return nil
	}

	signalUpperWick := signalHigh - math.Max(signalOpen, signalClose)
	signalLowerWick := math.Min(signalOpen, signalClose) - signalLow
	minWickRequired := signalRange * cfg.DisplacementSignalMinWickPct

	// Check each candidate execution-zone for entry
	for _, c := range candidates {
		zoneTop := c.zoneHigh
		zoneBottom := c.zoneLow

		// Optional: require BOTH breakout/displacement candle and signal candle to
		// touch (overlap) the liquidation zone bounds.
		if cfg.DisplacementRequireLiquidationZoneTouch && poiHigh > poiLow {
			// Definition: "touch" based on RANGE overlap (high/low), i.e. any intersection
			// with the liquidation zone bounds [poiLow, poiHigh].
			breakoutTouches := c.breakout.High >= poiLow && c.breakout.Low <= poiHigh
			signalTouches := signalHigh >= poiLow && signalLow <= poiHigh
			if !breakoutTouches || !signalTouches {
				debug(cfg, "Displacement rejected: breakout/signal not in liquidation zone", map[string]any{
					"poi_low":         poiLow,
					"poi_high":        poiHigh,
					"breakout_ts":     c.breakout.Timestamp.Format(time.RFC3339),
					"breakout_high":   c.breakout.High,
					"breakout_low":    c.breakout.Low,
					"signal_ts":       signalCandle.Timestamp.Format(time.RFC3339),
					"signal_high":     signalHigh,
					"signal_low":      signalLow,
					"breakout_touches": breakoutTouches,
					"signal_touches":   signalTouches,
				})
				continue
			}
		}

		// Require signal candle to overlap the execution zone.
		if !(signalHigh >= zoneBottom && signalLow <= zoneTop) {
			debug(cfg, "Displacement rejected: signal does not overlap exec-zone", map[string]any{
				"signal_ts":  signalCandle.Timestamp.Format(time.RFC3339),
				"signal_high": signalHigh,
				"signal_low":  signalLow,
				"zone_low":    zoneBottom,
				"zone_high":   zoneTop,
				"breakout_ts": c.breakout.Timestamp.Format(time.RFC3339),
				"zone_ts":     c.zoneCandle.Timestamp.Format(time.RFC3339),
			})
			continue
		}

		// Optional: require the signal candle to penetrate into the execution-zone candle
		// by at least N% of that candle's range (legacy setting).
		//
		// Interpretation:
		// - Bullish: signal wick must push DOWN into zone by pct (lower prices)
		// - Bearish: signal wick must push UP into zone by pct (higher prices)
		penPct := cfg.DisplacementZonePenetrationPct
		if penPct > 0 {
			// Clamp to [0,1] to avoid accidental misconfig (e.g. 10 instead of 0.10).
			if penPct > 1 {
				penPct = 1
			}
			zoneRange := zoneTop - zoneBottom
			if zoneRange > 0 {
				need := zoneRange * penPct
				if direction == "bullish" {
					requiredLow := zoneTop - need
					if signalLow > requiredLow {
						debug(cfg, "Displacement rejected: insufficient zone penetration (bullish)", map[string]any{
							"signal_ts":      signalCandle.Timestamp.Format(time.RFC3339),
							"signal_low":     signalLow,
							"zone_low":       zoneBottom,
							"zone_high":      zoneTop,
							"penetration_pct": cfg.DisplacementZonePenetrationPct,
							"required_low":   requiredLow,
							"breakout_ts":    c.breakout.Timestamp.Format(time.RFC3339),
							"exec_zone_ts":   c.zoneCandle.Timestamp.Format(time.RFC3339),
						})
						continue
					}
				}
				if direction == "bearish" {
					requiredHigh := zoneBottom + need
					if signalHigh < requiredHigh {
						debug(cfg, "Displacement rejected: insufficient zone penetration (bearish)", map[string]any{
							"signal_ts":       signalCandle.Timestamp.Format(time.RFC3339),
							"signal_high":     signalHigh,
							"zone_low":        zoneBottom,
							"zone_high":       zoneTop,
							"penetration_pct": cfg.DisplacementZonePenetrationPct,
							"required_high":   requiredHigh,
							"breakout_ts":     c.breakout.Timestamp.Format(time.RFC3339),
							"exec_zone_ts":    c.zoneCandle.Timestamp.Format(time.RFC3339),
						})
						continue
					}
				}
			}
		}

		if direction == "bearish" && c.isBearish {
			// 1) Strong upper wick (same config as before)
			if signalUpperWick < minWickRequired {
				debug(cfg, "Displacement rejected: weak upper wick (bearish)", map[string]any{
					"signal_ts":        signalCandle.Timestamp.Format(time.RFC3339),
					"upper_wick":       signalUpperWick,
					"min_required":     minWickRequired,
					"min_wick_pct":     cfg.DisplacementSignalMinWickPct,
					"signal_range":     signalRange,
					"zone_low":         zoneBottom,
					"zone_high":        zoneTop,
					"breakout_ts":      c.breakout.Timestamp.Format(time.RFC3339),
					"exec_zone_ts":     c.zoneCandle.Timestamp.Format(time.RFC3339),
				})
				continue
			}
			// 2) Close below the TOP of the execution zone
			if signalClose < zoneTop {
				return &PatternResult{
					Direction:      DirectionShort,
					PatternType:    PatternDisplacement,
					// SL anchor: execution-zone candle (candle before breakout).
					// This keeps SL placement consistent for both MARKET and LIMIT entries.
					PatternSLPrice: c.zoneCandle.High,
					PatternCandle:  signalCandle,
					// swing_candle used for limit-entry calculation (NEW: execution-zone candle).
					SwingCandle: c.zoneCandle,
				}
			}
			debug(cfg, "Displacement rejected: close not below zone top (bearish)", map[string]any{
				"signal_ts":    signalCandle.Timestamp.Format(time.RFC3339),
				"signal_close": signalClose,
				"zone_top":     zoneTop,
			})
		}

		if direction == "bullish" && !c.isBearish {
			// 1) Strong lower wick (same config as before)
			if signalLowerWick < minWickRequired {
				debug(cfg, "Displacement rejected: weak lower wick (bullish)", map[string]any{
					"signal_ts":        signalCandle.Timestamp.Format(time.RFC3339),
					"lower_wick":       signalLowerWick,
					"min_required":     minWickRequired,
					"min_wick_pct":     cfg.DisplacementSignalMinWickPct,
					"signal_range":     signalRange,
					"zone_low":         zoneBottom,
					"zone_high":        zoneTop,
					"breakout_ts":      c.breakout.Timestamp.Format(time.RFC3339),
					"exec_zone_ts":     c.zoneCandle.Timestamp.Format(time.RFC3339),
				})
				continue
			}
			// 2) Close above the LOW of the execution zone
			if signalClose > zoneBottom {
				return &PatternResult{
					Direction:      DirectionLong,
					PatternType:    PatternDisplacement,
					// SL anchor: execution-zone candle (candle before breakout).
					// This keeps SL placement consistent for both MARKET and LIMIT entries.
					PatternSLPrice: c.zoneCandle.Low,
					PatternCandle:  signalCandle,
					SwingCandle:    c.zoneCandle,
				}
			}
			debug(cfg, "Displacement rejected: close not above zone low (bullish)", map[string]any{
				"signal_ts":    signalCandle.Timestamp.Format(time.RFC3339),
				"signal_close": signalClose,
				"zone_low":     zoneBottom,
			})
		}
	}

	debug(cfg, "Displacement: no valid entry after scanning candidates", map[string]any{
		"dir":            direction,
		"candidates":     len(candidates),
		"signal_ts":      signalCandle.Timestamp.Format(time.RFC3339),
		"signal_close":   signalClose,
		"signal_high":    signalHigh,
		"signal_low":     signalLow,
		"min_wick_pct":   cfg.DisplacementSignalMinWickPct,
		"min_wick_value": minWickRequired,
	})
	return nil
}

type displacementBreakoutCandidate struct {
	breakoutIdx int
	breakout    *Candle
	zoneCandle  *Candle
	zoneHigh    float64
	zoneLow     float64
	isBearish   bool
}

func findDisplacementBreakoutCandidates(candles CandleSlice, direction string, cfg PatternConfig) []displacementBreakoutCandidate {
	var result []displacementBreakoutCandidate

	if len(candles) < 3 {
		return result
	}

	closedCandles := candles[:len(candles)-1] // exclude forming
	lookback := cfg.DisplacementLookbackCandles
	if lookback > len(closedCandles)-2 {
		lookback = len(closedCandles) - 2
	}
	if lookback < 1 {
		return result
	}

	atr := CalculateATRSingle(closedCandles, cfg.DisplacementATRPeriod)
	minBodySize := atr * cfg.DisplacementATRMultiplier

	startIdx := len(closedCandles) - lookback - 1
	if startIdx < 0 {
		startIdx = 0
	}
	endIdx := len(closedCandles) - 1 // exclude -2 (last closed candle)

	// Debug counters so logs can show whether we truly scanned older candles.
	scanned := 0
	rejectRange := 0
	rejectDirection := 0
	rejectTooClose := 0
	rejectBody := 0
	rejectWick := 0
	rejectZoneInvalid := 0
	rejectExecZoneInvalidated := 0
	replacedConsecutive := 0

	// Need i-1 to exist for the execution zone candle.
	scanStart := maxInt(1, startIdx)
	for i := scanStart; i < endIdx; i++ {
		scanned++
		candle := &closedCandles[i]
		candleOpen := candle.Open
		candleClose := candle.Close
		candleHigh := candle.High
		candleLow := candle.Low
		candleRange := candleHigh - candleLow

		if candleRange <= 0 {
			rejectRange++
			continue
		}

		bodySize := math.Abs(candleClose - candleOpen)
		isBearish := candleClose < candleOpen
		isBullish := candleClose > candleOpen

		// Check direction matches market
		if direction == "bearish" && !isBearish {
			rejectDirection++
			continue
		}
		if direction == "bullish" && !isBullish {
			rejectDirection++
			continue
		}

		// Optional: require breakout/displacement candle to be at least N candles away
		// from the signal (forming) candle so we don't trade "too close" breakouts.
		if cfg.DisplacementMinCandlesAway > 0 {
			away := (len(candles) - 1) - i // distance from forming candle index
			if away < cfg.DisplacementMinCandlesAway {
				rejectTooClose++
				debug(cfg, "Displacement rejected: breakout too close to signal", map[string]any{
					"breakout_idx": i,
					"breakout_ts":  candle.Timestamp.Format(time.RFC3339),
					"away":         away,
					"min_away":     cfg.DisplacementMinCandlesAway,
				})
				continue
			}
		}

		// Check body size
		if bodySize < minBodySize {
			rejectBody++
			continue
		}

		// Check wick sizes
		var upperWick, lowerWick float64
		if isBearish {
			upperWick = candleHigh - candleOpen
			lowerWick = candleClose - candleLow
		} else {
			upperWick = candleHigh - candleClose
			lowerWick = candleOpen - candleLow
		}

		maxWickAllowed := candleRange * cfg.DisplacementMaxWickPct
		if upperWick > maxWickAllowed || lowerWick > maxWickAllowed {
			rejectWick++
			continue
		}

		// NEW: execution zone candle is the candle immediately before breakout (i-1).
		zoneCandle := &closedCandles[i-1]
		zoneTop := zoneCandle.High
		zoneBottom := zoneCandle.Low
		if zoneTop <= zoneBottom {
			rejectZoneInvalid++
			continue
		}

		// Optional: invalidate candidate if the execution-zone candle body was already
		// retraced/visited by subsequent candles beyond a configured threshold.
		if cfg.DisplacementRejectionEnabled && cfg.DisplacementRejectionPct > 0 {
			if !validateDisplacementExecutionZoneBodyNotInvalidated(closedCandles, i, zoneCandle, direction, cfg) {
				rejectExecZoneInvalidated++
				continue
			}
		}

		cand := displacementBreakoutCandidate{
			breakoutIdx: i,
			breakout:    candle,
			zoneCandle:  zoneCandle,
			zoneHigh:    zoneTop,
			zoneLow:     zoneBottom,
			isBearish:   isBearish,
		}

		// If multiple consecutive candles qualify as breakout/displacement candles,
		// keep ONLY the most recent one in that consecutive streak.
		//
		// Example: if indices (older->newer) ... i-2, i-1, i all qualify, we keep only i.
		if len(result) > 0 && result[len(result)-1].breakoutIdx == i-1 {
			result[len(result)-1] = cand
			replacedConsecutive++
			continue
		}
		result = append(result, cand)
	}

	// Summary: helps verify whether we actually scanned deeper than the most recent candles.
	debug(cfg, "Displacement breakout scan summary", map[string]any{
		"dir":                    direction,
		"candles_total":          len(candles),
		"closed_candles":         len(closedCandles),
		"lookback_cfg":           cfg.DisplacementLookbackCandles,
		"lookback_used":          lookback,
		"scan_start_idx":         scanStart,
		"scan_end_excl":          endIdx,
		"scanned":                scanned,
		"atr":                    atr,
		"min_body_size":          minBodySize,
		"min_away":               cfg.DisplacementMinCandlesAway,
		"max_wick_pct":           cfg.DisplacementMaxWickPct,
		"rejection_enabled":      cfg.DisplacementRejectionEnabled,
		"rejection_pct":          cfg.DisplacementRejectionPct,
		"reject_range":           rejectRange,
		"reject_direction":       rejectDirection,
		"reject_too_close":       rejectTooClose,
		"reject_body":            rejectBody,
		"reject_wick":            rejectWick,
		"reject_zone_invalid":    rejectZoneInvalid,
		"reject_zone_invalidated": rejectExecZoneInvalidated,
		"candidates":             len(result),
		"replaced_consecutive":   replacedConsecutive,
	})

	return result
}

func validateDisplacementExecutionZoneBodyNotInvalidated(
	closedCandles CandleSlice,
	breakoutIdx int,
	zoneCandle *Candle,
	direction string,
	cfg PatternConfig,
) bool {
	// Interpretation:
	// - execution zone is the candle BEFORE breakout (zoneCandle)
	// - invalidate if ANY subsequent candle after breakout has already cut into the
	//   zone candle BODY by more than displacement_rejection_pct.
	pct := cfg.DisplacementRejectionPct
	if pct <= 0 {
		return true
	}
	if breakoutIdx+1 >= len(closedCandles) {
		return true
	}
	if zoneCandle == nil {
		return true
	}

	bodyTop := math.Max(zoneCandle.Open, zoneCandle.Close)
	bodyBottom := math.Min(zoneCandle.Open, zoneCandle.Close)
	bodySize := bodyTop - bodyBottom
	if bodySize <= 0 {
		return true
	}

	// Clamp pct to [0,1] to avoid accidental misconfig (e.g. 50 instead of 0.50).
	if pct > 1 {
		pct = 1
	}

	if direction == "bullish" {
		// Retrace into body from the TOP downward: invalidate if a candle low goes below
		// the allowed penetration threshold.
		invalidateLevel := bodyTop - (bodySize * pct)
		for i := breakoutIdx + 1; i < len(closedCandles); i++ {
			if closedCandles[i].Low <= invalidateLevel {
				debug(cfg, "Displacement invalidated: exec-zone body retraced too much (bullish)", map[string]any{
					"breakout_idx":      breakoutIdx,
					"breakout_ts":       closedCandles[breakoutIdx].Timestamp.Format(time.RFC3339),
					"zone_ts":           zoneCandle.Timestamp.Format(time.RFC3339),
					"zone_body_top":     bodyTop,
					"zone_body_bottom":  bodyBottom,
					"invalidate_pct":    cfg.DisplacementRejectionPct,
					"invalidate_level":  invalidateLevel,
					"violator_idx":      i,
					"violator_ts":       closedCandles[i].Timestamp.Format(time.RFC3339),
					"violator_low":      closedCandles[i].Low,
				})
				return false
			}
		}
		return true
	}

	if direction == "bearish" {
		// Retrace into body from the BOTTOM upward: invalidate if a candle high goes above
		// the allowed penetration threshold.
		invalidateLevel := bodyBottom + (bodySize * pct)
		for i := breakoutIdx + 1; i < len(closedCandles); i++ {
			if closedCandles[i].High >= invalidateLevel {
				debug(cfg, "Displacement invalidated: exec-zone body retraced too much (bearish)", map[string]any{
					"breakout_idx":      breakoutIdx,
					"breakout_ts":       closedCandles[breakoutIdx].Timestamp.Format(time.RFC3339),
					"zone_ts":           zoneCandle.Timestamp.Format(time.RFC3339),
					"zone_body_top":     bodyTop,
					"zone_body_bottom":  bodyBottom,
					"invalidate_pct":    cfg.DisplacementRejectionPct,
					"invalidate_level":  invalidateLevel,
					"violator_idx":      i,
					"violator_ts":       closedCandles[i].Timestamp.Format(time.RFC3339),
					"violator_high":     closedCandles[i].High,
				})
				return false
			}
		}
		return true
	}

	// Unknown direction: don't invalidate.
	return true
}

// DetectSMCBlindLimitPattern detects SMC Blind Limit pattern.
// This pattern simply identifies the current liquidation zone for blind limit entry.
// Entry: Long at zone high, Short at zone low
// Validates that the zone is within the configured distance from current price.
func DetectSMCBlindLimitPattern(
	candles CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	currentPrice float64,
	cfg PatternConfig,
) *PatternResult {
	if !cfg.SMCBlindLimitEnabled || len(candles) < 3 {
		debug(cfg, "SMCBlindLimit skipped: disabled or insufficient candles", map[string]any{
			"enabled": cfg.SMCBlindLimitEnabled,
			"candles": len(candles),
		})
		return nil
	}

	// For SMC Blind Limit, we always return a valid pattern if the zone is valid
	if poiHigh <= poiLow {
		debug(cfg, "SMCBlindLimit rejected: invalid zone", map[string]any{
			"poi_low":  poiLow,
			"poi_high": poiHigh,
		})
		return nil
	}

	// Validate distance from current price to zone boundary
	var entryPrice float64
	if direction == "bullish" {
		entryPrice = poiHigh // Long entry at zone high
	} else {
		entryPrice = poiLow // Short entry at zone low
	}

	distancePct := math.Abs(entryPrice-currentPrice) / currentPrice * 100
	if distancePct > cfg.SMCBlindLimitMaxDistancePct {
		debug(cfg, "SMCBlindLimit rejected: zone too far from current price", map[string]any{
			"current_price":  currentPrice,
			"entry_price":    entryPrice,
			"distance_pct":   distancePct,
			"max_distance":   cfg.SMCBlindLimitMaxDistancePct,
			"direction":      direction,
		})
		return nil
	}

	// Use the last closed candle as the pattern candle (for reference only)
	patternCandleIdx := len(candles) - 2 // last closed candle
	if patternCandleIdx < 0 {
		patternCandleIdx = 0
	}
	patternCandle := &candles[patternCandleIdx]

	debug(cfg, "SMCBlindLimit accepted", map[string]any{
		"direction":     direction,
		"current_price": currentPrice,
		"entry_price":   entryPrice,
		"distance_pct":  distancePct,
		"poi_low":       poiLow,
		"poi_high":      poiHigh,
		"pattern_idx":   patternCandleIdx,
		"pattern_ts":    patternCandle.Timestamp.Format(time.RFC3339),
	})

	// Convert string direction to TradeDirection
	var tradeDir TradeDirection
	if direction == "bullish" {
		tradeDir = DirectionLong
	} else {
		tradeDir = DirectionShort
	}

	return &PatternResult{
		PatternType:   PatternSMCBlindLimit,
		Direction:     tradeDir,
		PatternCandle: patternCandle,
		// For SMC Blind Limit, we don't need specific swing/zone candles
		// The entry logic will use the zone boundaries directly
		SwingCandle:   nil,
		PatternSLPrice: 0, // Will be calculated based on zone in execution
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
