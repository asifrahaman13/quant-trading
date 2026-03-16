package models

import "time"

// DirectionCacheData represents the direction analysis result stored in cache.
type DirectionCacheData struct {
	Symbol          string             `json:"symbol"`
	Direction       string             `json:"direction"`
	Timestamp       string             `json:"timestamp"`
	Timeframe       string             `json:"timeframe"`
	CandlesAnalyzed int                `json:"candles_analyzed"`
	RawHighs        []SwingPointData   `json:"raw_highs,omitempty"` // All detected swing highs (unfiltered)
	RawLows         []SwingPointData   `json:"raw_lows,omitempty"`  // All detected swing lows (unfiltered)
	FilteredHighs   []SwingPointData   `json:"filtered_highs"`      // SMC structure highs (Bearish: LH sequence, Bullish: HH between HLs)
	FilteredLows    []SwingPointData   `json:"filtered_lows"`       // SMC structure lows (Bearish: LL between LHs, Bullish: HL sequence)
	LastCandle      *CandleCacheData   `json:"last_candle,omitempty"`
	HTFCHOCHResult  *HTFCHOCHCacheData `json:"htf_choch_result,omitempty"`
}

// HTFCHOCHCacheData represents HTF CHOCH detection result for cache.
type HTFCHOCHCacheData struct {
	HasCHOCH           bool           `json:"has_choch"`
	PreviousDirection  string         `json:"previous_direction"`
	NewDirection       string         `json:"new_direction"`
	ExtremeSwingPoint  SwingPointData `json:"extreme_swing_point"`
	PreviousSwingPoint SwingPointData `json:"previous_swing_point"`
	BrokenSwingPoint   SwingPointData `json:"broken_swing_point"` // External level that was broken
	BreakCandleIdx     int            `json:"break_candle_idx"`
	BreakPrice         float64        `json:"break_price"`
	LiquidationOrigin  float64        `json:"liquidation_origin"`
}

// SwingPointData represents a swing point for cache storage.
type SwingPointData struct {
	Index int     `json:"index"`
	Price float64 `json:"price"`
}

// CandleCacheData represents OHLCV candle data for cache storage.
type CandleCacheData struct {
	Timestamp string  `json:"timestamp"`
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
}

// LiquidationCacheData represents liquidation zone data stored in cache.
type LiquidationCacheData struct {
	Symbol            string                     `json:"symbol"`
	Direction         interface{}                `json:"direction"`
	Timestamp         string                     `json:"timestamp"`
	Timeframe         string                     `json:"timeframe"`
	POIZones          interface{}                `json:"liquidation_zones"`
	ServiceVersion    string                     `json:"service_version,omitempty"`
	FVGZones          interface{}                `json:"fvg_zones,omitempty"`
	CurrentPrice      float64                    `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistanceData          `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistanceData          `json:"nearest_resistance,omitempty"`
	Locked            bool                       `json:"locked,omitempty"`
	ManualOverride    bool                       `json:"manual_override,omitempty"`
	LiquidityTargets  *LiquidityTargetsCacheData `json:"liquidity_targets,omitempty"`
}

// LiquidationWithWatchlist extends LiquidationCacheData with watchlist info for API responses.
type LiquidationWithWatchlist struct {
	LiquidationCacheData
	HasWatchlist   bool   `json:"has_watchlist"`
	WatchlistEntry string `json:"watchlist_entry,omitempty"`
	HasLFTBOS      bool   `json:"has_lftbos"`
}

// LiquidityTargetsCacheData represents HTF swing points as TP targets.
type LiquidityTargetsCacheData struct {
	SellSideLiquidity []LiquidityTargetData `json:"sell_side_liquidity,omitempty"`
	BuySideLiquidity  []LiquidityTargetData `json:"buy_side_liquidity,omitempty"`
}

// LiquidityTargetData represents a single liquidity target.
type LiquidityTargetData struct {
	Price       float64 `json:"price"`
	Index       int     `json:"index"`
	Type        string  `json:"type"`
	Distance    float64 `json:"distance"`
	DistancePct float64 `json:"distance_pct"`
}

// LiquidationZoneCacheData represents a single liquidation zone.
type LiquidationZoneCacheData struct {
	Low             float64          `json:"low"`
	High            float64          `json:"high"`
	RawLow          float64          `json:"raw_low"`
	RawHigh         float64          `json:"raw_high"`
	Type            string           `json:"type"`
	SizePercent     float64          `json:"size_percent"`
	Direction       string           `json:"direction"`
	CandlesAnalyzed int              `json:"candles_analyzed"`
	LastPrice       float64          `json:"last_price"`
	OriginCandle    *CandleCacheData `json:"origin_candle,omitempty"`
	Origin          string           `json:"origin,omitempty"`            // "OB", "FVG", "OTE", "EQH", "EQL", "SWING"
	OriginCandleIdx int              `json:"origin_candle_idx,omitempty"` // Candle index in HTF timeframe
}

// ZoneDistanceData represents distance calculation from current price to a zone.
type ZoneDistanceData struct {
	Type            string  `json:"type"`
	Distance        float64 `json:"distance"`
	DistancePercent float64 `json:"distance_pct"`
	ZoneLow         float64 `json:"zone_low"`
	ZoneHigh        float64 `json:"zone_high"`
}

// LiquidationCacheDataFull represents full liquidation data with zones parsed.
type LiquidationCacheDataFull struct {
	Symbol            string                     `json:"symbol"`
	Direction         interface{}                `json:"direction"`
	LiquidationZones  []LiquidationZoneCacheData `json:"liquidation_zones"`
	Timestamp         string                     `json:"timestamp"`
	Timeframe         string                     `json:"timeframe"`
	ServiceVersion    string                     `json:"service_version,omitempty"`
	Locked            bool                       `json:"locked,omitempty"`
	ManualOverride    bool                       `json:"manual_override,omitempty"`
	CurrentPrice      float64                    `json:"current_price,omitempty"`
	NearestSupport    *ZoneDistanceData          `json:"nearest_support,omitempty"`
	NearestResistance *ZoneDistanceData          `json:"nearest_resistance,omitempty"`
	LiquidityTargets  *LiquidityTargetsCacheData `json:"liquidity_targets,omitempty"`
}

// GetDirection returns the direction as a string.
func (l *LiquidationCacheDataFull) GetDirection() string {
	if l.Direction == nil {
		return DirectionRanged
	}
	if dirStr, ok := l.Direction.(string); ok {
		return dirStr
	}
	if dirMap, ok := l.Direction.(map[string]interface{}); ok {
		if dir, exists := dirMap["direction"]; exists {
			if dirStr, ok := dir.(string); ok {
				return dirStr
			}
		}
	}
	return DirectionRanged
}

// ExecutionCacheData represents trade execution data stored in cache.
type ExecutionCacheData struct {
	Symbol           string           `json:"symbol"`
	Direction        string           `json:"direction"`
	OrderID          string           `json:"order_id,omitempty"`
	OrderType        string           `json:"order_type,omitempty"`
	EntryPrice       float64          `json:"entry_price"`
	SLPrice          float64          `json:"sl_price"`
	TPPrice          float64          `json:"tp_price"`
	Quantity         float64          `json:"quantity"`
	Timestamp        string           `json:"timestamp"`
	PatternCandle    *CandleCacheData `json:"pattern_candle,omitempty"`
	SLDistance       float64          `json:"sl_distance"`
	SLDistancePct    float64          `json:"sl_distance_pct"`
	TPMultiplierUsed float64          `json:"tp_multiplier_used"`
	TPMultiplierSrc  string           `json:"tp_multiplier_source"`
	OrderResult      interface{}      `json:"order_result,omitempty"`
}

// Signal represents a trading signal for persistence.
type Signal struct {
	ID              string    `bson:"_id,omitempty" json:"id"`
	Symbol          string    `bson:"symbol" json:"symbol"`
	Direction       string    `bson:"direction" json:"direction"`
	Pattern         string    `bson:"pattern" json:"pattern"`
	EntryPrice      float64   `bson:"entry_price" json:"entry_price"`
	StopLoss        float64   `bson:"stop_loss" json:"stop_loss"`
	TakeProfit      float64   `bson:"take_profit" json:"take_profit"`
	ZoneType        string    `bson:"zone_type" json:"zone_type"`
	ZoneLow         float64   `bson:"zone_low" json:"zone_low"`
	ZoneHigh        float64   `bson:"zone_high" json:"zone_high"`
	StructureHigh   float64   `bson:"structure_high,omitempty" json:"structure_high,omitempty"`
	StructureLow    float64   `bson:"structure_low,omitempty" json:"structure_low,omitempty"`
	StructureRange  float64   `bson:"structure_range,omitempty" json:"structure_range,omitempty"`
	MarketStructure string    `bson:"market_structure" json:"market_structure"`
	OrderStatus     string    `bson:"order_status" json:"order_status"`
	OrderError      string    `bson:"order_error,omitempty" json:"order_error,omitempty"`
	OrderID         string    `bson:"order_id,omitempty" json:"order_id,omitempty"`
	Timestamp       time.Time `bson:"timestamp" json:"timestamp"`
	CreatedAt       time.Time `bson:"created_at" json:"created_at"`
}

// ============================================
// Watchlist Cache Data (for service_watcher)
// ============================================

// WatchlistCacheData represents a symbol on the watchlist with all entry zones.
// Published by service_watchlist, consumed by service_watcher.
type WatchlistCacheData struct {
	Symbol           string                     `json:"symbol"`
	Direction        string                     `json:"direction"`                   // "long" or "short"
	MarketStructure  string                     `json:"market_structure"`            // "bullish", "bearish", "ranged"
	Zone             WatchlistZoneData          `json:"zone"`                        // HTF liquidation zone
	CHOCH            *WatchlistCHOCHData        `json:"choch,omitempty"`             // CHOCH data if detected
	FVGs             []WatchlistFVGData         `json:"fvgs"`                        // ALL valid FVGs (not just first/last)
	OrderBlocks      []WatchlistOrderBlockData  `json:"order_blocks"`                // ALL valid Order Blocks
	LiquidityTargets *LiquidityTargetsCacheData `json:"liquidity_targets,omitempty"` // TP targets
	Timestamp        string                     `json:"timestamp"`
	ExpiresAt        string                     `json:"expires_at"` // When this watchlist entry expires
	Timeframe        string                     `json:"timeframe"`  // HTF timeframe used for analysis
}

// WatchlistZoneData represents the HTF liquidation zone.
type WatchlistZoneData struct {
	Low     float64 `json:"low"`
	High    float64 `json:"high"`
	Type    string  `json:"type"`     // "support" or "resistance"
	ZoneIdx int     `json:"zone_idx"` // Zone index from liquidation service
}

// WatchlistCHOCHData represents CHOCH detection data.
type WatchlistCHOCHData struct {
	HasCHOCH       bool    `json:"has_choch"`
	BreakPrice     float64 `json:"break_price"`
	SwingPrice     float64 `json:"swing_price"`
	SwingIndex     int     `json:"swing_index"`
	BreakCandleIdx int     `json:"break_candle_idx"`
	Timeframe      string  `json:"timeframe"`
	CandleCount    int     `json:"candle_count"` // Number of candles used for CHOCH detection
	// Internal level between last two BOS (the level that must be broken for CHOCH)
	InternalLevel    float64 `json:"internal_level,omitempty"`     // The internal low/high between last two BOS
	InternalLevelIdx int     `json:"internal_level_idx,omitempty"` // Index of the candle with the internal level
	// POI Zone: Area from extreme swing to CHOCH break candle
	POIZone *WatchlistPOIZoneData `json:"poi_zone,omitempty"`
	// LTF BOS levels found during CHOCH analysis
	BOSLevels []BOSLevel `json:"bos_levels,omitempty"`
	// Internal levels between consecutive BOS pairs
	InternalLevels []InternalLevel `json:"internal_levels,omitempty"`
}

// WatchlistPOIZoneData represents the Point of Interest zone from CHOCH detection.
type WatchlistPOIZoneData struct {
	High           float64 `json:"high"`
	Low            float64 `json:"low"`
	StartIdx       int     `json:"start_idx"`
	EndIdx         int     `json:"end_idx"`
	StartTimestamp string  `json:"start_timestamp"`
	EndTimestamp   string  `json:"end_timestamp"`
	Algorithm      string  `json:"algorithm"` // "structure_break" or "liquidity_sweep"
}

// WatchlistFVGData represents a Fair Value Gap entry zone.
type WatchlistFVGData struct {
	GapTop       float64 `json:"gap_top"`
	GapBottom    float64 `json:"gap_bottom"`
	FVGCandleIdx int     `json:"fvg_candle_idx"`
	FVGType      string  `json:"fvg_type"`    // "bullish" or "bearish"
	EntryPrice   float64 `json:"entry_price"` // Calculated entry at configured %
	StopLoss     float64 `json:"stop_loss"`   // Calculated SL from swing
	GapSize      float64 `json:"gap_size"`
	ATR          float64 `json:"atr"`
	Timestamp    string  `json:"timestamp"` // When the FVG candle was formed (for dynamic LTF candle calculation)
	// Refined zone after mitigation requirement
	RefinedTop    float64 `json:"refined_top"`    // Refined zone top after mitigation
	RefinedBottom float64 `json:"refined_bottom"` // Refined zone bottom after mitigation
}

// WatchlistOrderBlockData represents an Order Block entry zone.
type WatchlistOrderBlockData struct {
	High         float64 `json:"high"`
	Low          float64 `json:"low"`
	Open         float64 `json:"open"`
	Close        float64 `json:"close"`
	CandleIdx    int     `json:"candle_idx"`
	OBType       string  `json:"ob_type"`      // "bullish" or "bearish"
	EntryPrice   float64 `json:"entry_price"`  // Calculated entry at configured %
	StopLoss     float64 `json:"stop_loss"`    // Calculated SL
	Displacement float64 `json:"displacement"` // Price displacement after OB
	Timestamp    string  `json:"timestamp"`    // When the OB candle was formed (for dynamic LTF candle calculation)
}

// LFTBOSCacheData represents LFT BOS (Break of Structure) data stored in cache.
// This is published for ALL symbols with liquidation zones, regardless of watchlist patterns.
type LFTBOSCacheData struct {
	Symbol         string          `json:"symbol"`
	Direction      string          `json:"direction"`       // Market direction: bullish, bearish, ranged
	PatternBias    string          `json:"pattern_bias"`    // Derived from zone type for ranged markets
	Timeframe      string          `json:"timeframe"`       // Timeframe used for BOS detection
	BOSLevels      []BOSLevel      `json:"bos_levels"`      // All BOS levels found
	InternalLevels []InternalLevel `json:"internal_levels"` // Internal levels between BOS pairs
	LastBOSIdx     int             `json:"last_bos_idx"`    // Index of the most recent BOS
	LastBOSPrice   float64         `json:"last_bos_price"`  // Price of the most recent BOS
	InternalLevel  float64         `json:"internal_level"`  // Current internal level (between last two BOS)
	Timestamp      string          `json:"timestamp"`       // When this data was generated
	CandlesUsed    int             `json:"candles_used"`    // Number of candles analyzed
}
