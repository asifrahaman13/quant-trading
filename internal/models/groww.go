package models

// GrowwInstrument represents a tradable instrument on Groww.
// Kept in models so exchange clients stay thin.
type GrowwInstrument struct {
	Exchange         string  `json:"exchange"`
	ExchangeToken    string  `json:"exchange_token"`
	TradingSymbol    string  `json:"trading_symbol"`
	GrowwSymbol      string  `json:"groww_symbol"`
	Name             string  `json:"name"`
	InstrumentType   string  `json:"instrument_type"`
	Segment          string  `json:"segment"`
	LotSize          int     `json:"lot_size"`
	TickSize         float64 `json:"tick_size"`
	ExpiryDate       string  `json:"expiry_date"`
	StrikePrice      float64 `json:"strike_price"`
	UnderlyingSymbol string  `json:"underlying_symbol"`
}
