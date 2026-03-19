// Package direction implements Service A: Direction Determination Service.
package direction

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/config"
	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
	"github.com/asifr/quant-trading/internal/repository"
	"github.com/asifr/quant-trading/internal/services/common"
)

// DirectionConfig holds configuration for direction analysis.
type DirectionConfig struct {
	Timeframe               string
	DirectionTTL            int
	AnalysisIntervalSeconds int
	MaxCandles              int // Maximum candles to fetch for analysis
	// Pure SMC configuration
	SwingLookback int // Lookback for swing point detection
	MaxWorkers    int
}

// Type aliases for backward compatibility - data structs are now in models package
type DirectionResult = models.DirectionResult
type AnalysisResult = models.AnalysisResult

// Service is the Direction Determination Service (Service A).
type Service struct {
	config               DirectionConfig
	exchangeName         string // Name of the exchange this service is running for
	symbols              []string
	redis                *repository.RedisRepository
	api                  interfaces.MarketDataProvider // Use centralized interface
	logger               *logger.Logger
	positionLimitChecker *common.PositionLimitChecker
}

// Compile-time interface verification
var _ interfaces.DirectionService = (*Service)(nil)

// NewServiceForExchange creates a new Direction Service for a specific exchange.
// This is the primary constructor for creating direction services.
func NewServiceForExchange(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	accountAPI interfaces.AccountOperations,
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

	return NewServiceWithDepsAndSymbols(cfg, api, accountAPI, redis, symbols, exchangeName, log)
}

// NewServiceWithDepsAndSymbols creates a Direction Service with custom symbols.
func NewServiceWithDepsAndSymbols(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	accountAPI interfaces.AccountOperations,
	redis *repository.RedisRepository,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Parse direction config - simplified for pure SMC
	dirCfg := DirectionConfig{
		Timeframe:               cfg.Redis.AnalysisTimeframe,
		DirectionTTL:            cfg.Redis.DirectionTTL,
		AnalysisIntervalSeconds: cfg.Redis.AnalysisIntervalSeconds,
		MaxCandles:              cfg.Redis.MaxCandles,
		SwingLookback:           cfg.Redis.StructureChangeDetection.HTFCHOCHSwingLookback,
		MaxWorkers:              cfg.Redis.MaxWorkers,
	}

	// Default swing lookback if not configured
	if dirCfg.SwingLookback <= 0 {
		dirCfg.SwingLookback = 5
	}

	// Default max candles if not configured
	if dirCfg.MaxCandles <= 0 {
		dirCfg.MaxCandles = 120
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

	// Create position limit checker using shared config
	positionLimitChecker := common.NewPositionLimitChecker(accountAPI, cfg.PositionLimits.MaxOpenPositions, serviceLog)

	return &Service{
		config:               dirCfg,
		symbols:              symbols,
		redis:                redis,
		api:                  api,
		logger:               serviceLog,
		positionLimitChecker: positionLimitChecker,
	}, nil
}

// NewServiceWithDeps creates a new Direction Service with injected dependencies.
// This constructor enables testing and swapping exchange implementations.
func NewServiceWithDeps(cfg *config.Config, api interfaces.MarketDataProvider, accountAPI interfaces.AccountOperations, redis *repository.RedisRepository, log *logger.Logger) (*Service, error) {
	return NewServiceWithDepsAndSymbols(cfg, api, accountAPI, redis, cfg.Market.Symbols, "", log)
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}

// AnalyzeSymbol analyzes market direction for a single symbol using pure SMC structure.
// Returns (symbol, direction, hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing, directionData, error)
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) (string, string, bool, string, float64, float64, float64, *models.DirectionCacheData, error) {
	log := s.logger.WithSymbol(symbol)

	// Start trace span for symbol analysis
	tracer := otel.Tracer("direction-service")
	ctx, span := tracer.Start(ctx, "analyze.symbol",
		trace.WithAttributes(
			attribute.String("symbol", symbol),
			attribute.String("exchange", s.exchangeName),
			attribute.String("timeframe", s.config.Timeframe),
		),
	)
	defer span.End()

	// Fetch candle data with tracing
	_, apiSpan := tracer.Start(ctx, "api.get_klines",
		trace.WithAttributes(
			attribute.String("symbol", symbol),
			attribute.Int("max_candles", s.config.MaxCandles),
		),
	)
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, s.config.MaxCandles)
	apiSpan.End()

	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch candles")
		span.RecordError(err)
		span.SetAttributes(attribute.String("error", "fetch_failed"))
		return symbol, "error", false, "", 0, 0, 0, nil, err
	}

	span.SetAttributes(attribute.Int("candles.fetched", len(candles)))

	minCandles := 30
	if len(candles) < minCandles {
		log.Warn().
			Int("got", len(candles)).
			Int("need", minCandles).
			Msg("Insufficient data")
		span.SetAttributes(attribute.String("error", "insufficient_data"))
		return symbol, "error", false, "", 0, 0, 0, nil, fmt.Errorf("insufficient data: got %d, need %d", len(candles), minCandles)
	}

	// Run pure SMC direction analysis
	smcCfg := core.SMCDirectionConfig{
		SwingLookback: s.config.SwingLookback,
		MinSwings:     2,
		MaxAgeCandles: 0, // No age limit for direction
	}
	smcResult := core.AnalyzePureSMCDirection(candles, smcCfg)

	// Extract CHOCH info if detected
	hasCHOCH := smcResult.HasCHOCH
	chochFrom := smcResult.CHOCHFrom
	chochBrokenLevel := 0.0
	chochExtreme := 0.0
	chochPrevSwing := 0.0

	if hasCHOCH && smcResult.LatestEvent != nil {
		chochBrokenLevel = smcResult.LatestEvent.SwingPrice
		chochExtreme = smcResult.LatestEvent.BreakPrice
		// Find the previous swing of the same type for chochPrevSwing
		if smcResult.LatestEvent.SwingType == models.SwingTypeHigh && len(smcResult.SwingHighs) > 1 {
			chochPrevSwing = smcResult.SwingHighs[len(smcResult.SwingHighs)-2].Price
		} else if smcResult.LatestEvent.SwingType == models.SwingTypeLow && len(smcResult.SwingLows) > 1 {
			chochPrevSwing = smcResult.SwingLows[len(smcResult.SwingLows)-2].Price
		}
	}

	// Add analysis results to span
	span.SetAttributes(
		attribute.String("direction", smcResult.Direction),
		attribute.Bool("has_choch", hasCHOCH),
		attribute.String("choch_from", chochFrom),
		attribute.Int("bos_count", len(smcResult.BOSLevels)),
		attribute.Int("structure_events", len(smcResult.StructureEvents)),
	)

	// Log the result
	log.Info().
		Str("direction", smcResult.Direction).
		Bool("has_choch", hasCHOCH).
		Str("choch_from", chochFrom).
		Int("bos_count", len(smcResult.BOSLevels)).
		Int("swing_highs", len(smcResult.SwingHighs)).
		Int("swing_lows", len(smcResult.SwingLows)).
		Msg("Pure SMC direction analysis complete")

	// Build direction cache data
	directionData := s.buildDirectionCacheData(symbol, candles, smcResult)

	return symbol, smcResult.Direction, hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing, directionData, nil
}

// buildDirectionCacheData builds the cache data structure from SMC result.
func (s *Service) buildDirectionCacheData(symbol string, candles models.CandleSlice, result core.SMCDirectionResult) *models.DirectionCacheData {
	candleCount := len(candles)

	// Build swing points with labels (HH, HL, LH, LL)
	swingPoints := s.buildSwingPointsWithLabels(candles, result)

	// Convert structure events to cache format
	structureEvents := make([]models.SMCStructureEventData, len(result.StructureEvents))
	for i, event := range result.StructureEvents {
		structureEvents[i] = models.SMCStructureEventData{
			Type:           event.Type,
			Direction:      event.Direction,
			SwingType:      event.SwingType,
			SwingPrice:     event.SwingPrice,
			SwingIndex:     candleCount - 1 - event.SwingIndex,
			BreakPrice:     event.BreakPrice,
			BreakIndex:     candleCount - 1 - event.BreakIndex,
			BreakTimestamp: event.BreakTimestamp,
		}
	}

	// Find last BOS and CHOCH
	var lastBOS, lastCHOCH *models.SMCStructureEventData
	for i := len(structureEvents) - 1; i >= 0; i-- {
		if structureEvents[i].Type == models.StructureEventBOS && lastBOS == nil {
			lastBOS = &structureEvents[i]
		}
		if structureEvents[i].Type == models.StructureEventCHOCH && lastCHOCH == nil {
			lastCHOCH = &structureEvents[i]
		}
		if lastBOS != nil && lastCHOCH != nil {
			break
		}
	}

	// Build candle data for last candle
	var lastCandle *models.CandleCacheData
	if len(candles) > 0 {
		last := candles.Last()
		if last != nil {
			lastCandle = &models.CandleCacheData{
				Timestamp: last.Timestamp.Format(time.RFC3339),
				Open:      last.Open,
				High:      last.High,
				Low:       last.Low,
				Close:     last.Close,
				Volume:    last.Volume,
			}
		}
	}

	// Build market structure
	marketStructure := &models.MarketStructureCacheData{
		SwingPoints:     swingPoints,
		StructureEvents: structureEvents,
		CurrentTrend:    result.Direction,
		LastBOS:         lastBOS,
		LastCHOCH:       lastCHOCH,
	}

	data := &models.DirectionCacheData{
		Symbol:          symbol,
		Direction:       result.Direction,
		Timestamp:       time.Now().Format(time.RFC3339),
		Timeframe:       s.config.Timeframe,
		CandlesAnalyzed: candleCount,
		LastCandle:      lastCandle,
		MarketStructure: marketStructure,
	}

	return data
}

// buildSwingPointsWithLabels creates swing points with HH/HL/LH/LL labels based on structure.
func (s *Service) buildSwingPointsWithLabels(candles models.CandleSlice, result core.SMCDirectionResult) []models.SwingPointCacheData {
	candleCount := len(candles)

	// Merge all swings and sort by index
	type swingWithType struct {
		index     int
		price     float64
		swingType string
	}

	var allSwings []swingWithType
	for _, sh := range result.SwingHighs {
		allSwings = append(allSwings, swingWithType{index: sh.Index, price: sh.Price, swingType: models.SwingTypeHigh})
	}
	for _, sl := range result.SwingLows {
		allSwings = append(allSwings, swingWithType{index: sl.Index, price: sl.Price, swingType: models.SwingTypeLow})
	}

	// Sort by index (chronological)
	for i := 0; i < len(allSwings)-1; i++ {
		for j := i + 1; j < len(allSwings); j++ {
			if allSwings[j].index < allSwings[i].index {
				allSwings[i], allSwings[j] = allSwings[j], allSwings[i]
			}
		}
	}

	// Track previous highs and lows for labeling
	var prevHigh, prevLow float64
	swingPoints := make([]models.SwingPointCacheData, 0, len(allSwings))

	for _, sw := range allSwings {
		var label string
		if sw.swingType == models.SwingTypeHigh {
			if prevHigh == 0 {
				label = models.SwingLabelH
			} else if sw.price > prevHigh {
				label = models.SwingLabelHH
			} else {
				label = models.SwingLabelLH
			}
			prevHigh = sw.price
		} else {
			if prevLow == 0 {
				label = models.SwingLabelL
			} else if sw.price > prevLow {
				label = models.SwingLabelHL
			} else {
				label = models.SwingLabelLL
			}
			prevLow = sw.price
		}

		var timestamp int64
		if sw.index >= 0 && sw.index < len(candles) {
			timestamp = candles[sw.index].Timestamp.Unix()
		}

		swingPoints = append(swingPoints, models.SwingPointCacheData{
			Index:     candleCount - 1 - sw.index, // Convert to relative from latest
			Price:     sw.price,
			Type:      sw.swingType,
			Label:     label,
			Timestamp: timestamp,
		})
	}

	return swingPoints
}

// RunAnalysisCycle runs one complete analysis cycle for all symbols.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	cycleID := time.Now().Unix()

	// Start trace span for the analysis cycle
	tracer := otel.Tracer("direction-service")
	ctx, span := tracer.Start(ctx, "analysis.cycle",
		trace.WithAttributes(
			attribute.Int64("cycle.id", cycleID),
			attribute.Int("symbols.count", len(s.symbols)),
			attribute.String("exchange", s.exchangeName),
		),
	)
	defer span.End()

	// Check max open positions limit early to avoid unnecessary processing
	if s.positionLimitChecker.ShouldSkipCycle(ctx, span) {
		return nil
	}

	s.logger.Info().
		Int64("cycle_id", cycleID).
		Int("symbols", len(s.symbols)).
		Msg("🔄 Starting analysis cycle")

	startTime := time.Now()
	results, detailedResults := s.analyzeAllSymbols(ctx)
	cycleTime := time.Since(startTime)

	// Add results to span
	span.SetAttributes(
		attribute.Int("results.bullish", len(results[models.DirectionBullish])),
		attribute.Int("results.bearish", len(results[models.DirectionBearish])),
		attribute.Int("results.ranged", len(results[models.DirectionRanged])),
		attribute.Int("results.errors", len(results["error"])),
		attribute.Int64("cycle.duration_ms", cycleTime.Milliseconds()),
	)

	s.printCycleSummary(cycleID, cycleTime, results, detailedResults)

	// Log final cycle completion with prominent total time
	totalSymbols := len(results[models.DirectionBullish]) + len(results[models.DirectionBearish]) + len(results[models.DirectionRanged]) + len(results["error"])
	s.logCycleComplete(cycleID, cycleTime, totalSymbols)

	return nil
}

// analyzeAllSymbols analyzes all symbols concurrently using a worker pool.
// Results are collected first, then bulk-written to Redis at the end.
func (s *Service) analyzeAllSymbols(ctx context.Context) (map[string][]string, map[string]AnalysisResult) {
	results := map[string][]string{
		models.DirectionBullish: {},
		models.DirectionBearish: {},
		models.DirectionRanged:  {},
		"error":                 {},
	}

	// Track detailed results for summary table
	detailedResults := make(map[string]AnalysisResult)

	// Use worker pool with configurable concurrency
	maxWorkers := s.config.MaxWorkers // Concurrent API requests

	// Create channels
	jobs := make(chan string, len(s.symbols))
	resultsChan := make(chan AnalysisResult, len(s.symbols))

	// Start workers
	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				_, direction, hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing, directionData, err := s.AnalyzeSymbol(ctx, symbol)
				resultsChan <- AnalysisResult{
					Symbol:           symbol,
					Direction:        direction,
					Error:            err,
					HasCHOCH:         hasCHOCH,
					CHOCHFrom:        chochFrom,
					CHOCHBrokenLevel: chochBrokenLevel,
					CHOCHExtreme:     chochExtreme,
					CHOCHPrevSwing:   chochPrevSwing,
					DirectionData:    directionData,
				}
			}
		}()
	}

	// Send all jobs
	for _, symbol := range s.symbols {
		jobs <- symbol
	}
	close(jobs)

	// Wait for all workers to finish in a separate goroutine
	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Collect results (no Redis writes yet)
	var bulkItems []models.BulkSetItem
	ttl := time.Duration(s.config.DirectionTTL) * time.Second

	for result := range resultsChan {
		detailedResults[result.Symbol] = result
		if result.Error != nil {
			results["error"] = append(results["error"], result.Symbol)
		} else if _, ok := results[result.Direction]; ok {
			results[result.Direction] = append(results[result.Direction], result.Symbol)

			// Prepare bulk write item if we have direction data
			if result.DirectionData != nil {
				key := s.redis.BuildKey("direction", result.Symbol)
				jsonData, err := json.Marshal(result.DirectionData)
				if err != nil {
					s.logger.Error().Err(err).Str("symbol", result.Symbol).Msg("Failed to marshal direction data")
					continue
				}
				bulkItems = append(bulkItems, models.BulkSetItem{
					Key:   key,
					Value: string(jsonData),
					TTL:   ttl,
				})
			}
		} else {
			results["error"] = append(results["error"], result.Symbol)
		}
	}

	// Bulk write all results to Redis in a single pipeline
	if len(bulkItems) > 0 {
		// Clear old direction data just before writing new data
		// This minimizes the window where Redis has no data
		pattern := s.redis.BuildKey("direction", "*")
		deleted, err := s.redis.DeleteByPattern(ctx, pattern)
		if err != nil {
			s.logger.Warn().Err(err).Msg("Failed to clear old direction data")
		} else if deleted > 0 {
			s.logger.Debug().Int64("deleted", deleted).Msg("🗑️ Cleared old direction data before bulk write")
		}

		s.logger.Info().Int("items", len(bulkItems)).Msg("📤 Bulk publishing directions to Redis...")
		if err := s.redis.BulkSet(ctx, bulkItems); err != nil {
			s.logger.Error().Err(err).Msg("❌ Failed to bulk publish directions")
		} else {
			s.logger.Info().Int("items", len(bulkItems)).Msg("✅ Bulk published all directions to Redis")
		}
	}

	return results, detailedResults
}

// printCycleSummary prints a formatted summary of the analysis cycle.
func (s *Service) printCycleSummary(cycleID int64, cycleTime time.Duration, results map[string][]string, detailedResults map[string]AnalysisResult) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("======================================================================")

	s.logger.Info().Msg("======================================================================")

	total := 0
	for _, symbols := range results {
		total += len(symbols)
	}
	s.logger.Info().Int("total", total).Msg("   Total")

	directionEmoji := map[string]string{
		models.DirectionBullish: "🟢",
		models.DirectionBearish: "🔴",
		models.DirectionRanged:  "🟡",
		"error":                 "❌",
	}

	for _, direction := range []string{models.DirectionBullish, models.DirectionBearish, models.DirectionRanged, "error"} {
		symbols := results[direction]
		emoji := directionEmoji[direction]
		s.logger.Info().
			Str("direction", direction).
			Int("count", len(symbols)).
			Msgf("   %s %s: %d", emoji, direction, len(symbols))

		if len(symbols) > 0 {
			// Sort symbols for consistent output
			sort.Strings(symbols)

			// Print in chunks of 5
			for j := 0; j < len(symbols); j += 5 {
				end := j + 5
				if end > len(symbols) {
					end = len(symbols)
				}
				chunk := symbols[j:end]
				s.logger.Info().Msgf("      %s", joinStrings(chunk, ", "))
			}
		}
	}

	s.logger.Info().
		Int64("cycle_id", cycleID).
		Str("duration", cycleTime.String()).
		Msg("📊 CYCLE SUMMARY")

	s.logger.Info().Msg("======================================================================")

	// Print direction reason table (only for bullish/bearish)
	s.printDirectionReasonTable(results, detailedResults)

	// Swing points table disabled - too verbose
	// s.printSwingPointsTable(detailedResults)
}

// printDirectionReasonTable prints a table showing what led to each direction (CHOCH vs Normal)
func (s *Service) printDirectionReasonTable(results map[string][]string, detailedResults map[string]AnalysisResult) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("📋 DIRECTION REASON TABLE")
	s.logger.Info().Msg("================================================================================================================================")
	s.logger.Info().Msgf("%-20s | %-10s | %-10s | %-15s | %-12s | %-12s | %-12s", "SYMBOL", "DIRECTION", "REASON", "DETAILS", "EXTREME", "PREV_SWING", "EXT_LEVEL")
	s.logger.Info().Msg("--------------------------------------------------------------------------------------------------------------------------------")

	// Collect and sort bullish symbols
	bullishSymbols := results[models.DirectionBullish]
	sort.Strings(bullishSymbols)

	// Collect and sort bearish symbols
	bearishSymbols := results[models.DirectionBearish]
	sort.Strings(bearishSymbols)

	// Count CHOCH vs Normal
	chochCount := 0
	normalCount := 0

	// Print bullish symbols
	for _, symbol := range bullishSymbols {
		result, ok := detailedResults[symbol]
		if !ok {
			continue
		}

		reason := "Normal"
		details := "LIS/LDS"
		extreme := "-"
		prevSwing := "-"
		extLevel := "-"
		if result.HasCHOCH {
			reason = models.EntryZoneTypeCHOCH
			details = fmt.Sprintf("%s→bull", result.CHOCHFrom)
			extreme = fmt.Sprintf("%.6g", result.CHOCHExtreme)
			prevSwing = fmt.Sprintf("%.6g", result.CHOCHPrevSwing)
			extLevel = fmt.Sprintf("%.6g", result.CHOCHBrokenLevel)
			chochCount++
		} else {
			normalCount++
		}

		s.logger.Info().Msgf("%-20s | 🟢 %-7s | %-10s | %-15s | %-12s | %-12s | %-12s", symbol, "bullish", reason, details, extreme, prevSwing, extLevel)
	}

	// Print bearish symbols
	for _, symbol := range bearishSymbols {
		result, ok := detailedResults[symbol]
		if !ok {
			continue
		}

		reason := "Normal"
		details := "LIS/LDS"
		extreme := "-"
		prevSwing := "-"
		extLevel := "-"
		if result.HasCHOCH {
			reason = models.EntryZoneTypeCHOCH
			details = fmt.Sprintf("%s→bear", result.CHOCHFrom)
			extreme = fmt.Sprintf("%.6g", result.CHOCHExtreme)
			prevSwing = fmt.Sprintf("%.6g", result.CHOCHPrevSwing)
			extLevel = fmt.Sprintf("%.6g", result.CHOCHBrokenLevel)
			chochCount++
		} else {
			normalCount++
		}

		s.logger.Info().Msgf("%-20s | 🔴 %-7s | %-10s | %-15s | %-12s | %-12s | %-12s", symbol, "bearish", reason, details, extreme, prevSwing, extLevel)
	}

	s.logger.Info().Msg("================================================================================================================================")
	s.logger.Info().
		Int("choch_count", chochCount).
		Int("normal_count", normalCount).
		Msg("📊 REASON SUMMARY")
	s.logger.Info().Msg("================================================================================================================================")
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

// joinStrings joins strings with a separator.
func joinStrings(strs []string, sep string) string {
	if len(strs) == 0 {
		return ""
	}
	result := strs[0]
	for i := 1; i < len(strs); i++ {
		result += sep + strs[i]
	}
	return result
}

// Run runs the direction service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}

	s.logger.Info().Msg("🎯 Starting Direction Service (Service A)")
	s.logger.Info().
		Int("interval_seconds", intervalSeconds).
		Int("interval_minutes", intervalSeconds/60).
		Msg("   Interval")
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
