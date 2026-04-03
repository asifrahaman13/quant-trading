// Package watchlist implements the Watchlist Service.
// It analyzes orderflow at key Volume Profile levels and publishes trade signals to Redis.
package watchlist

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core/orderflow"
	"github.com/asifr/quant-trading/internal/exchange"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/common"
	"golang.org/x/time/rate"
)

// ExecutionConfig holds configuration for watchlist service.
type ExecutionConfig struct {
	Timeframe               string
	AnalysisIntervalSeconds int
	WatchlistTTLSeconds     int // Watchlist entry expiry

	// Pattern detection
	PatternConfig models.PatternConfig

	// Orderflow configuration
	OrderflowConfig *orderflow.Config

	// Market direction filters
	TradeBullishMarkets  bool
	TradeBearishMarkets  bool
	TradeRangedMarkets   bool
	RequireVerifiedZones bool

	// Zone source: "liquidation" (default) or "volumeprofile"
	ZoneSource string

	// API Rate Limiting
	APIRateLimiting config.APIRateLimitingConfig

	// Worker pool configuration
	MaxWorkers int
}

// Service is the Execution Service (Service C).
type Service struct {
	config               ExecutionConfig
	exchangeName         string // Name of the exchange this service is running for
	symbols              []string
	redis                *repository.RedisRepository
	api                  interfaces.ExchangeAPI // Use centralized interface
	logger               *logger.Logger
	rateLimiter          *rate.Limiter // API rate limiter shared across all goroutines
	positionLimitChecker *common.PositionLimitChecker
	analysisCycleLock    *common.AnalysisCycleLock
	orderflowAnalyzer    *orderflow.Analyzer
}

// Compile-time interface verification
var _ interfaces.ExecutionService = (*Service)(nil)

// NewServiceForExchange creates a new Execution Service for a specific exchange.
// This is the primary constructor for creating execution services.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.ExchangeAPI,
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

	strategyCfg := cfg.Strategy.StrategyExecution

	// Build pattern config - simplified for orderflow-only approach
	patternCfg := models.PatternConfig{
		SLBufferPercent: strategyCfg.SLBufferPercent,
	}

	execCfg := ExecutionConfig{
		Timeframe:               strategyCfg.ExecutionTimeframe,
		AnalysisIntervalSeconds: cfg.Redis.ExecutionIntervalSeconds,
		WatchlistTTLSeconds:     strategyCfg.WatchlistTTLSeconds,
		PatternConfig:           patternCfg,
		TradeBullishMarkets:     strategyCfg.TradeBullishMarkets,
		TradeBearishMarkets:     strategyCfg.TradeBearishMarkets,
		TradeRangedMarkets:      strategyCfg.TradeRangedMarkets,
		RequireVerifiedZones:    strategyCfg.RequireVerifiedZones,
		ZoneSource:              strategyCfg.ZoneSource,
		APIRateLimiting:         strategyCfg.APIRateLimiting,
		MaxWorkers:              strategyCfg.MaxWorkers,
	}

	// Initialize orderflow analyzer if enabled
	var orderflowAnalyzer *orderflow.Analyzer
	if strategyCfg.Orderflow.Enabled {
		ofCfg := orderflow.ConfigFromYAML(strategyCfg.Orderflow)
		execCfg.OrderflowConfig = &ofCfg

		// Create Binance orderflow provider and analyzer
		binanceProvider := exchange.NewBinanceOrderflowProvider()
		orderflowAnalyzer = orderflow.NewAnalyzerWithProvider(ofCfg, binanceProvider)

		log.Info().
			Str("confirmation_mode", ofCfg.ConfirmationMode).
			Int("lookback_candles", ofCfg.LookbackCandles).
			Float64("min_combined_score", ofCfg.MinCombinedScore).
			Bool("delta_exhaustion", ofCfg.DeltaExhaustion.Enabled).
			Bool("absorption", ofCfg.Absorption.Enabled).
			Bool("imbalance_flip", ofCfg.ImbalanceFlip.Enabled).
			Bool("volume_spike", ofCfg.VolumeSpikeNoProgress.Enabled).
			Bool("stacked_imbalance", ofCfg.StackedImbalanceFailure.Enabled).
			Msg("📊 Orderflow analysis enabled")
	}

	// Initialize API rate limiter if enabled
	var rateLimiter *rate.Limiter
	if execCfg.APIRateLimiting.Enabled {
		rps := float64(execCfg.APIRateLimiting.RequestsPerSecond)
		burst := execCfg.APIRateLimiting.BurstCapacity
		rateLimiter = rate.NewLimiter(rate.Limit(rps), burst)
		log.Info().
			Float64("requests_per_second", rps).
			Int("burst_capacity", burst).
			Msg("API rate limiter enabled")
	} else {
		log.Info().Msg("API rate limiter disabled")
	}

	// Create position limit checker using shared config
	positionLimitChecker := common.NewPositionLimitChecker(api, cfg.PositionLimits.MaxOpenPositions, log)

	// Create distributed lock for analysis cycle coordination
	// Lock TTL should be longer than the longest expected cycle (2 minutes should be safe)
	analysisCycleLock := common.NewAnalysisCycleLock(redis, "watchlist", 2*time.Minute, log)

	return &Service{
		config:               execCfg,
		symbols:              cfg.Market.Symbols,
		redis:                redis,
		api:                  api,
		logger:               log,
		rateLimiter:          rateLimiter,
		positionLimitChecker: positionLimitChecker,
		analysisCycleLock:    analysisCycleLock,
		orderflowAnalyzer:    orderflowAnalyzer,
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}

// convertPatternBiasToTradeDirection converts pattern bias to trade direction

var orderflowAlgoNames = map[string]string{
	"delta_exhaustion":          "Delta Exhaustion",
	"absorption":                "Absorption",
	"imbalance_flip":            "Imbalance Flip",
	"volume_spike_no_progress":  "Vol Spike No Progress",
	"stacked_imbalance_failure": "Stacked Imbalance Fail",
	"zone_imbalance":            "Zone Imbalance",
}

func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) []*models.WatchlistPotentialTrade {
	// Fetch zone data from Redis - use Volume Profile zones
	vpData, vpErr := s.getVolumeProfile(ctx, symbol)
	if vpErr != nil || vpData == nil {
		s.logger.WithSymbol(symbol).Debug().Msg("No Volume Profile data in Redis (skipping)")
		return nil
	}
	// Get current price for zone conversion
	ticker, tickerErr := s.api.GetTicker(ctx, symbol)
	if tickerErr != nil || ticker == nil {
		s.logger.WithSymbol(symbol).Error().Err(tickerErr).Msg("Failed to get market price")
		return nil
	}
	zoneData := s.convertVPToLiquidationZones(vpData, ticker.GetLastPrice())

	trades := s.AnalyzeSymbolWithData(ctx, symbol, zoneData, ticker.GetLastPrice())
	return trades
}

// AnalyzeSymbolWithData analyzes a symbol with pre-fetched zone data and market price.
// This is the optimized version that avoids redundant Redis reads and API calls.
// Returns trade candidates based on orderflow signals.
func (s *Service) AnalyzeSymbolWithData(ctx context.Context, symbol string, zoneData *models.LiquidationCacheDataFull, marketPriceValue float64) []*models.WatchlistPotentialTrade {
	log := s.logger.WithSymbol(symbol)

	if zoneData == nil {
		log.Debug().Msg("No liquidation data (skipping)")
		return nil
	}

	if marketPriceValue <= 0 {
		log.Debug().Msg("Invalid market price (skipping)")
		return nil
	}

	// Extract direction
	marketStructure := zoneData.GetDirection()

	// Apply market direction filter
	skipMarket := (marketStructure == models.DirectionBullish && !s.config.TradeBullishMarkets) ||
		(marketStructure == models.DirectionBearish && !s.config.TradeBearishMarkets) ||
		(marketStructure == models.DirectionRanged && !s.config.TradeRangedMarkets)
	if skipMarket {
		log.Debug().Str("direction", marketStructure).Msg("Skipping market (disabled in config)")
		return nil
	}

	// Check verification requirement
	if s.config.RequireVerifiedZones {
		if !zoneData.Locked {
			log.Debug().
				Bool("locked", zoneData.Locked).
				Msg("Skipping unverified zone")
			return nil
		}
	}

	log.Debug().
		Str("direction", marketStructure).
		Float64("price", marketPriceValue).
		Msg("Analyzing symbol for orderflow signals")

	return nil
}

// getActiveSymbols gets symbols that have POI zones from Service B.
// Returns symbols along with their pre-fetched zone data to avoid double Redis reads.
func (s *Service) getActiveSymbolsWithData(ctx context.Context) map[string]*models.LiquidationCacheDataFull {
	var symbols []string
	var err error

	// Choose data source based on ZoneSource config
	if s.config.ZoneSource == "volumeprofile" {
		symbols, err = s.getActiveVolumeProfileSymbols(ctx)
	} else {
		symbols, err = s.getActiveLiquidationSymbols(ctx)
	}

	if err != nil {
		s.logger.Error().Err(err).Str("zone_source", s.config.ZoneSource).Msg("Failed to get active symbols")
		return nil
	}

	if len(symbols) == 0 {
		s.logger.Debug().Str("zone_source", s.config.ZoneSource).Msg("No active symbols found")
		return nil
	}

	// Fetch zone data in parallel
	type result struct {
		symbol    string
		zoneData  *models.LiquidationCacheDataFull
		atKey     bool   // Whether price is at a key VP level (for orderflow filtering)
		levelType string // Which level: VAH, VAL, POC, HVN
	}

	resultsChan := make(chan result, len(symbols))
	maxWorkers := s.config.MaxWorkers
	if maxWorkers > len(symbols) {
		maxWorkers = len(symbols)
	}

	jobs := make(chan string, len(symbols))
	var wg sync.WaitGroup

	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				var zoneData *models.LiquidationCacheDataFull
				atKeyLevel := false
				levelType := ""

				// Fetch Volume Profile and convert to liquidation format
				vpData, vpErr := s.getVolumeProfile(ctx, symbol)
				if vpErr == nil && vpData != nil {
					// Get current price for conversion
					ticker, tickerErr := s.api.GetTicker(ctx, symbol)
					if tickerErr == nil && ticker != nil {
						currentPrice := ticker.GetLastPrice()
						zoneData = s.convertVPToLiquidationZones(vpData, currentPrice)

						// Check if price is near a key VP level (VAH, VAL, POC, or HVN)
						// Only these symbols will have orderflow fetched
						atKeyLevel = s.isPriceAtKeyVPLevel(vpData, currentPrice)
						if atKeyLevel {
							levelType = s.getKeyLevelType(vpData, currentPrice)
						}
					}
				}

				if zoneData != nil && len(zoneData.LiquidationZones) > 0 {
					// Mark whether this symbol should have orderflow checked
					zoneData.AtKeyLevel = atKeyLevel
					resultsChan <- result{symbol: symbol, zoneData: zoneData, atKey: atKeyLevel, levelType: levelType}
				} else {
					resultsChan <- result{symbol: symbol, zoneData: nil, atKey: false, levelType: ""}
				}
			}
		}()
	}

	// Send jobs
	for _, symbol := range symbols {
		jobs <- symbol
	}
	close(jobs)

	// Wait for workers and close results channel
	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect results
	activeSymbols := make(map[string]*models.LiquidationCacheDataFull)

	// Track stats by level type
	levelCounts := map[string]int{"POC": 0, "VAH": 0, "VAL": 0, "HVN_TOP": 0, "HVN_BOT": 0, "LVN_TOP": 0, "LVN_BOT": 0}
	var symbolsAtKeyLevels []string

	for r := range resultsChan {
		if r.zoneData != nil {
			activeSymbols[r.symbol] = r.zoneData
			if r.atKey {
				symbolsAtKeyLevels = append(symbolsAtKeyLevels, r.symbol)
				if r.levelType != "" {
					levelCounts[r.levelType]++
				}
			}
		}
	}

	// Log detailed summary
	s.logger.Info().
		Int("total_symbols", len(activeSymbols)).
		Int("at_key_levels", len(symbolsAtKeyLevels)).
		Int("at_VAH", levelCounts["VAH"]).
		Int("at_VAL", levelCounts["VAL"]).
		Int("at_POC", levelCounts["POC"]).
		Int("at_HVN_TOP", levelCounts["HVN_TOP"]).
		Int("at_HVN_BOT", levelCounts["HVN_BOT"]).
		Int("at_LVN_TOP", levelCounts["LVN_TOP"]).
		Int("at_LVN_BOT", levelCounts["LVN_BOT"]).
		Msg("🎯 Symbols filtered for orderflow")

	// Log the actual symbols at key levels (for debugging)
	if len(symbolsAtKeyLevels) > 0 && len(symbolsAtKeyLevels) <= 50 {
		s.logger.Info().
			Strs("symbols", symbolsAtKeyLevels).
			Msg("📊 Symbols at key VP levels (will fetch orderflow)")
	} else if len(symbolsAtKeyLevels) > 50 {
		s.logger.Info().
			Strs("symbols_sample", symbolsAtKeyLevels[:20]).
			Int("total", len(symbolsAtKeyLevels)).
			Msg("📊 Symbols at key VP levels (showing first 20)")
	}

	return activeSymbols
}

// hasSignificantLVNAbove checks if there's an LVN above the given price with minimum size.
func (s *Service) hasSignificantLVNAbove(vp *models.VolumeProfileCacheData, price float64, minSize float64) bool {
	for _, lvn := range vp.LVNs {
		lvnSize := lvn.High - lvn.Low
		if lvn.Low > price && lvnSize >= minSize {
			return true
		}
	}
	return false
}

// hasSignificantLVNBelow checks if there's an LVN below the given price with minimum size.
func (s *Service) hasSignificantLVNBelow(vp *models.VolumeProfileCacheData, price float64, minSize float64) bool {
	for _, lvn := range vp.LVNs {
		lvnSize := lvn.High - lvn.Low
		if lvn.High < price && lvnSize >= minSize {
			return true
		}
	}
	return false
}

// hasHVNAbove checks if there's an HVN above the given price.
func (s *Service) hasHVNAbove(vp *models.VolumeProfileCacheData, price float64) bool {
	for _, hvn := range vp.HVNs {
		if hvn.Low > price {
			return true
		}
	}
	return false
}

// hasHVNBelow checks if there's an HVN below the given price.
func (s *Service) hasHVNBelow(vp *models.VolumeProfileCacheData, price float64) bool {
	for _, hvn := range vp.HVNs {
		if hvn.High < price {
			return true
		}
	}
	return false
}

// isPriceAtKeyVPLevel checks if the current price is near a key VP level.
func (s *Service) isPriceAtKeyVPLevel(vp *models.VolumeProfileCacheData, currentPrice float64) bool {
	return s.getKeyLevelType(vp, currentPrice) != ""
}

// getKeyLevelType returns which key VP level the price is at (for logging).
func (s *Service) getKeyLevelType(vp *models.VolumeProfileCacheData, currentPrice float64) string {
	if vp == nil || currentPrice <= 0 {
		return ""
	}

	threshold := currentPrice * 0.0015
	minLVNSize := currentPrice * 0.005

	if vp.POC > 0 && abs(currentPrice-vp.POC) <= threshold {
		return "POC"
	}
	if vp.VAH > 0 && abs(currentPrice-vp.VAH) <= threshold {
		return "VAH"
	}
	if vp.VAL > 0 && abs(currentPrice-vp.VAL) <= threshold {
		return "VAL"
	}
	for _, hvn := range vp.HVNs {
		if abs(currentPrice-hvn.High) <= threshold && s.hasSignificantLVNAbove(vp, hvn.High, minLVNSize) {
			return "HVN_TOP"
		}
		if abs(currentPrice-hvn.Low) <= threshold && s.hasSignificantLVNBelow(vp, hvn.Low, minLVNSize) {
			return "HVN_BOT"
		}
	}
	for _, lvn := range vp.LVNs {
		lvnSize := lvn.High - lvn.Low
		if lvnSize >= minLVNSize {
			if abs(currentPrice-lvn.High) <= threshold && s.hasHVNAbove(vp, lvn.High) {
				return "LVN_TOP"
			}
			if abs(currentPrice-lvn.Low) <= threshold && s.hasHVNBelow(vp, lvn.Low) {
				return "LVN_BOT"
			}
		}
	}
	return ""
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}

// RunAnalysisCycle runs one complete analysis cycle.
// Priority: Limit orders (FVG/OB) sorted by TP distance %, then CHOCH fallback sorted by TP distance %.
// Executes ALL valid trades in priority order.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	startTime := time.Now()
	cycleID := startTime.Unix()

	// Start trace span for the watchlist cycle
	tracer := otel.Tracer("watchlist-service")
	ctx, span := tracer.Start(ctx, "watchlist.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	// Try to acquire distributed lock - only one of direction/liquidation/watchlist can run
	acquired, err := s.analysisCycleLock.TryAcquire(ctx)
	if err != nil {
		s.logger.Warn().Err(err).Msg("Failed to check analysis cycle lock")
		// Continue on error to avoid blocking all services
	} else if !acquired {
		span.SetAttributes(attribute.Bool("skipped.lock_held", true))
		return nil
	}
	defer func() {
		if acquired {
			_ = s.analysisCycleLock.Release(ctx)
		}
	}()

	s.logger.Info().Msg("🔄 Starting watchlist analysis cycle")

	// Check max open positions limit early to avoid unnecessary processing
	if s.positionLimitChecker.ShouldSkipCycle(ctx, span) {
		return nil
	}

	// Fetch ALL ticker prices in a single API call (major optimization)
	allPrices, err := s.api.GetAllTickers(ctx)
	if err != nil {
		s.logger.Error().Err(err).Msg("Failed to fetch batch ticker prices")
		return fmt.Errorf("failed to fetch batch ticker prices: %w", err)
	}
	s.logger.Info().Int("tickers_fetched", len(allPrices)).Msg("📊 Batch ticker prices fetched")

	// Get active symbols WITH their zone data (avoids double Redis reads)
	activeSymbolsData := s.getActiveSymbolsWithData(ctx)
	s.logger.Info().Int("symbols_with_zones", len(activeSymbolsData)).Msg("🎯 Active symbols")
	span.SetAttributes(attribute.Int("symbols.active", len(activeSymbolsData)))

	if len(activeSymbolsData) == 0 {
		cycleTime := time.Since(startTime)
		span.SetAttributes(attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()))
		s.logger.Info().Str("duration", cycleTime.String()).Msg("✅ Cycle completed")
		s.logCycleComplete(cycleID, cycleTime, 0)
		return nil
	}

	// Analyze all symbols - collect trade candidates
	limitOrders := s.analyzeAllSymbolsWithData(ctx, activeSymbolsData, allPrices)

	s.logger.Info().
		Int("limit_order_candidates", len(limitOrders)).
		Msg("📋 Trade candidates collected")

	// Group trades by symbol for publishing to Redis
	symbolTrades := make(map[string][]*models.WatchlistPotentialTrade)
	for _, trade := range limitOrders {
		symbolTrades[trade.Symbol] = append(symbolTrades[trade.Symbol], trade)
	}

	// Collect published symbols data for tabular summary
	var publishedSymbols []models.PublishedSymbolInfo

	// Build watchlist data for each symbol (collect for bulk write)
	var bulkItems []models.BulkSetItem
	ttl := time.Duration(s.config.WatchlistTTLSeconds) * time.Second
	if ttl == 0 {
		ttl = 4 * time.Hour // Default fallback
	}

	publishedCount := 0

	// Iterate over symbols with trades
	for symbol, trades := range symbolTrades {
		zoneData := activeSymbolsData[symbol]

		var watchlistData *models.WatchlistCacheData

		if len(trades) > 0 {
			// Use first trade for common data (all trades for same symbol share zone/direction)
			firstTrade := trades[0]

			// Build watchlist data
			watchlistData = &models.WatchlistCacheData{
				Symbol:          symbol,
				Direction:       string(firstTrade.Pattern.Direction),
				MarketStructure: firstTrade.MarketStructure,
				Zone: models.WatchlistZoneData{
					Low:     firstTrade.Zone.Low,
					High:    firstTrade.Zone.High,
					Type:    firstTrade.Zone.Type,
					ZoneIdx: firstTrade.ZoneIdx,
				},
				LiquidityTargets: firstTrade.LiquidityTargets,
				Timestamp:        time.Now().Format(time.RFC3339),
				ExpiresAt:        time.Now().Add(ttl).Format(time.RFC3339),
				Timeframe:        s.config.Timeframe,
			}
		} else {
			// No trades, create minimal watchlist entry with zone data
			watchlistData = &models.WatchlistCacheData{
				Symbol:          symbol,
				Direction:       "",
				MarketStructure: "",
				Timestamp:       time.Now().Format(time.RFC3339),
				ExpiresAt:       time.Now().Add(ttl).Format(time.RFC3339),
				Timeframe:       s.config.Timeframe,
			}
			if zoneData != nil {
				marketDir := zoneData.GetDirection()
				watchlistData.MarketStructure = marketDir
				// Set trade direction based on market structure
				switch marketDir {
				case models.DirectionBearish:
					watchlistData.Direction = string(models.DirectionShort)
				case models.DirectionBullish:
					watchlistData.Direction = string(models.DirectionLong)
				}
				watchlistData.LiquidityTargets = zoneData.LiquidityTargets
				if len(zoneData.LiquidationZones) > 0 {
					zone := zoneData.LiquidationZones[0]
					watchlistData.Zone = models.WatchlistZoneData{
						Low:     zone.Low,
						High:    zone.High,
						Type:    zone.Type,
						ZoneIdx: 1,
					}
				}
			}
		}

		// Save watchlist data to Redis
		key := s.redis.BuildKey("watchlist", symbol)
		jsonData, err := json.Marshal(watchlistData)
		if err != nil {
			s.logger.Error().Err(err).Str("symbol", symbol).Msg("Failed to marshal watchlist data")
			continue
		}
		bulkItems = append(bulkItems, models.BulkSetItem{
			Key:   key,
			Value: string(jsonData),
			TTL:   ttl,
		})

		publishedCount++

		// Add to summary
		publishedSymbols = append(publishedSymbols, models.PublishedSymbolInfo{
			Symbol:    symbol,
			OrderType: watchlistData.Direction,
			ZoneType:  watchlistData.Zone.Type,
		})
	}

	// Always clear old watchlist data first - even if no new zones found
	// This ensures stale entries are removed when zones disappear
	pattern := s.redis.BuildKey("watchlist", "*")
	deleted, err := s.redis.DeleteByPattern(ctx, pattern)
	if err != nil {
		s.logger.Warn().Err(err).Msg("Failed to clear old watchlist data")
	} else if deleted > 0 {
		s.logger.Debug().Int64("deleted", deleted).Msg("🗑️ Cleared old watchlist data")
	}

	// Bulk write all watchlist data to Redis in a single pipeline
	if len(bulkItems) > 0 {
		s.logger.Info().Int("items", len(bulkItems)).Msg("📤 Bulk publishing watchlist to Redis...")
		if err := s.redis.BulkSet(ctx, bulkItems); err != nil {
			s.logger.Error().Err(err).Msg("❌ Failed to bulk publish watchlist")
		} else {
			s.logger.Info().Int("items", len(bulkItems)).Msg("✅ Bulk published all watchlist data to Redis")
		}
	} else {
		s.logger.Info().Msg("📭 No watchlist entries to publish - all old entries cleared")
	}

	// Print tabular summary
	if len(publishedSymbols) > 0 {
		s.logger.Info().Msg("")
		s.logger.Info().Msg("┌──────────────────────────────────────────────────────────────────────────────────────────────────────────────────┐")
		s.logger.Info().Msg("│                                    📋 WATCHLIST PUBLISHED TO REDIS                                              │")
		s.logger.Info().Msg("├──────────────┬────────────┬──────────────────────────┬────────────────────┐")
		s.logger.Info().Msg("│ Symbol       │ Direction  │ Zone                     │ Type               │")
		s.logger.Info().Msg("├──────────────┼────────────┼──────────────────────────┼────────────────────┤")
		for _, info := range publishedSymbols {
			// Format zone
			zone := fmt.Sprintf("%10.6f - %-10.6f", info.ZoneLow, info.ZoneHigh)

			s.logger.Info().Msgf("│ %-12s │ %-10s │ %s │ %-18s │",
				info.Symbol, info.OrderType, zone, info.ZoneType)
		}
		s.logger.Info().Msg("└──────────────┴────────────┴──────────────────────────┴────────────────────┘")
		s.logger.Info().Msg("")
	}

	s.logger.Info().
		Int("symbols_analyzed", len(activeSymbolsData)).
		Int("symbols_with_patterns", len(symbolTrades)).
		Int("symbols_published", publishedCount).
		Int("total_entry_zones", len(publishedSymbols)).
		Int("total_patterns", len(limitOrders)).
		Str("duration", time.Since(startTime).String()).
		Msg("📊 Watchlist cycle summary")

	cycleTime := time.Since(startTime)
	span.SetAttributes(
		attribute.Int("symbols.analyzed", len(activeSymbolsData)),
		attribute.Int("symbols.with_patterns", len(symbolTrades)),
		attribute.Int("symbols.published", publishedCount),
		attribute.Int("patterns.total", len(limitOrders)),
		attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()),
	)

	s.logger.Info().Str("duration", cycleTime.String()).Msg("✅ Cycle completed")
	s.logCycleComplete(cycleID, cycleTime, len(activeSymbolsData))
	return nil
}

// logCycleComplete logs the final cycle completion with total time prominently.
func (s *Service) logCycleComplete(cycleID int64, cycleTime time.Duration, symbolCount int) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().
		Int64("cycle_id", cycleID).
		Int("symbols_processed", symbolCount).
		Str("total_time", cycleTime.String()).
		Float64("total_seconds", cycleTime.Seconds()).
		Msg("✅ CYCLE COMPLETE")
	s.logger.Info().Msg("⏱️ ================================================================================")
	s.logger.Info().Msg("")
}

// analyzeAllSymbolsWithData analyzes all symbols concurrently with pre-fetched zone data and prices.
// This avoids double Redis reads and per-symbol ticker API calls.
// Returns trade candidates.
func (s *Service) analyzeAllSymbolsWithData(ctx context.Context, symbolsData map[string]*models.LiquidationCacheDataFull, allPrices map[string]float64) []*models.WatchlistPotentialTrade {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan models.WatchlistAnalysisJob, len(symbolsData))
	resultsChan := make(chan models.WatchlistAnalysisResult, len(symbolsData))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for job := range jobs {
				limitOrders := s.AnalyzeSymbolWithData(ctx, job.Symbol, job.ZoneData, job.MarketPrice)
				resultsChan <- models.WatchlistAnalysisResult{
					Symbol:      job.Symbol,
					LimitOrders: limitOrders,
				}
			}
		}()
	}

	for symbol, zoneData := range symbolsData {
		price := allPrices[symbol]
		if price <= 0 {
			s.logger.Debug().Str("symbol", symbol).Msg("No price in batch ticker, skipping")
			continue
		}
		jobs <- models.WatchlistAnalysisJob{Symbol: symbol, ZoneData: zoneData, MarketPrice: price}
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var allLimitOrders []*models.WatchlistPotentialTrade
	for ar := range resultsChan {
		allLimitOrders = append(allLimitOrders, ar.LimitOrders...)
	}

	return allLimitOrders
}

// Run runs the watchlist service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}

	s.logger.Info().Msg("🎯 Starting Watchlist Service (Orderflow-based)")
	s.logger.Info().Int("interval_seconds", intervalSeconds).Msg("   Interval")
	s.logger.Info().Msg("   Publishes orderflow signals to Redis for execution service")
	s.logger.Info().Msg("================================================================================")

	ticker := time.NewTicker(time.Duration(intervalSeconds) * time.Second)
	defer ticker.Stop()

	// Run first cycle immediately
	if err := s.RunAnalysisCycle(ctx); err != nil {
		s.logger.Error().Err(err).Msg("Analysis cycle failed")
	}

	for {
		select {
		case <-ctx.Done():
			s.logger.Info().Msg("🛑 Service stopped")
			return ctx.Err()
		case <-ticker.C:
			if err := s.RunAnalysisCycle(ctx); err != nil {
				s.logger.Error().Err(err).Msg("Analysis cycle failed")
			}
		}
	}
}

// getVolumeProfile retrieves Volume Profile data from Redis.
func (s *Service) getVolumeProfile(ctx context.Context, symbol string) (*models.VolumeProfileCacheData, error) {
	key := s.redis.BuildKey("volumeprofile", symbol)
	data, err := s.redis.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if data == "" {
		return nil, nil
	}
	var result models.VolumeProfileCacheData
	if err := json.Unmarshal([]byte(data), &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// convertVPToLiquidationZones converts Volume Profile data to liquidation zone format.
// This allows the existing watchlist logic to work with VP-based zones.
func (s *Service) convertVPToLiquidationZones(vp *models.VolumeProfileCacheData, currentPrice float64) *models.LiquidationCacheDataFull {
	if vp == nil {
		return nil
	}

	var zones []models.LiquidationZoneCacheData

	// Determine direction based on price position relative to Value Area
	direction := models.DirectionRanged
	if currentPrice > vp.VAH {
		direction = models.DirectionBullish // Price above VA = bullish
	} else if currentPrice < vp.VAL {
		direction = models.DirectionBearish // Price below VA = bearish
	}

	// VAH as resistance zone
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.VAH - vp.TickSize*2,
		High:      vp.VAH + vp.TickSize*2,
		RawLow:    vp.VAH - vp.TickSize*2,
		RawHigh:   vp.VAH + vp.TickSize*2,
		Type:      models.ZoneTypeResistance,
		Direction: models.DirectionBearish,
		Origin:    "VAH",
		LastPrice: currentPrice,
	})

	// VAL as support zone
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.VAL - vp.TickSize*2,
		High:      vp.VAL + vp.TickSize*2,
		RawLow:    vp.VAL - vp.TickSize*2,
		RawHigh:   vp.VAL + vp.TickSize*2,
		Type:      models.ZoneTypeSupport,
		Direction: models.DirectionBullish,
		Origin:    "VAL",
		LastPrice: currentPrice,
	})

	// POC as neutral zone (can act as both S/R)
	pocZoneType := models.ZoneTypeSupport
	pocDirection := models.DirectionBullish
	if currentPrice < vp.POC {
		pocZoneType = models.ZoneTypeResistance
		pocDirection = models.DirectionBearish
	}
	zones = append(zones, models.LiquidationZoneCacheData{
		Low:       vp.POC - vp.TickSize,
		High:      vp.POC + vp.TickSize,
		RawLow:    vp.POC - vp.TickSize,
		RawHigh:   vp.POC + vp.TickSize,
		Type:      pocZoneType,
		Direction: pocDirection,
		Origin:    "POC",
		LastPrice: currentPrice,
	})

	// HVNs as S/R zones
	for _, hvn := range vp.HVNs {
		zoneType := models.ZoneTypeSupport
		zoneDir := models.DirectionBullish
		if hvn.Price > currentPrice {
			zoneType = models.ZoneTypeResistance
			zoneDir = models.DirectionBearish
		}
		zones = append(zones, models.LiquidationZoneCacheData{
			Low:       hvn.Low,
			High:      hvn.High,
			RawLow:    hvn.Low,
			RawHigh:   hvn.High,
			Type:      zoneType,
			Direction: zoneDir,
			Origin:    "HVN",
			LastPrice: currentPrice,
		})
	}

	return &models.LiquidationCacheDataFull{
		Symbol:           vp.Symbol,
		Direction:        direction,
		LiquidationZones: zones,
		Timestamp:        vp.Timestamp,
		Timeframe:        vp.Timeframe,
		CurrentPrice:     currentPrice,
	}
}

// getActiveVolumeProfileSymbols returns all symbols with active Volume Profile data.
func (s *Service) getActiveVolumeProfileSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey("volumeprofile", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("volumeprofile") + ":"
	var symbols []string
	for _, key := range keys {
		if len(key) > len(prefix) {
			symbols = append(symbols, key[len(prefix):])
		}
	}
	return symbols, nil
}

// getActiveLiquidationSymbols returns all symbols with active liquidation zones.
func (s *Service) getActiveLiquidationSymbols(ctx context.Context) ([]string, error) {
	pattern := s.redis.BuildKey("liquidation", "*")
	keys, err := s.redis.Keys(ctx, pattern)
	if err != nil {
		return nil, err
	}

	prefix := s.redis.BuildKey("liquidation") + ":"
	var symbols []string
	for _, key := range keys {
		if len(key) > len(prefix) {
			symbols = append(symbols, key[len(prefix):])
		}
	}
	return symbols, nil
}

// parseTimeframeToDuration converts a timeframe string (e.g., "5m", "15m", "1h") to time.Duration.
func parseTimeframeToDuration(tf string) time.Duration {
	switch tf {
	case "1m":
		return time.Minute
	case "3m":
		return 3 * time.Minute
	case "5m":
		return 5 * time.Minute
	case "15m":
		return 15 * time.Minute
	case "30m":
		return 30 * time.Minute
	case "1h":
		return time.Hour
	case "2h":
		return 2 * time.Hour
	case "4h":
		return 4 * time.Hour
	case "1d":
		return 24 * time.Hour
	default:
		return 5 * time.Minute // Default to 5m
	}
}
