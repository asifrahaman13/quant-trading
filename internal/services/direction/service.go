// Package direction implements Service A: Direction Determination Service.
package direction

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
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
)

// DirectionConfig holds configuration for direction analysis.
type DirectionConfig struct {
	Timeframe                   string
	DirectionTTL                int
	AnalysisIntervalSeconds     int
	DirectionCascade            [][]int
	MinSwingsRequired           int
	SubsequenceThresholdPct     float64
	TiebreakerDeltaThresholdPct float64
	ManipulationFilterEnabled   bool
	ManipulationWickThreshold   float64
	ManipulationATRMultiplier   float64
	ATRSwingValidation          bool
	ATRSwingMultiplier          float64
	ATRSwingPeriod              int
	MaxWorkers                  int
	StructureChangeDetection    config.StructureChangeConfig
}

// Type aliases for backward compatibility - data structs are now in models package
type StructureBreakEvent = models.StructureBreakEvent
type StructureTransition = models.StructureTransition
type DirectionResult = models.DirectionResult
type CascadeResult = models.CascadeResult
type AnalysisResult = models.AnalysisResult

// StructureMonitor tracks structure changes for symbols
type StructureMonitor struct {
	mutex             sync.RWMutex
	symbolDirections  map[string]string                      // symbol -> last direction
	symbolTransitions map[string]*models.StructureTransition // symbol -> active transition
}

// Service is the Direction Determination Service (Service A).
type Service struct {
	config           DirectionConfig
	exchangeName     string // Name of the exchange this service is running for
	symbols          []string
	redis            *repository.RedisRepository
	api              interfaces.MarketDataProvider // Use centralized interface
	logger           *logger.Logger
	structureMonitor *StructureMonitor
}

// Compile-time interface verification
var _ interfaces.DirectionService = (*Service)(nil)

// NewServiceForExchange creates a new Direction Service for a specific exchange.
// This is the primary constructor for creating direction services.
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

	return NewServiceWithDepsAndSymbols(cfg, api, redis, symbols, exchangeName, log)
}

// NewServiceWithDepsAndSymbols creates a Direction Service with custom symbols.
func NewServiceWithDepsAndSymbols(
	cfg *config.Config,
	api interfaces.MarketDataProvider,
	redis *repository.RedisRepository,
	symbols []string,
	exchangeName string,
	log *logger.Logger,
) (*Service, error) {
	// Parse direction config
	dirCfg := DirectionConfig{
		Timeframe:                   cfg.Redis.AnalysisTimeframe,
		DirectionTTL:                cfg.Redis.DirectionTTL,
		AnalysisIntervalSeconds:     cfg.Redis.AnalysisIntervalSeconds,
		DirectionCascade:            cfg.Redis.DirectionDetectionCascade,
		MinSwingsRequired:           cfg.Redis.MinSwingsRequired,
		SubsequenceThresholdPct:     cfg.Redis.SubsequenceThresholdPct,
		TiebreakerDeltaThresholdPct: cfg.Redis.TiebreakerDeltaThresholdPct,
		ManipulationFilterEnabled:   cfg.Redis.ManipulationFilterEnabled,
		ManipulationWickThreshold:   cfg.Redis.ManipulationWickThreshold,
		ManipulationATRMultiplier:   cfg.Redis.ManipulationATRMultiplier,
		ATRSwingValidation:          cfg.Redis.ATRSwingValidation,
		ATRSwingMultiplier:          cfg.Redis.ATRSwingMultiplier,
		ATRSwingPeriod:              cfg.Redis.ATRSwingPeriod,
		MaxWorkers:                  cfg.Redis.MaxWorkers,
		StructureChangeDetection:    cfg.Redis.StructureChangeDetection,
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

	return &Service{
		config:  dirCfg,
		symbols: symbols,
		redis:   redis,
		api:     api,
		logger:  serviceLog,
		structureMonitor: &StructureMonitor{
			symbolDirections:  make(map[string]string),
			symbolTransitions: make(map[string]*models.StructureTransition),
		},
	}, nil
}

// NewServiceWithDeps creates a new Direction Service with injected dependencies.
// This constructor enables testing and swapping exchange implementations.
func NewServiceWithDeps(cfg *config.Config, api interfaces.MarketDataProvider, redis *repository.RedisRepository, log *logger.Logger) (*Service, error) {
	return NewServiceWithDepsAndSymbols(cfg, api, redis, cfg.Market.Symbols, "", log)
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}

// AnalyzeSymbol analyzes market direction for a single symbol.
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

	// Calculate required candles
	maxCandles := s.getMaxCandlesRequired()
	minCandles := s.getMinCandlesRequired()

	// Fetch candle data with tracing
	_, apiSpan := tracer.Start(ctx, "api.get_klines",
		trace.WithAttributes(
			attribute.String("symbol", symbol),
			attribute.Int("max_candles", maxCandles),
		),
	)
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, maxCandles)
	apiSpan.End()

	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch candles")
		span.RecordError(err)
		span.SetAttributes(attribute.String("error", "fetch_failed"))
		return symbol, "error", false, "", 0, 0, 0, nil, err
	}

	span.SetAttributes(attribute.Int("candles.fetched", len(candles)))

	if len(candles) < minCandles {
		log.Warn().
			Int("got", len(candles)).
			Int("need", minCandles).
			Msg("Insufficient data")
		span.SetAttributes(attribute.String("error", "insufficient_data"))
		return symbol, "error", false, "", 0, 0, 0, nil, fmt.Errorf("insufficient data: got %d, need %d", len(candles), minCandles)
	}

	// Run cascade detection
	cascadeResult := s.runCascadeDetectionWithStructureAwareness(candles, symbol)

	// Check if CHOCH was detected
	hasCHOCH := false
	chochFrom := ""
	chochBrokenLevel := 0.0
	chochExtreme := 0.0
	chochPrevSwing := 0.0
	if cascadeResult.HTFCHOCHResult != nil && cascadeResult.HTFCHOCHResult.HasCHOCH {
		hasCHOCH = true
		chochFrom = cascadeResult.HTFCHOCHResult.PreviousDirection
		chochBrokenLevel = cascadeResult.HTFCHOCHResult.BrokenSwingPoint.Price
		chochExtreme = cascadeResult.HTFCHOCHResult.ExtremeSwingPoint.Price
		chochPrevSwing = cascadeResult.HTFCHOCHResult.PreviousSwingPoint.Price
	}

	// Add analysis results to span
	span.SetAttributes(
		attribute.String("direction", cascadeResult.Direction),
		attribute.Bool("has_choch", hasCHOCH),
		attribute.String("choch_from", chochFrom),
	)

	// Build direction cache data (but don't publish yet - will be bulk published)
	directionData := s.buildDirectionCacheData(symbol, cascadeResult)

	return symbol, cascadeResult.Direction, hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing, directionData, nil
}

// getMaxCandlesRequired returns the maximum candles required from cascade config.
func (s *Service) getMaxCandlesRequired() int {
	if len(s.config.DirectionCascade) == 0 {
		return 120
	}

	maxCandles := 0
	for _, cfg := range s.config.DirectionCascade {
		if len(cfg) > 0 && cfg[0] > maxCandles {
			maxCandles = cfg[0]
		}
	}
	return maxCandles
}

// getMinCandlesRequired returns the minimum candles required from cascade config.
func (s *Service) getMinCandlesRequired() int {
	if len(s.config.DirectionCascade) == 0 {
		return 30
	}

	minCandles := s.config.DirectionCascade[0][0]
	for _, cfg := range s.config.DirectionCascade {
		if len(cfg) > 0 && cfg[0] < minCandles {
			minCandles = cfg[0]
		}
	}
	return minCandles
}

// runCascadeDetection runs cascading direction detection with multiple configurations.
func (s *Service) runCascadeDetection(candles models.CandleSlice, symbol string) CascadeResult {
	log := s.logger.WithSymbol(symbol)

	finalResult := CascadeResult{
		Direction:    models.DirectionRanged,
		CascadeLevel: 0,
		// Always carry candles so published payload doesn't end up with
		// candles_analyzed=0 / last_candle=null if cascade configs are empty or all skipped.
		Candles: candles,
	}

	const minCandlesRequired = 70 // Minimum candles needed for analysis

	for idx, cascadeConfig := range s.config.DirectionCascade {
		if len(cascadeConfig) < 2 {
			continue
		}

		candlesRequired := cascadeConfig[0]
		lookback := cascadeConfig[1]

		// Check data availability - use available candles if less than required but >= minimum
		actualCandles := candlesRequired
		if len(candles) < candlesRequired {
			if len(candles) >= minCandlesRequired {
				// Use available candles instead of skipping
				actualCandles = len(candles)
				log.Info().
					Int("cascade", idx+1).
					Int("have", len(candles)).
					Int("requested", candlesRequired).
					Int("using", actualCandles).
					Msg("Using available candles (less than requested)")
			} else {
				log.Warn().
					Int("cascade", idx+1).
					Int("have", len(candles)).
					Int("min_required", minCandlesRequired).
					Msg("Insufficient data for cascade (below minimum)")
				continue
			}
		}

		// Get subset of data for this cascade level
		cascadeCandles := candles.Tail(actualCandles)

		// Check swing point availability
		swingCfg := models.SwingConfig{
			Lookback:                  lookback,
			FilterManipulation:        s.config.ManipulationFilterEnabled,
			ManipulationWickThreshold: s.config.ManipulationWickThreshold,
			ManipulationATRMultiplier: s.config.ManipulationATRMultiplier,
			ATRSwingValidation:        s.config.ATRSwingValidation,
			ATRSwingMultiplier:        s.config.ATRSwingMultiplier,
			ATRSwingPeriod:            s.config.ATRSwingPeriod,
		}
		swingHighs, swingLows := core.FindSwingPoints(cascadeCandles, swingCfg)

		if len(swingHighs) < 2 || len(swingLows) < 2 {
			log.Info().
				Int("cascade", idx+1).
				Int("highs", len(swingHighs)).
				Int("lows", len(swingLows)).
				Msg("Insufficient swings")
			continue
		}

		// Analyze direction
		msCfg := models.MarketStructureConfig{
			Lookback:                    lookback,
			SubsequenceThresholdPct:     s.config.SubsequenceThresholdPct,
			MinSwingsRequired:           s.config.MinSwingsRequired,
			TiebreakerDeltaThresholdPct: s.config.TiebreakerDeltaThresholdPct,
			FilterManipulation:          s.config.ManipulationFilterEnabled,
			ManipulationWickThreshold:   s.config.ManipulationWickThreshold,
			ManipulationATRMultiplier:   s.config.ManipulationATRMultiplier,
		}
		result := core.AnalyzeMarketStructure(cascadeCandles, msCfg)

		// Log cascade result
		log.Info().
			Int("cascade", idx+1).
			Int("candles", actualCandles).
			Int("lookback", lookback).
			Str("direction", result.Direction).
			Msg("Cascade result")
		log.Info().Msgf("[%s] CASCADE #%d [%d, %d]: %s",
			symbol,
			idx+1,
			actualCandles,
			lookback,
			strings.ToUpper(result.Direction),
		)

		// Check if tiebreaker was inconclusive
		if result.TiebreakerInconclusive {
			log.Info().
				Int("cascade", idx+1).
				Msg("Tiebreaker inconclusive, trying next")
			continue
		}

		// Use raw swing points (no filtering) - CHOCH detection handles structure breaks
		rawHighs := result.SwingHighs
		rawLows := result.SwingLows

		// Check if we found a clear direction
		if result.Direction == models.DirectionBullish || result.Direction == models.DirectionBearish {
			// Apply direction-based filtering to get external highs/lows
			filteredHighs, filteredLows := core.FilterSwingsByDirection(cascadeCandles, rawHighs, rawLows, result.Direction)

			cascadeResult := CascadeResult{
				Direction:     result.Direction,
				RawHighs:      rawHighs,      // Store raw swing points
				RawLows:       rawLows,       // Store raw swing points
				FilteredHighs: filteredHighs, // Direction-filtered swing points (external highs/lows)
				FilteredLows:  filteredLows,  // Direction-filtered swing points (external highs/lows)
				CascadeLevel:  idx + 1,
				ConfigUsed:    cascadeConfig,
				Candles:       cascadeCandles,
			}

			// Detect HTF CHOCH using raw swing points (if enabled in config)
			if s.config.StructureChangeDetection.HTFCHOCHEnabled {
				htfCHOCHCfg := models.HTFCHOCHConfig{
					SwingLookback: s.config.StructureChangeDetection.HTFCHOCHSwingLookback,
					MinSwings:     s.config.StructureChangeDetection.HTFCHOCHMinSwings,
					MaxAgeCandles: s.config.StructureChangeDetection.HTFCHOCHMaxAgeCandles,
				}

				htfCHOCH := core.DetectHTFCHOCH(cascadeCandles, result.Direction, htfCHOCHCfg)
				if htfCHOCH != nil && htfCHOCH.HasCHOCH {
					cascadeResult.HTFCHOCHResult = htfCHOCH
					// CHOCH detected - override the direction with the new direction
					cascadeResult.Direction = htfCHOCH.NewDirection

					// CRITICAL: Filter swing points to only include those AFTER the extreme point
					// The extreme point marks where the new trend started, so only swings
					// after that point are relevant for the current market structure
					extremeIdx := htfCHOCH.ExtremeSwingPoint.Index
					var rawHighsAfterExtreme []models.SwingPoint
					var rawLowsAfterExtreme []models.SwingPoint

					for _, high := range rawHighs {
						if high.Index >= extremeIdx {
							rawHighsAfterExtreme = append(rawHighsAfterExtreme, high)
						}
					}
					for _, low := range rawLows {
						if low.Index >= extremeIdx {
							rawLowsAfterExtreme = append(rawLowsAfterExtreme, low)
						}
					}

					// Apply direction-based filtering with the NEW direction
					filteredHighsAfterExtreme, filteredLowsAfterExtreme := core.FilterSwingsByDirection(
						cascadeCandles, rawHighsAfterExtreme, rawLowsAfterExtreme, htfCHOCH.NewDirection)

					// Update cascade result with filtered swings (raw stays the same)
					cascadeResult.FilteredHighs = filteredHighsAfterExtreme
					cascadeResult.FilteredLows = filteredLowsAfterExtreme

					log.Info().
						Str("prev_direction", htfCHOCH.PreviousDirection).
						Str("new_direction", htfCHOCH.NewDirection).
						Float64("liquidation_origin", htfCHOCH.LiquidationOrigin).
						Float64("extreme_swing", htfCHOCH.ExtremeSwingPoint.Price).
						Int("extreme_idx", extremeIdx).
						Float64("broken_swing", htfCHOCH.BrokenSwingPoint.Price).
						Int("original_highs", len(rawHighs)).
						Int("filtered_highs", len(filteredHighsAfterExtreme)).
						Int("original_lows", len(rawLows)).
						Int("filtered_lows", len(filteredLowsAfterExtreme)).
						Msg("HTF CHOCH detected - direction overridden, swings filtered to post-extreme only")
				}
			}

			return cascadeResult
		}

		// Store ranged result in case it's the last cascade
		if idx == len(s.config.DirectionCascade)-1 {
			finalResult = CascadeResult{
				Direction:     models.DirectionRanged,
				RawHighs:      rawHighs,
				RawLows:       rawLows,
				FilteredHighs: rawHighs,
				FilteredLows:  rawLows,
				CascadeLevel:  idx + 1,
				ConfigUsed:    cascadeConfig,
				Candles:       cascadeCandles,
			}
		}
	}

	return finalResult
}

// buildDirectionCacheData builds the cache data structure from cascade result.
func (s *Service) buildDirectionCacheData(symbol string, result CascadeResult) *models.DirectionCacheData {
	candleCount := len(result.Candles)

	// Convert raw swing points to cache format
	// Index is relative from latest candle (0 = most recent, higher = older)
	rawHighs := make([]models.SwingPointData, len(result.RawHighs))
	for i, sp := range result.RawHighs {
		rawHighs[i] = models.SwingPointData{
			Index: candleCount - 1 - sp.Index,
			Price: sp.Price,
		}
	}

	rawLows := make([]models.SwingPointData, len(result.RawLows))
	for i, sp := range result.RawLows {
		rawLows[i] = models.SwingPointData{
			Index: candleCount - 1 - sp.Index,
			Price: sp.Price,
		}
	}

	// Convert filtered swing points to cache format
	filteredHighs := make([]models.SwingPointData, len(result.FilteredHighs))
	for i, sp := range result.FilteredHighs {
		filteredHighs[i] = models.SwingPointData{
			Index: candleCount - 1 - sp.Index, // Convert to relative from latest
			Price: sp.Price,
		}
	}

	filteredLows := make([]models.SwingPointData, len(result.FilteredLows))
	for i, sp := range result.FilteredLows {
		filteredLows[i] = models.SwingPointData{
			Index: candleCount - 1 - sp.Index, // Convert to relative from latest
			Price: sp.Price,
		}
	}

	// Calculate external highs (highest high between consecutive swing lows)
	externalHighs := s.calculateExternalHighs(result.Candles, result.FilteredLows)
	// Convert external highs indices to relative from latest
	for i := range externalHighs {
		externalHighs[i].Index = candleCount - 1 - externalHighs[i].Index
	}

	// Calculate external lows (lowest low between consecutive swing highs)
	externalLows := s.calculateExternalLows(result.Candles, result.FilteredHighs)
	// Convert external lows indices to relative from latest
	for i := range externalLows {
		externalLows[i].Index = candleCount - 1 - externalLows[i].Index
	}

	// Build candle data for last candle
	var lastCandle *models.CandleCacheData
	if len(result.Candles) > 0 {
		last := result.Candles.Last()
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

	data := &models.DirectionCacheData{
		Symbol:          symbol,
		Direction:       result.Direction,
		Timestamp:       time.Now().Format(time.RFC3339),
		Timeframe:       s.config.Timeframe,
		CandlesAnalyzed: candleCount,
		RawHighs:        rawHighs,
		RawLows:         rawLows,
		FilteredHighs:   filteredHighs,
		FilteredLows:    filteredLows,
		ExternalHighs:   externalHighs,
		ExternalLows:    externalLows,
		LastCandle:      lastCandle,
	}

	// Add HTF CHOCH result if detected
	if result.HTFCHOCHResult != nil && result.HTFCHOCHResult.HasCHOCH {
		data.HTFCHOCHResult = &models.HTFCHOCHCacheData{
			HasCHOCH:          result.HTFCHOCHResult.HasCHOCH,
			PreviousDirection: result.HTFCHOCHResult.PreviousDirection,
			NewDirection:      result.HTFCHOCHResult.NewDirection,
			ExtremeSwingPoint: models.SwingPointData{
				Index: candleCount - 1 - result.HTFCHOCHResult.ExtremeSwingPoint.Index,
				Price: result.HTFCHOCHResult.ExtremeSwingPoint.Price,
			},
			PreviousSwingPoint: models.SwingPointData{
				Index: candleCount - 1 - result.HTFCHOCHResult.PreviousSwingPoint.Index,
				Price: result.HTFCHOCHResult.PreviousSwingPoint.Price,
			},
			BrokenSwingPoint: models.SwingPointData{
				Index: candleCount - 1 - result.HTFCHOCHResult.BrokenSwingPoint.Index,
				Price: result.HTFCHOCHResult.BrokenSwingPoint.Price,
			},
			BreakCandleIdx:    candleCount - 1 - result.HTFCHOCHResult.BreakCandleIdx,
			BreakPrice:        result.HTFCHOCHResult.BreakPrice,
			LiquidationOrigin: result.HTFCHOCHResult.LiquidationOrigin,
		}
	}

	return data
}

// calculateExternalHighs finds the highest high between each pair of consecutive swing lows.
// These are the "external highs" in SMC terminology - the swing highs that caused the move down.
func (s *Service) calculateExternalHighs(candles models.CandleSlice, swingLows []models.SwingPoint) []models.SwingPointData {
	if len(swingLows) < 2 || len(candles) == 0 {
		return nil
	}

	var externalHighs []models.SwingPointData

	// For each pair of consecutive swing lows, find the highest high between them
	for i := 0; i < len(swingLows)-1; i++ {
		startIdx := swingLows[i].Index
		endIdx := swingLows[i+1].Index

		if startIdx >= len(candles) || endIdx >= len(candles) || startIdx >= endIdx {
			continue
		}

		// Find highest high between these two swing lows
		highestHigh := candles[startIdx].High
		highestIdx := startIdx
		for j := startIdx; j <= endIdx && j < len(candles); j++ {
			if candles[j].High > highestHigh {
				highestHigh = candles[j].High
				highestIdx = j
			}
		}

		externalHighs = append(externalHighs, models.SwingPointData{
			Index: highestIdx,
			Price: highestHigh,
		})
	}

	return externalHighs
}

// calculateExternalLows finds the lowest low between each pair of consecutive swing highs.
// These are the "external lows" in SMC terminology - the swing lows that caused the move up.
func (s *Service) calculateExternalLows(candles models.CandleSlice, swingHighs []models.SwingPoint) []models.SwingPointData {
	if len(swingHighs) < 2 || len(candles) == 0 {
		return nil
	}

	var externalLows []models.SwingPointData

	// For each pair of consecutive swing highs, find the lowest low between them
	for i := 0; i < len(swingHighs)-1; i++ {
		startIdx := swingHighs[i].Index
		endIdx := swingHighs[i+1].Index

		if startIdx >= len(candles) || endIdx >= len(candles) || startIdx >= endIdx {
			continue
		}

		// Find lowest low between these two swing highs
		lowestLow := candles[startIdx].Low
		lowestIdx := startIdx
		for j := startIdx; j <= endIdx && j < len(candles); j++ {
			if candles[j].Low < lowestLow {
				lowestLow = candles[j].Low
				lowestIdx = j
			}
		}

		externalLows = append(externalLows, models.SwingPointData{
			Index: lowestIdx,
			Price: lowestLow,
		})
	}

	return externalLows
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

	// Clean up stale direction data before starting new cycle
	pattern := s.redis.BuildKey("direction", "*")
	deleted, err := s.redis.DeleteByPattern(ctx, pattern)
	if err != nil {
		s.logger.Warn().Err(err).Msg("⚠️ Failed to clean up stale direction data")
		span.RecordError(err)
	} else if deleted > 0 {
		s.logger.Info().Int64("deleted_keys", deleted).Msg("🧹 Cleaned up stale direction data")
		span.SetAttributes(attribute.Int64("cleanup.deleted_keys", deleted))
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

	// Print swing points table for debugging
	s.printSwingPointsTable(detailedResults)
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
			reason = "CHOCH"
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
			reason = "CHOCH"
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

// printSwingPointsTable prints all swing highs, swing lows, external highs, and external lows for each symbol
func (s *Service) printSwingPointsTable(detailedResults map[string]AnalysisResult) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("📊 SWING POINTS TABLE")
	s.logger.Info().Msg("================================================================================================================================")

	// Get sorted symbols
	symbols := make([]string, 0, len(detailedResults))
	for symbol := range detailedResults {
		symbols = append(symbols, symbol)
	}
	sort.Strings(symbols)

	for _, symbol := range symbols {
		result := detailedResults[symbol]
		if result.DirectionData == nil {
			continue
		}

		data := result.DirectionData

		// Print swing highs with index
		var shPrices []string
		for _, sh := range data.FilteredHighs {
			shPrices = append(shPrices, fmt.Sprintf("[%d]%.6g", sh.Index, sh.Price))
		}

		// Print swing lows with index
		var slPrices []string
		for _, sl := range data.FilteredLows {
			slPrices = append(slPrices, fmt.Sprintf("[%d]%.6g", sl.Index, sl.Price))
		}

		// Print external highs with index
		var ehPrices []string
		for _, eh := range data.ExternalHighs {
			ehPrices = append(ehPrices, fmt.Sprintf("[%d]%.6g", eh.Index, eh.Price))
		}

		// Print external lows with index
		var elPrices []string
		for _, el := range data.ExternalLows {
			elPrices = append(elPrices, fmt.Sprintf("[%d]%.6g", el.Index, el.Price))
		}

		s.logger.Info().Msgf("%-15s | DIR: %-7s | Candles: %d", symbol, data.Direction, data.CandlesAnalyzed)
		s.logger.Info().Msgf("  Swing Highs (%d): %s", len(shPrices), strings.Join(shPrices, ", "))
		s.logger.Info().Msgf("  Swing Lows  (%d): %s", len(slPrices), strings.Join(slPrices, ", "))
		s.logger.Info().Msgf("  Ext Highs   (%d): %s", len(ehPrices), strings.Join(ehPrices, ", "))
		s.logger.Info().Msgf("  Ext Lows    (%d): %s", len(elPrices), strings.Join(elPrices, ", "))
		s.logger.Info().Msg("--------------------------------------------------------------------------------------------------------------------------------")
	}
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

// detectStructureBreakRealTime detects real-time structure breaks
func (s *Service) detectStructureBreakRealTime(candles models.CandleSlice, symbol string) *StructureBreakEvent {
	if !s.config.StructureChangeDetection.Enabled || len(candles) < s.config.StructureChangeDetection.SignificantSwingLookback {
		return nil
	}

	s.logger.Debug().Str("symbol", symbol).Msg("Analyzing historical data for structure breaks...")

	// Analyze the historical candle data directly - no Redis dependency
	currentCandle := candles[len(candles)-1]
	currentPrice := currentCandle.Close

	// Get the last N candles for swing analysis
	analysisCandles := candles.Tail(s.config.StructureChangeDetection.SignificantSwingLookback)

	// Find significant swing points in historical data
	swingCfg := models.SwingConfig{
		Lookback:                  s.config.StructureChangeDetection.HTFCHOCHSwingLookback,
		FilterManipulation:        s.config.ManipulationFilterEnabled,
		ManipulationWickThreshold: s.config.ManipulationWickThreshold,
		ManipulationATRMultiplier: s.config.ManipulationATRMultiplier,
		ATRSwingValidation:        s.config.ATRSwingValidation,
		ATRSwingMultiplier:        s.config.ATRSwingMultiplier,
		ATRSwingPeriod:            s.config.ATRSwingPeriod,
	}

	swingHighs, swingLows := core.FindSwingPoints(analysisCandles, swingCfg)
	if len(swingHighs) < 2 || len(swingLows) < 2 {
		return nil // Need at least 2 of each to determine structure
	}

	// Determine previous structure from swing analysis
	previousStructure := s.analyzeHistoricalStructure(swingHighs, swingLows)
	if previousStructure == models.DirectionRanged {
		return nil // No clear previous structure to break from
	}

	// Check for bearish to bullish structure break
	if previousStructure == models.DirectionBearish {
		return s.checkBearishStructureBreak(currentPrice, currentCandle, swingHighs)
	}

	// Check for bullish to bearish structure break
	if previousStructure == models.DirectionBullish {
		return s.checkBullishStructureBreak(currentPrice, currentCandle, swingLows)
	}

	return nil
}

// analyzeHistoricalStructure determines the market structure from swing point analysis
func (s *Service) analyzeHistoricalStructure(swingHighs, swingLows []models.SwingPoint) string {
	if len(swingHighs) < 2 || len(swingLows) < 2 {
		return models.DirectionRanged
	}

	// Sort by time (index)
	sort.Slice(swingHighs, func(i, j int) bool { return swingHighs[i].Index < swingHighs[j].Index })
	sort.Slice(swingLows, func(i, j int) bool { return swingLows[i].Index < swingLows[j].Index })

	// Analyze recent structure trend - use last 3 swings if available
	recentHighs := swingHighs
	if len(swingHighs) > 3 {
		recentHighs = swingHighs[len(swingHighs)-3:] // Last 3 highs
	}

	recentLows := swingLows
	if len(swingLows) > 3 {
		recentLows = swingLows[len(swingLows)-3:] // Last 3 lows
	}

	// Check for higher highs and higher lows (bullish structure)
	bullishStructure := true
	if len(recentHighs) > 1 {
		for i := 1; i < len(recentHighs); i++ {
			if recentHighs[i].Price <= recentHighs[i-1].Price {
				bullishStructure = false
				break
			}
		}
	}
	if len(recentLows) > 1 && bullishStructure {
		for i := 1; i < len(recentLows); i++ {
			if recentLows[i].Price <= recentLows[i-1].Price {
				bullishStructure = false
				break
			}
		}
	}

	if bullishStructure && len(recentHighs) > 1 && len(recentLows) > 1 {
		return models.DirectionBullish
	}

	// Check for lower highs and lower lows (bearish structure)
	bearishStructure := true
	if len(recentHighs) > 1 {
		for i := 1; i < len(recentHighs); i++ {
			if recentHighs[i].Price >= recentHighs[i-1].Price {
				bearishStructure = false
				break
			}
		}
	}
	if len(recentLows) > 1 && bearishStructure {
		for i := 1; i < len(recentLows); i++ {
			if recentLows[i].Price >= recentLows[i-1].Price {
				bearishStructure = false
				break
			}
		}
	}

	if bearishStructure && len(recentHighs) > 1 && len(recentLows) > 1 {
		return models.DirectionBearish
	}

	return models.DirectionRanged
}

// checkBearishStructureBreak checks for higher high breaks in bearish markets
func (s *Service) checkBearishStructureBreak(currentPrice float64, currentCandle models.Candle, swingHighs []models.SwingPoint) *StructureBreakEvent {
	if len(swingHighs) == 0 {
		return nil
	}

	// Find the most recent significant high (non-manipulated)
	var mostRecentHigh *models.SwingPoint
	for i := len(swingHighs) - 1; i >= 0; i-- {
		high := &swingHighs[i]
		// Additional validation: ensure this swing high represents genuine price action
		if s.isValidStructureLevel(high, currentCandle, len(swingHighs)) {
			mostRecentHigh = high
			break
		}
	}

	if mostRecentHigh == nil {
		return nil
	}

	breakThreshold := mostRecentHigh.Price * (1 + s.config.StructureChangeDetection.BreakSignificancePct/100)

	if currentPrice > breakThreshold {
		significance := (currentPrice - mostRecentHigh.Price) / mostRecentHigh.Price * 100

		// Additional validation: ensure the current candle also represents genuine break
		if !s.isValidBreakCandle(currentCandle) {
			s.logger.Debug().
				Float64("break_level", mostRecentHigh.Price).
				Float64("current_price", currentPrice).
				Msg("Structure break detected but current candle appears manipulated - ignoring")
			return nil
		}

		s.logger.Warn().
			Float64("break_level", mostRecentHigh.Price).
			Float64("current_price", currentPrice).
			Float64("threshold", breakThreshold).
			Float64("significance_pct", significance).
			Msg("🚨 BEARISH STRUCTURE BREAK DETECTED - Higher High Break")

		return &StructureBreakEvent{
			BreakType:             models.BreakTypeHigherHighBreak,
			PreviousDirection:     models.DirectionBearish,
			PotentialNewDirection: models.DirectionBullish,
			KeyLevel:              mostRecentHigh.Price,
			BreakPrice:            currentPrice,
			Significance:          significance,
			BreakCandle:           currentCandle,
			RequiresConfirmation:  true,
			DetectedAt:            time.Now(),
		}
	}

	return nil
}

// checkBullishStructureBreak checks for lower low breaks in bullish markets
func (s *Service) checkBullishStructureBreak(currentPrice float64, currentCandle models.Candle, swingLows []models.SwingPoint) *StructureBreakEvent {
	if len(swingLows) == 0 {
		return nil
	}

	// Find the most recent significant low (non-manipulated)
	var mostRecentLow *models.SwingPoint
	for i := len(swingLows) - 1; i >= 0; i-- {
		low := &swingLows[i]
		// Additional validation: ensure this swing low represents genuine price action
		if s.isValidStructureLevel(low, currentCandle, len(swingLows)) {
			mostRecentLow = low
			break
		}
	}

	if mostRecentLow == nil {
		return nil
	}

	breakThreshold := mostRecentLow.Price * (1 - s.config.StructureChangeDetection.BreakSignificancePct/100)

	if currentPrice < breakThreshold {
		significance := (mostRecentLow.Price - currentPrice) / mostRecentLow.Price * 100

		// Additional validation: ensure the current candle also represents genuine break
		if !s.isValidBreakCandle(currentCandle) {
			s.logger.Debug().
				Float64("break_level", mostRecentLow.Price).
				Float64("current_price", currentPrice).
				Msg("Structure break detected but current candle appears manipulated - ignoring")
			return nil
		}

		s.logger.Warn().
			Float64("break_level", mostRecentLow.Price).
			Float64("current_price", currentPrice).
			Float64("threshold", breakThreshold).
			Float64("significance_pct", significance).
			Msg("🚨 BULLISH STRUCTURE BREAK DETECTED - Lower Low Break")

		return &StructureBreakEvent{
			BreakType:             models.BreakTypeLowerLowBreak,
			PreviousDirection:     models.DirectionBullish,
			PotentialNewDirection: models.DirectionBearish,
			KeyLevel:              mostRecentLow.Price,
			BreakPrice:            currentPrice,
			Significance:          significance,
			BreakCandle:           currentCandle,
			RequiresConfirmation:  true,
			DetectedAt:            time.Now(),
		}
	}

	return nil
}

// isValidStructureLevel validates that a swing point represents genuine price action for structure analysis
func (s *Service) isValidStructureLevel(swingPoint *models.SwingPoint, currentCandle models.Candle, totalSwings int) bool {
	// 1. Index-based validation: Don't use very recent swings (could be developing)
	// Ensure swing is not from the very latest candles
	if swingPoint.Index >= (totalSwings - 2) {
		return false
	}

	// 2. Significance validation: Swing should be meaningful in price terms
	minSignificanceDistance := 0.005 // At least 0.5% from current price for significance
	priceDistance := math.Abs(swingPoint.Price-currentCandle.Close) / currentCandle.Close
	if priceDistance < minSignificanceDistance {
		return false
	}

	// 3. Price level validation: Avoid swing points that are too close to current price
	// This helps filter out noise and ensures we're looking at meaningful structure levels
	return true
}

// isValidBreakCandle validates that the current breaking candle represents genuine price movement
func (s *Service) isValidBreakCandle(candle models.Candle) bool {
	// 1. Body size validation: Break should have substantial body, not just wick
	bodySize := math.Abs(candle.Close - candle.Open)
	totalRange := candle.High - candle.Low

	if totalRange <= 0 {
		return false
	}

	bodyRatio := bodySize / totalRange
	minBodyRatio := 0.3 // At least 30% body (not just wick manipulation)

	if bodyRatio < minBodyRatio {
		s.logger.Debug().
			Float64("body_ratio", bodyRatio).
			Float64("min_required", minBodyRatio).
			Msg("Break candle has insufficient body ratio - likely manipulation")
		return false
	}

	// 2. Wick validation: Excessive wicks suggest manipulation
	wickRatio := candle.WickRatio()
	maxWickRatio := s.config.ManipulationWickThreshold // Use configured threshold

	if wickRatio > maxWickRatio {
		s.logger.Debug().
			Float64("wick_ratio", wickRatio).
			Float64("max_allowed", maxWickRatio).
			Msg("Break candle has excessive wick ratio - likely manipulation")
		return false
	}

	// 3. Close validation: Close should be in direction of break (not reversal wick)
	breakDirection := models.DirectionUnknown
	if candle.Close > candle.Open {
		breakDirection = models.DirectionBullish
	} else if candle.Close < candle.Open {
		breakDirection = models.DirectionBearish
	}

	// For structure breaks, we want the close to confirm the break direction
	if breakDirection == models.DirectionUnknown {
		return false // Doji candles are ambiguous for structure breaks
	}

	return true
}

// enterStructureTransition starts a structure transition period
func (s *Service) enterStructureTransition(symbol string, breakEvent *StructureBreakEvent) {
	s.structureMonitor.mutex.Lock()
	defer s.structureMonitor.mutex.Unlock()

	transition := &StructureTransition{
		Symbol:              symbol,
		BreakEvent:          *breakEvent,
		TransitionStartTime: time.Now(),
		CandlesSinceBreak:   0,
		ConfirmationPending: true,
		Confirmed:           false,
	}

	s.structureMonitor.symbolTransitions[symbol] = transition

	s.logger.Info().
		Str("symbol", symbol).
		Str("previous_direction", breakEvent.PreviousDirection).
		Str("potential_direction", breakEvent.PotentialNewDirection).
		Msg("🔄 ENTERED STRUCTURE TRANSITION")
}

// isInTransition checks if symbol is in structure transition
func (s *Service) isInTransition(symbol string) bool {
	s.structureMonitor.mutex.RLock()
	defer s.structureMonitor.mutex.RUnlock()

	transition, exists := s.structureMonitor.symbolTransitions[symbol]
	return exists && !transition.Confirmed
}

// getTransitionContext returns the current transition context
func (s *Service) getTransitionContext(symbol string) *StructureTransition {
	s.structureMonitor.mutex.RLock()
	defer s.structureMonitor.mutex.RUnlock()

	return s.structureMonitor.symbolTransitions[symbol]
}

// updateTransitionProgress updates transition progress
func (s *Service) updateTransitionProgress(symbol string) {
	s.structureMonitor.mutex.Lock()
	defer s.structureMonitor.mutex.Unlock()

	if transition, exists := s.structureMonitor.symbolTransitions[symbol]; exists {
		transition.CandlesSinceBreak++
	}
}

// exitTransitionMode confirms structure change and exits transition
func (s *Service) exitTransitionMode(symbol string, confirmedDirection string) {
	s.structureMonitor.mutex.Lock()
	defer s.structureMonitor.mutex.Unlock()

	if transition, exists := s.structureMonitor.symbolTransitions[symbol]; exists {
		transition.Confirmed = true
		transition.ConfirmationPending = false

		// Update the stored direction
		s.structureMonitor.symbolDirections[symbol] = confirmedDirection

		s.logger.Info().
			Str("symbol", symbol).
			Str("confirmed_direction", confirmedDirection).
			Int("confirmation_candles", transition.CandlesSinceBreak).
			Msg("✅ STRUCTURE CHANGE CONFIRMED")

		// Clean up after some time (keep for reference)
		go func() {
			time.Sleep(time.Hour) // Keep transition record for 1 hour
			s.structureMonitor.mutex.Lock()
			delete(s.structureMonitor.symbolTransitions, symbol)
			s.structureMonitor.mutex.Unlock()
		}()
	}
}

// runCascadeDetectionWithStructureAwareness enhanced cascade with structure detection
func (s *Service) runCascadeDetectionWithStructureAwareness(candles models.CandleSlice, symbol string) CascadeResult {
	// Step 1: Check for real-time structure breaks using historical data
	structureBreak := s.detectStructureBreakRealTime(candles, symbol)

	if structureBreak != nil {
		s.logger.Warn().
			Str("symbol", symbol).
			Str("break_type", structureBreak.BreakType).
			Str("previous_direction", structureBreak.PreviousDirection).
			Str("potential_direction", structureBreak.PotentialNewDirection).
			Float64("key_level", structureBreak.KeyLevel).
			Float64("break_price", structureBreak.BreakPrice).
			Float64("significance_pct", structureBreak.Significance).
			Msg("⚡ ENTERING STRUCTURE TRANSITION MODE")

		s.enterStructureTransition(symbol, structureBreak)

		return CascadeResult{
			Direction:                "transitioning",
			PreviousDirection:        structureBreak.PreviousDirection,
			PendingDirection:         structureBreak.PotentialNewDirection,
			TransitionMode:           true,
			StructureChangeConfirmed: false,
			Confidence:               0.3, // Low confidence during transition
			CascadeLevel:             0,
			Candles:                  candles,
		}
	}

	// Step 2: Check if we're in transition mode
	if s.isInTransition(symbol) {
		s.updateTransitionProgress(symbol)
		return s.handleTransitionMode(candles, symbol)
	}

	// Step 3: Run normal cascade detection
	result := s.runCascadeDetection(candles, symbol)

	// Store successful direction (but no Redis dependency)
	if result.Direction != models.DirectionRanged {
		s.structureMonitor.mutex.Lock()
		s.structureMonitor.symbolDirections[symbol] = result.Direction
		s.structureMonitor.mutex.Unlock()
	}

	return result
}

// handleTransitionMode handles cascade during transition periods
func (s *Service) handleTransitionMode(candles models.CandleSlice, symbol string) CascadeResult {
	transition := s.getTransitionContext(symbol)
	if transition == nil {
		return CascadeResult{Direction: models.DirectionRanged, Candles: candles}
	}

	// Require confirmation after specified candles
	if transition.CandlesSinceBreak >= s.config.StructureChangeDetection.ConfirmationCandles {
		// Run cascade with stricter requirements for confirmation
		result := s.runCascadeDetection(candles, symbol)

		if s.config.StructureChangeDetection.TransitionMode.RequireDoubleConfirmation && result.CascadeLevel < 2 {
			// Require at least 2 cascade levels during transition
			result.Direction = "transitioning"
			result.TransitionMode = true
		}

		if result.Direction == transition.BreakEvent.PotentialNewDirection {
			// Confirmation achieved!
			s.exitTransitionMode(symbol, result.Direction)
			result.StructureChangeConfirmed = true
			return result
		}
	}

	// Still in transition
	return CascadeResult{
		Direction:      "transitioning",
		TransitionMode: true,
		Confidence:     0.4,
		CascadeLevel:   0,
		Candles:        candles,
	}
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
