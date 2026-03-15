package dto

// LiquidationZone represents a zone for chart display.
type LiquidationZone struct {
	Price  float64 `json:"price"`
	Low    float64 `json:"low,omitempty"`
	High   float64 `json:"high,omitempty"`
	Side   string  `json:"side"`
	Type   string  `json:"type"`
	Origin string  `json:"origin,omitempty"`
}

// ChartCandle represents a candlestick for chart display.
type ChartCandle struct {
	Time  int64   `json:"time"`
	Open  float64 `json:"open"`
	High  float64 `json:"high"`
	Low   float64 `json:"low"`
	Close float64 `json:"close"`
}

// PrecisionResponse represents the precision response for a symbol.
type PrecisionResponse struct {
	Symbol    string `json:"symbol"`
	Precision int    `json:"precision"`
}
