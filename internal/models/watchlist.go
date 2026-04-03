package models

// WatchlistPotentialTrade represents a trade candidate found during watchlist analysis.
// Watchlist publishes patterns with entry zones; execution service handles SL/TP/R:R.
type WatchlistPotentialTrade struct {
	Symbol           string
	Pattern          *PatternResult
	Zone             LiquidationZoneCacheData
	ZoneIdx          int
	MarketStructure  string
	MarketPrice      float64
	LiquidityTargets *LiquidityTargetsCacheData
}

// WatchlistAnalysisResult holds results from analyzing a single symbol.
type WatchlistAnalysisResult struct {
	Symbol      string
	LimitOrders []*WatchlistPotentialTrade
}

// WatchlistAnalysisJob represents a job for the worker pool with pre-fetched data.
type WatchlistAnalysisJob struct {
	Symbol      string
	ZoneData    *LiquidationCacheDataFull
	MarketPrice float64
}

// PublishedSymbolInfo represents a symbol entry published to the watchlist for logging.
type PublishedSymbolInfo struct {
	Symbol    string
	OrderType string // long or short
	ZoneLow   float64
	ZoneHigh  float64
	ZoneType  string // Orderflow signal type
}
