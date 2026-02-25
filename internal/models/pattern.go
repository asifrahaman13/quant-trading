package models

import "github.com/rs/zerolog"

// PatternType represents the type of trading pattern.
type PatternType string

const (
	// Pure SMC Patterns Only
	PatternCHOCH         PatternType = "choch"          // MANDATORY: Change of Character (Confirmation)
	PatternOrderBlock    PatternType = "order_block"    // OPTIONAL: Order Block Entry Tool
	PatternFVG           PatternType = "fvg"            // OPTIONAL: Fair Value Gap Entry Tool (Alternative to Order Block)
	PatternAggressiveFVG PatternType = "aggressive_fvg" // OPTIONAL: Aggressive FVG Entry (no CHOCH required)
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

	// CHOCH Swing Point Information (for database analytics)
	CHOCHSwingPoint *CHOCHSwingPointInfo
}

// CHOCHSwingPointInfo contains information about the swing point that caused CHOCH
type CHOCHSwingPointInfo struct {
	SwingPrice     float64 `json:"swing_price"`     // Price level of the protected swing
	SwingIndex     int     `json:"swing_index"`     // Candle index where swing was formed
	SwingType      string  `json:"swing_type"`      // "higher_low" or "lower_high"
	SwingTimestamp string  `json:"swing_timestamp"` // When the swing point was formed
	BreakIndex     int     `json:"break_index"`     // Candle index where CHOCH break occurred
	BreakPrice     float64 `json:"break_price"`     // Price at which structure was broken
	BreakTimestamp string  `json:"break_timestamp"` // When the structure break occurred
}

// PatternConfig holds configuration for pattern detection.
type PatternConfig struct {
	// CHOCH (Change of Character) Entry - ENABLED
	CHOCHEnabled         bool
	CHOCHTimeframe       string
	CHOCHCandles         int
	CHOCHAnalysisCandles int
	CHOCHSwingLookback   int
	// If enabled, require the break candle to touch (overlap) the liquidation zone
	CHOCHRequireLiquidationZoneTouch bool

	// **CHOCH Validation - Age Limit**
	CHOCHMaxAgeCandles int // Maximum age of CHOCH break in candles (default: 5)

	// **CHOCH Break Confirmation Settings**
	CHOCHConfirmationEnabled       bool // Enable additional confirmation after break candle
	CHOCHConfirmationLookback      int  // Check confirmation in next N candles after break
	CHOCHConfirmationRequiredCount int  // Minimum number of candles that must respect the broken level

	// If enabled, use CHOCH break candle as direct entry (no need for OB/FVG)
	CHOCHAsDirectEntry   bool
	CHOCHOnlyDirectEntry bool    // Skip FVG/OB entirely, only use CHOCH direct entry
	CHOCHEntryLevelPct   float64 // Entry level between swing extreme and break candle (0.5 = 50%)

	// SMC Order Block Entry - ENABLED
	// Order Block = Last opposite candle before violent move (displacement)
	OrderBlockEnabled                     bool
	OrderBlockRequireLiquidationZoneTouch bool    // Order Block MUST be within liquidation zone
	OrderBlockEntryLevelPct               float64 // Entry level within order block (0.5 = 50% mitigation)
	OrderBlockMinImpulsive                int     // Minimum impulsive candles in the move
	OrderBlockMaxLookback                 int     // Maximum candles to look back for OB
	OrderBlockDisplacementMult            float64 // Displacement must be >= this * OB body
	OrderBlockMaxOppositeInMove           int     // Max opposite candles allowed within impulsive move

	// SMC Fair Value Gap Entry - ALTERNATIVE
	FVGEnabled                     bool    // Enable FVG pattern detection
	FVGRequireLiquidationZoneTouch bool    // FVG MUST be within liquidation zone - non negotiable
	FVGEntryLevelPct               float64 // Entry level within FVG (0.1 = 10% from gap bottom for higher fill rate)
	FVGSelectionStrategy           string  // "first" for oldest FVG, "last" for newest FVG
	FVGMinGapATRPct                float64 // Minimum gap size as % of ATR (0.30 = 30%)

	// Aggressive Entry - FVG after zone cross (no CHOCH required)
	AggressiveEntryEnabled      bool    // Enable aggressive FVG entry
	AggressiveEntryLevelPct     float64 // Entry level within FVG (0.50 = 50% of gap)
	AggressiveMinGapATRPct      float64 // Minimum gap size as % of ATR
	AggressiveMaxLookback       int     // Max candles to look back for FVG after zone cross
	AggressiveSelectionStrategy string  // "first" or "last" FVG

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
}

// OrderBlock represents an Order Block structure for SMC
type OrderBlock struct {
	StartIdx  int     // Start index of the order block
	EndIdx    int     // End index of the order block
	High      float64 // High of the order block
	Low       float64 // Low of the order block
	Direction string  // "bullish" or "bearish"
	Age       int     // Age in candles
	Strength  float64 // Strength score (0.0 to 1.0)
	IsValid   bool    // Is the order block still valid
}

// OrderBlockConfig holds configuration for Order Block detection.
type OrderBlockConfig struct {
	MinImpulsive      int     // Minimum impulsive candles in the move
	MaxLookback       int     // Maximum candles to look back for OB
	DisplacementMult  float64 // Displacement must be >= this * OB body
	MaxOppositeInMove int     // Max opposite candles allowed within impulsive move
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
