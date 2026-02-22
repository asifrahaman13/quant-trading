package models

// PatternType represents the type of trading pattern.
type PatternType string

const (
	// Pure SMC Patterns Only
	PatternCHOCH      PatternType = "choch"       // MANDATORY: Change of Character (Confirmation)
	PatternOrderBlock PatternType = "order_block" // OPTIONAL: Order Block Entry Tool
	PatternFVG        PatternType = "fvg"         // OPTIONAL: Fair Value Gap Entry Tool (Alternative to Order Block)

	// Legacy patterns - ALL DISABLED for pure SMC
	PatternSwingPoint     PatternType = "swing_point"     // DISABLED
	PatternBreakoutCandle PatternType = "breakout_candle" // DISABLED
	PatternDisplacement   PatternType = "displacement"    // DISABLED
	PatternSMCBlindLimit  PatternType = "smc_blind_limit" // DISABLED
	PatternTouchAndGo     PatternType = "touch_and_go"    // SMC Tap and Go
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
	CHOCHOnlyDirectEntry bool    // Skip FVG/OB/TouchAndGo entirely, only use CHOCH direct entry
	CHOCHEntryLevelPct   float64 // Entry level between swing extreme and break candle (0.5 = 50%)

	// SMC Order Block Entry - ENABLED
	OrderBlockEnabled                     bool
	OrderBlockRequireLiquidationZoneTouch bool    // Order Block MUST be within liquidation zone
	OrderBlockMinCandles                  int     // Minimum candles for valid order block (3+ candles)
	OrderBlockMaxAgeCandles               int     // Maximum age of order block in candles
	OrderBlockValidation                  bool    // Enable order block quality validation
	OrderBlockEntryLevelPct               float64 // Entry level within order block (0.5 = 50% mitigation)
	OrderBlockMinStrength                 float64 // Minimum strength score for valid order block

	// SMC Fair Value Gap Entry - ALTERNATIVE
	FVGEnabled                     bool    // Enable FVG pattern detection
	FVGRequireLiquidationZoneTouch bool    // FVG MUST be within liquidation zone - non negotiable
	FVGEntryLevelPct               float64 // Entry level within FVG (0.1 = 10% from gap bottom for higher fill rate)
	FVGSelectionStrategy           string  // "first" for oldest FVG, "last" for newest FVG
	FVGMinGapATRPct                float64 // Minimum gap size as % of ATR (0.30 = 30%)

	// SMC Touch and Go Entry - TAP PATTERN
	TouchAndGoEnabled         bool    // Enable Touch and Go pattern detection
	TouchAndGoLookback        int     // Number of candles to look back for tap pattern
	TouchAndGoMinWickPct      float64 // Minimum wick percentage for valid tap
	TouchAndGoRespectLookback int     // N candles before tap must respect zone

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidation LiquidityInvalidationConfig

	// Risk Management Settings
	SLBufferPercent float64 // Stop Loss buffer percentage (e.g., 0.002 = 0.2%)

	// Optional debug hook (for detailed Service C logs).
	// When set, core pattern detection can emit reason-level debug info
	// (e.g., why a breakout candle was invalidated).
	DebugLog func(msg string, fields map[string]any)
}

// MarketStructure represents current market structure state for CHOCH analysis
type MarketStructure struct {
	Direction      string  // "bullish", "bearish", "ranged"
	ProtectedSwing float64 // The swing that needs to be broken for CHOCH
	SwingIndex     int     // Index of the protected swing candle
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
