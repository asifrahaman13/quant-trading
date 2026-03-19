package models

// Service name constants
const (
	ServiceDirection    = "service_direction"
	ServiceExecution    = "service_execution"
	ServiceLiquidation  = "service_liquidation"
	ServiceWatchlist    = "service_watchlist"
	ServiceOrderManager = "service_order_manager"
	ServiceWebServer    = "web_server"
)

// Log file path constants
const (
	LogFileDirection    = "logs/service_direction.log"
	LogFileExecution    = "logs/service_execution.log"
	LogFileLiquidation  = "logs/service_liquidation.log"
	LogFileWatchlist    = "logs/service_watchlist.log"
	LogFileOrderManager = "logs/service_order_manager.log"
	LogFileWebServer    = "logs/web_server.log"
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

// EntryZoneType constants for entry zone types (FVG, OB, CHOCH, etc.)
const (
	EntryZoneTypeFVG      = "FVG"
	EntryZoneTypeOB       = "OB"
	EntryZoneTypeCHOCH    = "CHOCH"
	EntryZoneTypeCHOCHPOI = "choch_poi"
)

// PatternName constants for pattern names (lowercase for internal use)
const (
	PatternNameFVG        = "fvg"
	PatternNameOrderBlock = "order_block"
)

// ZoneOrigin constants for zone origin/source
const (
	ZoneOriginOB      = "OB"
	ZoneOriginFVG     = "FVG"
	ZoneOriginOTE     = "OTE"
	ZoneOriginEQH     = "EQH"
	ZoneOriginEQL     = "EQL"
	ZoneOriginSwing   = "SWING"
	ZoneOriginUnknown = "unknown"
)

// ZoneOriginHTF constants for HTF zone origins (used in liquidation service)
const (
	ZoneOriginHTFFVG        = "htf_fvg"
	ZoneOriginHTFOrderBlock = "htf_order_block"
	ZoneOriginOTEFib        = "ote_fib"
)

// LiquidityType constants for liquidity zone types
const (
	LiquidityTypeLiquidityTarget = "liquidity_target"
)

// ZoneOriginPriority maps zone origins to their priority (lower = higher priority)
var ZoneOriginPriority = map[string]int{
	ZoneOriginOB:    1, // Highest priority
	ZoneOriginFVG:   2,
	ZoneOriginOTE:   3,
	ZoneOriginEQH:   4,
	ZoneOriginEQL:   5,
	ZoneOriginSwing: 6,
}

// NormalizeZoneOrigin converts HTF zone origins to standard display names
func NormalizeZoneOrigin(origin string) string {
	switch origin {
	case ZoneOriginHTFFVG:
		return ZoneOriginFVG
	case ZoneOriginHTFOrderBlock:
		return ZoneOriginOB
	case ZoneOriginOTEFib:
		return ZoneOriginOTE
	case "":
		return ZoneOriginUnknown
	default:
		return origin
	}
}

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

// BOSChainType constants for BOS chain visualization
const (
	BOSChainTypeEntry = "entry"
	BOSChainTypeBOS   = "bos"
)

// SwingType constants for swing point types
const (
	SwingTypeHigh = "high"
	SwingTypeLow  = "low"
)

// SwingLabel constants for swing point labels (HH/HL/LH/LL)
const (
	SwingLabelH  = "H"  // First high
	SwingLabelL  = "L"  // First low
	SwingLabelHH = "HH" // Higher High
	SwingLabelHL = "HL" // Higher Low
	SwingLabelLH = "LH" // Lower High
	SwingLabelLL = "LL" // Lower Low
)

// CHOCHSwingType constants for CHOCH swing point types (used in CHOCH detection)
const (
	CHOCHSwingTypeHigherLow = "higher_low" // Bullish CHOCH - broke above a higher low
	CHOCHSwingTypeLowerHigh = "lower_high" // Bearish CHOCH - broke below a lower high
	CHOCHSwingTypeSwingHigh = "swing_high" // Generic swing high reference
	CHOCHSwingTypeSwingLow  = "swing_low"  // Generic swing low reference
)

// StructureEventType constants for market structure events
const (
	StructureEventBOS   = "BOS"   // Break of Structure (continuation)
	StructureEventCHOCH = "CHOCH" // Change of Character (reversal)
)

// LiquidityTargetType constants for liquidity target types
const (
	LiquidityTargetSwingHigh = "swing_high"
	LiquidityTargetSwingLow  = "swing_low"
)

// IsValidDirection checks if a direction string is valid
func IsValidDirection(direction string) bool {
	return direction == DirectionBullish || direction == DirectionBearish || direction == DirectionRanged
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

// IsValidEntryZoneType checks if an entry zone type is valid
func IsValidEntryZoneType(zoneType string) bool {
	return zoneType == EntryZoneTypeFVG || zoneType == EntryZoneTypeOB ||
		zoneType == EntryZoneTypeCHOCH || zoneType == EntryZoneTypeCHOCHPOI
}

// IsValidZoneOrigin checks if a zone origin is valid
func IsValidZoneOrigin(origin string) bool {
	_, ok := ZoneOriginPriority[origin]
	return ok
}
