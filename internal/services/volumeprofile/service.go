// Package volumeprofile implements the Volume Profile Service.
// This service replaces the Direction and Liquidation services with
// Volume Profile-based analysis for identifying key trading levels.
package volumeprofile

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/asifr/quant-trading/internal/config"
	vp "github.com/asifr/quant-trading/internal/core/volumeprofile"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/common"
)

// ServiceConfig holds configuration for Volume Profile service.
type ServiceConfig struct {
	Timeframe               string
	TTL                     int // Cache TTL in seconds
	AnalysisIntervalSeconds int
	MaxCandles              int // Candles to fetch for VP calculation
	MaxWorkers              int

	// Volume Profile specific config
	ValueAreaPct    float64 // Default 0.70 (70%)
	NumLevels       int     // Number of price levels
	HVNMinVolumePct float64 // Minimum volume % for HVN
	LVNMaxVolumePct float64 // Maximum volume % for LVN
	MinNodeLevels   int     // Minimum consecutive levels for a node
	SessionType     string  // "daily", "weekly", "custom"
	SessionHours    int     // For custom session type

	// Multiple timeframe configs
	Timeframes []TimeframeConfig
}

// TimeframeConfig holds configuration for a single VP timeframe.
type TimeframeConfig struct {
	Name        string // Display name (e.g., "1h", "4h", "daily")
	CandleTF    string // Candle timeframe to fetch
	Candles     int    // Number of candles
	SessionType string // Session type
}

// Service is the Volume Profile Service.
type Service struct {
	config            ServiceConfig
	exchangeName      string
	symbols           []string
	redis             *repository.RedisRepository
	api               interfaces.MarketDataProvider
	logger            *logger.Logger
	analysisCycleLock *common.AnalysisCycleLock
	vpConfig          vp.Config
}

// NewServiceForExchange creates a new Volume Profile Service for a specific exchange.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Setup Redis with exchange-specific key prefix
	keyPrefix := cfg.Redis.KeyPrefix
	if exchangeName != "" {
		keyPrefix = fmt.Sprintf("%s:%s", cfg.Redis.KeyPrefix, strings.ToLower(exchangeName))
	}

	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: keyPrefix,
		TLS:       cfg.Redis.TLS,
	}
	if cfg.Redis.Username != nil {
		redisCfg.Username = *cfg.Redis.Username
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}

	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	return NewServiceWithDeps(cfg, api, redis, symbols, exchangeName, log)
}

// NewServiceWithDeps creates a Volume Profile Service with injected dependencies.
func NewServiceWithDeps(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	redis *repository.RedisRepository,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Parse service config from global config
	// Use VolumeProfile config if available, otherwise use defaults
	svcCfg := ServiceConfig{
		Timeframe:               cfg.Redis.AnalysisTimeframe,
		TTL:                     cfg.Redis.DirectionTTL, // Reuse direction TTL
		AnalysisIntervalSeconds: cfg.Redis.AnalysisIntervalSeconds,
		MaxCandles:              cfg.Redis.MaxCandles,
		MaxWorkers:              cfg.Redis.MaxWorkers,
		// VP defaults
		ValueAreaPct:    0.70,
		NumLevels:       100,
		HVNMinVolumePct: 0.02,
		LVNMaxVolumePct: 0.005,
		MinNodeLevels:   3,
		SessionType:     "daily",
		SessionHours:    24,
	}

	// Override with VP-specific config if available
	if cfg.VolumeProfile != nil {
		if cfg.VolumeProfile.Timeframe != "" {
			svcCfg.Timeframe = cfg.VolumeProfile.Timeframe
		}
		if cfg.VolumeProfile.TTL > 0 {
			svcCfg.TTL = cfg.VolumeProfile.TTL
		}
		if cfg.VolumeProfile.MaxCandles > 0 {
			svcCfg.MaxCandles = cfg.VolumeProfile.MaxCandles
		}
		if cfg.VolumeProfile.ValueAreaPct > 0 {
			svcCfg.ValueAreaPct = cfg.VolumeProfile.ValueAreaPct
		}
		if cfg.VolumeProfile.NumLevels > 0 {
			svcCfg.NumLevels = cfg.VolumeProfile.NumLevels
		}
		if cfg.VolumeProfile.SessionType != "" {
			svcCfg.SessionType = cfg.VolumeProfile.SessionType
		}

		// Parse multiple timeframes if configured
		if len(cfg.VolumeProfile.Timeframes) > 0 {
			for _, tf := range cfg.VolumeProfile.Timeframes {
				svcCfg.Timeframes = append(svcCfg.Timeframes, TimeframeConfig{
					Name:        tf.Name,
					CandleTF:    tf.CandleTF,
					Candles:     tf.Candles,
					SessionType: tf.SessionType,
				})
			}
		}
	}

	// If no timeframes configured, use legacy single timeframe
	if len(svcCfg.Timeframes) == 0 {
		svcCfg.Timeframes = []TimeframeConfig{
			{
				Name:        svcCfg.SessionType,
				CandleTF:    svcCfg.Timeframe,
				Candles:     svcCfg.MaxCandles,
				SessionType: svcCfg.SessionType,
			},
		}
	}

	// Default max candles if not configured
	if svcCfg.MaxCandles <= 0 {
		svcCfg.MaxCandles = 288 // 24 hours of 5-minute candles
	}

	// Use provided symbols or fall back to config
	if len(symbols) == 0 {
		symbols = cfg.Market.Symbols
	}

	// Add exchange name to logger context
	serviceLog := log
	if exchangeName != "" {
		serviceLog = log.WithField("exchange", exchangeName)
	}

	// Create distributed lock for analysis cycle coordination
	analysisCycleLock := common.NewAnalysisCycleLock(redis, "volumeprofile", 2*time.Minute, serviceLog)

	// Create VP calculation config
	vpConfig := vp.Config{
		ValueAreaPct:    svcCfg.ValueAreaPct,
		NumLevels:       svcCfg.NumLevels,
		HVNMinVolumePct: svcCfg.HVNMinVolumePct,
		LVNMaxVolumePct: svcCfg.LVNMaxVolumePct,
		MinNodeLevels:   svcCfg.MinNodeLevels,
		SessionType:     svcCfg.SessionType,
		SessionHours:    svcCfg.SessionHours,
	}

	return &Service{
		config:            svcCfg,
		exchangeName:      exchangeName,
		symbols:           symbols,
		redis:             redis,
		api:               api,
		logger:            serviceLog,
		analysisCycleLock: analysisCycleLock,
		vpConfig:          vpConfig,
	}, nil
}

// Run runs the Volume Profile service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}
	if intervalSeconds == 0 {
		intervalSeconds = 60 // Default 1 minute
	}

	// Build timeframe names for logging
	tfNames := make([]string, len(s.config.Timeframes))
	for i, tf := range s.config.Timeframes {
		tfNames[i] = tf.Name
	}

	s.logger.Info().
		Int("interval_seconds", intervalSeconds).
		Int("symbols", len(s.symbols)).
		Strs("timeframes", tfNames).
		Float64("value_area_pct", s.config.ValueAreaPct).
		Msg("🚀 Volume Profile Service starting")

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	// Run immediately on start
	s.runAnalysisCycle(ctx)

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("Volume Profile Service shutting down")
			return ctx.Err()
		case <-ticker.C:
			s.runAnalysisCycle(ctx)
		}
	}
}

// runAnalysisCycle runs a single analysis cycle for all symbols.
func (s *Service) runAnalysisCycle(ctx context.Context) {
	// Try to acquire distributed lock
	acquired, err := s.analysisCycleLock.TryAcquire(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to acquire analysis cycle lock")
		return
	}
	if !acquired {
		s.logger.Debug().Msg("Another instance is running analysis cycle, skipping")
		return
	}
	defer s.analysisCycleLock.Release(ctx)

	startTime := time.Now()
	s.logger.Info().
		Int("symbols", len(s.symbols)).
		Int("timeframes", len(s.config.Timeframes)).
		Msg("📊 Starting Volume Profile analysis cycle")

	// Analyze all symbols for all timeframes in parallel
	results := s.analyzeAllSymbolsAllTimeframes(ctx)

	// Bulk write results to Redis
	if len(results) > 0 {
		// Clear old data first
		if _, err := s.redis.DeleteByPattern(ctx, s.redis.BuildKey("volumeprofile", "*")); err != nil {
			s.logger.Error().Err(err).Msg("Failed to clear old volume profile data")
		}

		// Write new data
		if err := s.bulkWriteResultsMultiTF(ctx, results); err != nil {
			s.logger.Error().Err(err).Msg("Failed to write volume profile results")
		}
	}

	elapsed := time.Since(startTime)
	s.logger.Info().
		Int("profiles_written", len(results)).
		Dur("elapsed", elapsed).
		Msg("✅ Volume Profile analysis cycle complete")
}

// analyzeAllSymbolsAllTimeframes analyzes all symbols for all timeframes.
// Returns a map of "symbol:timeframe" -> VolumeProfileCacheData
func (s *Service) analyzeAllSymbolsAllTimeframes(ctx context.Context) map[string]*models.VolumeProfileCacheData {
	results := make(map[string]*models.VolumeProfileCacheData)
	var mu sync.Mutex
	var wg sync.WaitGroup

	// Create worker pool
	maxWorkers := s.config.MaxWorkers
	if maxWorkers <= 0 {
		maxWorkers = 50
	}
	semaphore := make(chan struct{}, maxWorkers)

	for _, symbol := range s.symbols {
		for _, tf := range s.config.Timeframes {
			wg.Add(1)
			go func(sym string, tfConfig TimeframeConfig) {
				defer wg.Done()

				// Acquire semaphore
				semaphore <- struct{}{}
				defer func() { <-semaphore }()

				// Analyze symbol for this timeframe
				result := s.analyzeSymbolForTimeframe(ctx, sym, tfConfig)
				if result != nil {
					key := fmt.Sprintf("%s:%s", sym, tfConfig.Name)
					mu.Lock()
					results[key] = result
					mu.Unlock()
				}
			}(symbol, tf)
		}
	}

	wg.Wait()
	return results
}

// analyzeSymbolForTimeframe analyzes a single symbol for a specific timeframe.
func (s *Service) analyzeSymbolForTimeframe(ctx context.Context, symbol string, tfConfig TimeframeConfig) *models.VolumeProfileCacheData {
	log := s.logger.WithSymbol(symbol)

	// Fetch candles for this timeframe
	candles, err := s.api.GetKlines(ctx, symbol, tfConfig.CandleTF, tfConfig.Candles, true)
	if err != nil {
		log.Debug().Err(err).Str("timeframe", tfConfig.Name).Msg("Failed to fetch candles")
		return nil
	}

	minCandles := 10
	if tfConfig.Candles < 50 {
		minCandles = tfConfig.Candles / 2
	}
	if len(candles) < minCandles {
		log.Debug().Int("candles", len(candles)).Str("timeframe", tfConfig.Name).Msg("Insufficient candles for VP analysis")
		return nil
	}

	// Create VP config for this timeframe
	vpConfig := vp.Config{
		ValueAreaPct:    s.config.ValueAreaPct,
		NumLevels:       s.config.NumLevels,
		HVNMinVolumePct: s.config.HVNMinVolumePct,
		LVNMaxVolumePct: s.config.LVNMaxVolumePct,
		MinNodeLevels:   s.config.MinNodeLevels,
		SessionType:     tfConfig.SessionType,
		SessionHours:    s.config.SessionHours,
	}

	// Calculate Volume Profile
	profile := vp.Calculate(candles, vpConfig)
	if profile == nil {
		log.Debug().Str("timeframe", tfConfig.Name).Msg("Failed to calculate Volume Profile")
		return nil
	}

	// Get current price
	currentPrice := candles[len(candles)-1].Close

	// Get trading zones
	tradingZones := profile.GetZonesForTrading(currentPrice)

	// Convert price levels for histogram (limit to reasonable number for JSON size)
	priceLevels := convertPriceLevels(profile.PriceLevels, profile.POC, profile.VAH, profile.VAL)

	// Convert to cache data
	cacheData := &models.VolumeProfileCacheData{
		Symbol:       symbol,
		Timeframe:    tfConfig.Name,
		Timestamp:    time.Now().Format(time.RFC3339),
		POC:          profile.POC,
		VAH:          profile.VAH,
		VAL:          profile.VAL,
		HVNs:         convertVolumeNodes(profile.HVNs),
		LVNs:         convertVolumeNodes(profile.LVNs),
		PriceLevels:  priceLevels,
		TradingZones: convertTradingZones(tradingZones),
		TotalVolume:  profile.TotalVolume,
		ValueAreaPct: profile.ValueAreaPct,
		PriceRange:   profile.PriceRange,
		TickSize:     profile.TickSize,
		LevelCount:   profile.LevelCount,
		CandlesUsed:  profile.CandlesUsed,
		SessionStart: profile.StartTime.Format(time.RFC3339),
		SessionEnd:   profile.EndTime.Format(time.RFC3339),
		SessionType:  tfConfig.SessionType,
		CurrentPrice: currentPrice,
	}

	// Set price context
	cacheData.PriceRelativeToVA = cacheData.GetPriceContext()

	log.Debug().
		Str("timeframe", tfConfig.Name).
		Float64("poc", profile.POC).
		Float64("vah", profile.VAH).
		Float64("val", profile.VAL).
		Int("hvns", len(profile.HVNs)).
		Int("lvns", len(profile.LVNs)).
		Str("price_context", cacheData.PriceRelativeToVA).
		Msg("Volume Profile calculated")

	return cacheData
}

// analyzeSymbol analyzes a single symbol using the first (default) timeframe.
// Kept for backward compatibility.
func (s *Service) analyzeSymbol(ctx context.Context, symbol string) *models.VolumeProfileCacheData {
	if len(s.config.Timeframes) == 0 {
		return nil
	}
	return s.analyzeSymbolForTimeframe(ctx, symbol, s.config.Timeframes[0])
}

// bulkWriteResultsMultiTF writes all multi-timeframe results to Redis.
// Keys are in format: volumeprofile:{symbol}:{timeframe}
func (s *Service) bulkWriteResultsMultiTF(ctx context.Context, results map[string]*models.VolumeProfileCacheData) error {
	for key, data := range results {
		jsonData, err := json.Marshal(data)
		if err != nil {
			s.logger.Error().Err(err).Str("key", key).Msg("Failed to marshal VP data")
			continue
		}

		// Key format: symbol:timeframe -> volumeprofile:symbol:timeframe
		redisKey := s.redis.BuildKey("volumeprofile", key)
		ttl := time.Duration(s.config.TTL) * time.Second
		if err := s.redis.Set(ctx, redisKey, string(jsonData), ttl); err != nil {
			s.logger.Error().Err(err).Str("key", key).Msg("Failed to write VP data to Redis")
		}
	}

	return nil
}

// bulkWriteResults writes all results to Redis (legacy single-timeframe format).
func (s *Service) bulkWriteResults(ctx context.Context, results map[string]*models.VolumeProfileCacheData) error {
	for symbol, data := range results {
		jsonData, err := json.Marshal(data)
		if err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal VP data")
			continue
		}

		key := s.redis.BuildKey("volumeprofile", symbol)
		ttl := time.Duration(s.config.TTL) * time.Second
		if err := s.redis.Set(ctx, key, string(jsonData), ttl); err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to write VP data to Redis")
		}
	}

	return nil
}

// GetVolumeProfile retrieves Volume Profile data for a symbol from Redis.
func (s *Service) GetVolumeProfile(ctx context.Context, symbol string) (*models.VolumeProfileCacheData, error) {
	key := s.redis.BuildKey("volumeprofile", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}

	var vpData models.VolumeProfileCacheData
	if err := json.Unmarshal([]byte(data), &vpData); err != nil {
		return nil, fmt.Errorf("failed to unmarshal VP data: %w", err)
	}

	return &vpData, nil
}

// GetAllVolumeProfiles retrieves all Volume Profile data from Redis.
func (s *Service) GetAllVolumeProfiles(ctx context.Context) (map[string]*models.VolumeProfileCacheData, error) {
	pattern := s.redis.BuildKey("volumeprofile", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	results := make(map[string]*models.VolumeProfileCacheData)
	for _, key := range keys {
		data, err := s.redis.Get(ctx, key)
		if err != nil {
			continue
		}

		var vpData models.VolumeProfileCacheData
		if err := json.Unmarshal([]byte(data), &vpData); err != nil {
			continue
		}

		results[vpData.Symbol] = &vpData
	}

	return results, nil
}

// Helper functions

func convertVolumeNodes(nodes []vp.VolumeNode) []models.VolumeNodeCacheData {
	result := make([]models.VolumeNodeCacheData, len(nodes))
	for i, node := range nodes {
		result[i] = models.VolumeNodeCacheData{
			Price:      node.Price,
			Low:        node.Low,
			High:       node.High,
			Volume:     node.Volume,
			VolumePct:  node.VolumePct,
			Strength:   node.Strength,
			LevelCount: node.LevelCount,
		}
	}
	return result
}

func convertTradingZones(zones []vp.TradingZone) []models.VPTradingZoneCacheData {
	result := make([]models.VPTradingZoneCacheData, len(zones))
	for i, zone := range zones {
		result[i] = models.VPTradingZoneCacheData{
			Type:     string(zone.Type),
			Low:      zone.Low,
			High:     zone.High,
			Price:    zone.Price,
			Strength: zone.Strength,
			Volume:   zone.Volume,
			IsTarget: zone.IsTarget,
		}
	}
	return result
}

func convertPriceLevels(levels []vp.PriceLevel, poc, vah, val float64) []models.PriceLevelCacheData {
	if len(levels) == 0 {
		return nil
	}

	// Find max volume for normalization
	maxVol := 0.0
	for _, level := range levels {
		if level.Volume > maxVol {
			maxVol = level.Volume
		}
	}

	// Convert levels, keeping all for proper histogram rendering
	result := make([]models.PriceLevelCacheData, len(levels))
	for i, level := range levels {
		// Normalize volume percentage relative to max (for bar width)
		volPct := 0.0
		if maxVol > 0 {
			volPct = (level.Volume / maxVol) * 100
		}

		result[i] = models.PriceLevelCacheData{
			Price:     level.Price,
			Volume:    level.Volume,
			VolumePct: volPct,
			IsPOC:     level.Price == poc,
			InVA:      level.Price >= val && level.Price <= vah,
		}
	}
	return result
}
