package models

import "github.com/rs/zerolog"

// PatternType represents the type of trading pattern.
type PatternType string

const (
	// Trading Patterns
	PatternCHOCH           PatternType = "choch"            // MANDATORY: Change of Character (Confirmation)
	PatternOrderBlock      PatternType = "order_block"      // OPTIONAL: Order Block Entry Tool
	PatternFVG             PatternType = "fvg"              // OPTIONAL: Fair Value Gap Entry Tool (Alternative to Order Block)
	PatternVolumeRejection PatternType = "volume_rejection" // Volume rejection with confirmation
	PatternVolumeProfile   PatternType = "volume_profile"   // Volume Profile CHOCH (HVN breakout)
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
	// Entry Price - calculated from actual structure (Order Block or FVG range)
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
	// Liquidity Sweep specific fields
	SweepCandleIdx  int     `json:"sweep_candle_idx,omitempty"`  // Index of the sweep candle
	SweepCandleTime int64   `json:"sweep_candle_time,omitempty"` // Timestamp of the sweep candle
	SweepHigh       float64 `json:"sweep_high,omitempty"`        // High of the sweep candle
	SweepLow        float64 `json:"sweep_low,omitempty"`         // Low of the sweep candle
}

// VolumeRejectionResult holds the result of volume rejection pattern detection.
type VolumeRejectionResult struct {
	Found     bool   // Whether a valid pattern was found
	Direction string // "bullish" or "bearish"

	// Rejection candle info
	RejectionCandleIdx  int     // Index of the rejection candle
	RejectionCandleTime int64   // Timestamp of the rejection candle
	RejectionHigh       float64 // High of the rejection candle
	RejectionLow        float64 // Low of the rejection candle
	RejectionOpen       float64 // Open of the rejection candle
	RejectionClose      float64 // Close of the rejection candle
	RejectionVolume     float64 // Volume of the rejection candle
	RejectionWickPct    float64 // Wick percentage of the rejection candle

	// Confirmation candle info
	ConfirmationCandleIdx  int     // Index of the confirmation candle
	ConfirmationCandleTime int64   // Timestamp of the confirmation candle
	ConfirmationHigh       float64 // High of the confirmation candle
	ConfirmationLow        float64 // Low of the confirmation candle
	ConfirmationOpen       float64 // Open of the confirmation candle
	ConfirmationClose      float64 // Close of the confirmation candle
	ConfirmationVolume     float64 // Volume of the confirmation candle
	ConfirmationBodyPct    float64 // Body percentage of the confirmation candle

	// Volume stats
	AverageVolume float64 // Average volume used for comparison

	// Total candles analyzed (for age calculation)
	TotalCandles int

	// Trade levels
	EntryPrice float64 // Suggested entry price (confirmation candle close)
	StopLoss   float64 // Stop loss level (beyond rejection candle wick)

	// Refined fib POI from last BOS (choch_poi_zone_fib_level), same math as CHOCH/VP — not full rejection range.
	POIZone *WatchlistPOIZoneData `json:"poi_zone,omitempty"`
}

// PatternConfigs holds configuration for different pattern types.
type PatternConfigs struct {
	VolumeRejection VolumeRejectionPatternEntry
	VolumeProfile   VolumeProfilePatternEntry
	StructureBreak  PatternConfigEntry
	LiquiditySweep  PatternConfigEntry
	BOSChainAligned PatternConfigEntry
	FVG             PatternConfigEntry
	OrderBlock      PatternConfigEntry
}

// PatternConfigEntry holds configuration for a single pattern type.
type PatternConfigEntry struct {
	Name           string // Display name for the pattern
	Priority       int    // Lower number = higher priority
	EntryType      string // "direct_entry" or "entry_on_choch"
	MaxAgeCandles  int    // Max age of pattern for entry validity
	MaxAgeAfterBOS int    // Max candles after latest BOS for CHOCH break
	// MaxAgeAfterLastBOSCandles limits how many candles after the latest LTF BOS
	// the pattern is allowed to form and still be considered relevant.
	MaxAgeAfterLastBOSCandles int
	// FibLevel is used by patterns that publish fib-based POI zones.
	FibLevel float64
}

// VolumeRejectionPatternEntry holds configuration for volume rejection pattern.
type VolumeRejectionPatternEntry struct {
	Name           string // Display name for the pattern
	Priority       int    // Lower number = higher priority
	EntryType      string // "direct_entry" or "entry_on_choch"
	MaxAgeCandles  int    // Max age of pattern for entry validity
	MaxAgeAfterBOS int    // Max candles after latest BOS for CHOCH break

	// Volume Rejection specific settings
	RejectionVolumeMult    float64 // Volume multiplier for rejection candle (2.0 = 2x avg)
	RejectionMinWickPct    float64 // Min wick % for rejection candle (0.30 = 30%)
	ConfirmationVolumeMult float64 // Volume multiplier for confirmation candle (1.5 = 1.5x avg)
	ConfirmationMinBodyPct float64 // Min body % for confirmation candle (0.80 = 80%)
	ConfirmationLookback   int     // Max candles to look for confirmation after rejection
	VolumeAvgPeriod        int     // Number of candles to calculate average volume
}

// VolumeProfilePatternEntry holds configuration for volume profile CHOCH pattern.
type VolumeProfilePatternEntry struct {
	Name           string // Display name for the pattern
	Priority       int    // Lower number = higher priority
	EntryType      string // "direct_entry" or "entry_on_choch"
	MaxAgeCandles  int    // Max age of pattern for entry validity
	MaxAgeAfterBOS int    // Max candles after latest BOS for CHOCH break
	Enabled        bool   // Enable/disable volume profile CHOCH detection

	// Volume Profile specific settings
	NumLevels      int     // Number of price levels for VP calculation (default: 500)
	MinHVNs        int     // Minimum HVNs required for CHOCH (default: 1)
	HVNBreakoutPct float64 // % above/below HVN to confirm breakout (default: 0.001 = 0.1%)

	// KDE-based HVN detection parameters
	BandwidthFactor    float64 `yaml:"bandwidth_factor"`     // Multiplier for computed bandwidth (default: 1.0)
	MinProminenceRatio float64 `yaml:"min_prominence_ratio"` // Min peak prominence relative to max (default: 0.15)
	HVNBoundaryRatio   float64 `yaml:"hvn_boundary_ratio"`   // Density ratio for HVN boundaries (default: 0.5)
}

// PatternConfig holds configuration for pattern detection.
type PatternConfig struct {
	// CHOCH (Change of Character) - MANDATORY
	CHOCHTimeframe       string
	CHOCHAnalysisCandles int
	CHOCHSwingLookback   int // Also used for BOS swing validation
	// If enabled, require the break candle to touch (overlap) the liquidation zone
	CHOCHRequireLiquidationZoneTouch bool
	// If enabled, require the BOS extreme point to touch the liquidation zone before considering FVG patterns (BOS-based).
	// NOTE: This is separate from CHOCHRequireLiquidationZoneTouch.
	FVGRequireLiquidationZoneTouch bool
	// If enabled, require the BOS extreme point to touch the liquidation zone before considering Order Block patterns (BOS-based).
	// NOTE: This is separate from CHOCHRequireLiquidationZoneTouch.
	OrderBlockRequireLiquidationZoneTouch bool
	// POI Zone Fibonacci level (0.382 = 38.2% retracement from the extreme)
	CHOCHPOIZoneFibLevel float64

	// ============================================
	// Age Validation Settings
	// ============================================
	// CHOCH Structure Break: Max candles from present candle to breaking candle (legacy fallback)
	CHOCHMaxAgeCandles int
	// CHOCH: Max candles AFTER the latest BOS the CHOCH break can occur
	// If the CHOCH break happens too long after the last BOS, it's considered stale.
	CHOCHMaxAgeAfterBOS int
	// FVG: Max candles AFTER the CHOCH breaking candle (FVG before breaking candle is fine)
	FVGMaxAgeAfterCHOCHCandles int
	// FVG: Max candles from CURRENT candle (absolute limit)
	FVGMaxAgeCandles int
	// FVG: Max candles AFTER the latest LTF BOS candle index
	FVGMaxAgeAfterLastBOSCandles int
	// Order Block: Max candles AFTER the CHOCH breaking candle (OB before breaking candle is fine)
	OrderBlockMaxAgeAfterCHOCHCandles int
	// Order Block: Max candles from CURRENT candle (absolute limit)
	OrderBlockMaxAgeCandles int
	// Order Block: Max candles AFTER the latest LTF BOS candle index
	OrderBlockMaxAgeAfterLastBOSCandles int

	// **CHOCH Algorithm 2: Liquidity Sweep**
	// Detects when price sweeps liquidity above/below a BOS level and rejects with a wick.
	// For bearish: wick goes above BOS high, closes below BOS high
	// For bullish: wick goes below BOS low, closes above BOS low
	// Uses the same CHOCHSwingLookback setting as Algorithm 1
	CHOCHExhaustionEnabled bool // Enable CHOCH detection via liquidity sweep (Algorithm 2)

	// **CHOCH Algorithm 2: Liquidity Sweep Settings**
	CHOCHLiquiditySweepMinWickPct float64 // Minimum wick percentage for liquidity sweep (default: 0.60 = 60%)

	// **Internal Level Retracement Validation**
	// For an internal level to be valid for CHOCH, price must retrace at least this percentage
	// into the range between the previous BOS and previous internal level.
	// 0.5 = 50% retracement required (default)
	CHOCHInternalRetracementPct float64

	// Order Block Entry - ENABLED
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

	// Fair Value Gap Entry - ALTERNATIVE
	FVGEnabled       bool    // Enable FVG pattern detection
	FVGEntryLevelPct float64 // Entry level within FVG (0.5 = 50% from gap edge)
	FVGMinGapATRPct  float64 // Minimum gap size as % of ATR (0.30 = 30%)
	FVGSwingLookback int     // Lookback candles for swing point detection
	// FVG impulse-volume confirmation (conviction filter)
	FVGImpulseVolumeMult float64 // C2 volume must be >= avgVolume * this (0 disables)
	FVGVolumeAvgPeriod   int     // Avg volume lookback window (candles)
	// FVG impulse wick filter (conviction filter)
	FVGMaxWickPct float64 // max(upperWick, lowerWick)/range <= this (0 disables)

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidation LiquidityInvalidationConfig

	// Price Movement Validation
	// Skip publishing watchlist data if price has moved more than this % of the CHOCH range
	// after the break. Prevents stale entries where price already moved significantly.
	MaxPriceMovementPct float64

	// Pattern-specific configurations (entry behavior, priority)
	Patterns PatternConfigs

	// Optional debug hook (for detailed Service C logs).
	// When set, core pattern detection can emit reason-level debug info
	// (e.g., why a breakout candle was invalidated).
	DebugLog func(msg string, fields map[string]any)

	// Logger for Order Block detection (zerolog)
	Logger zerolog.Logger
}

// BOSLevel represents a Break of Structure level
type BOSLevel struct {
	Index         int     `json:"index"`          // Candle index where BOS occurred
	Price         float64 `json:"price"`          // Price level of the BOS (swing high/low that was broken)
	BOSPrice      float64 `json:"bos_price"`      // Close price of the BOS candle
	Timestamp     int64   `json:"timestamp"`      // Unix timestamp of the BOS candle
	IsValid       bool    `json:"is_valid"`       // Whether this BOS is still valid (not invalidated by later structure)
	InvalidatedBy int     `json:"invalidated_by"` // Candle index that invalidated this BOS (-1 if valid)
}

// InternalLevel represents the internal level between two consecutive BOS
type InternalLevel struct {
	Price          float64 `json:"price"`           // The internal low (bearish) or high (bullish) between two BOS
	Index          int     `json:"index"`           // Candle index where the internal level was found
	Timestamp      int64   `json:"timestamp"`       // Unix timestamp of the internal level candle
	FromBOS        int     `json:"from_bos"`        // Index of the prior BOS (0-based)
	ToBOS          int     `json:"to_bos"`          // Index of the next BOS (0-based)
	IsValid        bool    `json:"is_valid"`        // Whether this internal level is valid for CHOCH
	RetracementPct float64 `json:"retracement_pct"` // Actual retracement percentage achieved (0.0 to 1.0)
	InvalidReason  string  `json:"invalid_reason"`  // "no_retracement" or "structure_broken" or ""
	InvalidatedBy  int     `json:"invalidated_by"`  // Candle index that invalidated this level (-1 if valid)
}

// CHOCHAlgorithm represents the algorithm used for CHOCH detection
type CHOCHAlgorithm string

const (
	CHOCHAlgorithmStructureBreak CHOCHAlgorithm = "structure_break"
	CHOCHAlgorithmLiquiditySweep CHOCHAlgorithm = "liquidity_sweep"
)

// DisplayName returns the human-readable display name for the algorithm
func (a CHOCHAlgorithm) DisplayName() string {
	switch a {
	case CHOCHAlgorithmLiquiditySweep:
		return EntryZoneTypeLiquiditySweep
	default:
		return EntryZoneTypeChangeOfChar
	}
}

// CHOCHResult represents the result of CHOCH detection
type CHOCHResult struct {
	HasCHOCH        bool
	Algorithm       CHOCHAlgorithm // "structure_break" or "liquidity_sweep"
	PrevStructure   string
	NewStructure    string
	ProtectedSwing  float64
	SwingIndex      int    // Index of the protected swing candle
	SwingType       string // "higher_low" or "lower_high"
	BreakPrice      float64
	BreakCandleIdx  int
	BreakCandleIdxs []int // All break candle indices for zone validation
	CandleCount     int   // Total number of candles analyzed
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

	// Liquidity Sweep specific fields
	SweepCandleIdx int     // Index of the sweep candle (for liquidity_sweep algorithm)
	SweepHigh      float64 // High of the sweep candle
	SweepLow       float64 // Low of the sweep candle
}

// OrderBlock represents an Order Block structure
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

// EQHLResult holds the result of an equal highs/lows search.
type EQHLResult struct {
	Price     float64
	CandleIdx int
}

// BOSInfo holds information about a Break of Structure point.
type BOSInfo struct {
	Idx   int
	Level float64
}
