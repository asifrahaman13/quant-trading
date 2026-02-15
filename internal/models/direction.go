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
}

// AnalysisResult holds the result of a symbol analysis.
type AnalysisResult struct {
	Symbol    string
	Direction string
	Error     error
}
