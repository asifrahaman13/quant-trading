package models

// Service name constants
const (
	ServiceExecution     = "service_execution"
	ServiceWatchlist     = "service_watchlist"
	ServiceOrderflow     = "service_orderflow"
	ServiceOrderManager  = "service_order_manager"
	ServiceVolumeProfile = "service_volumeprofile"
	ServiceWebServer     = "web_server"
)

// Log file path constants
const (
	LogFileExecution     = "logs/service_execution.log"
	LogFileWatchlist     = "logs/service_watchlist.log"
	LogFileOrderflow     = "logs/service_orderflow.log"
	LogFileOrderManager  = "logs/service_order_manager.log"
	LogFileVolumeProfile = "logs/service_volumeprofile.log"
	LogFileWebServer     = "logs/web_server.log"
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

// EntryZoneType constants for entry zone types
const (
	EntryZoneTypeOrderflow = "Orderflow"
)

// ZoneOrigin constants for zone origin/source (VP-based)
const (
	ZoneOriginVPPOC = "VP_POC"
	ZoneOriginVPVAH = "VP_VAH"
	ZoneOriginVPVAL = "VP_VAL"
	ZoneOriginVPHVN = "VP_HVN"
	ZoneOriginVPLVN = "VP_LVN"
)

// LiquidityType constants for liquidity zone types
const (
	LiquidityTypeLiquidityTarget = "liquidity_target"
)

// NormalizeZoneOrigin converts zone origins to standard display names
func NormalizeZoneOrigin(origin string) string {
	if origin == "" {
		return "unknown"
	}
	return origin
}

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

// CVD direction constants
const (
	CVDDirectionBullish = "bullish"
	CVDDirectionBearish = "bearish"
	CVDDirectionNeutral = "neutral"
	CVDDirectionUnknown = "unknown"
)

// VP level type constants
const (
	VPLevelPOC    = "POC"
	VPLevelVAH    = "VAH"
	VPLevelVAL    = "VAL"
	VPLevelHVN    = "HVN"
	VPLevelLVN    = "LVN"
	VPLevelHVNTop = "HVN_TOP"
	VPLevelHVNBot = "HVN_BOT"
	VPLevelLVNTop = "LVN_TOP"
	VPLevelLVNBot = "LVN_BOT"
)

// Price context constants (relative to Value Area)
const (
	PriceContextAboveVA  = "above_va"
	PriceContextBelowVA  = "below_va"
	PriceContextInsideVA = "inside_va"
)

// VP Zone type constants
const (
	VPZoneTypePOC           = "poc"
	VPZoneTypeVAH           = "vah"
	VPZoneTypeVAL           = "val"
	VPZoneTypeHVN           = "hvn"
	VPZoneTypeHVNSupport    = "hvn_support"
	VPZoneTypeHVNResistance = "hvn_resistance"
	VPZoneTypeLVN           = "lvn"
)

// Session type constants
const (
	SessionTypeDaily  = "daily"
	SessionTypeWeekly = "weekly"
	SessionTypeCustom = "custom"
)
