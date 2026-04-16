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
	EntryZoneTypeFVG             = "fvg"
	EntryZoneTypeOB              = "order_block"
	EntryZoneTypeCHOCH           = "choch"
	EntryZoneTypeCHOCHPOI        = "choch_poi"
	EntryZoneTypeChangeOfChar    = "structure_break"
	EntryZoneTypeLiquiditySweep  = "liquidity_sweep"
	EntryZoneTypeVolumeRejection = "volume_rejection"
	EntryZoneTypeVolumeProfile   = "volume_profile"
	EntryZoneTypeBOSChainAligned = "bos_chain_aligned"
)

// EntryType constants define how the execution service should handle entries.
// These are set by the watchlist service and read by the execution service.
const (
	// EntryTypeDirect means enter immediately when price touches the zone.
	// No confirmation required - used for high-conviction setups.
	EntryTypeDirect = "direct_entry"

	// EntryTypePriceReached means wait until the current price reaches the watchlist POI zone,
	// then enter immediately (market order) without LTF CHOCH confirmation.
	EntryTypePriceReached = "price_reached"

	// EntryTypeOnCHOCH means wait for CHOCH confirmation in execution timeframe.
	// The execution service will monitor for CHOCH and enter when confirmed.
	EntryTypeOnCHOCH = "entry_on_choch"
)

// ZoneOrigin constants for zone origin/source
const (
	ZoneOriginOB      = "order_block"
	ZoneOriginFVG     = "fvg"
	ZoneOriginEQH     = "eqh"
	ZoneOriginEQL     = "eql"
	ZoneOriginSwing   = "swing"
	ZoneOriginUnknown = "unknown"
)

// ZoneOriginHTF constants for HTF zone origins (used in liquidation service)
const (
	ZoneOriginHTFFVG        = "htf_fvg"
	ZoneOriginHTFOrderBlock = "htf_order_block"
)

// LiquidityType constants for liquidity zone types
const (
	LiquidityTypeLiquidityTarget = "liquidity_target"
)

// NormalizeZoneOrigin converts HTF zone origins to standard display names
func NormalizeZoneOrigin(origin string) string {
	switch origin {
	case ZoneOriginHTFFVG:
		return ZoneOriginFVG
	case ZoneOriginHTFOrderBlock:
		return ZoneOriginOB
	case "":
		return ZoneOriginUnknown
	default:
		return origin
	}
}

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

// ChartType constants for chart screenshot types
const (
	ChartTypeHTF         = "htf"
	ChartTypeWatchlist   = "watchlist"
	ChartTypeExecution   = "execution"
	ChartTypeLiquidation = "liquidation"
)

// Exchange name constants
const (
	ExchangeCoinDCX = "coindcx"
	ExchangeGroww   = "groww"
	ExchangeZerodha = "zerodha"
	ExchangeKite    = "kite" // Alias for Zerodha
)
