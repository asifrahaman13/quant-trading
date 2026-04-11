package models

// Execution/notification string constants used across services.
// Keep these centralized to avoid hardcoded literals.

// TradeNotification pattern labels (human/UI facing).
const (
	TradeNotificationPatternCHOCH = "choch"
	TradeNotificationPatternFVG   = "fvg"
	TradeNotificationPatternOB    = "order_block"
)

// Confirmation "Type" values used by execution service.
const (
	ConfirmationTypeWatchlistDirect = "watchlist_direct"
	ConfirmationTypeWatchlistFVG    = "watchlist_fvg"
	ConfirmationTypeWatchlistOB     = "watchlist_ob"
	ConfirmationTypeWatchlistVP     = "watchlist_vp"
	ConfirmationTypeLTFCHOCH        = "ltf_choch"
	ConfirmationTypeVolumeRejection = "volume_rejection"
)

// Entry zone type values stored in Redis trades.
const (
	EntryZoneTypeLTFCHOCH = "ltf_choch"
)
