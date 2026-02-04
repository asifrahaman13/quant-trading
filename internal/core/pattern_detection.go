package core

import (
	"fmt"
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
	PatternCHOCH          PatternType = "choch"
	PatternTouchAndGo     PatternType = "touch_and_go"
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
	SwingPointEnabled               bool
	StrongWickRatio                 float64
	WickRespectCandles              int
	WickRespectRatio                float64
	WickRespectRatioAfter           float64
	WickRespectTolerance            float64
	ZoneBreakoutConfirmationEnabled bool
	PatternDetectionLookback        int
	SwingPointConfirmationCandles   int

	// Breakout Candle
	BreakoutCandleEnabled        bool
	BreakoutCandleScanCandles    int
	BreakoutCandleATRPeriod      int
	BreakoutCandleATRMultiplier  float64
	BreakoutCandleMinBodyRatio   float64
	BreakoutCandleRespectCandles int
	BreakoutBodyInvalidationPct  float64

	// Displacement Entry
	DisplacementEntryEnabled    bool
	DisplacementLookbackCandles int
	// Require the breakout/displacement candle to be at least N candles behind the
	// signal (forming) candle. 0 disables the filter.
	DisplacementMinCandlesAway     int
	DisplacementMaxWickPct         float64
	DisplacementATRPeriod          int
	DisplacementATRMultiplier      float64
	DisplacementRejectionEnabled   bool
	DisplacementRejectionPct       float64
	DisplacementSignalMinWickPct   float64
	DisplacementZonePenetrationPct float64
	// If enabled, require BOTH:
	// - breakout/displacement candle, and
	// - signal (forming) candle
	// to touch (overlap) the current liquidation zone [poiLow, poiHigh].
	DisplacementRequireLiquidationZoneTouch bool

	// SMC Blind Limit Entry
	SMCBlindLimitEnabled        bool
	SMCBlindLimitMaxDistancePct float64

	// CHOCH (Change of Character) Entry
	CHOCHEnabled         bool
	CHOCHTimeframe       string
	CHOCHCandles         int
	CHOCHAnalysisCandles int
	CHOCHSwingLookback   int
	// If enabled, require the break candle to touch (overlap) the liquidation zone
	CHOCHRequireLiquidationZoneTouch bool

	// Touch And Go Entry
	TouchAndGoEnabled    bool
	TouchAndGoLookback   int     // Number of completed candles to look back, excluding forming candle (default: 2)
	TouchAndGoMinWickPct float64 // Minimum wick percentage of candle range (default: 0.35 = 35%)

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidation LiquidityInvalidationConfig

	// Optional debug hook (for detailed Service C logs).
	// When set, core pattern detection can emit reason-level debug info
	// (e.g., why a breakout candle was invalidated).
	DebugLog func(msg string, fields map[string]any)
}

// DefaultPatternConfig returns the default pattern configuration.
func DefaultPatternConfig() PatternConfig {
	return PatternConfig{
		SwingPointEnabled:               true,
		StrongWickRatio:                 0.3,
		WickRespectCandles:              10,
		WickRespectRatio:                0.5,
		WickRespectRatioAfter:           0.5,
		WickRespectTolerance:            0.002,
		ZoneBreakoutConfirmationEnabled: true,
		PatternDetectionLookback:        3,
		SwingPointConfirmationCandles:   0,

		BreakoutCandleEnabled:        false,
		BreakoutCandleScanCandles:    2,
		BreakoutCandleATRPeriod:      14,
		BreakoutCandleATRMultiplier:  0.3,
		BreakoutCandleMinBodyRatio:   0.2,
		BreakoutCandleRespectCandles: 5,
		BreakoutBodyInvalidationPct:  0.50,

		DisplacementEntryEnabled:                false,
		DisplacementLookbackCandles:             20,
		DisplacementMinCandlesAway:              0,
		DisplacementMaxWickPct:                  0.20,
		DisplacementATRPeriod:                   14,
		DisplacementATRMultiplier:               2.0,
		DisplacementRejectionEnabled:            false,
		DisplacementRejectionPct:                0.50,
		DisplacementSignalMinWickPct:            0.30,
		DisplacementZonePenetrationPct:          0.50,
		DisplacementRequireLiquidationZoneTouch: false,
		SMCBlindLimitEnabled:                    false,
		SMCBlindLimitMaxDistancePct:             1.0,
		CHOCHEnabled:                            false,
		CHOCHTimeframe:                          "5m",
		CHOCHCandles:                            50,
		CHOCHAnalysisCandles:                    25,
		CHOCHSwingLookback:                      2,
		CHOCHRequireLiquidationZoneTouch:        true,
		TouchAndGoEnabled:                       false,
		TouchAndGoLookback:                      2,
		TouchAndGoMinWickPct:                    0.35, // 35%
		LiquidityInvalidation:                   DefaultLiquidityInvalidationConfig(),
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
		"dir":           direction,
		"lookback_n":    cfg.PatternDetectionLookback,
		"candles":       len(candles),
		"poi_low":       poiLow,
		"poi_high":      poiHigh,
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
				"candidate_idx":        candleAIdx,
				"candidate_ts":         candleA.Timestamp.Format(time.RFC3339),
				"prior_idx":            checkIdx,
				"prior_ts":             candles[checkIdx].Timestamp.Format(time.RFC3339),
				"prior_low":            candles[checkIdx].Low,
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
				"candidate_idx":         candleAIdx,
				"candidate_ts":          candleA.Timestamp.Format(time.RFC3339),
				"after_idx":             checkIdx,
				"after_ts":              candles[checkIdx].Timestamp.Format(time.RFC3339),
				"after_low":             candles[checkIdx].Low,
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
				"candidate_idx":        candleAIdx,
				"candidate_ts":         candleA.Timestamp.Format(time.RFC3339),
				"prior_idx":            checkIdx,
				"prior_ts":             candles[checkIdx].Timestamp.Format(time.RFC3339),
				"prior_high":           candles[checkIdx].High,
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
				"candidate_idx":         candleAIdx,
				"candidate_ts":          candleA.Timestamp.Format(time.RFC3339),
				"after_idx":             checkIdx,
				"after_ts":              candles[checkIdx].Timestamp.Format(time.RFC3339),
				"after_high":            candles[checkIdx].High,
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
				"breakout_idx":   candleIdx,
				"breakout_ts":    closedCandles[candleIdx].Timestamp.Format(time.RFC3339),
				"respect_n":      respectN,
				"prior_idx":      i,
				"prior_ts":       closedCandles[i].Timestamp.Format(time.RFC3339),
				"prior_high":     closedCandles[i].High,
				"breakout_close": candleClose,
			})
			return false
		}
		if direction == "bearish" && closedCandles[i].Low <= candleClose {
			debug(cfg, "Breakout rejected: respect filter failed (bearish)", map[string]any{
				"breakout_idx":   candleIdx,
				"breakout_ts":    closedCandles[candleIdx].Timestamp.Format(time.RFC3339),
				"respect_n":      respectN,
				"prior_idx":      i,
				"prior_ts":       closedCandles[i].Timestamp.Format(time.RFC3339),
				"prior_low":      closedCandles[i].Low,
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
					"poi_low":          poiLow,
					"poi_high":         poiHigh,
					"breakout_ts":      c.breakout.Timestamp.Format(time.RFC3339),
					"breakout_high":    c.breakout.High,
					"breakout_low":     c.breakout.Low,
					"signal_ts":        signalCandle.Timestamp.Format(time.RFC3339),
					"signal_high":      signalHigh,
					"signal_low":       signalLow,
					"breakout_touches": breakoutTouches,
					"signal_touches":   signalTouches,
				})
				continue
			}
		}

		// Require signal candle to overlap the execution zone.
		if !(signalHigh >= zoneBottom && signalLow <= zoneTop) {
			debug(cfg, "Displacement rejected: signal does not overlap exec-zone", map[string]any{
				"signal_ts":   signalCandle.Timestamp.Format(time.RFC3339),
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
							"signal_ts":       signalCandle.Timestamp.Format(time.RFC3339),
							"signal_low":      signalLow,
							"zone_low":        zoneBottom,
							"zone_high":       zoneTop,
							"penetration_pct": cfg.DisplacementZonePenetrationPct,
							"required_low":    requiredLow,
							"breakout_ts":     c.breakout.Timestamp.Format(time.RFC3339),
							"exec_zone_ts":    c.zoneCandle.Timestamp.Format(time.RFC3339),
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
					"signal_ts":    signalCandle.Timestamp.Format(time.RFC3339),
					"upper_wick":   signalUpperWick,
					"min_required": minWickRequired,
					"min_wick_pct": cfg.DisplacementSignalMinWickPct,
					"signal_range": signalRange,
					"zone_low":     zoneBottom,
					"zone_high":    zoneTop,
					"breakout_ts":  c.breakout.Timestamp.Format(time.RFC3339),
					"exec_zone_ts": c.zoneCandle.Timestamp.Format(time.RFC3339),
				})
				continue
			}
			// 2) Close below the TOP of the execution zone
			if signalClose < zoneTop {
				return &PatternResult{
					Direction:   DirectionShort,
					PatternType: PatternDisplacement,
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
					"signal_ts":    signalCandle.Timestamp.Format(time.RFC3339),
					"lower_wick":   signalLowerWick,
					"min_required": minWickRequired,
					"min_wick_pct": cfg.DisplacementSignalMinWickPct,
					"signal_range": signalRange,
					"zone_low":     zoneBottom,
					"zone_high":    zoneTop,
					"breakout_ts":  c.breakout.Timestamp.Format(time.RFC3339),
					"exec_zone_ts": c.zoneCandle.Timestamp.Format(time.RFC3339),
				})
				continue
			}
			// 2) Close above the LOW of the execution zone
			if signalClose > zoneBottom {
				return &PatternResult{
					Direction:   DirectionLong,
					PatternType: PatternDisplacement,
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
		"dir":                     direction,
		"candles_total":           len(candles),
		"closed_candles":          len(closedCandles),
		"lookback_cfg":            cfg.DisplacementLookbackCandles,
		"lookback_used":           lookback,
		"scan_start_idx":          scanStart,
		"scan_end_excl":           endIdx,
		"scanned":                 scanned,
		"atr":                     atr,
		"min_body_size":           minBodySize,
		"min_away":                cfg.DisplacementMinCandlesAway,
		"max_wick_pct":            cfg.DisplacementMaxWickPct,
		"rejection_enabled":       cfg.DisplacementRejectionEnabled,
		"rejection_pct":           cfg.DisplacementRejectionPct,
		"reject_range":            rejectRange,
		"reject_direction":        rejectDirection,
		"reject_too_close":        rejectTooClose,
		"reject_body":             rejectBody,
		"reject_wick":             rejectWick,
		"reject_zone_invalid":     rejectZoneInvalid,
		"reject_zone_invalidated": rejectExecZoneInvalidated,
		"candidates":              len(result),
		"replaced_consecutive":    replacedConsecutive,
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
					"breakout_idx":     breakoutIdx,
					"breakout_ts":      closedCandles[breakoutIdx].Timestamp.Format(time.RFC3339),
					"zone_ts":          zoneCandle.Timestamp.Format(time.RFC3339),
					"zone_body_top":    bodyTop,
					"zone_body_bottom": bodyBottom,
					"invalidate_pct":   cfg.DisplacementRejectionPct,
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
		// Retrace into body from the BOTTOM upward: invalidate if a candle high goes above
		// the allowed penetration threshold.
		invalidateLevel := bodyBottom + (bodySize * pct)
		for i := breakoutIdx + 1; i < len(closedCandles); i++ {
			if closedCandles[i].High >= invalidateLevel {
				debug(cfg, "Displacement invalidated: exec-zone body retraced too much (bearish)", map[string]any{
					"breakout_idx":     breakoutIdx,
					"breakout_ts":      closedCandles[breakoutIdx].Timestamp.Format(time.RFC3339),
					"zone_ts":          zoneCandle.Timestamp.Format(time.RFC3339),
					"zone_body_top":    bodyTop,
					"zone_body_bottom": bodyBottom,
					"invalidate_pct":   cfg.DisplacementRejectionPct,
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
			"current_price": currentPrice,
			"entry_price":   entryPrice,
			"distance_pct":  distancePct,
			"max_distance":  cfg.SMCBlindLimitMaxDistancePct,
			"direction":     direction,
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
		SwingCandle:    nil,
		PatternSLPrice: 0, // Will be calculated based on zone in execution
	}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// MarketStructure represents current market structure state for CHOCH analysis
type MarketStructure struct {
	Direction      string  // "bullish", "bearish", "ranged"
	ProtectedSwing float64 // The swing that needs to be broken for CHOCH
	SwingIndex     int     // Index of the protected swing candle
}

// CHOCHResult represents the result of CHOCH detection
type CHOCHResult struct {
	HasCHOCH       bool
	PrevStructure  string
	NewStructure   string
	ProtectedSwing float64
	BreakPrice     float64
	BreakCandleIdx int
}

// DetectCHOCHPattern detects Change of Character (CHOCH) pattern.
// This pattern identifies when market structure shifts on lower timeframe and aligns with HTF direction.
// It uses precise market structure analysis with protected swing levels.
func DetectCHOCHPattern(
	candles CandleSlice,
	direction string,
	poiLow, poiHigh float64,
	htfDirection string,
	chochCandles CandleSlice,
	cfg PatternConfig,
) *PatternResult {
	if !cfg.CHOCHEnabled {
		return nil
	}

	// Use provided CHOCH candles for structure analysis
	if len(chochCandles) < cfg.CHOCHAnalysisCandles {
		debug(cfg, "CHOCH rejected: insufficient candles", map[string]any{
			"fetched":  len(chochCandles),
			"required": cfg.CHOCHAnalysisCandles,
		})
		return nil
	}

	// Use closed candles for structure analysis
	closedCandles := chochCandles[:len(chochCandles)-1]
	if len(closedCandles) < cfg.CHOCHAnalysisCandles {
		return nil
	}

	// First detect current market structure
	structure := DetermineCurrentStructureDetailed(closedCandles, cfg.CHOCHSwingLookback)

	// Check for NORMAL ALIGNMENT first (structure already aligned with HTF)
	if structure.Direction != "ranged" && structure.Direction == htfDirection {
		debug(cfg, "NORMAL ALIGNMENT detected", map[string]any{
			"structure_direction": structure.Direction,
			"htf_direction":       htfDirection,
			"protected_swing":     structure.ProtectedSwing,
		})

		// For normal alignment, use the most recent candle as the "pattern candle"
		latestCandle := &closedCandles[len(closedCandles)-1]

		// Convert string direction to TradeDirection
		var tradeDir TradeDirection
		if structure.Direction == "bullish" {
			tradeDir = DirectionLong
		} else {
			tradeDir = DirectionShort
		}

		debug(cfg, "✅ NORMAL ALIGNMENT SIGNAL", map[string]any{
			"signal_type": "ALIGNMENT_TRADING_SIGNAL",
			"direction":   structure.Direction,
		})

		return &PatternResult{
			PatternType:    PatternCHOCH,
			Direction:      tradeDir,
			PatternCandle:  latestCandle,
			SwingCandle:    nil,                      // Normal alignment doesn't use swing candle reference
			PatternSLPrice: structure.ProtectedSwing, // Use protected swing for behind_candle SL
		}
	}

	// If not already aligned, proceed with CHOCH (structure change) detection
	chochResult := detectCHOCH(closedCandles, htfDirection, cfg, "") // Remove symbol param from debug

	if !chochResult.HasCHOCH {
		debug(cfg, "CHOCH rejected: no valid structure change", map[string]any{
			"prev_structure":  chochResult.PrevStructure,
			"curr_structure":  chochResult.NewStructure,
			"htf_direction":   htfDirection,
			"protected_swing": chochResult.ProtectedSwing,
		})
		return nil
	}

	// Validate that the break candle is within the liquidation zone (if enabled)
	if cfg.CHOCHRequireLiquidationZoneTouch && poiHigh > poiLow {
		breakCandle := &closedCandles[chochResult.BreakCandleIdx]
		if !(breakCandle.Low <= poiHigh && breakCandle.High >= poiLow) {
			debug(cfg, "CHOCH rejected: break candle not within liquidation zone", map[string]any{
				"break_candle_low":  breakCandle.Low,
				"break_candle_high": breakCandle.High,
				"zone_low":          poiLow,
				"zone_high":         poiHigh,
				"break_candle_idx":  chochResult.BreakCandleIdx,
				"break_ts":          breakCandle.Timestamp.Format(time.RFC3339),
			})
			return nil
		}
	}

	// Use the break candle as pattern candle
	patternCandle := &closedCandles[chochResult.BreakCandleIdx]

	// Convert string direction to TradeDirection
	var tradeDir TradeDirection
	if chochResult.NewStructure == "bullish" {
		tradeDir = DirectionLong
	} else {
		tradeDir = DirectionShort
	}

	debug(cfg, "CHOCH accepted", map[string]any{
		"prev_structure":   chochResult.PrevStructure,
		"new_structure":    chochResult.NewStructure,
		"protected_swing":  chochResult.ProtectedSwing,
		"break_price":      chochResult.BreakPrice,
		"break_candle_idx": chochResult.BreakCandleIdx,
		"pattern_ts":       patternCandle.Timestamp.Format(time.RFC3339),
	})

	return &PatternResult{
		PatternType:    PatternCHOCH,
		Direction:      tradeDir,
		PatternCandle:  patternCandle,
		SwingCandle:    nil,                        // CHOCH doesn't use swing candle reference
		PatternSLPrice: chochResult.ProtectedSwing, // Use protected swing for behind_candle SL
	}
}

// detectCHOCH implements the precise CHOCH detection algorithm
func detectCHOCH(candles CandleSlice, htfDirection string, cfg PatternConfig, symbol string) CHOCHResult {
	result := CHOCHResult{
		HasCHOCH:      false,
		PrevStructure: "ranged",
		NewStructure:  "ranged",
	}

	if len(candles) < 15 {
		debug(cfg, "CHOCH rejected: insufficient candles", map[string]any{
			"candles_count":    len(candles),
			"minimum_required": 15,
		})
		return result
	}

	// Step 1: Determine current market structure and protected swing
	structure := DetermineCurrentStructureDetailed(candles, cfg.CHOCHSwingLookback)
	result.PrevStructure = structure.Direction
	result.ProtectedSwing = structure.ProtectedSwing

	// Debug: Show detailed structure analysis
	debug(cfg, "Market structure analysis", map[string]any{
		"direction":       structure.Direction,
		"protected_swing": structure.ProtectedSwing,
		"swing_index":     structure.SwingIndex,
		"swing_timestamp": func() string {
			if structure.SwingIndex >= 0 && structure.SwingIndex < len(candles) {
				return candles[structure.SwingIndex].Timestamp.Format("15:04:05")
			}
			return "N/A"
		}(),
	})

	if structure.Direction == "ranged" {
		debug(cfg, "CHOCH rejected: ranged market structure", map[string]any{
			"htf_direction": htfDirection,
		})
		return result
	}

	// Step 2: Look for CHOCH in recent candles (check last 5 candles for break)
	startIdx := len(candles) - 5
	if startIdx < structure.SwingIndex+1 {
		startIdx = structure.SwingIndex + 1
	}

	var chochCandles []int

	debug(cfg, "Scanning for CHOCH breaks", map[string]any{
		"scan_range":          fmt.Sprintf("candles %d to %d", startIdx, len(candles)-1),
		"protected_swing":     structure.ProtectedSwing,
		"structure_direction": structure.Direction,
	})

	// Step 3: Check for CLOSE-based break of protected swing
	for i := startIdx; i < len(candles); i++ {
		candle := candles[i]

		if structure.Direction == "bullish" {
			// Bearish CHOCH: CLOSE below last Higher Low
			if candle.Close < structure.ProtectedSwing {
				chochCandles = append(chochCandles, i)
				debug(cfg, "Potential bearish CHOCH break", map[string]any{
					"candle_index":    i,
					"candle_time":     candle.Timestamp.Format("15:04:05"),
					"close_price":     candle.Close,
					"protected_swing": structure.ProtectedSwing,
					"break_amount":    structure.ProtectedSwing - candle.Close,
				})
			}
		} else if structure.Direction == "bearish" {
			// Bullish CHOCH: CLOSE above last Lower High
			if candle.Close > structure.ProtectedSwing {
				chochCandles = append(chochCandles, i)
				debug(cfg, "Potential bullish CHOCH break", map[string]any{
					"candle_index":    i,
					"candle_time":     candle.Timestamp.Format("15:04:05"),
					"close_price":     candle.Close,
					"protected_swing": structure.ProtectedSwing,
					"break_amount":    candle.Close - structure.ProtectedSwing,
				})
			}
		}
	}

	// Step 4: Validate CHOCH timing - SIMPLIFIED for immediate structure change detection
	if len(chochCandles) == 0 {
		debug(cfg, "CHOCH rejected: no break candles found", map[string]any{
			"scanned_candles": len(candles) - startIdx,
			"protected_swing": structure.ProtectedSwing,
		})
		return result
	}

	debug(cfg, "Found potential CHOCH breaks", map[string]any{
		"break_candles_count": len(chochCandles),
		"break_indices":       chochCandles,
	})

	// SIMPLIFIED: Take the FIRST break as valid CHOCH (structure invalidation = immediate change)
	// This aligns with SMC principle: "first swing invalidation means change of structure"
	validCHOCHIdx := chochCandles[0]

	debug(cfg, "Using first break as valid CHOCH", map[string]any{
		"valid_choch_idx":   validCHOCHIdx,
		"break_candle_time": candles[validCHOCHIdx].Timestamp.Format("15:04:05"),
		"break_price":       candles[validCHOCHIdx].Close,
		"protected_swing":   structure.ProtectedSwing,
	})

	// Step 5: Check for invalidation (reclaim of protected swing)
	invalidated := false
	for i := validCHOCHIdx + 1; i < len(candles); i++ {
		candle := candles[i]

		if structure.Direction == "bullish" {
			// Invalidation: price closes back above HL after bearish CHOCH
			if candle.Close >= structure.ProtectedSwing {
				invalidated = true
				debug(cfg, "CHOCH invalidated", map[string]any{
					"invalidation_candle_idx":  i,
					"invalidation_candle_time": candle.Timestamp.Format("15:04:05"),
					"close_price":              candle.Close,
					"protected_swing":          structure.ProtectedSwing,
					"reason":                   "price closed back above HL",
				})
				break
			}
		} else {
			// Invalidation: price closes back below LH after bullish CHOCH
			if candle.Close <= structure.ProtectedSwing {
				invalidated = true
				debug(cfg, "CHOCH invalidated", map[string]any{
					"invalidation_candle_idx":  i,
					"invalidation_candle_time": candle.Timestamp.Format("15:04:05"),
					"close_price":              candle.Close,
					"protected_swing":          structure.ProtectedSwing,
					"reason":                   "price closed back below LH",
				})
				break
			}
		}
	}

	if invalidated {
		return result
	}

	// Step 6: Determine CHOCH direction and check HTF alignment
	var newDirection string
	if structure.Direction == "bullish" {
		newDirection = "bearish" // Bullish structure → bearish CHOCH
	} else {
		newDirection = "bullish" // Bearish structure → bullish CHOCH
	}

	// Check for different types of alignment
	isHTFAligned := newDirection == htfDirection
	isHTFCounter := (htfDirection == "bearish" && newDirection == "bullish") ||
		(htfDirection == "bullish" && newDirection == "bearish")
	isCurrentlyAligned := structure.Direction == htfDirection // ALREADY aligned with HTF

	debug(cfg, "CHOCH pattern analysis", map[string]any{
		"prev_structure":    structure.Direction,
		"new_direction":     newDirection,
		"htf_direction":     htfDirection,
		"htf_aligned_choch": isHTFAligned,
		"htf_counter_choch": isHTFCounter,
		"currently_aligned": isCurrentlyAligned,
		"break_price":       candles[validCHOCHIdx].Close,
		"protected_swing":   structure.ProtectedSwing,
		"break_candle_idx":  validCHOCHIdx,
		"break_candle_time": candles[validCHOCHIdx].Timestamp.Format("15:04:05"),
	})

	// Signal CHOCH when it aligns with HTF direction (structure change TO HTF direction)
	if isHTFAligned {
		result.HasCHOCH = true
		result.NewStructure = newDirection
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
		debug(cfg, "✅ HTF-ALIGNED CHOCH SIGNAL (Structure Change)", map[string]any{
			"signal_type": "CHOCH_TRADING_SIGNAL",
			"direction":   fmt.Sprintf("%s -> %s", structure.Direction, newDirection),
		})
	} else if isHTFCounter {
		// Counter-trend CHOCH detected but not signaled for trading
		result.NewStructure = newDirection
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
		debug(cfg, "📊 COUNTER-TREND CHOCH (No trading signal)", map[string]any{
			"signal_type": "ANALYSIS_ONLY",
			"direction":   fmt.Sprintf("%s -> %s", structure.Direction, newDirection),
		})
		// HasCHOCH remains false - no trading signal
	}

	return result
}

// DetermineCurrentStructureDetailed provides detailed structure analysis for CHOCH
func DetermineCurrentStructureDetailed(candles CandleSlice, swingLookback int) MarketStructure {
	// Find swing highs and lows using the configured lookback
	swingHighs := findSwingPointsForCHOCH(candles, true, swingLookback)
	swingLows := findSwingPointsForCHOCH(candles, false, swingLookback)

	// Create a simple debug function for this analysis
	debugLog := func(msg string) {
		fmt.Printf("    %s\n", msg)
	}

	// Debug: Show all detected swing points
	debugLog("🔍 SWING ANALYSIS:")
	debugLog(fmt.Sprintf("  • Found %d swing highs, %d swing lows", len(swingHighs), len(swingLows)))

	if len(swingHighs) > 0 {
		recentHighsStr := "  • Recent swing highs: "
		for i, sh := range swingHighs {
			if i >= len(swingHighs)-3 { // Show last 3
				recentHighsStr += fmt.Sprintf("[%d: %.6f@%s] ", sh.Index, sh.Price, candles[sh.Index].Timestamp.Format("15:04"))
			}
		}
		debugLog(recentHighsStr)
	}

	if len(swingLows) > 0 {
		recentLowsStr := "  • Recent swing lows:  "
		for i, sl := range swingLows {
			if i >= len(swingLows)-3 { // Show last 3
				recentLowsStr += fmt.Sprintf("[%d: %.6f@%s] ", sl.Index, sl.Price, candles[sl.Index].Timestamp.Format("15:04"))
			}
		}
		debugLog(recentLowsStr)
	}

	if len(swingHighs) < 3 || len(swingLows) < 3 {
		debugLog("  ❌ Insufficient swings for structure (need 3+ of each type)")
		return MarketStructure{Direction: "ranged"}
	}

	// Get the most recent swings (focus on last 4 swings of each type)
	recentHighs := swingHighs
	recentLows := swingLows

	if len(swingHighs) > 4 {
		recentHighs = swingHighs[len(swingHighs)-4:]
	}
	if len(swingLows) > 4 {
		recentLows = swingLows[len(swingLows)-4:]
	}

	// Check for bullish structure: HH → HL → HH pattern
	if len(recentHighs) >= 2 && len(recentLows) >= 2 {
		lastTwoHighs := recentHighs[len(recentHighs)-2:]
		lastTwoLows := recentLows[len(recentLows)-2:]

		// Ensure we have proper sequence timing
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			higherHighs := lastTwoHighs[1].Price > lastTwoHighs[0].Price
			higherLows := lastTwoLows[1].Price > lastTwoLows[0].Price

			debugLog(fmt.Sprintf("  📊 BULLISH CHECK: HH=%.6f>%.6f(%v), HL=%.6f>%.6f(%v)",
				lastTwoHighs[1].Price, lastTwoHighs[0].Price, higherHighs,
				lastTwoLows[1].Price, lastTwoLows[0].Price, higherLows))

			// Additional validation: make sure the swing timing makes sense
			lastHL := lastTwoLows[len(lastTwoLows)-1]

			if higherHighs && higherLows && lastHL.Index < len(candles)-1 {
				debugLog(fmt.Sprintf("  ✅ BULLISH STRUCTURE DETECTED! Protected HL=%.6f @candle[%d]",
					lastHL.Price, lastHL.Index))
				return MarketStructure{
					Direction:      "bullish",
					ProtectedSwing: lastHL.Price,
					SwingIndex:     lastHL.Index,
				}
			}
		}

		// Check for bearish structure: LL → LH → LL pattern
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			lowerHighs := lastTwoHighs[1].Price < lastTwoHighs[0].Price
			lowerLows := lastTwoLows[1].Price < lastTwoLows[0].Price

			debugLog(fmt.Sprintf("  📊 BEARISH CHECK: LH=%.6f<%.6f(%v), LL=%.6f<%.6f(%v)",
				lastTwoHighs[1].Price, lastTwoHighs[0].Price, lowerHighs,
				lastTwoLows[1].Price, lastTwoLows[0].Price, lowerLows))

			lastLH := lastTwoHighs[len(lastTwoHighs)-1]

			if lowerHighs && lowerLows && lastLH.Index < len(candles)-1 {
				debugLog(fmt.Sprintf("  ✅ BEARISH STRUCTURE DETECTED! Protected LH=%.6f @candle[%d]",
					lastLH.Price, lastLH.Index))
				return MarketStructure{
					Direction:      "bearish",
					ProtectedSwing: lastLH.Price,
					SwingIndex:     lastLH.Index,
				}
			}
		}
	}

	debugLog("  ⚪ RANGED STRUCTURE (no clear HH/HL or LL/LH pattern)")
	return MarketStructure{Direction: "ranged"}
}

// findSwingPointsForCHOCH finds swing points optimized for CHOCH analysis
func findSwingPointsForCHOCH(candles CandleSlice, isHigh bool, lookback int) []SwingPoint {
	var swings []SwingPoint

	// Use configurable lookback, but ensure it's reasonable for the dataset
	if lookback > len(candles)/8 {
		lookback = maxInt(1, len(candles)/8)
	}

	for i := lookback; i < len(candles)-lookback; i++ {
		current := candles[i]
		isSwing := true

		// Check if current candle is higher/lower than surrounding candles
		for j := i - lookback; j <= i+lookback; j++ {
			if j == i {
				continue
			}

			if isHigh {
				// For swing high: current should be highest
				if current.High <= candles[j].High {
					isSwing = false
					break
				}
			} else {
				// For swing low: current should be lowest
				if current.Low >= candles[j].Low {
					isSwing = false
					break
				}
			}
		}

		if isSwing {
			price := current.High
			if !isHigh {
				price = current.Low
			}

			swings = append(swings, SwingPoint{
				Index: i,
				Price: price,
			})
		}
	}

	return swings
}

// DetectTouchAndGoPattern detects Touch and Go patterns.
// This pattern occurs when a candle "touches" the liquidation zone with a wick
// but closes outside the zone in the favorable direction.
//
// For SHORT (bearish bias):
// - Candle wick touches/crosses into the zone (high >= zoneBottom)
// - Candle closes below the zone (close < zoneBottom)
// - Wick must be at least MinWickPct of the candle range
//
// For LONG (bullish bias):
// - Candle wick touches/crosses into the zone (low <= zoneTop)
// - Candle closes above the zone (close > zoneTop)
// - Wick must be at least MinWickPct of the candle range
//
// Lookback: checks the last N completed candles (EXCLUDING current forming candle)
func DetectTouchAndGoPattern(candles CandleSlice, direction string, poiLow, poiHigh float64, cfg PatternConfig) *PatternResult {
	// Need at least lookback + 1 candles (lookback completed + 1 forming)
	if len(candles) < cfg.TouchAndGoLookback+1 {
		debug(cfg, "Touch and Go: insufficient candles", map[string]any{
			"candles_len":  len(candles),
			"lookback":     cfg.TouchAndGoLookback,
			"min_required": cfg.TouchAndGoLookback + 1,
		})
		return nil
	}

	// Check the last N completed candles (EXCLUDING the forming candle at index len-1)
	// If we have 100 candles and lookback=1, we check candle at index: 98 (the -2 candle)
	// If we have 100 candles and lookback=2, we check candles at indices: 97, 98 (the -3, -2 candles)
	// (index 99 is the developing candle that we exclude)
	startIdx := len(candles) - cfg.TouchAndGoLookback - 1
	endIdx := len(candles) - 1 // Exclude the forming candle

	for i := startIdx; i < endIdx; i++ {
		candle := &candles[i]
		candleRange := candle.High - candle.Low

		if candleRange <= 0 {
			continue // Skip invalid candles
		}

		// Check for SHORT pattern (bearish bias)
		if direction == "bearish" {
			// 1. Wick must touch/cross into the zone (high >= poiLow)
			if candle.High >= poiLow {
				// 2. Must close below the zone (close < poiLow)
				if candle.Close < poiLow {
					// 3. Check wick size requirement
					upperWick := candle.High - math.Max(candle.Open, candle.Close)
					wickPct := upperWick / candleRange

					if wickPct >= cfg.TouchAndGoMinWickPct {
						debug(cfg, "Touch and Go SHORT pattern detected", map[string]any{
							"candle_idx":   i,
							"candle_high":  candle.High,
							"candle_close": candle.Close,
							"zone_low":     poiLow,
							"zone_high":    poiHigh,
							"upper_wick":   upperWick,
							"wick_pct":     wickPct,
							"min_wick_pct": cfg.TouchAndGoMinWickPct,
						})

						return &PatternResult{
							Direction:      DirectionShort,
							PatternType:    PatternTouchAndGo,
							PatternSLPrice: poiHigh, // SL above the zone
							PatternCandle:  candle,
						}
					} else {
						debug(cfg, "Touch and Go SHORT: wick too small", map[string]any{
							"wick_pct":     wickPct,
							"min_wick_pct": cfg.TouchAndGoMinWickPct,
						})
					}
				} else {
					debug(cfg, "Touch and Go SHORT: candle didn't close below zone", map[string]any{
						"candle_close": candle.Close,
						"zone_low":     poiLow,
					})
				}
			}
		}

		// Check for LONG pattern (bullish bias)
		if direction == "bullish" {
			// 1. Wick must touch/cross into the zone (low <= poiHigh)
			if candle.Low <= poiHigh {
				// 2. Must close above the zone (close > poiHigh)
				if candle.Close > poiHigh {
					// 3. Check wick size requirement
					lowerWick := math.Min(candle.Open, candle.Close) - candle.Low
					wickPct := lowerWick / candleRange

					if wickPct >= cfg.TouchAndGoMinWickPct {
						debug(cfg, "Touch and Go LONG pattern detected", map[string]any{
							"candle_idx":   i,
							"candle_low":   candle.Low,
							"candle_close": candle.Close,
							"zone_low":     poiLow,
							"zone_high":    poiHigh,
							"lower_wick":   lowerWick,
							"wick_pct":     wickPct,
							"min_wick_pct": cfg.TouchAndGoMinWickPct,
						})

						return &PatternResult{
							Direction:      DirectionLong,
							PatternType:    PatternTouchAndGo,
							PatternSLPrice: poiLow, // SL below the zone
							PatternCandle:  candle,
						}
					} else {
						debug(cfg, "Touch and Go LONG: wick too small", map[string]any{
							"wick_pct":     wickPct,
							"min_wick_pct": cfg.TouchAndGoMinWickPct,
						})
					}
				} else {
					debug(cfg, "Touch and Go LONG: candle didn't close above zone", map[string]any{
						"candle_close": candle.Close,
						"zone_high":    poiHigh,
					})
				}
			}
		}
	}

	debug(cfg, "Touch and Go: no pattern found", map[string]any{
		"direction": direction,
		"zone_low":  poiLow,
		"zone_high": poiHigh,
		"lookback":  cfg.TouchAndGoLookback,
	})

	return nil
}
