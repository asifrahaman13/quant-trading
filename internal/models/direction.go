package models

import (
	"time"
)

// StructureBreakEvent represents a detected structure break
type StructureBreakEvent struct {
	BreakType             string    `json:"break_type"` // "higher_high_break", "lower_low_break"
	PreviousDirection     string    `json:"previous_direction"`
	PotentialNewDirection string    `json:"potential_new_direction"`
	KeyLevel              float64   `json:"key_level"`
	BreakPrice            float64   `json:"break_price"`
	Significance          float64   `json:"significance"` // Percentage break beyond key level
	BreakCandle           Candle    `json:"break_candle"`
	RequiresConfirmation  bool      `json:"requires_confirmation"`
	DetectedAt            time.Time `json:"detected_at"`
}

// StructureTransition represents an ongoing structure transition
type StructureTransition struct {
	Symbol              string              `json:"symbol"`
	BreakEvent          StructureBreakEvent `json:"break_event"`
	TransitionStartTime time.Time           `json:"transition_start_time"`
	CandlesSinceBreak   int                 `json:"candles_since_break"`
	ConfirmationPending bool                `json:"confirmation_pending"`
	Confirmed           bool                `json:"confirmed"`
}

// DirectionResult holds the result of direction analysis.
type DirectionResult struct {
	Direction              string
	FilteredHighs          []SwingPoint
	FilteredLows           []SwingPoint
	TiebreakerInconclusive bool
	Reason                 string
	CandlesAnalyzed        int
}

// CascadeResult holds the result of cascade direction detection.
type CascadeResult struct {
	Direction     string
	RawHighs      []SwingPoint // All detected swing highs (unfiltered)
	RawLows       []SwingPoint // All detected swing lows (unfiltered)
	FilteredHighs []SwingPoint
	FilteredLows  []SwingPoint
	CascadeLevel  int
	ConfigUsed    []int
	Candles       CandleSlice
	Confidence    float64
	// Structure change context
	PreviousDirection        string
	PendingDirection         string
	TransitionMode           bool
	StructureChangeConfirmed bool
	// HTF CHOCH detection result
	HTFCHOCHResult *HTFCHOCHResult
}

// HTFCHOCHResult holds the result of Higher Timeframe CHOCH detection
type HTFCHOCHResult struct {
	HasCHOCH           bool       `json:"has_choch"`
	PreviousDirection  string     `json:"previous_direction"`   // Direction before CHOCH
	NewDirection       string     `json:"new_direction"`        // Direction after CHOCH
	ExtremeSwingPoint  SwingPoint `json:"extreme_swing_point"`  // The extreme point (lowest low or highest high)
	PreviousSwingPoint SwingPoint `json:"previous_swing_point"` // The previous swing point (same type as extreme)
	BrokenSwingPoint   SwingPoint `json:"broken_swing_point"`   // The external level that was broken (high between lows, or low between highs)
	BreakCandleIdx     int        `json:"break_candle_idx"`     // Index of the candle that broke the swing
	BreakPrice         float64    `json:"break_price"`          // Price at which the break occurred
	LiquidationOrigin  float64    `json:"liquidation_origin"`   // Price to mark liquidation from (extreme point)
}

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
