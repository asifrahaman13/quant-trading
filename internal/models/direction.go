package models

// AnalysisResult holds the result of a symbol analysis.
type AnalysisResult struct {
	Symbol           string
	Direction        string
	Error            error
	HasCHOCH         bool                // Whether CHOCH was detected for this symbol
	CHOCHFrom        string              // Previous direction before CHOCH (e.g., "bearish" -> "bullish")
	CHOCHBrokenLevel float64             // The external level that was broken to trigger CHOCH
	CHOCHExtreme     float64             // The extreme swing point (lowest low or highest high)
	CHOCHPrevSwing   float64             // The previous swing point (same type as extreme)
	DirectionData    *DirectionCacheData // Pre-built cache data for bulk publishing
}

// SMCStructureEvent represents a BOS or CHOCH event in the market structure.
type SMCStructureEvent struct {
	Type           string  // StructureEventBOS or StructureEventCHOCH
	Direction      string  // Direction AFTER this event (bullish/bearish)
	SwingType      string  // SwingTypeHigh or SwingTypeLow - which swing was broken
	SwingPrice     float64 // Price of the broken swing
	SwingIndex     int     // Index of the broken swing candle
	BreakPrice     float64 // Price at which the break occurred
	BreakIndex     int     // Index of the break candle
	BreakTimestamp int64   // Timestamp of the break
}

// SMCDirectionResult contains the result of pure SMC direction analysis.
type SMCDirectionResult struct {
	Direction         string              // Current market direction (bullish/bearish/unknown)
	PreviousDirection string              // Direction before the latest event
	StructureEvents   []SMCStructureEvent // All BOS/CHOCH events detected
	LatestEvent       *SMCStructureEvent  // Most recent structure event
	SwingHighs        []SwingPoint        // All swing highs detected
	SwingLows         []SwingPoint        // All swing lows detected
	BOSLevels         []BOSLevel          // BOS levels for downstream use
	InternalLevels    []InternalLevel     // Internal levels between BOS
	HasCHOCH          bool                // Whether a CHOCH was detected
	CHOCHFrom         string              // Direction before CHOCH
	CHOCHTo           string              // Direction after CHOCH
}

// SMCDirectionConfig holds configuration for SMC direction analysis.
type SMCDirectionConfig struct {
	SwingLookback int  // Lookback for swing point detection (default: 5)
	MinSwings     int  // Minimum swings required to establish direction (default: 2)
	MaxAgeCandles int  // Maximum age of structure events to consider (0 = no limit)
	DebugEnabled  bool // Enable debug logging
}

// DefaultSMCDirectionConfig returns default configuration for SMC direction analysis.
func DefaultSMCDirectionConfig() SMCDirectionConfig {
	return SMCDirectionConfig{
		SwingLookback: 5,
		MinSwings:     2,
		MaxAgeCandles: 0,
		DebugEnabled:  false,
	}
}
