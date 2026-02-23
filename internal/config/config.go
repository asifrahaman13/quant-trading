// Package config handles configuration loading from YAML and environment variables.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/joho/godotenv"
	"gopkg.in/yaml.v3"
)

// Config represents the complete application configuration.
type Config struct {
	Redis          RedisConfig          `yaml:"redis"`
	MongoDB        MongoDBConfig        `yaml:"mongodb"`
	RiskManagement RiskManagementConfig `yaml:"risk_management"`
	Strategy       StrategyConfig       `yaml:"strategy"`
	OrderManager   OrderManagerConfig   `yaml:"order_manager"`
	Exchanges      MultiExchangeConfig  `yaml:"exchanges"`
	Logging        LoggingConfig        `yaml:"logging"`
	TrailingStop   TrailingStopConfig   `yaml:"trailing_stop"`
	Market         MarketConfig         `yaml:"market"`
}

// RedisConfig holds Redis connection and SMC analysis parameters.
type RedisConfig struct {
	Host                     string  `yaml:"host"`
	Port                     int     `yaml:"port"`
	DB                       int     `yaml:"db"`
	Password                 *string `yaml:"password"`
	KeyPrefix                string  `yaml:"key_prefix"`
	DirectionTTL             int     `yaml:"direction_ttl"`
	LiquidationTTL           int     `yaml:"liquidation_ttl"`
	AnalysisIntervalSeconds  int     `yaml:"analysis_interval_seconds"`
	ExecutionIntervalSeconds int     `yaml:"execution_interval_seconds"`
	AnalysisTimeframe        string  `yaml:"analysis_timeframe"`
	MaxWorkers               int     `yaml:"max_workers"`

	// Structure change detection configuration
	StructureChangeDetection    StructureChangeConfig `yaml:"structure_change_detection"`
	ZoneManagement              ZoneManagementConfig  `yaml:"zone_management"`
	DirectionDetectionCascade   [][]int               `yaml:"direction_detection_cascade"`
	MinSwingsRequired           int                   `yaml:"min_swings_required"`
	SubsequenceThresholdPct     float64               `yaml:"subsequence_threshold_pct"`
	TiebreakerDeltaThresholdPct float64               `yaml:"tiebreaker_delta_threshold_pct"`
	ManipulationFilterEnabled   bool                  `yaml:"manipulation_filter_enabled"`
	ManipulationWickThreshold   float64               `yaml:"manipulation_wick_threshold"`
	ManipulationATRMultiplier   float64               `yaml:"manipulation_atr_multiplier"`
	LiquidityMode               string                `yaml:"liquidity_mode"`
	RangedMaxResistanceZones    int                   `yaml:"ranged_max_resistance_zones"`
	RangedMaxSupportZones       int                   `yaml:"ranged_max_support_zones"`
	BullishMaxSupportZones      int                   `yaml:"bullish_max_support_zones"`
	BearishMaxResistanceZones   int                   `yaml:"bearish_max_resistance_zones"`
}

// StructureChangeConfig holds structure change detection settings
type StructureChangeConfig struct {
	Enabled                  bool                 `yaml:"enabled"`
	SignificantSwingLookback int                  `yaml:"significant_swing_lookback"`
	BreakSignificancePct     float64              `yaml:"break_significance_pct"`
	ConfirmationCandles      int                  `yaml:"confirmation_candles"`
	TransitionMode           TransitionModeConfig `yaml:"transition_mode"`
	StructureMemoryCandles   int                  `yaml:"structure_memory_candles"`
	// HTF CHOCH detection settings
	HTFCHOCHEnabled       bool `yaml:"htf_choch_enabled"`
	HTFCHOCHSwingLookback int  `yaml:"htf_choch_swing_lookback"`
	HTFCHOCHMinSwings     int  `yaml:"htf_choch_min_swings"`
}

// TransitionModeConfig holds transition mode settings
type TransitionModeConfig struct {
	Enabled                   bool    `yaml:"enabled"`
	MaxTransitionCandles      int     `yaml:"max_transition_candles"`
	ConfidenceReduction       float64 `yaml:"confidence_reduction"`
	RequireDoubleConfirmation bool    `yaml:"require_double_confirmation"`
}

// ZoneManagementConfig holds zone invalidation and regeneration settings
type ZoneManagementConfig struct {
	StructureChangeHandling StructureChangeHandlingConfig `yaml:"structure_change_handling"`
}

// StructureChangeHandlingConfig holds zone handling during structure changes
type StructureChangeHandlingConfig struct {
	Enabled                 bool    `yaml:"enabled"`
	InvalidatePreviousZones bool    `yaml:"invalidate_previous_zones"`
	PostChangeLookback      int     `yaml:"post_change_lookback"`
	IncludeBreakoutZone     bool    `yaml:"include_breakout_zone"`
	BreakoutZoneConfidence  float64 `yaml:"breakout_zone_confidence"`
}

// MongoDBConfig holds MongoDB connection settings.
type MongoDBConfig struct {
	Enabled  bool    `yaml:"enabled"`
	Host     string  `yaml:"host"`
	Port     int     `yaml:"port"`
	Database string  `yaml:"database"`
	Username *string `yaml:"username"`
	Password *string `yaml:"password"`
}

// RiskManagementConfig holds risk management parameters.
type RiskManagementConfig struct {
	// Position sizing
	Leverage int `yaml:"leverage"` // Default leverage for position sizing

	// SMC-based TP calculation using liquidity targets
	MinRiskRewardRatio          float64 `yaml:"min_risk_reward_ratio"`           // Minimum R:R to take trade
	MaxSLDistancePct            float64 `yaml:"max_sl_distance_pct"`             // Max SL distance (skip if exceeded)
	MinSLDistancePct            float64 `yaml:"min_sl_distance_pct"`             // Min SL distance (skip if too tight)
	MaxTPDistancePct            float64 `yaml:"max_tp_distance_pct"`             // Max TP distance (0 = no limit)
	TradingFeePercent           float64 `yaml:"trading_fee_percent"`             // Trading fee for net profit calc
	SLBufferPercent             float64 `yaml:"sl_buffer_percent"`               // Buffer beyond swing point for SL
	AllowNoLiquidityTarget      bool    `yaml:"allow_no_liquidity_target"`       // Allow trades when no liquidity target found
	DefaultTPRiskRewardMultiple float64 `yaml:"default_tp_risk_reward_multiple"` // Default R:R multiplier when no liquidity target (e.g., 3.0)
}

// StrategyConfig holds strategy parameters.
type StrategyConfig struct {
	SmartMoneyLiquidation SmartMoneyLiquidationConfig `yaml:"smart_money_liquidation"`
	SmartMoneyExecution   SmartMoneyExecutionConfig   `yaml:"smart_money_execution"`
}

// OrderManagerConfig holds settings for cancelling stale open orders.
type OrderManagerConfig struct {
	Enabled            bool `yaml:"enabled"`
	IntervalMinutes    int  `yaml:"interval_minutes"`
	CancelAfterMinutes int  `yaml:"cancel_after_minutes"`
	MaxPages           int  `yaml:"max_pages"`
	PageSize           int  `yaml:"page_size"`

	// Trailing Stop Loss Configuration
	TrailingSL TrailingStopLossConfig `yaml:"trailing_sl"`
}

// TrailingStopLossConfig holds trailing stop loss settings.
type TrailingStopLossConfig struct {
	Enabled bool `yaml:"enabled"` // Enable/disable trailing SL feature

	// Timeframe for candle analysis (e.g., "5m", "15m")
	Timeframe string `yaml:"timeframe"`

	// Number of candles to fetch for swing analysis
	CandleLookback int `yaml:"candle_lookback"`

	// Swing point detection lookback (number of candles on each side)
	SwingLookback int `yaml:"swing_lookback"`

	// Minimum profit percentage before trailing SL activates (e.g., 0.3 = 30%)
	ActivationProfitPct float64 `yaml:"activation_profit_pct"`

	// Buffer percentage beyond swing point for SL placement (e.g., 0.002 = 0.2%)
	SLBufferPct float64 `yaml:"sl_buffer_pct"`

	// Only trail if new SL is better than current SL (closer to entry but still in profit)
	OnlyImprove bool `yaml:"only_improve"`
}

// SmartMoneyLiquidationConfig holds liquidation zone settings.
type SmartMoneyLiquidationConfig struct {
	ZoneTolerance      float64 `yaml:"zone_tolerance"`
	FibRetracementLow  float64 `yaml:"fib_retracement_low"`
	FibRetracementHigh float64 `yaml:"fib_retracement_high"`

	// Zone Type Toggles - enable/disable each zone detection method
	OTEZonesEnabled        bool `yaml:"ote_zones_enabled"`         // Fib retracement zones (0.618-0.786)
	OrderBlockZonesEnabled bool `yaml:"order_block_zones_enabled"` // HTF Order Block zones
	FVGZonesEnabled        bool `yaml:"fvg_zones_enabled"`         // HTF Fair Value Gap zones
	SwingZonesEnabled      bool `yaml:"swing_zones_enabled"`       // Swing-based zones for ranged markets
	EQHLZonesEnabled       bool `yaml:"eqhl_zones_enabled"`        // Equal Highs/Lows liquidity zones

	// Order Block settings for HTF zone detection
	OrderBlockMinCandles       int     `yaml:"order_block_min_candles"`       // Minimum candles for valid OB
	OrderBlockMaxAgeCandles    int     `yaml:"order_block_max_age_candles"`   // Maximum age of OB in candles
	OrderBlockMinStrength      float64 `yaml:"order_block_min_strength"`      // Minimum strength score
	OrderBlockMinImpulsive     int     `yaml:"order_block_min_impulsive"`     // Minimum consecutive impulsive candles (default: 2)
	OrderBlockMaxLookback      int     `yaml:"order_block_max_lookback"`      // Maximum candles to look back for OB (default: 30)
	OrderBlockDisplacementMult float64 `yaml:"order_block_displacement_mult"` // Displacement multiplier (default: 1.5)

	// FVG settings for HTF zone detection
	FVGMinGapATRPct float64 `yaml:"fvg_min_gap_atr_pct"` // Minimum gap size as % of ATR

	// Equal Highs/Lows settings
	EQHLMinCandles     int     `yaml:"eqhl_min_candles"`     // Minimum candles with equal highs/lows (default: 3)
	EQHLTolerance      float64 `yaml:"eqhl_tolerance"`       // Price tolerance for "equal" (default: 0.001 = 0.1%)
	EQHLZoneBuffer     float64 `yaml:"eqhl_zone_buffer"`     // Buffer above/below equal level (default: 0.02 = 2%)
	EQHLLookbackWindow int     `yaml:"eqhl_lookback_window"` // How many candles to look back for matching highs/lows (default: 3)
}

// SmartMoneyExecutionConfig holds execution settings.
type SmartMoneyExecutionConfig struct {
	Enabled                                 bool    `yaml:"enabled"`
	RequireVerifiedZones                    bool    `yaml:"require_verified_zones"`
	TradeBullishMarkets                     bool    `yaml:"trade_bullish_markets"`
	TradeBearishMarkets                     bool    `yaml:"trade_bearish_markets"`
	TradeRangedMarkets                      bool    `yaml:"trade_ranged_markets"`
	SwingPointEnabled                       bool    `yaml:"swing_point_enabled"`
	PatternDetectionLookback                int     `yaml:"pattern_detection_lookback"`
	StrongWickRatio                         float64 `yaml:"strong_wick_ratio"`
	WickRespectCandles                      int     `yaml:"wick_respect_candles"`
	WickRespectRatio                        float64 `yaml:"wick_respect_ratio"`
	WickRespectRatioAfter                   float64 `yaml:"wick_respect_ratio_after"`
	SwingPointConfirmationCandles           int     `yaml:"swing_point_confirmation_candles"`
	FVGZonesEnabled                         bool    `yaml:"fvg_zones_enabled"`
	FVGATRMultiplier                        float64 `yaml:"fvg_atr_multiplier"`
	FVGATRPeriod                            int     `yaml:"fvg_atr_period"`
	ConfirmationMarginPercent               float64 `yaml:"confirmation_margin_percent"`
	WickRespectTolerance                    float64 `yaml:"wick_respect_tolerance"`
	ZoneBreakoutConfirmationEnabled         bool    `yaml:"zone_breakout_confirmation_enabled"`
	BreakoutCandleEnabled                   bool    `yaml:"breakout_candle_enabled"`
	BreakoutCandleScanCandles               int     `yaml:"breakout_candle_scan_candles"`
	BreakoutCandleATRPeriod                 int     `yaml:"breakout_candle_atr_period"`
	BreakoutCandleATRMultiplier             float64 `yaml:"breakout_candle_atr_multiplier"`
	BreakoutCandleMinBodyRatio              float64 `yaml:"breakout_candle_min_body_ratio"`
	BreakoutCandleRespectCandles            int     `yaml:"breakout_candle_respect_candles"`
	BreakoutBodyInvalidationPct             float64 `yaml:"breakout_body_invalidation_pct"`
	DisplacementEntryEnabled                bool    `yaml:"displacement_entry_enabled"`
	DisplacementLookbackCandles             int     `yaml:"displacement_lookback_candles"`
	DisplacementMinCandlesAway              int     `yaml:"displacement_min_candles_away"`
	DisplacementMaxWickPct                  float64 `yaml:"displacement_max_wick_pct"`
	DisplacementATRPeriod                   int     `yaml:"displacement_atr_period"`
	DisplacementATRMultiplier               float64 `yaml:"displacement_atr_multiplier"`
	DisplacementRejectionEnabled            bool    `yaml:"displacement_rejection_enabled"`
	DisplacementRejectionPct                float64 `yaml:"displacement_rejection_pct"`
	DisplacementSignalMinWickPct            float64 `yaml:"displacement_signal_min_wick_pct"`
	DisplacementZonePenetrationPct          float64 `yaml:"displacement_zone_penetration_pct"`
	DisplacementRequireLiquidationZoneTouch bool    `yaml:"displacement_require_liquidation_zone_touch"`
	SMCBlindLimitEnabled                    bool    `yaml:"smc_blind_limit_enabled"`
	SMCBlindLimitMaxDistancePct             float64 `yaml:"smc_blind_limit_max_distance_pct"`
	CHOCHEnabled                            bool    `yaml:"choch_enabled"`
	CHOCHTimeframe                          string  `yaml:"choch_timeframe"`
	CHOCHCandles                            int     `yaml:"choch_candles"`
	CHOCHAnalysisCandles                    int     `yaml:"choch_analysis_candles"`
	CHOCHSwingLookback                      int     `yaml:"choch_swing_lookback"`
	CHOCHRequireLiquidationZoneTouch        bool    `yaml:"choch_require_liquidation_zone_touch"`

	// **CHOCH Validation - Age Limit**
	CHOCHMaxAgeCandles int `yaml:"choch_max_age_candles"`

	// **CHOCH Break Confirmation Settings**
	CHOCHConfirmationEnabled       bool `yaml:"choch_confirmation_enabled"`
	CHOCHConfirmationLookback      int  `yaml:"choch_confirmation_lookback"`
	CHOCHConfirmationRequiredCount int  `yaml:"choch_confirmation_required_count"`

	CHOCHAsDirectEntry   bool    `yaml:"choch_as_direct_entry"`
	CHOCHOnlyDirectEntry bool    `yaml:"choch_only_direct_entry"` // Skip FVG/OB/TouchAndGo, only use CHOCH direct entry
	CHOCHEntryLevelPct   float64 `yaml:"choch_entry_level_pct"`   // Entry level between swing extreme and break candle (0.5 = 50%)

	// SMC Order Block Entry Configuration
	OrderBlockEnabled                     bool    `yaml:"order_block_enabled"`
	OrderBlockRequireLiquidationZoneTouch bool    `yaml:"order_block_require_liquidation_zone_touch"`
	OrderBlockMinCandles                  int     `yaml:"order_block_min_candles"`
	OrderBlockMaxAgeCandles               int     `yaml:"order_block_max_age_candles"`
	OrderBlockValidationRequired          bool    `yaml:"order_block_validation_required"`
	OrderBlockMinStrength                 float64 `yaml:"order_block_min_strength"`
	OrderBlockEntryLevelPct               float64 `yaml:"order_block_entry_level_pct"`

	// SMC Fair Value Gap Entry Configuration
	FVGEnabled                     bool    `yaml:"fvg_enabled"`
	FVGRequireLiquidationZoneTouch bool    `yaml:"fvg_require_liquidation_zone_touch"`
	FVGEntryLevelPct               float64 `yaml:"fvg_entry_level_pct"`    // Entry level within FVG (0.1 = 10% from gap bottom)
	FVGSelectionStrategy           string  `yaml:"fvg_selection_strategy"` // "first" for oldest FVG, "last" for newest FVG
	FVGMinGapATRPct                float64 `yaml:"fvg_min_gap_atr_pct"`    // Minimum gap size as % of ATR (0.30 = 30%)

	TouchAndGoEnabled         bool    `yaml:"touch_and_go_enabled"`
	TouchAndGoLookback        int     `yaml:"touch_and_go_lookback"`
	TouchAndGoMinWickPct      float64 `yaml:"touch_and_go_min_wick_pct"`
	TouchAndGoRespectLookback int     `yaml:"touch_and_go_respect_lookback"`

	// Liquidity Zone Invalidation Settings
	LiquidityInvalidationEnabled     bool    `yaml:"liquidity_invalidation_enabled"`
	LiquidityCloseBeyondEnabled      bool    `yaml:"liquidity_close_beyond_enabled"`
	LiquiditySwingRetracementEnabled bool    `yaml:"liquidity_swing_retracement_enabled"`
	LiquiditySwingRetracementPct     float64 `yaml:"liquidity_swing_retracement_pct"`

	ExecutionTimeframe        string                `yaml:"execution_timeframe"`
	PriorityType              string                `yaml:"priority_type"` // "expectancy" or "fill_rate"
	TradeCooldownEnabled      bool                  `yaml:"trade_cooldown_enabled"`
	TradeCooldownMinutes      int                   `yaml:"trade_cooldown_minutes"`
	TradeAmountUSDT           float64               `yaml:"trade_amount_usdt"`
	SLType                    string                `yaml:"sl_type"`
	SLBufferPercent           float64               `yaml:"sl_buffer_percent"`
	OrderType                 string                `yaml:"order_type"`
	LimitEntryDisplacementPct float64               `yaml:"limit_entry_displacement_pct"`
	LimitEntrySwingPointPct   float64               `yaml:"limit_entry_swing_point_pct"`
	LimitEntryBreakoutPct     float64               `yaml:"limit_entry_breakout_pct"`
	APIRateLimiting           APIRateLimitingConfig `yaml:"api_rate_limiting"`
}

// APIRateLimitingConfig holds API request throttling settings.
type APIRateLimitingConfig struct {
	Enabled           bool `yaml:"enabled"`
	RequestsPerSecond int  `yaml:"requests_per_second"`
	BurstCapacity     int  `yaml:"burst_capacity"`
}

// MultiExchangeConfig holds configuration for multiple exchanges.
type MultiExchangeConfig struct {
	Exchanges []ExchangeInstanceConfig `yaml:"exchanges"`
}

// ExchangeInstanceConfig holds configuration for a single exchange instance.
type ExchangeInstanceConfig struct {
	Name       string   `yaml:"name"`        // Exchange identifier: "coindcx", "binance", "bybit", etc.
	Enabled    bool     `yaml:"enabled"`     // Whether this exchange is active
	BaseURL    string   `yaml:"base_url"`    // API base URL
	UseFutures bool     `yaml:"use_futures"` // Whether to use futures API
	Symbols    []string `yaml:"symbols"`     // Symbols to trade on this exchange (overrides global if set)
}

// LoggingConfig holds logging settings.
type LoggingConfig struct {
	Level       string `yaml:"level"`
	File        string `yaml:"file"`
	MaxBytes    int    `yaml:"max_bytes"`
	BackupCount int    `yaml:"backup_count"`
}

// TrailingStopConfig holds trailing stop settings.
type TrailingStopConfig struct {
	Enabled                    bool    `yaml:"enabled"`
	ActivationProfitPct        float64 `yaml:"activation_profit_pct"`
	TrailingDistancePct        float64 `yaml:"trailing_distance_pct"`
	MinTrailingDistancePct     float64 `yaml:"min_trailing_distance_pct"`
	MaxTrailingDistancePct     float64 `yaml:"max_trailing_distance_pct"`
	TrailingTPEnabled          bool    `yaml:"trailing_tp_enabled"`
	TPActivationProfitPct      float64 `yaml:"tp_activation_profit_pct"`
	TPTrailingDistancePct      float64 `yaml:"tp_trailing_distance_pct"`
	TPMinDistancePct           float64 `yaml:"tp_min_distance_pct"`
	TPMaxDistancePct           float64 `yaml:"tp_max_distance_pct"`
	BreakEvenEnabled           bool    `yaml:"break_even_enabled"`
	BreakEvenProfitPct         float64 `yaml:"break_even_profit_pct"`
	LeverageIncreaseEnabled    bool    `yaml:"leverage_increase_enabled"`
	LeverageIncreaseProfitPct  float64 `yaml:"leverage_increase_profit_pct"`
	LeverageIncreaseMultiplier float64 `yaml:"leverage_increase_multiplier"`
	MaxLeverage                float64 `yaml:"max_leverage"`
	PartialProfitEnabled       bool    `yaml:"partial_profit_enabled"`
	PartialProfitPct           float64 `yaml:"partial_profit_pct"`
	PartialProfitSize          float64 `yaml:"partial_profit_size"`
}

// MarketConfig holds market-related settings.
type MarketConfig struct {
	Timeframe    string   `yaml:"timeframe"`
	Symbols      []string `yaml:"symbols"`
	MinTradeSize float64  `yaml:"min_trade_size"`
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
func Load(configPath string) (*Config, error) {
	// Support split config: if a sibling shared.yaml exists, merge it with the service config.
	//
	// Example:
	// - configs/shared.yaml
	// - configs/service_c.yaml
	//
	// service file overrides shared.
	var merged map[string]any
	p := filepath.Clean(configPath)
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

	// Set defaults
	cfg.setDefaults()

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

// setDefaults sets default values for configuration fields.
// Environment variables take precedence over config file values.
func (c *Config) setDefaults() {
	// Redis defaults - environment variables override config
	if envHost := os.Getenv("REDIS_HOST"); envHost != "" {
		c.Redis.Host = envHost
	} else if c.Redis.Host == "" {
		c.Redis.Host = "localhost"
	}
	if c.Redis.Port == 0 {
		c.Redis.Port = 6379
	}
	if c.Redis.KeyPrefix == "" {
		c.Redis.KeyPrefix = "smc"
	}
	if c.Redis.DirectionTTL == 0 {
		c.Redis.DirectionTTL = 30000
	}
	if c.Redis.LiquidationTTL == 0 {
		c.Redis.LiquidationTTL = 30000 // 30000 seconds default
	}
	if c.Redis.AnalysisIntervalSeconds == 0 {
		c.Redis.AnalysisIntervalSeconds = 600
	}
	if c.Redis.AnalysisTimeframe == "" {
		c.Redis.AnalysisTimeframe = "4h"
	}
	if len(c.Redis.DirectionDetectionCascade) == 0 {
		c.Redis.DirectionDetectionCascade = [][]int{{120, 5}, {70, 3}, {30, 3}}
	}
	if c.Redis.MinSwingsRequired == 0 {
		c.Redis.MinSwingsRequired = 3
	}
	if c.Redis.SubsequenceThresholdPct == 0 {
		c.Redis.SubsequenceThresholdPct = 50.0
	}
	if c.Redis.TiebreakerDeltaThresholdPct == 0 {
		c.Redis.TiebreakerDeltaThresholdPct = 3.0
	}
	if c.Redis.ManipulationWickThreshold == 0 {
		c.Redis.ManipulationWickThreshold = 0.65
	}
	if c.Redis.ManipulationATRMultiplier == 0 {
		c.Redis.ManipulationATRMultiplier = 3.0
	}
	if c.Redis.MaxWorkers == 0 {
		c.Redis.MaxWorkers = 300
	}
	if c.Redis.BullishMaxSupportZones == 0 {
		c.Redis.BullishMaxSupportZones = 1 // Keep only 1 support zone for bullish markets
	}
	if c.Redis.BearishMaxResistanceZones == 0 {
		c.Redis.BearishMaxResistanceZones = 1 // Keep only 1 resistance zone for bearish markets
	}

	// Structure change detection defaults
	if c.Redis.StructureChangeDetection.SignificantSwingLookback == 0 {
		c.Redis.StructureChangeDetection = StructureChangeConfig{
			Enabled:                  true,
			SignificantSwingLookback: 50,
			BreakSignificancePct:     0.3,
			ConfirmationCandles:      3,
			StructureMemoryCandles:   20,
			TransitionMode: TransitionModeConfig{
				Enabled:                   true,
				MaxTransitionCandles:      10,
				ConfidenceReduction:       0.4,
				RequireDoubleConfirmation: true,
			},
		}
	}

	// Zone management defaults
	if !c.Redis.ZoneManagement.StructureChangeHandling.Enabled {
		c.Redis.ZoneManagement = ZoneManagementConfig{
			StructureChangeHandling: StructureChangeHandlingConfig{
				Enabled:                 true,
				InvalidatePreviousZones: true,
				PostChangeLookback:      30,
				IncludeBreakoutZone:     true,
				BreakoutZoneConfidence:  0.8,
			},
		}
	}

	// Logging defaults
	if c.Logging.Level == "" {
		c.Logging.Level = "INFO"
	}

	// MongoDB defaults - environment variables override config
	if envHost := os.Getenv("MONGODB_HOST"); envHost != "" {
		c.MongoDB.Host = envHost
	} else if c.MongoDB.Host == "" {
		c.MongoDB.Host = "localhost"
	}
	if c.MongoDB.Port == 0 {
		c.MongoDB.Port = 27017
	}
	if c.MongoDB.Database == "" {
		c.MongoDB.Database = "smart_money_trading"
	}

	// Order manager defaults
	if c.OrderManager.IntervalMinutes == 0 {
		c.OrderManager.IntervalMinutes = 5
	}
	if c.OrderManager.CancelAfterMinutes == 0 {
		c.OrderManager.CancelAfterMinutes = 90
	}
	if c.OrderManager.MaxPages == 0 {
		c.OrderManager.MaxPages = 5
	}
	if c.OrderManager.PageSize == 0 {
		c.OrderManager.PageSize = 100
	}

	// Risk management defaults (SMC-based TP using liquidity targets)
	if c.RiskManagement.Leverage == 0 {
		c.RiskManagement.Leverage = 1 // Default 1x leverage
	}
	if c.RiskManagement.MinRiskRewardRatio == 0 {
		c.RiskManagement.MinRiskRewardRatio = 2.0 // Minimum 2:1 R:R
	}
	if c.RiskManagement.MaxSLDistancePct == 0 {
		c.RiskManagement.MaxSLDistancePct = 7.0 // Max 7% SL distance
	}
	if c.RiskManagement.MinSLDistancePct == 0 {
		c.RiskManagement.MinSLDistancePct = 0.2 // Min 0.2% SL distance
	}
	if c.RiskManagement.MaxTPDistancePct == 0 {
		c.RiskManagement.MaxTPDistancePct = 20.0 // Max 20% TP distance
	}
	if c.RiskManagement.TradingFeePercent == 0 {
		c.RiskManagement.TradingFeePercent = 0.12 // 0.12% trading fee
	}
	if c.RiskManagement.SLBufferPercent == 0 {
		c.RiskManagement.SLBufferPercent = 0.002 // 0.2% buffer
	}
	// AllowNoLiquidityTarget defaults to false (no explicit default needed)
	if c.RiskManagement.DefaultTPRiskRewardMultiple == 0 {
		c.RiskManagement.DefaultTPRiskRewardMultiple = 3.0 // Default 3:1 R:R when no liquidity target
	}

	// Strategy defaults (execution)
	if c.Strategy.SmartMoneyExecution.WickRespectRatioAfter == 0 {
		c.Strategy.SmartMoneyExecution.WickRespectRatioAfter = c.Strategy.SmartMoneyExecution.WickRespectRatio
	}
	if c.Strategy.SmartMoneyExecution.BreakoutBodyInvalidationPct == 0 {
		c.Strategy.SmartMoneyExecution.BreakoutBodyInvalidationPct = 0.50
	}
	// SMCBlindLimitEnabled defaults to false (no explicit default needed)
	// SMCBlindLimitMaxDistancePct defaults to 1.0 (1%)
	if c.Strategy.SmartMoneyExecution.SMCBlindLimitMaxDistancePct == 0 {
		c.Strategy.SmartMoneyExecution.SMCBlindLimitMaxDistancePct = 1.0
	}

	// CHOCH (Change of Character) Entry defaults
	// CHOCHEnabled defaults to false (no explicit default needed)
	if c.Strategy.SmartMoneyExecution.CHOCHTimeframe == "" {
		c.Strategy.SmartMoneyExecution.CHOCHTimeframe = "5m"
	}
	if c.Strategy.SmartMoneyExecution.CHOCHCandles == 0 {
		c.Strategy.SmartMoneyExecution.CHOCHCandles = 50
	}
	if c.Strategy.SmartMoneyExecution.CHOCHAnalysisCandles == 0 {
		c.Strategy.SmartMoneyExecution.CHOCHAnalysisCandles = 25
	}
	if c.Strategy.SmartMoneyExecution.CHOCHSwingLookback == 0 {
		c.Strategy.SmartMoneyExecution.CHOCHSwingLookback = 2
	}
	// CHOCHRequireLiquidationZoneTouch defaults to true (recommended for better signals)

	// CHOCH Max Age Candles - Use value from YAML or set reasonable default if zero
	if c.Strategy.SmartMoneyExecution.CHOCHMaxAgeCandles == 0 {
		fmt.Printf("DEBUG: Setting default CHOCHMaxAgeCandles=5\n")
		c.Strategy.SmartMoneyExecution.CHOCHMaxAgeCandles = 5 // Default 5 candles max age (fresh setups only)
	} else {
		fmt.Printf("DEBUG: CHOCHMaxAgeCandles loaded from config: %d\n", c.Strategy.SmartMoneyExecution.CHOCHMaxAgeCandles)
	}

	// CHOCH Entry Level default (35% between swing extreme and break candle - closer to swing)
	if c.Strategy.SmartMoneyExecution.CHOCHEntryLevelPct == 0 {
		c.Strategy.SmartMoneyExecution.CHOCHEntryLevelPct = 0.35
	}

	// API Rate Limiting defaults
	if c.Strategy.SmartMoneyExecution.APIRateLimiting.RequestsPerSecond == 0 {
		c.Strategy.SmartMoneyExecution.APIRateLimiting.RequestsPerSecond = 10
	}
	if c.Strategy.SmartMoneyExecution.APIRateLimiting.BurstCapacity == 0 {
		c.Strategy.SmartMoneyExecution.APIRateLimiting.BurstCapacity = 20
	}

	// Strategy defaults (liquidation)
	if c.Strategy.SmartMoneyLiquidation.FibRetracementLow == 0 {
		c.Strategy.SmartMoneyLiquidation.FibRetracementLow = 0.618
	}
	if c.Strategy.SmartMoneyLiquidation.FibRetracementHigh == 0 {
		c.Strategy.SmartMoneyLiquidation.FibRetracementHigh = 0.786
	}

	// Zone type defaults - OTE enabled by default for backward compatibility
	// Note: bool defaults to false, so we only need to document the behavior
	// OTEZonesEnabled: defaults to false (must be explicitly enabled)
	// OrderBlockZonesEnabled: defaults to false (must be explicitly enabled)
	// FVGZonesEnabled: defaults to false (must be explicitly enabled)

	// HTF Order Block defaults for liquidation zones
	if c.Strategy.SmartMoneyLiquidation.OrderBlockMinCandles == 0 {
		c.Strategy.SmartMoneyLiquidation.OrderBlockMinCandles = 3
	}
	if c.Strategy.SmartMoneyLiquidation.OrderBlockMaxAgeCandles == 0 {
		c.Strategy.SmartMoneyLiquidation.OrderBlockMaxAgeCandles = 50
	}
	if c.Strategy.SmartMoneyLiquidation.OrderBlockMinStrength == 0 {
		c.Strategy.SmartMoneyLiquidation.OrderBlockMinStrength = 0.3
	}

	// HTF FVG defaults for liquidation zones
	if c.Strategy.SmartMoneyLiquidation.FVGMinGapATRPct == 0 {
		c.Strategy.SmartMoneyLiquidation.FVGMinGapATRPct = 0.30
	}

	// Liquidity invalidation defaults - only set percentage if not configured
	// Don't override explicit enable/disable settings from config files
	if c.Strategy.SmartMoneyExecution.LiquiditySwingRetracementPct == 0 {
		c.Strategy.SmartMoneyExecution.LiquiditySwingRetracementPct = 0.60
	}

	// FVG Entry Level default (10% for higher fill rate)
	if c.Strategy.SmartMoneyExecution.FVGEntryLevelPct == 0 {
		c.Strategy.SmartMoneyExecution.FVGEntryLevelPct = 0.10
	}

	// FVG Minimum Gap ATR % default (30% of ATR)
	if c.Strategy.SmartMoneyExecution.FVGMinGapATRPct == 0 {
		c.Strategy.SmartMoneyExecution.FVGMinGapATRPct = 0.30
	}

	// Order Block Entry Level default (50% mitigation)
	if c.Strategy.SmartMoneyExecution.OrderBlockEntryLevelPct == 0 {
		c.Strategy.SmartMoneyExecution.OrderBlockEntryLevelPct = 0.50
	}
}

// LoadMultiExchangeCredentials loads credentials for multiple exchanges from environment variables.
// Environment variable naming convention:
//   - {EXCHANGE}_API_KEY (e.g., COINDCX_API_KEY, BINANCE_API_KEY, BYBIT_API_KEY)
//   - {EXCHANGE}_API_SECRET (e.g., COINDCX_API_SECRET, BINANCE_API_SECRET, BYBIT_API_SECRET)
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
		// Convert exchange name to uppercase for env var lookup
		envPrefix := strings.ToUpper(name)
		apiKey := os.Getenv(envPrefix + "_API_KEY")
		apiSecret := os.Getenv(envPrefix + "_API_SECRET")

		if apiKey == "" || apiSecret == "" {
			return nil, fmt.Errorf("%s_API_KEY and %s_API_SECRET must be set for exchange %s",
				envPrefix, envPrefix, name)
		}

		creds.Credentials = append(creds.Credentials, ExchangeCredentials{
			Name:      name,
			APIKey:    apiKey,
			APISecret: apiSecret,
		})
	}

	return creds, nil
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
