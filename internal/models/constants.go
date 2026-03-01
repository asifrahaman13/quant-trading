package models

// Service name constants
const (
	ServiceDirection    = "service_direction"
	ServiceExecution    = "service_execution"
	ServiceLiquidation  = "service_liquidation"
	ServiceWatchlist    = "service_watchlist"
	ServiceOrderManager = "service_order_manager"
)

// Log file path constants
const (
	LogFileDirection    = "logs/service_direction.log"
	LogFileExecution    = "logs/service_execution.log"
	LogFileLiquidation  = "logs/service_liquidation.log"
	LogFileWatchlist    = "logs/service_watchlist.log"
	LogFileOrderManager = "logs/service_order_manager.log"
)

// Direction constants for market structure
const (
	DirectionBullish = "bullish"
	DirectionBearish = "bearish"
	DirectionRanged  = "ranged"
	DirectionUnknown = "unknown"
)

// CandleColor constants for candle type (bullish/bearish)
const (
	CandleColorBullish = "bullish" // Green candle: Close > Open
	CandleColorBearish = "bearish" // Red candle: Close < Open
)

// TradeSide constants for trade direction
const (
	TradeSideLong  = "long"
	TradeSideShort = "short"
)

// OrderSide constants for order side
const (
	OrderSideBuy  = "buy"
	OrderSideSell = "sell"
)

// ZoneType constants for support/resistance zones
const (
	ZoneTypeSupport    = "support"
	ZoneTypeResistance = "resistance"
	ZoneTypeDemand     = "demand"
	ZoneTypeSupply     = "supply"
)

// FVGType constants for Fair Value Gap types
const (
	FVGTypeBullish = "bullish"
	FVGTypeBearish = "bearish"
)

// BreakType constants for structure breaks
const (
	BreakTypeHigherHighBreak = "higher_high_break"
	BreakTypeLowerLowBreak   = "lower_low_break"
)

// IsValidDirection checks if a direction string is valid
func IsValidDirection(direction string) bool {
	return direction == DirectionBullish || direction == DirectionBearish || direction == DirectionRanged
}

// DirectionToOrderSide converts a trade direction to order side
func DirectionToOrderSide(direction string) string {
	if direction == TradeSideLong || direction == DirectionBullish {
		return OrderSideBuy
	}
	return OrderSideSell
}

// IsBullishDirection checks if direction is bullish/long
func IsBullishDirection(direction string) bool {
	return direction == TradeSideLong || direction == DirectionBullish
}

// IsBearishDirection checks if direction is bearish/short
func IsBearishDirection(direction string) bool {
	return direction == TradeSideShort || direction == DirectionBearish
}

// IsValidZoneType checks if a zone type string is valid
func IsValidZoneType(zoneType string) bool {
	return zoneType == ZoneTypeSupport || zoneType == ZoneTypeResistance ||
		zoneType == ZoneTypeDemand || zoneType == ZoneTypeSupply
}

// IsBullishZone checks if a zone type is bullish (support/demand)
func IsBullishZone(zoneType string) bool {
	return zoneType == ZoneTypeSupport || zoneType == ZoneTypeDemand
}

// IsBearishZone checks if a zone type is bearish (resistance/supply)
func IsBearishZone(zoneType string) bool {
	return zoneType == ZoneTypeResistance || zoneType == ZoneTypeSupply
}
