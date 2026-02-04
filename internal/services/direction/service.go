// Package direction implements Service A: Direction Determination Service.
package direction

import (
	"context"
	"fmt"
	"math"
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
	StructureChangeDetection    config.StructureChangeConfig
}

// StructureBreakEvent represents a detected structure break
type StructureBreakEvent struct {
	BreakType               string    `json:"break_type"`               // "higher_high_break", "lower_low_break"
	PreviousDirection       string    `json:"previous_direction"`
	PotentialNewDirection   string    `json:"potential_new_direction"`
	KeyLevel               float64    `json:"key_level"`
	BreakPrice             float64    `json:"break_price"`
	Significance           float64    `json:"significance"`              // Percentage break beyond key level
	BreakCandle            core.Candle `json:"break_candle"`
	RequiresConfirmation   bool      `json:"requires_confirmation"`
	DetectedAt             time.Time `json:"detected_at"`
}

// StructureTransition represents an ongoing structure transition
type StructureTransition struct {
	Symbol                string               `json:"symbol"`
	BreakEvent           StructureBreakEvent   `json:"break_event"`
	TransitionStartTime  time.Time            `json:"transition_start_time"`
	CandlesSinceBreak    int                  `json:"candles_since_break"`
	ConfirmationPending  bool                 `json:"confirmation_pending"`
	Confirmed            bool                 `json:"confirmed"`
}

// StructureMonitor tracks structure changes for symbols
type StructureMonitor struct {
	mutex              sync.RWMutex
	symbolDirections   map[string]string              // symbol -> last direction
	symbolTransitions  map[string]*StructureTransition // symbol -> active transition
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
	Direction                string
	FilteredHighs            []core.SwingPoint
	FilteredLows             []core.SwingPoint
	CascadeLevel             int
	ConfigUsed               []int
	Candles                  core.CandleSlice
	Confidence               float64
	// Structure change context
	PreviousDirection        string
	PendingDirection         string
	TransitionMode           bool
	StructureChangeConfirmed bool
}

// Service is the Direction Determination Service (Service A).
type Service struct {
	config          DirectionConfig
	symbols         []string
	redis           *repository.RedisRepository
	api             *exchange.CoinDCXAPI
	logger          *logger.Logger
	structureMonitor *StructureMonitor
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
		StructureChangeDetection:    cfg.Redis.StructureChangeDetection,
	}

	log.Info().
		Str("timeframe", dirCfg.Timeframe).
		Int("symbols", len(cfg.Market.Symbols)).
		Int("direction_ttl", dirCfg.DirectionTTL).
		Int("interval", dirCfg.AnalysisIntervalSeconds).
		Bool("structure_detection_enabled", dirCfg.StructureChangeDetection.Enabled).
		Int("structure_lookback", dirCfg.StructureChangeDetection.SignificantSwingLookback).
		Float64("break_significance_pct", dirCfg.StructureChangeDetection.BreakSignificancePct).
		Bool("transition_mode_enabled", dirCfg.StructureChangeDetection.TransitionMode.Enabled).
		Msg("🚀 Direction Service (Service A) initialized")

	return &Service{
		config:  dirCfg,
		symbols: cfg.Market.Symbols,
		redis:   redis,
		api:     api,
		logger:  log,
		structureMonitor: &StructureMonitor{
			symbolDirections:  make(map[string]string),
			symbolTransitions: make(map[string]*StructureTransition),
		},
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
	cascadeResult := s.runCascadeDetectionWithStructureAwareness(candles, symbol)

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

// detectStructureBreakRealTime detects real-time structure breaks
func (s *Service) detectStructureBreakRealTime(candles core.CandleSlice, symbol string) *StructureBreakEvent {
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
	swingCfg := core.SwingConfig{
		Lookback:                  5,
		FilterManipulation:        s.config.ManipulationFilterEnabled,
		ManipulationWickThreshold: s.config.ManipulationWickThreshold,
		ManipulationATRMultiplier: s.config.ManipulationATRMultiplier,
	}
	
	swingHighs, swingLows := core.FindSwingPoints(analysisCandles, swingCfg)
	if len(swingHighs) < 2 || len(swingLows) < 2 {
		return nil // Need at least 2 of each to determine structure
	}

	// Determine previous structure from swing analysis
	previousStructure := s.analyzeHistoricalStructure(swingHighs, swingLows)
	if previousStructure == "ranged" {
		return nil // No clear previous structure to break from
	}

	// Check for bearish to bullish structure break
	if previousStructure == "bearish" {
		return s.checkBearishStructureBreak(currentPrice, currentCandle, swingHighs)
	}

	// Check for bullish to bearish structure break
	if previousStructure == "bullish" {
		return s.checkBullishStructureBreak(currentPrice, currentCandle, swingLows)
	}

	return nil
}

// analyzeHistoricalStructure determines the market structure from swing point analysis
func (s *Service) analyzeHistoricalStructure(swingHighs, swingLows []core.SwingPoint) string {
	if len(swingHighs) < 2 || len(swingLows) < 2 {
		return "ranged"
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
		return "bullish"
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
		return "bearish"
	}

	return "ranged"
}

// checkBearishStructureBreak checks for higher high breaks in bearish markets
func (s *Service) checkBearishStructureBreak(currentPrice float64, currentCandle core.Candle, swingHighs []core.SwingPoint) *StructureBreakEvent {
	if len(swingHighs) == 0 {
		return nil
	}

	// Find the most recent significant high (non-manipulated)
	var mostRecentHigh *core.SwingPoint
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
			BreakType:             "higher_high_break",
			PreviousDirection:     "bearish",
			PotentialNewDirection: "bullish",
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
func (s *Service) checkBullishStructureBreak(currentPrice float64, currentCandle core.Candle, swingLows []core.SwingPoint) *StructureBreakEvent {
	if len(swingLows) == 0 {
		return nil
	}

	// Find the most recent significant low (non-manipulated)
	var mostRecentLow *core.SwingPoint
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
			BreakType:             "lower_low_break",
			PreviousDirection:     "bullish",
			PotentialNewDirection: "bearish",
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
func (s *Service) isValidStructureLevel(swingPoint *core.SwingPoint, currentCandle core.Candle, totalSwings int) bool {
	// 1. Index-based validation: Don't use very recent swings (could be developing)
	// Ensure swing is not from the very latest candles
	if swingPoint.Index >= (totalSwings - 2) {
		return false
	}

	// 2. Significance validation: Swing should be meaningful in price terms
	minSignificanceDistance := 0.005 // At least 0.5% from current price for significance
	priceDistance := math.Abs(swingPoint.Price - currentCandle.Close) / currentCandle.Close
	if priceDistance < minSignificanceDistance {
		return false
	}

	// 3. Price level validation: Avoid swing points that are too close to current price
	// This helps filter out noise and ensures we're looking at meaningful structure levels
	return true
}

// isValidBreakCandle validates that the current breaking candle represents genuine price movement
func (s *Service) isValidBreakCandle(candle core.Candle) bool {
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
	breakDirection := "unknown"
	if candle.Close > candle.Open {
		breakDirection = "bullish"
	} else if candle.Close < candle.Open {
		breakDirection = "bearish"
	}
	
	// For structure breaks, we want the close to confirm the break direction
	if breakDirection == "unknown" {
		return false // Doji candles are ambiguous for structure breaks
	}

	return true
}

// enterStructureTransition starts a structure transition period
func (s *Service) enterStructureTransition(symbol string, breakEvent *StructureBreakEvent) {
	s.structureMonitor.mutex.Lock()
	defer s.structureMonitor.mutex.Unlock()

	transition := &StructureTransition{
		Symbol:               symbol,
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
func (s *Service) runCascadeDetectionWithStructureAwareness(candles core.CandleSlice, symbol string) CascadeResult {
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
	if result.Direction != "ranged" {
		s.structureMonitor.mutex.Lock()
		s.structureMonitor.symbolDirections[symbol] = result.Direction
		s.structureMonitor.mutex.Unlock()
	}
	
	return result
}

// handleTransitionMode handles cascade during transition periods
func (s *Service) handleTransitionMode(candles core.CandleSlice, symbol string) CascadeResult {
	transition := s.getTransitionContext(symbol)
	if transition == nil {
		return CascadeResult{Direction: "ranged", Candles: candles}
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
		Direction:       "transitioning",
		TransitionMode:  true,
		Confidence:      0.4,
		CascadeLevel:    0,
		Candles:         candles,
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
