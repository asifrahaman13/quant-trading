// Package direction implements Service A: Direction Determination Service.
package direction

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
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
	MaxWorkers                  int
}

// DirectionResult holds the result of direction analysis.
type DirectionResult struct {
	Direction              string
	FilteredHighs          []core.SwingPoint
	FilteredLows           []core.SwingPoint
	TiebreakerInconclusive bool
	Reason                 string
	CandlesAnalyzed        int
}

// CascadeResult holds the result of cascade direction detection.
type CascadeResult struct {
	Direction     string
	FilteredHighs []core.SwingPoint
	FilteredLows  []core.SwingPoint
	CascadeLevel  int
	ConfigUsed    []int
	Candles       core.CandleSlice
}

// Service is the Direction Determination Service (Service A).
type Service struct {
	config  DirectionConfig
	symbols []string
	redis   *repository.RedisRepository
	api     *exchange.CoinDCXAPI
	logger  *logger.Logger
}

// NewService creates a new Direction Service.
func NewService(cfg *config.Config, creds *config.APICredentials, log *logger.Logger) (*Service, error) {
	// Setup Redis
	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: cfg.Redis.KeyPrefix,
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}

	redis, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		return nil, fmt.Errorf("failed to create Redis repository: %w", err)
	}

	// Setup API
	api := exchange.NewCoinDCXAPI(
		creds.APIKey,
		creds.APISecret,
		cfg.Exchange.BaseURL,
		log,
		true, // useFutures
	)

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
		MaxWorkers:                  cfg.Redis.MaxWorkers,
	}

	log.Info().
		Str("timeframe", dirCfg.Timeframe).
		Int("symbols", len(cfg.Market.Symbols)).
		Int("direction_ttl", dirCfg.DirectionTTL).
		Int("interval", dirCfg.AnalysisIntervalSeconds).
		Msg("🚀 Direction Service (Service A) initialized")

	return &Service{
		config:  dirCfg,
		symbols: cfg.Market.Symbols,
		redis:   redis,
		api:     api,
		logger:  log,
	}, nil
}

// Close closes all connections.
func (s *Service) Close() error {
	return s.redis.Close()
}

// AnalyzeSymbol analyzes market direction for a single symbol.
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) (string, string, error) {
	log := s.logger.WithSymbol(symbol)

	// Calculate required candles
	maxCandles := s.getMaxCandlesRequired()
	minCandles := s.getMinCandlesRequired()

	// Fetch candle data
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, maxCandles)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch candles")
		return symbol, "error", err
	}

	if len(candles) < minCandles {
		log.Warn().
			Int("got", len(candles)).
			Int("need", minCandles).
			Msg("Insufficient data")
		return symbol, "error", fmt.Errorf("insufficient data: got %d, need %d", len(candles), minCandles)
	}

	// Run cascade detection
	cascadeResult := s.runCascadeDetection(candles, symbol)

	// Publish to Redis
	if err := s.publishDirection(ctx, symbol, cascadeResult); err != nil {
		log.Error().Err(err).Msg("Failed to publish direction")
		return symbol, cascadeResult.Direction, err
	}

	return symbol, cascadeResult.Direction, nil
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
func (s *Service) runCascadeDetection(candles core.CandleSlice, symbol string) CascadeResult {
	log := s.logger.WithSymbol(symbol)

	finalResult := CascadeResult{
		Direction:    "ranged",
		CascadeLevel: 0,
		// Always carry candles so published payload doesn't end up with
		// candles_analyzed=0 / last_candle=null if cascade configs are empty or all skipped.
		Candles: candles,
	}

	for idx, cascadeConfig := range s.config.DirectionCascade {
		if len(cascadeConfig) < 2 {
			continue
		}

		candlesRequired := cascadeConfig[0]
		lookback := cascadeConfig[1]

		// Check data availability
		if len(candles) < candlesRequired {
			log.Warn().
				Int("cascade", idx+1).
				Int("have", len(candles)).
				Int("need", candlesRequired).
				Msg("Insufficient data for cascade")
			continue
		}

		// Get subset of data for this cascade level
		cascadeCandles := candles.Tail(candlesRequired)

		// Check swing point availability
		swingCfg := core.SwingConfig{
			Lookback:                  lookback,
			FilterManipulation:        s.config.ManipulationFilterEnabled,
			ManipulationWickThreshold: s.config.ManipulationWickThreshold,
			ManipulationATRMultiplier: s.config.ManipulationATRMultiplier,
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
		msCfg := core.MarketStructureConfig{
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
			Int("candles", candlesRequired).
			Int("lookback", lookback).
			Str("direction", result.Direction).
			Msg("Cascade result")
		log.Info().Msgf("[%s] CASCADE #%d [%d, %d]: %s",
			symbol,
			idx+1,
			candlesRequired,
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

		// Filter swings based on direction
		filteredHighs, filteredLows := core.FilterSwingsByDirection(
			cascadeCandles,
			result.SwingHighs,
			result.SwingLows,
			result.Direction,
		)

		// Check if we found a clear direction
		if result.Direction == "bullish" || result.Direction == "bearish" {
			return CascadeResult{
				Direction:     result.Direction,
				FilteredHighs: filteredHighs,
				FilteredLows:  filteredLows,
				CascadeLevel:  idx + 1,
				ConfigUsed:    cascadeConfig,
				Candles:       cascadeCandles,
			}
		}

		// Store ranged result in case it's the last cascade
		if idx == len(s.config.DirectionCascade)-1 {
			finalResult = CascadeResult{
				Direction:     "ranged",
				FilteredHighs: filteredHighs,
				FilteredLows:  filteredLows,
				CascadeLevel:  idx + 1,
				ConfigUsed:    cascadeConfig,
				Candles:       cascadeCandles,
			}
		}
	}

	return finalResult
}

// publishDirection publishes direction data to Redis.
func (s *Service) publishDirection(ctx context.Context, symbol string, result CascadeResult) error {
	// Convert swing points to repository format
	filteredHighs := make([]repository.SwingPoint, len(result.FilteredHighs))
	for i, sp := range result.FilteredHighs {
		filteredHighs[i] = repository.SwingPoint{Index: sp.Index, Price: sp.Price}
	}

	filteredLows := make([]repository.SwingPoint, len(result.FilteredLows))
	for i, sp := range result.FilteredLows {
		filteredLows[i] = repository.SwingPoint{Index: sp.Index, Price: sp.Price}
	}

	// Build candle data for last candle
	var lastCandle *repository.CandleData
	if len(result.Candles) > 0 {
		last := result.Candles.Last()
		if last != nil {
			lastCandle = &repository.CandleData{
				Timestamp: last.Timestamp.Format(time.RFC3339),
				Open:      last.Open,
				High:      last.High,
				Low:       last.Low,
				Close:     last.Close,
				Volume:    last.Volume,
			}
		}
	}

	data := &repository.DirectionData{
		Symbol:          symbol,
		Direction:       result.Direction,
		Timestamp:       time.Now().Format(time.RFC3339),
		Timeframe:       s.config.Timeframe,
		CandlesAnalyzed: len(result.Candles),
		FilteredHighs:   filteredHighs,
		FilteredLows:    filteredLows,
		LastCandle:      lastCandle,
	}

	if err := s.redis.SetDirection(ctx, symbol, data, s.config.DirectionTTL); err != nil {
		return err
	}

	s.logger.Info().
		Str("symbol", symbol).
		Str("direction", result.Direction).
		Int("ttl", s.config.DirectionTTL).
		Msg("📤 Published direction")
	s.logger.WithSymbol(symbol).Info().Msgf("📤 [%s] Published: %s (TTL: %ds)",
		symbol,
		strings.ToUpper(result.Direction),
		s.config.DirectionTTL,
	)

	return nil
}

// RunAnalysisCycle runs one complete analysis cycle for all symbols.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	cycleID := time.Now().Unix()
	s.logger.Info().
		Int64("cycle_id", cycleID).
		Int("symbols", len(s.symbols)).
		Msg("🔄 Starting analysis cycle")

	startTime := time.Now()
	results := s.analyzeAllSymbols(ctx)
	cycleTime := time.Since(startTime)

	s.printCycleSummary(cycleID, cycleTime, results)
	return nil
}

// AnalysisResult holds the result of a symbol analysis.
type AnalysisResult struct {
	Symbol    string
	Direction string
	Error     error
}

// analyzeAllSymbols analyzes all symbols concurrently using a worker pool.
func (s *Service) analyzeAllSymbols(ctx context.Context) map[string][]string {
	results := map[string][]string{
		"bullish": {},
		"bearish": {},
		"ranged":  {},
		"error":   {},
	}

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
				_, direction, err := s.AnalyzeSymbol(ctx, symbol)
				resultsChan <- AnalysisResult{
					Symbol:    symbol,
					Direction: direction,
					Error:     err,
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

	// Collect results
	for result := range resultsChan {
		if result.Error != nil {
			results["error"] = append(results["error"], result.Symbol)
		} else if _, ok := results[result.Direction]; ok {
			results[result.Direction] = append(results[result.Direction], result.Symbol)
		} else {
			results["error"] = append(results["error"], result.Symbol)
		}
	}

	return results
}

// printCycleSummary prints a formatted summary of the analysis cycle.
func (s *Service) printCycleSummary(cycleID int64, cycleTime time.Duration, results map[string][]string) {
	s.logger.Info().Msg("")
	s.logger.Info().Msg("======================================================================")

	s.logger.Info().Msg("======================================================================")

	total := 0
	for _, symbols := range results {
		total += len(symbols)
	}
	s.logger.Info().Int("total", total).Msg("   Total")

	directionEmoji := map[string]string{
		"bullish": "🟢",
		"bearish": "🔴",
		"ranged":  "🟡",
		"error":   "❌",
	}

	for _, direction := range []string{"bullish", "bearish", "ranged", "error"} {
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
