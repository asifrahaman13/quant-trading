package models

import "github.com/rs/zerolog"

// PatternType represents the type of trading pattern.
type PatternType string

const (
	// Pure SMC Patterns Only
	PatternCHOCH      PatternType = "choch"       // MANDATORY: Change of Character (Confirmation)
	PatternOrderBlock PatternType = "order_block" // OPTIONAL: Order Block Entry Tool
	PatternFVG        PatternType = "fvg"         // OPTIONAL: Fair Value Gap Entry Tool (Alternative to Order Block)

	// Classic Candlestick Patterns (LTF Confirmation)
	PatternMorningStar        string = "morning_star"         // Bullish reversal (3 candles)
	PatternEveningStar        string = "evening_star"         // Bearish reversal (3 candles)
	PatternTweezerTop         string = "tweezer_top"          // Bearish reversal (2 candles)
	PatternTweezerBottom      string = "tweezer_bottom"       // Bullish reversal (2 candles)
	PatternThreeWhiteSoldiers string = "three_white_soldiers" // Bullish continuation (3 candles)
	PatternThreeBlackCrows    string = "three_black_crows"    // Bearish continuation (3 candles)
)

// TradeDirection represents trade direction.
type TradeDirection string

const (
	DirectionLong  TradeDirection = TradeSideLong
	DirectionShort TradeDirection = TradeSideShort
)

// PatternResult holds the result of pattern detection.
type PatternResult struct {
	Direction      TradeDirection
	PatternType    PatternType
	PatternSLPrice float64
	PatternCandle  *Candle
	SwingCandle    *Candle
	// SMC Entry Price - calculated from actual structure (Order Block or FVG range)
	EntryPrice    float64
	StructureHigh float64 // High of the detected structure (Order Block or FVG)
	StructureLow  float64 // Low of the detected structure (Order Block or FVG)

	// Pattern candle index (for filtering FVGs within OB impulsive moves)
	PatternCandleIdx int // Index of the pattern candle (OB candle or FVG C3 candle)

	// Order Block specific: Impulsive move range (for FVG filtering)
	ImpulsiveStartIdx int // Index where impulsive move starts (OB candle index)
	ImpulsiveEndIdx   int // Index where impulsive move ends

	// CHOCH Swing Point Information (for database analytics)
	CHOCHSwingPoint *CHOCHSwingPointInfo

	// CHOCH POI Zone: Area from extreme swing to CHOCH break candle
	CHOCHPOIZone *CHOCHPOIZoneInfo
}

// CHOCHPOIZoneInfo contains the Point of Interest zone from CHOCH detection
type CHOCHPOIZoneInfo struct {
	High           float64 `json:"high"`            // High of the POI zone
	Low            float64 `json:"low"`             // Low of the POI zone
	StartIdx       int     `json:"start_idx"`       // Start index (extreme swing candle)
	EndIdx         int     `json:"end_idx"`         // End index (CHOCH break candle)
	StartTimestamp string  `json:"start_timestamp"` // Timestamp of start candle
	EndTimestamp   string  `json:"end_timestamp"`   // Timestamp of end candle
	Algorithm      string  `json:"algorithm"`       // "structure_break" or "liquidity_sweep"
}

// CHOCHSwingPointInfo contains information about the swing point that caused CHOCH
type CHOCHSwingPointInfo struct {
	SwingPrice       float64         `json:"swing_price"`               // Price level of the protected swing
	SwingIndex       int             `json:"swing_index"`               // Candle index where swing was formed
	SwingType        string          `json:"swing_type"`                // "higher_low" or "lower_high"
	SwingTimestamp   string          `json:"swing_timestamp"`           // When the swing point was formed
	BreakIndex       int             `json:"break_index"`               // Candle index where CHOCH break occurred
	BreakPrice       float64         `json:"break_price"`               // Price at which structure was broken
	BreakTimestamp   string          `json:"break_timestamp"`           // When the structure break occurred
	CandleCount      int             `json:"candle_count"`              // Number of candles used for CHOCH detection
	InternalLevel    float64         `json:"internal_level"`            // Internal low/high between last two BOS (level to break for CHOCH)
	InternalLevelIdx int             `json:"internal_level_idx"`        // Index of the candle with the internal level
	BOSLevels        []BOSLevel      `json:"bos_levels,omitempty"`      // All BOS levels found during analysis
	InternalLevels   []InternalLevel `json:"internal_levels,omitempty"` // Internal levels between consecutive BOS pairs
}

// PatternConfig holds configuration for pattern detection.
type PatternConfig struct {
	// CHOCH (Change of Character) - MANDATORY
	CHOCHTimeframe       string
	CHOCHAnalysisCandles int
	CHOCHSwingLookback   int // Also used for BOS swing validation
	// If enabled, require the break candle to touch (overlap) the liquidation zone
	CHOCHRequireLiquidationZoneTouch bool

	// ============================================
	// Age Validation Settings
	// ============================================
	// CHOCH Structure Break: Max candles from present candle to breaking candle
	CHOCHMaxAgeCandles int
	// Liquidity Sweep: Min candles from present candle to sweep candle (range-bound requirement)
	LiquiditySweepMinAgeCandles int
	// Liquidity Sweep: Max candles from present candle to sweep candle
	LiquiditySweepMaxAgeCandles int
	// FVG: Max candles AFTER the CHOCH breaking candle (FVG before breaking candle is fine)
	FVGMaxAgeAfterCHOCHCandles int
	// FVG: Max candles from CURRENT candle (absolute limit)
	FVGMaxAgeCandles int
	// Order Block: Max candles AFTER the CHOCH breaking candle (OB before breaking candle is fine)
	OrderBlockMaxAgeAfterCHOCHCandles int
	// Order Block: Max candles from CURRENT candle (absolute limit)
	OrderBlockMaxAgeCandles int

	// **CHOCH Algorithm 2: Liquidity Sweep**
	// Detects when price sweeps liquidity above/below a BOS level and rejects with a wick.
	// For bearish: wick goes above BOS high, closes below BOS high
	// For bullish: wick goes below BOS low, closes above BOS low
	// Uses the same CHOCHSwingLookback setting as Algorithm 1
	CHOCHExhaustionEnabled bool // Enable CHOCH detection via liquidity sweep (Algorithm 2)

	// **CHOCH Algorithm 2: Liquidity Sweep Settings**
	CHOCHLiquiditySweepMinWickPct float64 // Minimum wick percentage for liquidity sweep (default: 0.60 = 60%)

	// SMC Order Block Entry - ENABLED
	// Order Block = Last opposite candle before violent move (displacement)
	OrderBlockEnabled           bool
	OrderBlockEntryLevelPct     float64 // Entry level within order block (0.5 = 50% mitigation)
	OrderBlockMinImpulsive      int     // Minimum impulsive candles in the move
	OrderBlockMaxLookback       int     // Maximum candles to look back for OB
	OrderBlockDisplacementMult  float64 // Displacement must be >= this * OB body
	OrderBlockMaxOppositeInMove int     // Max opposite candles allowed within impulsive move
	OrderBlockATRPeriod         int     // ATR period for zone selection (default: 14)
	OrderBlockATRMultiplier     float64 // If candle range > ATR * this, use body (default: 0.5)
	OrderBlockSwingLookback     int     // Swing lookback for BOS validation

	// SMC Fair Value Gap Entry - ALTERNATIVE
	FVGEnabled       bool    // Enable FVG pattern detection
	FVGEntryLevelPct float64 // Entry level within FVG (0.5 = 50% from gap edge)
	FVGMinGapATRPct  float64 // Minimum gap size as % of ATR (0.30 = 30%)
	FVGMitigationPct float64 // Required retracement into FVG (0.618 = 61.8%)
	FVGSwingLookback int     // Lookback candles for swing point detection

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidation LiquidityInvalidationConfig

	// Risk Management Settings
	SLBufferPercent float64 // Stop Loss buffer percentage (e.g., 0.002 = 0.2%)

	// Optional debug hook (for detailed Service C logs).
	// When set, core pattern detection can emit reason-level debug info
	// (e.g., why a breakout candle was invalidated).
	DebugLog func(msg string, fields map[string]any)

	// Logger for Order Block detection (zerolog)
	Logger zerolog.Logger
}

// MarketStructure represents current market structure state for CHOCH analysis
type MarketStructure struct {
	Direction      string  // "bullish", "bearish", "ranged"
	ProtectedSwing float64 // The swing that needs to be broken for CHOCH
	SwingIndex     int     // Index of the protected swing candle
}

// HTFCHOCHConfig holds configuration for Higher Timeframe CHOCH detection.
type HTFCHOCHConfig struct {
	SwingLookback int // Lookback for swing point detection (default: 5 for 4H)
	MinSwings     int // Minimum swings required (default: 3)
	MaxAgeCandles int // Max candles since CHOCH break (0 = no limit)
}

// BOSLevel represents a Break of Structure level
type BOSLevel struct {
	Index     int     `json:"index"`     // Candle index where BOS occurred
	Price     float64 `json:"price"`     // Price level of the BOS (swing high/low that was broken)
	BOSPrice  float64 `json:"bos_price"` // Close price of the BOS candle
	Timestamp int64   `json:"timestamp"` // Unix timestamp of the BOS candle
}

// InternalLevel represents the internal level between two consecutive BOS
type InternalLevel struct {
	Price     float64 `json:"price"`     // The internal low (bearish) or high (bullish) between two BOS
	Index     int     `json:"index"`     // Candle index where the internal level was found
	Timestamp int64   `json:"timestamp"` // Unix timestamp of the internal level candle
	FromBOS   int     `json:"from_bos"`  // Index of the prior BOS (0-based)
	ToBOS     int     `json:"to_bos"`    // Index of the next BOS (0-based)
}

// CHOCHResult represents the result of CHOCH detection
type CHOCHResult struct {
	HasCHOCH        bool
	PrevStructure   string
	NewStructure    string
	ProtectedSwing  float64
	SwingIndex      int    // Index of the protected swing candle
	SwingType       string // "higher_low" or "lower_high"
	BreakPrice      float64
	BreakCandleIdx  int
	BreakCandleIdxs []int // All break candle indices for zone validation
	// Latest swing point for entry calculation (tighter SL)
	LatestSwingPrice float64 // Price of the latest swing point (for entry/SL)
	LatestSwingIndex int     // Index of the latest swing point
	// POI Zone: From extreme swing to CHOCH break candle
	POIZoneHigh     float64 // High of the POI zone
	POIZoneLow      float64 // Low of the POI zone
	POIZoneStartIdx int     // Start index (extreme swing candle)
	POIZoneEndIdx   int     // End index (CHOCH break candle)
	// Internal level between last two BOS (the level that must be broken for CHOCH)
	InternalLevel    float64 // The internal low/high between last two BOS
	InternalLevelIdx int     // Index of the candle with the internal level
	// All BOS levels found during analysis
	BOSLevels []BOSLevel `json:"bos_levels,omitempty"`
	// All internal levels between consecutive BOS pairs
	InternalLevels []InternalLevel `json:"internal_levels,omitempty"`
}

// CHOCHConfirmationResult represents the result of Liquidity Sweep (Algorithm 2) detection
type CHOCHConfirmationResult struct {
	HasConfirmation    bool    // Whether liquidity sweep was detected
	Direction          string  // "bullish" or "bearish" - the NEW direction after sweep
	ExhaustedSwing1    float64 // First swing point (the one that was NOT taken out)
	ExhaustedSwing2    float64 // Second swing point (failed to take out the first)
	ExhaustedSwing1Idx int     // Index of first swing
	ExhaustedSwing2Idx int     // Index of second swing (failed attempt)
	ExtremeSwingPrice  float64 // The extreme swing that penetrated the zone
	ExtremeSwingIdx    int     // Index of the extreme swing
	SLPrice            float64 // Stop loss price (at the extreme swing)
	// Intermediate swing validation (price must take out swing between extreme and failed)
	IntermediateSwingPrice float64 // Price of the intermediate swing that was taken out
	IntermediateSwingIdx   int     // Index of the intermediate swing
	IntermediateSwingTaken bool    // Whether the intermediate swing was taken out
	// POI Zone: From extreme swing to CHOCH candle (failed swing)
	POIZoneHigh     float64 // High of the POI zone
	POIZoneLow      float64 // Low of the POI zone
	POIZoneStartIdx int     // Start index (extreme swing candle)
	POIZoneEndIdx   int     // End index (failed swing candle)
	// BOS Levels for visualization
	BOSLevels []BOSLevel // All BOS levels found during detection
}

// OrderBlock represents an Order Block structure for SMC
type OrderBlock struct {
	StartIdx          int     // Start index of the order block
	EndIdx            int     // End index of the order block
	High              float64 // High of the order block
	Low               float64 // Low of the order block
	Direction         string  // "bullish" or "bearish"
	Age               int     // Age in candles
	Strength          float64 // Strength score (0.0 to 1.0)
	IsValid           bool    // Is the order block still valid
	ImpulsiveStartIdx int     // Index where impulsive move starts (OB candle index)
	ImpulsiveEndIdx   int     // Index where impulsive move ends
}

// OrderBlockConfig holds configuration for Order Block detection.
type OrderBlockConfig struct {
	MinImpulsive      int     // Minimum impulsive candles in the move
	MaxLookback       int     // Maximum candles to look back for OB
	DisplacementMult  float64 // Displacement must be >= this * OB body
	MaxOppositeInMove int     // Max opposite candles allowed within impulsive move
	ATRPeriod         int     // ATR period for zone selection (default: 14)
	ATRMultiplier     float64 // If candle range > ATR * this, use body instead of range (default: 0.5)
	SwingLookback     int     // Swing lookback for BOS validation (uses existing swing_point_lookback)
}

// OrderBlockResult represents a detected Order Block with full details.
type OrderBlockResult struct {
	CandleIdx         int     // Index of the OB candle
	Candle            Candle  // The OB candle itself
	High              float64 // Zone high (body high)
	Low               float64 // Zone low (body low)
	Direction         string  // "bullish" or "bearish"
	Strength          float64 // Displacement ratio (displacement / body)
	ImpulsiveCount    int     // Number of impulsive candles
	OppositeCount     int     // Number of opposite candles in move
	Age               int     // Candles from end
	ImpulsiveEndIdx   int     // Index where impulsive move ends
	ImpulsiveStartIdx int     // Index where impulsive move starts
}

// ImpulsiveMove holds information about a detected impulsive move.
type ImpulsiveMove struct {
	OBCandleIdx   int // Index of the Order Block candle (first opposite candle where move breaks)
	EndIdx        int // Last candle index of the impulsive move
	Count         int // Number of impulsive candles in the move
	OppositeCount int // Number of opposite candles within the move (before it breaks)
}

// ConfirmationResult holds the result of an LTF confirmation pattern check.
type ConfirmationResult struct {
	Type      string  // Pattern type: "zone_rejection", "engulfing", "morning_star", "evening_star", "tweezer_top", "tweezer_bottom", "three_white_soldiers", "three_black_crows"
	CandleIdx int     // Index of the confirmation candle (last candle of the pattern)
	Candle    *Candle // The confirmation candle
	StopLoss  float64 // Stop loss price (extreme of last 5 candles - high for short, low for long)
}

// EntryZone represents a valid entry zone (FVG or Order Block).
type EntryZone struct {
	Type           string  // "fvg" or "order_block"
	High           float64 // Zone high
	Low            float64 // Zone low
	EntryPrice     float64 // Suggested entry price
	StopLoss       float64 // Suggested stop loss
	TouchCandleIdx int     // Index of the candle that touched the zone
}

// CandlestickConfig holds configuration for candlestick pattern detection.
type CandlestickConfig struct {
	// Engulfing pattern
	EngulfingMinBodyRatio float64
	EngulfingMaxWickRatio float64 // Max wick as % of candle range (0.3 = 30%)

	// Star patterns (Morning Star, Evening Star)
	StarBodyRatio           float64
	ThreeConsecutiveMinBody float64

	// Tweezer patterns
	TweezerTolerancePct float64

	// Three White Soldiers / Three Black Crows
	ThreeConsecutiveMaxWick float64
}

// EQHLResult holds the result of an equal highs/lows search.
type EQHLResult struct {
	Price     float64
	CandleIdx int
}
