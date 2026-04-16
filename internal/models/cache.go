package models

import "time"

// DirectionCacheData represents the direction analysis result stored in cache.
type DirectionCacheData struct {
	Symbol          string           `json:"symbol"`
	Direction       string           `json:"direction"`
	Timestamp       string           `json:"timestamp"`
	Timeframe       string           `json:"timeframe"`
	CandlesAnalyzed int              `json:"candles_analyzed"`
	LastCandle      *CandleCacheData `json:"last_candle,omitempty"`
	// Market structure
	MarketStructure *MarketStructureCacheData `json:"market_structure,omitempty"`
}

// MarketStructureCacheData represents the complete market structure for visualization.
type MarketStructureCacheData struct {
	SwingPoints     []SwingPointCacheData     `json:"swing_points"`     // All significant swing points
	StructureEvents []StructureEventCacheData `json:"structure_events"` // BOS/CHOCH events
	CurrentTrend    string                    `json:"current_trend"`    // bullish/bearish/unknown
	LastBOS         *StructureEventCacheData  `json:"last_bos,omitempty"`
	LastCHOCH       *StructureEventCacheData  `json:"last_choch,omitempty"`
}

// SwingPointCacheData represents a swing point with its type for visualization.
type SwingPointCacheData struct {
	Index     int     `json:"index"`
	Price     float64 `json:"price"`
	Type      string  `json:"type"`  // "high" or "low"
	Label     string  `json:"label"` // "HH", "HL", "LH", "LL" based on structure
	Timestamp int64   `json:"timestamp"`
}

// StructureEventCacheData represents a BOS or CHOCH event for cache storage.
type StructureEventCacheData struct {
	Type           string  `json:"type"`            // "BOS" or "CHOCH"
	Direction      string  `json:"direction"`       // Direction AFTER this event
	SwingType      string  `json:"swing_type"`      // "high" or "low"
	SwingPrice     float64 `json:"swing_price"`     // Price of the broken swing
	SwingIndex     int     `json:"swing_index"`     // Index of the broken swing
	BreakPrice     float64 `json:"break_price"`     // Price at which break occurred
	BreakIndex     int     `json:"break_index"`     // Index of the break candle
	BreakTimestamp int64   `json:"break_timestamp"` // Unix timestamp
}

// BOSLevelData represents a BOS level for cache storage.
type BOSLevelData struct {
	Index         int     `json:"index"`
	Price         float64 `json:"price"`
	BOSPrice      float64 `json:"bos_price"`
	Timestamp     int64   `json:"timestamp"`
	IsValid       bool    `json:"is_valid"`
	InvalidatedBy int     `json:"invalidated_by"`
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
	HasCHOCH       bool   `json:"has_choch"`
	WatchlistEntry string `json:"watchlist_entry,omitempty"`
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
	Origin          string           `json:"origin,omitempty"`            // "order_block", "fvg", "ote", "eqh", "eql", "swing"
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
	Symbol           string                      `json:"symbol"`
	Direction        string                      `json:"direction"`                   // "long" or "short"
	MarketStructure  string                      `json:"market_structure"`            // "bullish", "bearish", "ranged"
	Zone             WatchlistZoneData           `json:"zone"`                        // HTF liquidation zone
	CHOCH            *WatchlistCHOCHData         `json:"choch,omitempty"`             // CHOCH data if detected
	BOSChainAligned  *WatchlistBOSChainAligned   `json:"bos_chain_aligned,omitempty"` // BOS-chain continuation aligned with HTF direction
	VolumeRejection  *WatchlistVolumeRejection   `json:"volume_rejection,omitempty"`  // Volume rejection pattern if detected
	VolumeProfile    *WatchlistVolumeProfileData `json:"volume_profile,omitempty"`    // Volume Profile CHOCH if detected
	FVGs             []WatchlistFVGData          `json:"fvgs"`                        // ALL valid FVGs (not just first/last)
	OrderBlocks      []WatchlistOrderBlockData   `json:"order_blocks"`                // ALL valid Order Blocks
	LiquidityTargets *LiquidityTargetsCacheData  `json:"liquidity_targets,omitempty"` // TP targets
	Timestamp        string                      `json:"timestamp"`
	ExpiresAt        string                      `json:"expires_at"` // When this watchlist entry expires
	Timeframe        string                      `json:"timeframe"`  // HTF timeframe used for analysis
}

// HasWatchlistTableSignal is true when the watchlist log table would print at least one row for
// this symbol: FVG, OB, validated CHOCH (HasCHOCH), volume rejection, or VP with HVN CHOCH
// (VolumeProfile.HasCHOCH). It is false for raw BOS-only payloads and for VP that only has a
// fib POI zone without a confirmed VP CHOCH — those must not be written to Redis or scanned by execution.
func (d *WatchlistCacheData) HasWatchlistTableSignal() bool {
	if d == nil {
		return false
	}
	if len(d.FVGs) > 0 || len(d.OrderBlocks) > 0 {
		return true
	}
	if d.CHOCH != nil && d.CHOCH.HasCHOCH {
		return true
	}
	if d.BOSChainAligned != nil && d.BOSChainAligned.HasPattern {
		return true
	}
	if d.VolumeRejection != nil {
		return true
	}
	if d.VolumeProfile != nil && d.VolumeProfile.HasCHOCH {
		return true
	}
	return false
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
	// Liquidity Sweep specific fields
	SweepCandleIdx  int     `json:"sweep_candle_idx,omitempty"`  // Index of the sweep candle
	SweepCandleTime int64   `json:"sweep_candle_time,omitempty"` // Timestamp of the sweep candle
	SweepHigh       float64 `json:"sweep_high,omitempty"`        // High of the sweep candle
	SweepLow        float64 `json:"sweep_low,omitempty"`         // Low of the sweep candle
	// Pattern metadata for execution behavior
	PatternName     string `json:"pattern_name,omitempty"`     // Pattern identifier (e.g., "structure_break", "liquidity_sweep")
	PatternPriority int    `json:"pattern_priority,omitempty"` // Lower = higher priority
	EntryType       string `json:"entry_type,omitempty"`       // "direct_entry" or "entry_on_choch"
	MaxAgeCandles   int    `json:"max_age_candles,omitempty"`  // Max age for entry validity
}

// WatchlistBOSChainAligned represents a continuation pattern where LTF BOS chaining
// starts aligning with the HTF direction (e.g., bearish HTF: BOS1 -> BOS2 -> BOS3 closes below).
// The POI zone is computed from BOS1 to BOS3 using fib retracement (typically 0.618).
type WatchlistBOSChainAligned struct {
	HasPattern bool   `json:"has_pattern"`
	Direction  string `json:"direction"` // "bullish" or "bearish"

	// BOS indices are in watchlist CHOCH timeframe candle space (same as `choch.bos_levels`).
	BOS1Idx int `json:"bos1_idx"`
	BOS2Idx int `json:"bos2_idx"`
	BOS3Idx int `json:"bos3_idx"`

	BOS1Time int64 `json:"bos1_time"`
	BOS2Time int64 `json:"bos2_time"`
	BOS3Time int64 `json:"bos3_time"`

	BOS1High float64 `json:"bos1_high"`
	BOS1Low  float64 `json:"bos1_low"`
	BOS2High float64 `json:"bos2_high"`
	BOS2Low  float64 `json:"bos2_low"`
	BOS3High float64 `json:"bos3_high"`
	BOS3Low  float64 `json:"bos3_low"`

	// For display / SL reference (bearish: BOS1High, bullish: BOS1Low)
	ProtectedLevel float64 `json:"protected_level,omitempty"`

	POIZone *WatchlistPOIZoneData `json:"poi_zone,omitempty"`

	// Pattern metadata (execution behavior)
	PatternName     string `json:"pattern_name,omitempty"`
	PatternPriority int    `json:"pattern_priority,omitempty"`
	EntryType       string `json:"entry_type,omitempty"`      // "direct_entry" | "price_reached" | "entry_on_choch"
	MaxAgeCandles   int    `json:"max_age_candles,omitempty"` // Max age for entry validity (pattern candle age)
	TotalCandles    int    `json:"total_candles,omitempty"`   // Total candles analyzed (for age calculation)
	Timeframe       string `json:"timeframe,omitempty"`       // CHOCH timeframe used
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
	StopLoss     float64 `json:"stop_loss"`   // Calculated SL at opposite side of zone
	GapSize      float64 `json:"gap_size"`
	ATR          float64 `json:"atr"`
	Timestamp    string  `json:"timestamp"` // When the FVG candle was formed (for dynamic LTF candle calculation)

	// Pattern metadata (execution behavior)
	PatternName     string `json:"pattern_name"`
	PatternPriority int    `json:"pattern_priority"`
	EntryType       string `json:"entry_type"` // "direct_entry" or "entry_on_choch"
	MaxAgeCandles   int    `json:"max_age_candles"`
	TotalCandles    int    `json:"total_candles"` // Total candles analyzed (for age calculation)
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

	// Pattern metadata (execution behavior)
	PatternName     string `json:"pattern_name"`
	PatternPriority int    `json:"pattern_priority"`
	EntryType       string `json:"entry_type"` // "direct_entry" or "entry_on_choch"
	MaxAgeCandles   int    `json:"max_age_candles"`
	TotalCandles    int    `json:"total_candles"` // Total candles analyzed (for age calculation)
}

// WatchlistVolumeRejection represents a volume rejection pattern detected.
type WatchlistVolumeRejection struct {
	Direction string `json:"direction"` // "bullish" or "bearish"

	// Rejection candle info
	RejectionCandleIdx  int     `json:"rejection_candle_idx"`
	RejectionCandleTime int64   `json:"rejection_candle_time"`
	RejectionHigh       float64 `json:"rejection_high"`
	RejectionLow        float64 `json:"rejection_low"`
	RejectionVolume     float64 `json:"rejection_volume"`
	RejectionWickPct    float64 `json:"rejection_wick_pct"`

	// Confirmation candle info
	ConfirmationCandleIdx  int     `json:"confirmation_candle_idx"`
	ConfirmationCandleTime int64   `json:"confirmation_candle_time"`
	ConfirmationHigh       float64 `json:"confirmation_high"`
	ConfirmationLow        float64 `json:"confirmation_low"`
	ConfirmationVolume     float64 `json:"confirmation_volume"`
	ConfirmationBodyPct    float64 `json:"confirmation_body_pct"`

	// Volume stats
	AverageVolume float64 `json:"average_volume"`

	// Trade levels
	EntryPrice float64 `json:"entry_price"`
	StopLoss   float64 `json:"stop_loss"`

	// Pattern metadata
	PatternName     string `json:"pattern_name"`
	PatternPriority int    `json:"pattern_priority"`
	EntryType       string `json:"entry_type"` // "direct_entry" or "entry_on_choch"
	MaxAgeCandles   int    `json:"max_age_candles"`
	TotalCandles    int    `json:"total_candles"` // Total candles analyzed (for age calculation)
	Timeframe       string `json:"timeframe"`

	// Fib-refined POI from last BOS (choch_poi_zone_fib_level), same as CHOCH/VP — not full rejection range.
	POIZone *WatchlistPOIZoneData `json:"poi_zone,omitempty"`
}

// LTFCHOCHCacheData represents execution timeframe CHOCH data stored in cache.
// This is the CHOCH detection on the execution timeframe, starting from the watchlist CHOCH break candle.
type LTFCHOCHCacheData struct {
	Symbol          string          `json:"symbol"`
	HTFDirection    string          `json:"htf_direction"`     // HTF direction from watchlist: long, short
	CHOCHDirection  string          `json:"choch_direction"`   // CHOCH direction we're looking for: bullish, bearish
	HasCHOCH        bool            `json:"has_choch"`         // Whether CHOCH was detected
	Algorithm       string          `json:"algorithm"`         // "structure_break" or "liquidity_sweep"
	BreakPrice      float64         `json:"break_price"`       // Price at which CHOCH occurred
	BreakCandleIdx  int             `json:"break_candle_idx"`  // Index of the break candle
	BreakCandleTime int64           `json:"break_candle_time"` // Timestamp of the break candle
	ProtectedSwing  float64         `json:"protected_swing"`   // The swing that was broken (SL level)
	NewStructure    string          `json:"new_structure"`     // New market structure after CHOCH
	BOSLevels       []BOSLevelData  `json:"bos_levels"`        // All BOS levels found
	InternalLevels  []InternalLevel `json:"internal_levels"`   // Internal levels between BOS pairs
	InternalLevel   float64         `json:"internal_level"`    // Current internal level (between last two BOS)
	Timeframe       string          `json:"timeframe"`         // Execution timeframe used
	StartTimestamp  int64           `json:"start_timestamp"`   // Timestamp we started CHOCH detection from
	CandlesAnalyzed int             `json:"candles_analyzed"`  // Number of candles analyzed
	Timestamp       string          `json:"timestamp"`         // When this data was generated
	// Liquidity Sweep specific fields
	SweepCandleIdx  int     `json:"sweep_candle_idx,omitempty"`  // Index of the sweep candle (for liquidity_sweep)
	SweepCandleTime int64   `json:"sweep_candle_time,omitempty"` // Timestamp of the sweep candle
	SweepHigh       float64 `json:"sweep_high,omitempty"`        // High of the sweep candle
	SweepLow        float64 `json:"sweep_low,omitempty"`         // Low of the sweep candle
	// Internal level that was broken for confirmation (for liquidity_sweep)
	InternalLevelTime int64 `json:"internal_level_time,omitempty"` // Timestamp of the internal level candle
}

// ============================================
// Volume Profile Cache Data (for watchlist)
// ============================================

// WatchlistVolumeProfileData represents Volume Profile CHOCH detection data.
type WatchlistVolumeProfileData struct {
	HasCHOCH        bool    `json:"has_choch"`
	Direction       string  `json:"direction"`         // "bullish" or "bearish"
	BreakPrice      float64 `json:"break_price"`       // Price at which CHOCH occurred
	BreakCandleIdx  int     `json:"break_candle_idx"`  // Index of the break candle
	BreakCandleTime int64   `json:"break_candle_time"` // Timestamp of the break candle

	// Volume Profile levels
	POC float64 `json:"poc"` // Point of Control
	VAH float64 `json:"vah"` // Value Area High
	VAL float64 `json:"val"` // Value Area Low

	// HVN that was broken for CHOCH
	BrokenHVN *WatchlistHVNData `json:"broken_hvn,omitempty"`

	// All HVNs for display
	HVNs []WatchlistHVNData `json:"hvns"`

	// Price levels for histogram display
	PriceLevels []WatchlistVPPriceLevel `json:"price_levels,omitempty"`

	// POI Zone: Entry zone for LTF confirmation (like CHOCH POI zone)
	// For VP, this is the broken HVN zone or Value Area
	POIZone *WatchlistPOIZoneData `json:"poi_zone,omitempty"`

	// Range info
	StartIdx     int     `json:"start_idx"`     // Start candle index (BOS start)
	EndIdx       int     `json:"end_idx"`       // End candle index (last BOS)
	StartTime    int64   `json:"start_time"`    // Start timestamp (Unix)
	EndTime      int64   `json:"end_time"`      // End timestamp (Unix)
	TotalVolume  float64 `json:"total_volume"`  // Total volume in the range
	TotalCandles int     `json:"total_candles"` // Total candles analyzed (for age calculation)

	// Pattern metadata
	PatternName     string `json:"pattern_name"`
	PatternPriority int    `json:"pattern_priority"`
	EntryType       string `json:"entry_type"` // "direct_entry" or "entry_on_choch"
	MaxAgeCandles   int    `json:"max_age_candles"`
	Timeframe       string `json:"timeframe"`
}

// WatchlistHVNData represents a High Volume Node for watchlist display.
type WatchlistHVNData struct {
	Price      float64 `json:"price"`       // Center price
	Low        float64 `json:"low"`         // Lower boundary
	High       float64 `json:"high"`        // Upper boundary
	Volume     float64 `json:"volume"`      // Total volume
	VolumePct  float64 `json:"volume_pct"`  // Percentage of total volume
	LevelCount int     `json:"level_count"` // Number of price levels
}

// WatchlistVPPriceLevel represents a price level for histogram display.
type WatchlistVPPriceLevel struct {
	Price     float64 `json:"price"`
	Volume    float64 `json:"volume"`
	VolumePct float64 `json:"volume_pct"`
	IsPOC     bool    `json:"is_poc,omitempty"`
	InVA      bool    `json:"in_va,omitempty"` // Is within Value Area
}

// ExecutionVolumeProfileData represents Volume Profile data calculated during execution for SL placement.
type ExecutionVolumeProfileData struct {
	Symbol    string  `json:"symbol"`
	Timeframe string  `json:"timeframe"`
	StartIdx  int     `json:"start_idx"`
	EndIdx    int     `json:"end_idx"`
	StartTime string  `json:"start_time"`
	EndTime   string  `json:"end_time"`
	BOSHigh   float64 `json:"bos_high"` // BOS high used as VP start
	BOSLow    float64 `json:"bos_low"`  // BOS low (for reference)

	// Volume Profile levels
	POC         float64                 `json:"poc"`
	VAH         float64                 `json:"vah"`
	VAL         float64                 `json:"val"`
	HVNs        []WatchlistHVNData      `json:"hvns"`
	PriceLevels []WatchlistVPPriceLevel `json:"price_levels,omitempty"`
	TotalVolume float64                 `json:"total_volume"`

	// SL calculation details
	EntryPrice    float64 `json:"entry_price"`
	EntryZoneHigh float64 `json:"entry_zone_high"` // The zone we're matching (e.g., FVG top, OB edge)
	EntryZoneLow  float64 `json:"entry_zone_low"`
	EntryHVNIdx   int     `json:"entry_hvn_idx"` // Index of HVN containing entry zone (-1 if none)
	SLHVNIdx      int     `json:"sl_hvn_idx"`    // Index of HVN used for SL (-1 if VAH/VAL)
	CalculatedSL  float64 `json:"calculated_sl"` // VP-based SL
	SLSource      string  `json:"sl_source"`     // "hvn_boundary", "vah", "val"
	Direction     string  `json:"direction"`     // "long" or "short"
	PatternType   string  `json:"pattern_type"`  // "fvg", "order_block", "choch", etc.

	Timestamp string `json:"timestamp"`
}
