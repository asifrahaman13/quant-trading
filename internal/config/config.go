// Package config handles configuration loading from YAML and environment variables.
package config

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/asifr/quant-trading/internal/models"
	"github.com/joho/godotenv"
	kiteconnect "github.com/zerodha/gokiteconnect/v4"
	"gopkg.in/yaml.v3"
)

// KiteAccessTokenCache holds the cached Zerodha access token.
type KiteAccessTokenCache struct {
	AccessToken string    `json:"access_token"`
	CreatedAt   time.Time `json:"created_at"`
}

func kiteAccessTokenCachePath() string {
	// Override for containers / multi-host setups.
	if p := strings.TrimSpace(os.Getenv("ZERODHA_ACCESS_TOKEN_CACHE_PATH")); p != "" {
		return p
	}
	// Services run from repo root; keep it local and persistent across restarts.
	return ".cache/kite/access_token.json"
}

// KiteAccessTokenCachePath returns where we persist the access token.
// Exported for CLI tools.
func KiteAccessTokenCachePath() string { return kiteAccessTokenCachePath() }

// SaveKiteAccessTokenToCache persists the token for reuse across restarts.
// Exported for CLI tools.
func SaveKiteAccessTokenToCache(accessToken string) error {
	return saveKiteAccessTokenToCache(accessToken)
}

// LoadKiteAccessToken loads the cached access token from disk.
// Returns the cache struct with AccessToken and CreatedAt fields.
func LoadKiteAccessToken() (*KiteAccessTokenCache, error) {
	path := kiteAccessTokenCachePath()
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var c KiteAccessTokenCache
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

func loadKiteAccessTokenFromCache() (string, error) {
	path := kiteAccessTokenCachePath()
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	var c KiteAccessTokenCache
	if err := json.Unmarshal(b, &c); err != nil {
		return "", err
	}
	return strings.TrimSpace(c.AccessToken), nil
}

func saveKiteAccessTokenToCache(accessToken string) error {
	accessToken = strings.TrimSpace(accessToken)
	if accessToken == "" {
		return fmt.Errorf("kite cache: empty access token")
	}
	path := kiteAccessTokenCachePath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	c := KiteAccessTokenCache{AccessToken: accessToken, CreatedAt: time.Now().UTC()}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Telegram configuration defaults
const (
	DefaultTelegramSessionFile      = "secret/telegram_session.json"
	DefaultTelegramChartBaseURL     = "http://localhost:3000"
	DefaultTelegramHTFChartCandles  = 200
	DefaultTelegramWatchlistCandles = 200
	DefaultTelegramLTFChartCandles  = 100
)

// Config represents the complete application configuration.
type Config struct {
	Redis          RedisConfig          `yaml:"redis"`
	HTTP           HTTPConfig           `yaml:"http"`
	PositionLimits PositionLimitsConfig `yaml:"position_limits"`
	RiskManagement RiskManagementConfig `yaml:"risk_management"`
	Strategy       StrategyConfig       `yaml:"strategy"`
	OrderManager   OrderManagerConfig   `yaml:"order_manager"`
	Exchanges      MultiExchangeConfig  `yaml:"exchanges"`
	Logging        LoggingConfig        `yaml:"logging"`
	Telegram       TelegramConfig       `yaml:"-"` // Loaded from env vars only
}

// PositionLimitsConfig holds position limit settings shared across all services.
type PositionLimitsConfig struct {
	MaxOpenPositions int `yaml:"max_open_positions"` // Max concurrent positions (0 = unlimited)
}

// RedisConfig holds Redis connection and analysis parameters.
type RedisConfig struct {
	Host                     string  `yaml:"host"`
	PortStr                  string  `yaml:"port"` // String to support env var expansion
	Port                     int     `yaml:"-"`    // Actual port (set after expansion)
	DB                       int     `yaml:"db"`
	Username                 *string `yaml:"username"`
	Password                 *string `yaml:"password"`
	KeyPrefix                string  `yaml:"key_prefix"`
	TLS                      bool    `yaml:"tls"` // Enable TLS for cloud Redis
	DirectionTTL             int     `yaml:"direction_ttl"`
	LiquidationTTL           int     `yaml:"liquidation_ttl"`
	AnalysisIntervalSeconds  int     `yaml:"analysis_interval_seconds"`
	ExecutionIntervalSeconds int     `yaml:"execution_interval_seconds"`
	WatcherIntervalSeconds   int     `yaml:"watcher_interval_seconds"` // Watcher service interval
	AnalysisTimeframe        string  `yaml:"analysis_timeframe"`
	MaxCandles               int     `yaml:"max_candles"`          // Max candles to fetch for analysis
	SwingPointLookback       int     `yaml:"swing_point_lookback"` // Swing point lookback for liquidation zones
	MaxWorkers               int     `yaml:"max_workers"`

	// Legacy config fields (kept for backward compatibility with YAML files)
	MinSwingsRequired           int     `yaml:"min_swings_required"`
	SubsequenceThresholdPct     float64 `yaml:"subsequence_threshold_pct"`
	TiebreakerDeltaThresholdPct float64 `yaml:"tiebreaker_delta_threshold_pct"`
	ManipulationFilterEnabled   bool    `yaml:"manipulation_filter_enabled"`
	ManipulationWickThreshold   float64 `yaml:"manipulation_wick_threshold"`
	ManipulationATRMultiplier   float64 `yaml:"manipulation_atr_multiplier"`
	ATRSwingValidation          bool    `yaml:"atr_swing_validation"`
	ATRSwingMultiplier          float64 `yaml:"atr_swing_multiplier"`
	ATRSwingPeriod              int     `yaml:"atr_swing_period"`
	LiquidityMode               string  `yaml:"liquidity_mode"`
	RangedMaxResistanceZones    int     `yaml:"ranged_max_resistance_zones"`
	RangedMaxSupportZones       int     `yaml:"ranged_max_support_zones"`
	BullishMaxSupportZones      int     `yaml:"bullish_max_support_zones"`
	BearishMaxResistanceZones   int     `yaml:"bearish_max_resistance_zones"`
}

// HTTPConfig holds HTTP client connection pool settings.
type HTTPConfig struct {
	MaxIdleConns        int `yaml:"max_idle_conns"`          // Total max idle connections (default: 1000)
	MaxIdleConnsPerHost int `yaml:"max_idle_conns_per_host"` // Max idle connections per host (default: 500)
	MaxConnsPerHost     int `yaml:"max_conns_per_host"`      // Max total connections per host (default: 500)
	IdleConnTimeoutSecs int `yaml:"idle_conn_timeout_secs"`  // Idle connection timeout in seconds (default: 90)
	RequestTimeoutSecs  int `yaml:"request_timeout_secs"`    // Request timeout in seconds (default: 90)
}

// GetHTTPConfigWithDefaults returns HTTP config with sensible defaults.
func (c *Config) GetHTTPConfigWithDefaults() HTTPConfig {
	cfg := c.HTTP
	if cfg.MaxIdleConns == 0 {
		cfg.MaxIdleConns = 1000
	}
	if cfg.MaxIdleConnsPerHost == 0 {
		cfg.MaxIdleConnsPerHost = 500
	}
	if cfg.MaxConnsPerHost == 0 {
		cfg.MaxConnsPerHost = 500
	}
	if cfg.IdleConnTimeoutSecs == 0 {
		cfg.IdleConnTimeoutSecs = 90
	}
	if cfg.RequestTimeoutSecs == 0 {
		cfg.RequestTimeoutSecs = 90
	}
	return cfg
}

// PatternConfigs holds configuration for different pattern types.
type PatternConfigs struct {
	VolumeRejection VolumeRejectionPatternConfig `yaml:"volume_rejection"`
	VolumeProfile   VolumeProfilePatternConfig   `yaml:"volume_profile"`
	StructureBreak  PatternConfig                `yaml:"structure_break"`
	LiquiditySweep  PatternConfig                `yaml:"liquidity_sweep"`
	FVG             FVGPatternConfig             `yaml:"fvg"`
	OrderBlock      OrderBlockPatternConfig      `yaml:"order_block"`
}

// FVGPatternConfig holds config for Fair Value Gap detection + execution behavior.
// NOTE: FVG does not require CHOCH; it can be executed independently.
type FVGPatternConfig struct {
	PatternConfig `yaml:",inline"`

	Enabled       bool    `yaml:"enabled"`
	EntryLevelPct float64 `yaml:"entry_level_pct"`
	MinGapATRPct  float64 `yaml:"min_gap_atr_pct"`
	SwingLookback int     `yaml:"swing_lookback"`
	// ImpulseVolumeMult requires the impulse candle (C2) volume to be >= avgVolume * this multiplier.
	// Set 0 to disable volume filter.
	ImpulseVolumeMult float64 `yaml:"impulse_volume_mult"`
	// VolumeAvgPeriod is the number of candles used to compute average volume for the impulse-volume check.
	VolumeAvgPeriod int `yaml:"volume_avg_period"`
	// MaxWickPct requires the impulse candle (C2) to have max(upperWick, lowerWick)/range <= this.
	// Set 0 to disable wick filter.
	MaxWickPct float64 `yaml:"max_wick_pct"`
}

// OrderBlockPatternConfig holds config for Order Block detection + execution behavior.
// NOTE: OB does not require CHOCH; it can be executed independently.
type OrderBlockPatternConfig struct {
	PatternConfig `yaml:",inline"`

	Enabled           bool    `yaml:"enabled"`
	EntryLevelPct     float64 `yaml:"entry_level_pct"`
	MinImpulsive      int     `yaml:"min_impulsive"`
	MaxLookback       int     `yaml:"max_lookback"`
	DisplacementMult  float64 `yaml:"displacement_mult"`
	MaxOppositeInMove int     `yaml:"max_opposite_in_move"`
	ATRPeriod         int     `yaml:"atr_period"`
	ATRMultiplier     float64 `yaml:"atr_multiplier"`
}

// PatternConfig holds configuration for a single pattern type.
type PatternConfig struct {
	Name          string `yaml:"name"`            // Display name for the pattern
	Priority      int    `yaml:"priority"`        // Lower number = higher priority
	EntryType     string `yaml:"entry_type"`      // "direct_entry" or "entry_on_choch"
	MaxAgeCandles int    `yaml:"max_age_candles"` // Max age of pattern for entry validity
	// MaxAgeAfterLastBOSCandles limits how many candles AFTER the latest LTF BOS
	// the pattern is allowed to form and still be considered relevant.
	// This is used by BOS-based OB/FVG detection (watchlist).
	MaxAgeAfterLastBOSCandles int `yaml:"max_age_after_last_bos_candles"`
	// MaxAgeAfterBOS limits how many candles AFTER the latest BOS the CHOCH break can occur.
	// If the CHOCH break happens too long after the last BOS, it's considered stale.
	MaxAgeAfterBOS int `yaml:"max_age_after_bos"`
}

// VolumeRejectionPatternConfig holds configuration for volume rejection pattern.
type VolumeRejectionPatternConfig struct {
	Name          string `yaml:"name"`            // Display name for the pattern
	Priority      int    `yaml:"priority"`        // Lower number = higher priority
	EntryType     string `yaml:"entry_type"`      // "direct_entry" or "entry_on_choch"
	MaxAgeCandles int    `yaml:"max_age_candles"` // Max age of pattern for entry validity
	// MaxAgeAfterBOS limits how many candles AFTER the latest BOS the CHOCH break can occur.
	// If the CHOCH break happens too long after the last BOS, it's considered stale.
	MaxAgeAfterBOS int `yaml:"max_age_after_bos"`

	// Volume Rejection specific settings
	RejectionVolumeMult    float64 `yaml:"rejection_volume_mult"`     // Volume multiplier for rejection candle (2.0 = 2x avg)
	RejectionMinWickPct    float64 `yaml:"rejection_min_wick_pct"`    // Min wick % for rejection candle (0.30 = 30%)
	ConfirmationVolumeMult float64 `yaml:"confirmation_volume_mult"`  // Volume multiplier for confirmation candle (1.5 = 1.5x avg)
	ConfirmationMinBodyPct float64 `yaml:"confirmation_min_body_pct"` // Min body % for confirmation candle (0.80 = 80%)
	ConfirmationLookback   int     `yaml:"confirmation_lookback"`     // Max candles to look for confirmation after rejection
	VolumeAvgPeriod        int     `yaml:"volume_avg_period"`         // Number of candles to calculate average volume
}

// VolumeProfilePatternConfig holds configuration for volume profile CHOCH pattern.
type VolumeProfilePatternConfig struct {
	Name          string `yaml:"name"`            // Display name for the pattern
	Priority      int    `yaml:"priority"`        // Lower number = higher priority
	EntryType     string `yaml:"entry_type"`      // "direct_entry" or "entry_on_choch"
	MaxAgeCandles int    `yaml:"max_age_candles"` // Max age of pattern for entry validity
	// MaxAgeAfterBOS limits how many candles AFTER the latest BOS the CHOCH break can occur.
	// If the CHOCH break happens too long after the last BOS, it's considered stale.
	MaxAgeAfterBOS int  `yaml:"max_age_after_bos"`
	Enabled        bool `yaml:"enabled"` // Enable/disable volume profile CHOCH detection

	// Volume Profile specific settings
	NumLevels       int     `yaml:"num_levels"`         // Number of price levels for VP calculation (default: 50)
	HVNMinVolumePct float64 `yaml:"hvn_min_volume_pct"` // Minimum volume % for HVN detection (default: 0.02 = 2%)
	MinNodeLevels   int     `yaml:"min_node_levels"`    // Minimum consecutive levels to form a node (default: 3)
	MinHVNs         int     `yaml:"min_hvns"`           // Minimum HVNs required for CHOCH (default: 1)
	HVNBreakoutPct  float64 `yaml:"hvn_breakout_pct"`   // % above/below HVN to confirm breakout (default: 0.001 = 0.1%)
}

// RiskManagementConfig holds risk management parameters.
type RiskManagementConfig struct {
	// Position sizing
	Leverage int `yaml:"leverage"` // Default leverage for position sizing

	// Risk-based position sizing (professional approach)
	MaxRiskPerTradePct float64 `yaml:"max_risk_per_trade_pct"` // Max risk per trade as % of account equity (e.g., 1.0 = 1%)
	MaxPositionPct     float64 `yaml:"max_position_pct"`       // Max position size as % of equity (e.g., 0.95 = 95%)

	// TP calculation using liquidity targets
	MinRiskRewardRatio float64 `yaml:"min_risk_reward_ratio"` // Minimum R:R to take trade
	MinSLDistancePct   float64 `yaml:"min_sl_distance_pct"`   // Min SL distance (skip if too tight)
	MaxTPDistancePct   float64 `yaml:"max_tp_distance_pct"`   // Max TP distance (0 = no limit) - DEPRECATED, use MaxTPMultiplier
	MaxTPMultiplier    float64 `yaml:"max_tp_multiplier"`     // Max TP as multiple of SL distance (e.g., 3.3 = 3.3x SL)
	MaxTPRawPct        float64 `yaml:"max_tp_raw_pct"`        // Max TP as raw percentage (e.g., 3.3 = 3.3%)
	TradingFeePercent  float64 `yaml:"trading_fee_percent"`   // Trading fee for net profit calc
	SLBufferPercent    float64 `yaml:"sl_buffer_percent"`     // Buffer applied to SL at execution (widen stop)

	// Volume Profile based SL (required for all entries)
	VPSLEnabled         bool    `yaml:"vp_sl_enabled"`            // Enable VP-based SL (required)
	VPSLNumLevels       int     `yaml:"vp_sl_num_levels"`         // Number of price levels for VP calculation (default: 50)
	VPSLHVNMinVolumePct float64 `yaml:"vp_sl_hvn_min_volume_pct"` // Min volume % for HVN detection (default: 0.02 = 2%)
	VPSLMinNodeLevels   int     `yaml:"vp_sl_min_node_levels"`    // Min consecutive levels to form HVN (default: 2)
	VPSLBufferPct       float64 `yaml:"vp_sl_buffer_pct"`         // Buffer beyond HVN boundary (default: 0.001 = 0.1%)
}

// StrategyConfig holds strategy parameters.
type StrategyConfig struct {
	Liquidation       LiquidationStrategyConfig `yaml:"liquidation"`
	StrategyExecution StrategyExecutionConfig   `yaml:"strategy_execution"`
	Watcher           WatcherConfig             `yaml:"watcher"`
}

// OrderManagerConfig holds settings for cancelling stale open orders.
type OrderManagerConfig struct {
	Enabled            bool `yaml:"enabled"`
	IntervalMinutes    int  `yaml:"interval_minutes"`
	CancelAfterMinutes int  `yaml:"cancel_after_minutes"`
	MaxPages           int  `yaml:"max_pages"`
	PageSize           int  `yaml:"page_size"`
	MaxWorkers         int  `yaml:"max_workers"` // Worker pool size for parallel processing

	// Trailing Stop Loss Configuration
	TrailingSL TrailingStopLossConfig `yaml:"trailing_sl"`
}

// TrailingStopLossConfig holds trailing stop loss settings.
type TrailingStopLossConfig struct {
	Enabled bool `yaml:"enabled"` // Enable/disable trailing SL feature

	// Timeframe for candle analysis (e.g., "5m", "15m")
	Timeframe string `yaml:"timeframe"`

	// Number of candles to fetch for analysis
	CandleLookback int `yaml:"candle_lookback"`

	// Dynamic SL tiers based on SL distance percentage
	// Used for: breakeven moves and max TP payout
	// Note: activation_sl_multiple is no longer used (CHOCH exit replaces swing trailing)
	SLTiers []models.TrailingSLTier `yaml:"sl_tiers"`

	// Partial profit taking configuration
	PartialProfit PartialProfitConfig `yaml:"partial_profit"`

	// CHOCH-based exit strategy
	CHOCHExit CHOCHExitConfig `yaml:"choch_exit"`
}

// CHOCHExitConfig holds configuration for CHOCH exit strategy.
// Activation threshold is controlled by sl_tiers.activation_sl_multiple.
type CHOCHExitConfig struct {
	// Enable/disable CHOCH exit strategy
	Enabled bool `yaml:"enabled"`

	// Timeframe for candle analysis (should match trailing_sl timeframe)
	Timeframe string `yaml:"timeframe"`

	// Number of candles to fetch for BOS chain analysis
	CandleLookback int `yaml:"candle_lookback"`

	// Swing lookback for BOS validation (BOS candle must be a valid swing point)
	// Set to 0 to disable swing validation
	SwingLookback int `yaml:"swing_lookback"`
}

// PartialProfitConfig holds configuration for partial profit taking.
type PartialProfitConfig struct {
	Enabled bool                `yaml:"enabled"` // Enable/disable partial profit taking
	Tiers   []PartialProfitTier `yaml:"tiers"`   // Partial profit tiers
}

// PartialProfitTier defines a single partial profit taking level.
type PartialProfitTier struct {
	// Minimum R:R multiple to trigger this tier (e.g., 2.0 = 2R)
	MinRRMultiple float64 `yaml:"min_rr_multiple"`
	// Minimum profit percentage (price move) to trigger (e.g., 2.0 = 2%)
	MinProfitPct float64 `yaml:"min_profit_pct"`
	// Percentage of position to close (e.g., 0.4 = 40%)
	ClosePercent float64 `yaml:"close_percent"`
}

// GetTierForSLDistance returns the appropriate trailing SL tier based on the SL distance percentage.
// Returns nil if no matching tier is found.
func (c *TrailingStopLossConfig) GetTierForSLDistance(slDistancePct float64) *models.TrailingSLTier {
	for i := range c.SLTiers {
		if slDistancePct <= c.SLTiers[i].MaxSLDistancePct {
			return &c.SLTiers[i]
		}
	}
	// If no tier matches, return the last tier as fallback (if exists)
	if len(c.SLTiers) > 0 {
		return &c.SLTiers[len(c.SLTiers)-1]
	}
	return nil
}

// LiquidationStrategyConfig holds liquidation zone settings.
type LiquidationStrategyConfig struct {
	ZoneTolerance      float64 `yaml:"zone_tolerance"`
	FibRetracementLow  float64 `yaml:"fib_retracement_low"`
	FibRetracementHigh float64 `yaml:"fib_retracement_high"`

	// Worker pool configuration
	MaxWorkers int `yaml:"max_workers"`

	// Zone Type Toggles - enable/disable each zone detection method
	OrderBlockZonesEnabled bool `yaml:"order_block_zones_enabled"` // HTF Order Block zones
	FVGZonesEnabled        bool `yaml:"fvg_zones_enabled"`         // HTF Fair Value Gap zones
	SwingZonesEnabled      bool `yaml:"swing_zones_enabled"`       // Swing-based zones for ranged markets
	EQHLZonesEnabled       bool `yaml:"eqhl_zones_enabled"`        // Equal Highs/Lows liquidity zones

	// Order Block settings for HTF zone detection
	OrderBlockMinImpulsive      int     `yaml:"order_block_min_impulsive"`        // Minimum impulsive candles in the move
	OrderBlockMaxLookback       int     `yaml:"order_block_max_lookback"`         // Maximum candles to look back for OB
	OrderBlockDisplacementMult  float64 `yaml:"order_block_displacement_mult"`    // Displacement multiplier
	OrderBlockMaxOppositeInMove int     `yaml:"order_block_max_opposite_in_move"` // Max opposite candles allowed within impulsive move
	OrderBlockATRPeriod         int     `yaml:"order_block_atr_period"`           // ATR period for zone selection (default: 14)
	OrderBlockATRMultiplier     float64 `yaml:"order_block_atr_multiplier"`       // If candle range > ATR * this, use body (default: 0.5)

	// FVG settings for HTF zone detection
	FVGMinGapATRPct float64 `yaml:"fvg_min_gap_atr_pct"` // Minimum gap size as % of ATR

	// Equal Highs/Lows settings
	EQHLMinCandles        int     `yaml:"eqhl_min_candles"`         // Minimum candles with equal highs/lows (default: 3)
	EQHLTolerance         float64 `yaml:"eqhl_tolerance"`           // Price tolerance for "equal" (default: 0.001 = 0.1%)
	EQHLZoneBuffer        float64 `yaml:"eqhl_zone_buffer"`         // Buffer above/below equal level (default: 0.02 = 2%)
	EQHLLookbackWindow    int     `yaml:"eqhl_lookback_window"`     // How many candles to look back for matching highs/lows (default: 50)
	EQHLSkipRecentCandles int     `yaml:"eqhl_skip_recent_candles"` // Skip this many recent candles when searching (default: 10)
}

// StrategyExecutionConfig holds execution settings.
type StrategyExecutionConfig struct {
	Enabled              bool `yaml:"enabled"`
	ExecutionEnabled     bool `yaml:"execution_enabled"` // If false, skip order placement (dry run mode)
	RequireVerifiedZones bool `yaml:"require_verified_zones"`
	TradeBullishMarkets  bool `yaml:"trade_bullish_markets"`
	TradeBearishMarkets  bool `yaml:"trade_bearish_markets"`
	TradeRangedMarkets   bool `yaml:"trade_ranged_markets"`

	// Worker pool configuration
	MaxWorkers int `yaml:"max_workers"`

	FVGZonesEnabled                  bool    `yaml:"fvg_zones_enabled"`  // Used by liquidation service
	FVGATRMultiplier                 float64 `yaml:"fvg_atr_multiplier"` // Used by liquidation service
	FVGATRPeriod                     int     `yaml:"fvg_atr_period"`     // Used by liquidation service
	CHOCHTimeframe                   string  `yaml:"choch_timeframe"`
	CHOCHAnalysisCandles             int     `yaml:"choch_analysis_candles"`
	CHOCHSwingLookback               int     `yaml:"choch_swing_lookback"`           // Also used for BOS swing validation
	CHOCHInternalRetracementPct      float64 `yaml:"choch_internal_retracement_pct"` // Min retracement % for valid internal level (0.5 = 50%)
	CHOCHRequireLiquidationZoneTouch bool    `yaml:"choch_require_liquidation_zone_touch"`
	// If true, require liquidation zone touch for BOS-based FVG detection (default false).
	FVGRequireLiquidationZoneTouch bool `yaml:"fvg_require_liquidation_zone_touch"`
	// If true, require liquidation zone touch for BOS-based Order Block detection (default false).
	OrderBlockRequireLiquidationZoneTouch bool    `yaml:"order_block_require_liquidation_zone_touch"`
	CHOCHPOIZoneFibLevel                  float64 `yaml:"choch_poi_zone_fib_level"` // POI Zone Fibonacci level (0.382 = 38.2%)

	// ============================================
	// Age Validation Settings
	// ============================================
	// CHOCH Structure Break: Max candles from present candle to breaking candle (legacy fallback)
	CHOCHMaxAgeCandles int `yaml:"choch_max_age_candles"`
	// FVG: Max candles AFTER the CHOCH breaking candle (FVG before breaking candle is fine)
	FVGMaxAgeAfterCHOCHCandles int `yaml:"fvg_max_age_after_choch_candles"`
	// FVG: Max candles from CURRENT candle (absolute limit)
	FVGMaxAgeCandles int `yaml:"fvg_max_age_candles"`
	// Order Block: Max candles AFTER the CHOCH breaking candle (OB before breaking candle is fine)
	OrderBlockMaxAgeAfterCHOCHCandles int `yaml:"order_block_max_age_after_choch_candles"`
	// Order Block: Max candles from CURRENT candle (absolute limit)
	OrderBlockMaxAgeCandles int `yaml:"order_block_max_age_candles"`

	// **CHOCH Algorithm 2: Liquidity Sweep**
	// Detects when price sweeps liquidity above/below a BOS level and rejects with a wick.
	// For bearish: wick goes above BOS high, closes below BOS high
	// For bullish: wick goes below BOS low, closes above BOS low
	// Uses the same CHOCHSwingLookback setting as Algorithm 1
	CHOCHExhaustionEnabled        bool    `yaml:"choch_exhaustion_enabled"`
	CHOCHLiquiditySweepMinWickPct float64 `yaml:"choch_liquidity_sweep_min_wick_pct"` // Minimum wick % for liquidity sweep (default: 0.40)

	// Pattern-specific configurations
	Patterns PatternConfigs `yaml:"patterns"`

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidationEnabled     bool    `yaml:"liquidity_invalidation_enabled"`
	LiquidityCloseBeyondEnabled      bool    `yaml:"liquidity_close_beyond_enabled"`
	LiquiditySwingRetracementEnabled bool    `yaml:"liquidity_swing_retracement_enabled"`
	LiquiditySwingRetracementPct     float64 `yaml:"liquidity_swing_retracement_pct"`

	// Price Movement Validation
	// Skip publishing watchlist data if price has moved more than this % of the CHOCH range
	// after the break. Prevents stale entries where price already moved significantly.
	MaxPriceMovementPct float64 `yaml:"max_price_movement_pct"`

	ExecutionTimeframe  string                `yaml:"execution_timeframe"`
	SLBufferPercent     float64               `yaml:"sl_buffer_percent"`     // Unused: SL is not buffered (zone/structural level used as-is)
	WatchlistTTLSeconds int                   `yaml:"watchlist_ttl_seconds"` // Watchlist entry expiry (choch_max_age_candles × choch_timeframe)
	APIRateLimiting     APIRateLimitingConfig `yaml:"api_rate_limiting"`
}

// APIRateLimitingConfig holds API request throttling settings.
type APIRateLimitingConfig struct {
	Enabled           bool `yaml:"enabled"`
	RequestsPerSecond int  `yaml:"requests_per_second"`
	BurstCapacity     int  `yaml:"burst_capacity"`
}

// WatcherConfig holds LTF confirmation and execution settings for the Watcher service.
type WatcherConfig struct {
	Enabled          bool `yaml:"enabled"`
	ExecutionEnabled bool `yaml:"execution_enabled"` // If false, skip order placement (dry run mode)

	// Worker pool configuration
	MaxWorkers int `yaml:"max_workers"`

	// LTF timeframe for CHOCH detection
	LTFTimeframe string `yaml:"ltf_timeframe"`
	LTFCandles   int    `yaml:"ltf_candles"` // Number of candles to fetch for CHOCH detection

	// CHOCH detection settings
	CHOCHSwingLookback          int     `yaml:"choch_swing_lookback"`           // Swing lookback for BOS validation
	CHOCHInternalRetracementPct float64 `yaml:"choch_internal_retracement_pct"` // Min retracement % for valid internal level (0.5 = 50%)
	CHOCHMaxAgeCandles          int     `yaml:"choch_max_age_candles"`          // Max age of CHOCH to be valid
	CHOCHPOIZoneFibLevel        float64 `yaml:"choch_poi_zone_fib_level"`       // POI Zone Fibonacci level (0.382 = 38.2%)

	// Order Execution
	OrderType            string `yaml:"order_type"`
	TradeCooldownEnabled bool   `yaml:"trade_cooldown_enabled"`
	TradeCooldownMinutes int    `yaml:"trade_cooldown_minutes"`

	// Stop Loss & Take Profit
	SLBufferPercent float64 `yaml:"sl_buffer_percent"` // Buffer applied to SL at execution (widen stop)
	UseWatchlistTP  bool    `yaml:"use_watchlist_tp"`

	// Volume Profile based SL (required for all entries)
	VPSLEnabled         bool    `yaml:"vp_sl_enabled"`            // Enable VP-based SL (required)
	VPSLNumLevels       int     `yaml:"vp_sl_num_levels"`         // Number of price levels for VP calculation (default: 50)
	VPSLHVNMinVolumePct float64 `yaml:"vp_sl_hvn_min_volume_pct"` // Min volume % for HVN detection (default: 0.02 = 2%)
	VPSLMinNodeLevels   int     `yaml:"vp_sl_min_node_levels"`    // Min consecutive levels to form HVN (default: 2)
	VPSLBufferPct       float64 `yaml:"vp_sl_buffer_pct"`         // Buffer beyond HVN boundary (default: 0.001 = 0.1%)
}

// MultiExchangeConfig holds configuration for multiple exchanges.
type MultiExchangeConfig struct {
	Exchanges []ExchangeInstanceConfig `yaml:"exchanges"`
}

// ExchangeInstanceConfig holds configuration for a single exchange instance.
type ExchangeInstanceConfig struct {
	Name       string   `yaml:"name"`        // Exchange identifier: see models.Exchange* constants
	Enabled    bool     `yaml:"enabled"`     // Whether this exchange is active
	BaseURL    string   `yaml:"base_url"`    // API base URL
	UseFutures bool     `yaml:"use_futures"` // Whether to use futures API
	Symbols    []string `yaml:"symbols"`     // Symbols to trade on this exchange (required when exchange is enabled)
}

// LoggingConfig holds logging settings.
type LoggingConfig struct {
	Level       string `yaml:"level"`
	File        string `yaml:"file"`
	MaxBytes    int    `yaml:"max_bytes"`
	BackupCount int    `yaml:"backup_count"`
	// OpenTelemetry/Loki configuration
	LokiEnabled     bool   `yaml:"loki_enabled"`
	LokiEndpoint    string `yaml:"loki_endpoint"`    // OTLP endpoint (e.g., https://otlp-gateway-prod-ap-south-1.grafana.net/otlp)
	LokiAuthHeader  string `yaml:"loki_auth_header"` // Pre-encoded Authorization header (Basic xxx)
	LokiBatchSize   int    `yaml:"loki_batch_size"`
	LokiFlushPeriod int    `yaml:"loki_flush_period_seconds"`
}

// TelegramConfig holds Telegram MTProto configuration.
type TelegramConfig struct {
	Enabled      bool   // Enable/disable Telegram notifications
	APIID        int    // Telegram API ID from my.telegram.org
	APIHash      string // Telegram API Hash from my.telegram.org
	Phone        string // Phone number for authentication
	ChatID       int64  // Chat/Channel ID to send messages to
	SessionFile  string // Path to session file for persistent auth
	ChartBaseURL string // Base URL for chart screenshots (e.g., "http://localhost:3000")

	// Chart screenshot settings - number of candles to display
	HTFChartCandles       int // Candles for HTF/liquidation chart (default: 200)
	WatchlistChartCandles int // Candles for watchlist/POI chart (default: 200)
	LTFChartCandles       int // Candles for LTF/execution chart (default: 100)
}

// ExchangeCredentials holds API credentials for a specific exchange.
type ExchangeCredentials struct {
	Name      string // Exchange name (matches ExchangeInstanceConfig.Name)
	APIKey    string
	APISecret string
}

// MultiExchangeCredentials holds credentials for multiple exchanges.
type MultiExchangeCredentials struct {
	Credentials []ExchangeCredentials
}

// Load loads configuration from a YAML file.
// It checks for TRADING_PROFILE env var (scalping, intraday, swing) to load from profile-specific folders.
func Load(configPath string) (*Config, error) {
	// Load .env file first so environment variables are available for expansion
	for _, path := range []string{".env", "../.env", "../../.env"} {
		if _, err := os.Stat(path); err == nil {
			_ = godotenv.Load(path)
			break
		}
	}

	// Check for TRADING_PROFILE env var to determine config folder
	// Default to "swing" if not set
	profile := os.Getenv("TRADING_PROFILE")
	if profile == "" {
		profile = "swing"
	}
	p := filepath.Clean(configPath)

	// Validate and redirect to profile-specific folder
	validProfiles := map[string]bool{"scalping": true, "intraday": true, "swing": true}
	if !validProfiles[profile] {
		return nil, fmt.Errorf("invalid TRADING_PROFILE: %s (must be scalping, intraday, or swing)", profile)
	}

	// Replace configs/ with configs/{profile}/
	dir := filepath.Dir(p)
	base := filepath.Base(p)
	if strings.HasSuffix(dir, "configs") {
		p = filepath.Join(dir, profile, base)
	} else if strings.Contains(dir, "configs") {
		// Already in a profile folder, replace it
		parts := strings.Split(dir, string(filepath.Separator))
		for i, part := range parts {
			if part == "configs" && i+1 < len(parts) {
				parts[i+1] = profile
				break
			}
		}
		p = filepath.Join(append(parts, base)...)
	}

	// Support split config: if a sibling shared.yaml exists, merge it with the service config.
	//
	// Example:
	// - configs/shared.yaml
	// - configs/service_c.yaml
	//
	// service file overrides shared.
	var merged map[string]any
	sharedPath := filepath.Join(filepath.Dir(p), "shared.yaml")
	if filepath.Base(p) != "shared.yaml" {
		if _, err := os.Stat(sharedPath); err == nil {
			sharedBytes, err := os.ReadFile(sharedPath)
			if err != nil {
				return nil, fmt.Errorf("failed to read shared config file: %w", err)
			}
			serviceBytes, err := os.ReadFile(p)
			if err != nil {
				return nil, fmt.Errorf("failed to read config file: %w", err)
			}

			var shared map[string]any
			var svc map[string]any
			if err := yaml.Unmarshal(sharedBytes, &shared); err != nil {
				return nil, fmt.Errorf("failed to parse shared config file: %w", err)
			}
			if err := yaml.Unmarshal(serviceBytes, &svc); err != nil {
				return nil, fmt.Errorf("failed to parse config file: %w", err)
			}

			merged = deepMerge(shared, svc)
		}
	}

	if merged == nil {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, fmt.Errorf("failed to read config file: %w", err)
		}
		if err := yaml.Unmarshal(data, &merged); err != nil {
			return nil, fmt.Errorf("failed to parse config file: %w", err)
		}
	}

	mergedBytes, err := yaml.Marshal(merged)
	if err != nil {
		return nil, fmt.Errorf("failed to re-marshal merged config: %w", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(mergedBytes, &cfg); err != nil {
		return nil, fmt.Errorf("failed to parse merged config: %w", err)
	}

	// Set defaults (only env var overrides)
	cfg.setDefaults()

	// Validate all required config values are present
	if err := cfg.validate(); err != nil {
		panic(fmt.Sprintf("Config validation failed: %v", err))
	}

	return &cfg, nil
}

func deepMerge(base map[string]any, override map[string]any) map[string]any {
	out := make(map[string]any, len(base))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range override {
		bv, ok := out[k]
		if ok {
			bm, bok := bv.(map[string]any)
			om, ook := v.(map[string]any)
			if bok && ook {
				out[k] = deepMerge(bm, om)
				continue
			}
		}
		out[k] = v
	}
	return out
}

// setDefaults only handles environment variable overrides - NO default values.
// All config values MUST be set in YAML files. Missing values will cause panic.
func (c *Config) setDefaults() {
	// Environment variable overrides for infrastructure (Redis)
	if envHost := os.Getenv("REDIS_HOST"); envHost != "" {
		c.Redis.Host = envHost
	}

	// Expand environment variables in Redis config
	c.Redis.Host = expandEnvVar(c.Redis.Host)
	c.Redis.PortStr = expandEnvVar(c.Redis.PortStr)

	// Convert port string to int
	if c.Redis.PortStr != "" {
		if port, err := strconv.Atoi(c.Redis.PortStr); err == nil {
			c.Redis.Port = port
		}
	}
	// Fallback to REDIS_PORT env var if not set
	if c.Redis.Port == 0 {
		if envPort := os.Getenv("REDIS_PORT"); envPort != "" {
			if port, err := strconv.Atoi(envPort); err == nil {
				c.Redis.Port = port
			}
		}
	}
	// Default to 6379 if still not set
	if c.Redis.Port == 0 {
		c.Redis.Port = 6379
	}

	if c.Redis.Username != nil {
		expanded := expandEnvVar(*c.Redis.Username)
		c.Redis.Username = &expanded
	}
	if c.Redis.Password != nil {
		expanded := expandEnvVar(*c.Redis.Password)
		c.Redis.Password = &expanded
	}

	// Expand environment variables in Loki/OTel config
	c.Logging.LokiEndpoint = expandEnvVar(c.Logging.LokiEndpoint)
	c.Logging.LokiAuthHeader = expandEnvVar(c.Logging.LokiAuthHeader)

	// Debug output for CHOCH config
	if c.Strategy.StrategyExecution.CHOCHMaxAgeCandles > 0 {
		fmt.Printf("DEBUG: CHOCHMaxAgeCandles loaded from config: %d\n", c.Strategy.StrategyExecution.CHOCHMaxAgeCandles)
	}

	// Max risk per trade override from environment
	if envRisk := os.Getenv("MAX_RISK_PER_TRADE_PCT"); envRisk != "" {
		if v, err := strconv.ParseFloat(envRisk, 64); err == nil {
			c.RiskManagement.MaxRiskPerTradePct = v
		}
	}

	// Position limits override from environment
	if envMaxPos := os.Getenv("MAX_OPEN_POSITIONS"); envMaxPos != "" {
		if v, err := strconv.Atoi(envMaxPos); err == nil {
			c.PositionLimits.MaxOpenPositions = v
		}
	}

	// Load Telegram configuration from environment
	c.loadTelegramConfig()
}

// loadTelegramConfig loads Telegram MTProto configuration from environment variables.
func (c *Config) loadTelegramConfig() {
	// API ID
	if apiID := os.Getenv("TELEGRAM_API_ID"); apiID != "" {
		if v, err := strconv.Atoi(apiID); err == nil {
			c.Telegram.APIID = v
		}
	}

	// API Hash
	c.Telegram.APIHash = os.Getenv("TELEGRAM_API_HASH")

	// Phone number
	c.Telegram.Phone = os.Getenv("TELEGRAM_PHONE")

	// Chat ID
	if chatID := os.Getenv("TELEGRAM_CHAT_ID"); chatID != "" {
		if v, err := strconv.ParseInt(chatID, 10, 64); err == nil {
			c.Telegram.ChatID = v
		}
	}

	// Session file path
	c.Telegram.SessionFile = os.Getenv("TELEGRAM_SESSION_FILE")
	if c.Telegram.SessionFile == "" {
		c.Telegram.SessionFile = DefaultTelegramSessionFile
	}

	// Chart base URL for screenshots
	c.Telegram.ChartBaseURL = os.Getenv("TELEGRAM_CHART_BASE_URL")
	if c.Telegram.ChartBaseURL == "" {
		c.Telegram.ChartBaseURL = DefaultTelegramChartBaseURL
	}

	// Chart candle counts
	if htfCandles := os.Getenv("TELEGRAM_HTF_CHART_CANDLES"); htfCandles != "" {
		if v, err := strconv.Atoi(htfCandles); err == nil {
			c.Telegram.HTFChartCandles = v
		}
	}
	if c.Telegram.HTFChartCandles == 0 {
		c.Telegram.HTFChartCandles = DefaultTelegramHTFChartCandles
	}

	if watchlistCandles := os.Getenv("TELEGRAM_WATCHLIST_CHART_CANDLES"); watchlistCandles != "" {
		if v, err := strconv.Atoi(watchlistCandles); err == nil {
			c.Telegram.WatchlistChartCandles = v
		}
	}
	if c.Telegram.WatchlistChartCandles == 0 {
		c.Telegram.WatchlistChartCandles = DefaultTelegramWatchlistCandles
	}

	if ltfCandles := os.Getenv("TELEGRAM_LTF_CHART_CANDLES"); ltfCandles != "" {
		if v, err := strconv.Atoi(ltfCandles); err == nil {
			c.Telegram.LTFChartCandles = v
		}
	}
	if c.Telegram.LTFChartCandles == 0 {
		c.Telegram.LTFChartCandles = DefaultTelegramLTFChartCandles
	}

	// Enable Telegram if all required fields are present
	c.Telegram.Enabled = c.Telegram.APIID != 0 &&
		c.Telegram.APIHash != "" &&
		c.Telegram.Phone != "" &&
		c.Telegram.ChatID != 0
}

// expandEnvVar expands ${VAR} or $VAR patterns in a string.
func expandEnvVar(s string) string {
	// Match ${VAR} pattern
	re := regexp.MustCompile(`\$\{([^}]+)\}`)
	result := re.ReplaceAllStringFunc(s, func(match string) string {
		varName := match[2 : len(match)-1] // Remove ${ and }
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match // Keep original if not found
	})

	// Also handle $VAR pattern (without braces)
	re2 := regexp.MustCompile(`\$([A-Z_][A-Z0-9_]*)`)
	result = re2.ReplaceAllStringFunc(result, func(match string) string {
		varName := match[1:] // Remove $
		if val := os.Getenv(varName); val != "" {
			return val
		}
		return match
	})

	return result
}

// validate checks that basic required config values are present.
// Service-specific validation happens at service initialization time.
func (c *Config) validate() error {
	var missing []string

	// Only validate truly shared infrastructure config
	if c.Redis.Host == "" {
		missing = append(missing, "redis.host")
	}
	if c.Redis.Port == 0 {
		missing = append(missing, "redis.port")
	}
	if c.Redis.KeyPrefix == "" {
		missing = append(missing, "redis.key_prefix")
	}
	if c.Logging.Level == "" {
		missing = append(missing, "logging.level")
	}

	if len(missing) > 0 {
		return fmt.Errorf("missing required config values: %v", missing)
	}
	return nil
}

// LoadMultiExchangeCredentials loads credentials for multiple exchanges from environment variables.
// Supported exchanges are defined in models.Exchange* constants.
// Environment variable naming convention:
//   - {EXCHANGE}_API_KEY (e.g., COINDCX_API_KEY)
//   - {EXCHANGE}_API_SECRET (e.g., COINDCX_API_SECRET)
//
// Special case for Groww (TOTP-based authentication):
//   - GROW_TOTP_API_KEY: JWT with role "auth-totp" (permanent)
//   - GROW_TOTP_SECRET: TOTP secret for generating 6-digit codes
//
// Special case for Zerodha Kite Connect (exchange name "zerodha" or "kite"):
//   - ZERODHA_API_KEY: Kite API key
//   - ZERODHA_ACCESS_TOKEN: session access token (from login + /session/token); stored in APISecret slot
//   - OPTIONAL: ZERODHA_API_SECRET + ZERODHA_REQUEST_TOKEN can be used to auto-exchange request_token -> access_token
func LoadMultiExchangeCredentials(envPath string, exchangeNames []string) (*MultiExchangeCredentials, error) {
	// Try to load .env file if it exists
	if envPath != "" {
		_ = godotenv.Load(envPath)
	} else {
		// Try common locations
		for _, path := range []string{".env", "../.env", "../../.env"} {
			if _, err := os.Stat(path); err == nil {
				_ = godotenv.Load(path)
				break
			}
		}
	}

	creds := &MultiExchangeCredentials{
		Credentials: make([]ExchangeCredentials, 0, len(exchangeNames)),
	}

	for _, name := range exchangeNames {
		var apiKey, apiSecret string

		// Special handling for Groww (TOTP-based authentication)
		if strings.EqualFold(name, models.ExchangeGroww) {
			apiKey = os.Getenv("GROW_TOTP_API_KEY")
			apiSecret = os.Getenv("GROW_TOTP_SECRET")
			if apiKey == "" || apiSecret == "" {
				return nil, fmt.Errorf("GROW_TOTP_API_KEY and GROW_TOTP_SECRET must be set for exchange %s", name)
			}
		} else if strings.EqualFold(name, models.ExchangeZerodha) || strings.EqualFold(name, models.ExchangeKite) {
			apiKey = os.Getenv("ZERODHA_API_KEY")
			if apiKey == "" {
				return nil, fmt.Errorf("ZERODHA_API_KEY must be set for exchange %s", name)
			}

			// Do NOT read ZERODHA_ACCESS_TOKEN from env (it’s easy to accidentally paste request_token).
			// Instead: prefer our local cache, else generate via official GenerateSession().
			apiSecret, _ = loadKiteAccessTokenFromCache()
			if apiSecret == "" {
				appSecret := os.Getenv("ZERODHA_API_SECRET")
				reqTok := os.Getenv("ZERODHA_REQUEST_TOKEN")
				if appSecret == "" || reqTok == "" {
					return nil, fmt.Errorf("zerodha: missing access token; set ZERODHA_API_SECRET + ZERODHA_REQUEST_TOKEN to auto-generate (access token is cached to %s)", kiteAccessTokenCachePath())
				}
				ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
				defer cancel()
				tok, err := generateKiteAccessToken(ctx, apiKey, appSecret, reqTok)
				if err != nil {
					return nil, fmt.Errorf("failed to auto-generate Zerodha access token (request_token is short-lived/single-use; re-login and update ZERODHA_REQUEST_TOKEN): %w", err)
				}
				apiSecret = tok
				_ = saveKiteAccessTokenToCache(tok)
				// Also export to env for this process so downstream uses work.
				_ = os.Setenv("ZERODHA_ACCESS_TOKEN", tok)
			}
		} else {
			// Standard credential loading for other exchanges
			envPrefix := strings.ToUpper(name)
			apiKey = os.Getenv(envPrefix + "_API_KEY")
			apiSecret = os.Getenv(envPrefix + "_API_SECRET")
			if apiKey == "" || apiSecret == "" {
				return nil, fmt.Errorf("%s_API_KEY and %s_API_SECRET must be set for exchange %s",
					envPrefix, envPrefix, name)
			}
		}

		creds.Credentials = append(creds.Credentials, ExchangeCredentials{
			Name:      name,
			APIKey:    apiKey,
			APISecret: apiSecret,
		})
	}

	return creds, nil
}

func generateKiteAccessToken(ctx context.Context, apiKey, apiSecret, requestToken string) (string, error) {
	apiKey = strings.TrimSpace(apiKey)
	apiSecret = strings.TrimSpace(apiSecret)
	requestToken = strings.TrimSpace(requestToken)
	if apiKey == "" || apiSecret == "" || requestToken == "" {
		return "", fmt.Errorf("kite: missing apiKey/apiSecret/requestToken")
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}
	kc := kiteconnect.New(apiKey)
	data, err := kc.GenerateSession(requestToken, apiSecret)
	if err != nil {
		return "", err
	}
	if data.AccessToken == "" {
		return "", fmt.Errorf("kite session: missing access_token")
	}
	return data.AccessToken, nil
}

// GetCredentialsForExchange returns credentials for a specific exchange.
func (m *MultiExchangeCredentials) GetCredentialsForExchange(name string) (*ExchangeCredentials, error) {
	for i := range m.Credentials {
		if strings.EqualFold(m.Credentials[i].Name, name) {
			return &m.Credentials[i], nil
		}
	}
	return nil, fmt.Errorf("credentials not found for exchange: %s", name)
}

// GetEnabledExchanges returns a list of enabled exchange configurations.
func (c *Config) GetEnabledExchanges() []ExchangeInstanceConfig {
	enabled := make([]ExchangeInstanceConfig, 0)
	for _, ex := range c.Exchanges.Exchanges {
		if ex.Enabled {
			enabled = append(enabled, ex)
		}
	}
	return enabled
}

// GetEnabledExchangeNames returns names of all enabled exchanges.
func (c *Config) GetEnabledExchangeNames() []string {
	names := make([]string, 0)
	for _, ex := range c.Exchanges.Exchanges {
		if ex.Enabled {
			names = append(names, ex.Name)
		}
	}
	return names
}

// UnionEnabledExchangeSymbols returns the union of Symbols from all enabled exchanges,
// preserving first-seen order and skipping duplicates and empty strings.
func (c *Config) UnionEnabledExchangeSymbols() []string {
	seen := make(map[string]struct{})
	out := make([]string, 0)
	for _, ex := range c.Exchanges.Exchanges {
		if !ex.Enabled {
			continue
		}
		for _, s := range ex.Symbols {
			s = strings.TrimSpace(s)
			if s == "" {
				continue
			}
			if _, ok := seen[s]; ok {
				continue
			}
			seen[s] = struct{}{}
			out = append(out, s)
		}
	}
	return out
}

// FindConfigPath attempts to find the config file in common locations.
func FindConfigPath(basePath string) string {
	paths := []string{
		filepath.Join(basePath, "config.yaml"),
		filepath.Join(basePath, "..", "config.yaml"),
		filepath.Join(basePath, "..", "..", "config.yaml"),
		"config.yaml",
	}

	for _, p := range paths {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}

	return "config.yaml"
}
