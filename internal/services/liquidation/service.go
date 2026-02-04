// Package liquidation implements Service B: Liquidation Zone Service.
package liquidation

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

// LiquidationConfig holds configuration for liquidation zone analysis.
type LiquidationConfig struct {
	Timeframe                 string
	LiquidationTTL            int
	AnalysisIntervalSeconds   int
	SwingPointLookback        int
	MaxCandles                int
	FVGZonesEnabled           bool
	FVGATRMultiplier          float64
	FVGATRPeriod              int
	RangedMaxResistanceZones  int
	RangedMaxSupportZones     int
	ZoneTolerance             float64
	FibRetracementLow         float64
	FibRetracementHigh        float64
	ManipulationFilterEnabled bool
	ManipulationWickThreshold float64
	ManipulationATRMultiplier float64
	MaxWorkers                int
}

// LiquidationZone represents a POI zone with full metadata.
type LiquidationZone struct {
	Low             float64
	High            float64
	RawLow          float64
	RawHigh         float64
	ZoneType        string
	Direction       string
	Confidence      float64
	CandlesAnalyzed int
	LastPrice       float64
	SizePercent     float64
	OriginCandle    *repository.CandleData
}

// LiquidationResult holds the result of liquidation zone analysis.
type LiquidationResult struct {
	Symbol    string
	Direction string
	Zones     []LiquidationZone
	Success   bool
}

// Service is the Liquidation Zone Service (Service B).
type Service struct {
	config  LiquidationConfig
	symbols []string
	redis   *repository.RedisRepository
	api     *exchange.CoinDCXAPI
	logger  *logger.Logger
}

// NewService creates a new Liquidation Service.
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
		true,
	)

	// Get cascade config for lookback and max candles
	directionCascade := cfg.Redis.DirectionDetectionCascade
	swingPointLookback := 5
	maxCandles := 120
	if len(directionCascade) > 0 && len(directionCascade[0]) > 1 {
		maxCandles = directionCascade[0][0]
		swingPointLookback = directionCascade[0][1]
	}

	liqCfg := LiquidationConfig{
		Timeframe:                 cfg.Redis.AnalysisTimeframe,
		LiquidationTTL:            cfg.Redis.LiquidationTTL,
		AnalysisIntervalSeconds:   cfg.Redis.AnalysisIntervalSeconds,
		SwingPointLookback:        swingPointLookback,
		MaxCandles:                maxCandles,
		FVGZonesEnabled:           cfg.Strategy.SmartMoneyExecution.FVGZonesEnabled,
		FVGATRMultiplier:          cfg.Strategy.SmartMoneyExecution.FVGATRMultiplier,
		FVGATRPeriod:              cfg.Strategy.SmartMoneyExecution.FVGATRPeriod,
		RangedMaxResistanceZones:  cfg.Redis.RangedMaxResistanceZones,
		RangedMaxSupportZones:     cfg.Redis.RangedMaxSupportZones,
		ZoneTolerance:             cfg.Strategy.SmartMoneyLiquidation.ZoneTolerance,
		FibRetracementLow:         cfg.Strategy.SmartMoneyLiquidation.FibRetracementLow,
		FibRetracementHigh:        cfg.Strategy.SmartMoneyLiquidation.FibRetracementHigh,
		ManipulationFilterEnabled: cfg.Redis.ManipulationFilterEnabled,
		ManipulationWickThreshold: cfg.Redis.ManipulationWickThreshold,
		ManipulationATRMultiplier: cfg.Redis.ManipulationATRMultiplier,
		MaxWorkers:                cfg.Redis.MaxWorkers,
	}

	// Sanity: fib levels must be within (0,1) and low < high; otherwise fall back to defaults.
	if liqCfg.FibRetracementLow <= 0 || liqCfg.FibRetracementLow >= 1 ||
		liqCfg.FibRetracementHigh <= 0 || liqCfg.FibRetracementHigh >= 1 ||
		liqCfg.FibRetracementLow >= liqCfg.FibRetracementHigh {
		liqCfg.FibRetracementLow = 0.618
		liqCfg.FibRetracementHigh = 0.786
	}

	fvgStatus := "❌ disabled"
	if liqCfg.FVGZonesEnabled {
		fvgStatus = "✅ enabled"
	}

	log.Info().
		Str("timeframe", liqCfg.Timeframe).
		Int("symbols", len(cfg.Market.Symbols)).
		Int("liquidation_ttl", liqCfg.LiquidationTTL).
		Int("max_candles", liqCfg.MaxCandles).
		Str("fvg_zones", fvgStatus).
		Msg("🚀 Liquidation Service (Service B) initialized")

	return &Service{
		config:  liqCfg,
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

// getDirectionData gets direction data from Redis (Service A output).
func (s *Service) getDirectionData(ctx context.Context, symbol string) (*repository.DirectionData, error) {
	return s.redis.GetDirection(ctx, symbol)
}

// AnalyzeSymbol analyzes liquidation zones for a single symbol.
func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) LiquidationResult {
	log := s.logger.WithSymbol(symbol)

	// Get direction data from Service A
	directionData, err := s.getDirectionData(ctx, symbol)
	if err != nil || directionData == nil {
		return LiquidationResult{Symbol: symbol, Direction: "unknown", Success: false}
	}

	direction := directionData.Direction

	// Fetch candle data
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, s.config.MaxCandles)
	if err != nil || len(candles) < 5 {
		log.Warn().Msg("Insufficient candle data")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Exclude developing candle
	closedCandles := candles[:len(candles)-1]
	if len(closedCandles) < 5 {
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Find liquidation zones
	zones := s.findLiquidationZones(closedCandles, direction, directionData)

	if len(zones) == 0 {
		log.Debug().Msg("No liquidation zones found")
		return LiquidationResult{Symbol: symbol, Direction: direction, Success: false}
	}

	// Publish to Redis
	if err := s.publishLiquidationData(ctx, symbol, directionData, zones); err != nil {
		log.Error().Err(err).Msg("Failed to publish liquidation data")
		return LiquidationResult{Symbol: symbol, Direction: direction, Zones: zones, Success: false}
	}

	return LiquidationResult{Symbol: symbol, Direction: direction, Zones: zones, Success: true}
}

// findLiquidationZones finds all liquidation zones for a symbol.
func (s *Service) findLiquidationZones(
	candles core.CandleSlice,
	direction string,
	directionData *repository.DirectionData,
) []LiquidationZone {
	if len(candles) < 10 {
		return nil
	}

	// Convert filtered swings from direction data
	swingHighs := make([]core.SwingPoint, len(directionData.FilteredHighs))
	for i, h := range directionData.FilteredHighs {
		swingHighs[i] = core.SwingPoint{Index: h.Index, Price: h.Price}
	}
	swingLows := make([]core.SwingPoint, len(directionData.FilteredLows))
	for i, l := range directionData.FilteredLows {
		swingLows[i] = core.SwingPoint{Index: l.Index, Price: l.Price}
	}

	if len(swingHighs) == 0 || len(swingLows) == 0 {
		return nil
	}

	// Find raw POI zones based on direction
	var rawZones []rawPOIZone

	if direction == "ranged" {
		// For ranged markets, use swing-based zones
		poiZones := core.CreatePOIZonesFromSwings(
			candles, swingHighs, swingLows,
			s.config.RangedMaxResistanceZones,
			s.config.RangedMaxSupportZones,
			direction,
		)
		for _, pz := range poiZones {
			rawZones = append(rawZones, rawPOIZone{
				zoneLow:   pz.ZoneLow,
				zoneHigh:  pz.ZoneHigh,
				zoneType:  pz.ZoneType,
				poiCandle: pz.POICandle,
			})
		}
	} else {
		// For trending markets, use Fibonacci retracement zones (0.618 - 0.786)
		// based on swing low->next swing high (bullish) or swing high->next swing low (bearish).
		rawZones = append(rawZones, buildFibonacciRetracementPOIZones(
			candles,
			swingHighs,
			swingLows,
			direction,
			s.config.FibRetracementLow,
			s.config.FibRetracementHigh,
		)...)

		// Add FVG zones if enabled
		if s.config.FVGZonesEnabled {
			fvgCfg := core.FVGConfig{
				ATRMultiplier: s.config.FVGATRMultiplier,
				ATRPeriod:     s.config.FVGATRPeriod,
			}
			fvgZones := core.FindFairValueGaps(candles, direction, fvgCfg)
			relevantFVG := core.FilterFVGByDirection(fvgZones, direction)

			for _, fz := range relevantFVG {
				rawZones = append(rawZones, rawPOIZone{
					zoneLow:  fz.GapBottom,
					zoneHigh: fz.GapTop,
					zoneType: fz.ZoneType,
				})
			}
		}
	}

	// Build liquidation zones
	lastPrice := candles[len(candles)-1].Close
	var zones []LiquidationZone

	for _, rz := range rawZones {
		zone := s.buildLiquidationZone(rz, direction, len(candles), lastPrice)
		if zone != nil {
			zones = append(zones, *zone)
		}
	}

	return zones
}

type rawPOIZone struct {
	zoneLow   float64
	zoneHigh  float64
	zoneType  string
	poiCandle *core.Candle
}

// buildFibonacciRetracementPOIZones builds fib retracement POI zones:
// - Bullish: for each swing low, take next swing high => retracement zone [0.618, 0.786] of the move.
// - Bearish: for each swing high, take next swing low => retracement zone [0.618, 0.786] of the move.
//
// Zone boundaries:
// - Bullish (support): [high - range*0.786, high - range*0.618]
// - Bearish (resistance): [low + range*0.618, low + range*0.786]
func buildFibonacciRetracementPOIZones(
	candles core.CandleSlice,
	swingHighs []core.SwingPoint,
	swingLows []core.SwingPoint,
	direction string,
	fibLow float64,
	fibHigh float64,
) []rawPOIZone {
	if direction != "bullish" && direction != "bearish" {
		return nil
	}

	// Ensure swings are processed chronologically.
	highs := make([]core.SwingPoint, len(swingHighs))
	copy(highs, swingHighs)
	lows := make([]core.SwingPoint, len(swingLows))
	copy(lows, swingLows)

	sort.Slice(highs, func(i, j int) bool { return highs[i].Index < highs[j].Index })
	sort.Slice(lows, func(i, j int) bool { return lows[i].Index < lows[j].Index })

	var zones []rawPOIZone

	if direction == "bullish" {
		hi := 0
		for _, lo := range lows {
			for hi < len(highs) && highs[hi].Index <= lo.Index {
				hi++
			}
			if hi >= len(highs) {
				break
			}
			h := highs[hi]

			// Range: swing low -> next swing high
			if h.Price <= lo.Price {
				continue
			}
			rng := h.Price - lo.Price
			zoneHigh := h.Price - (rng * fibLow)
			zoneLow := h.Price - (rng * fibHigh)
			if zoneHigh <= zoneLow {
				continue
			}

			var poi *core.Candle
			if h.Index >= 0 && h.Index < len(candles) {
				poi = &candles[h.Index]
			}

			zones = append(zones, rawPOIZone{
				zoneLow:   zoneLow,
				zoneHigh:  zoneHigh,
				zoneType:  "support",
				poiCandle: poi,
			})
		}
		return zones
	}

	// Bearish
	li := 0
	for _, h := range highs {
		for li < len(lows) && lows[li].Index <= h.Index {
			li++
		}
		if li >= len(lows) {
			break
		}
		lo := lows[li]

		// Range: swing high -> next swing low
		if h.Price <= lo.Price {
			continue
		}
		rng := h.Price - lo.Price
		zoneLow := lo.Price + (rng * fibLow)
		zoneHigh := lo.Price + (rng * fibHigh)
		if zoneHigh <= zoneLow {
			continue
		}

		var poi *core.Candle
		if lo.Index >= 0 && lo.Index < len(candles) {
			poi = &candles[lo.Index]
		}

		zones = append(zones, rawPOIZone{
			zoneLow:   zoneLow,
			zoneHigh:  zoneHigh,
			zoneType:  "resistance",
			poiCandle: poi,
		})
	}

	return zones
}

// buildLiquidationZone builds a LiquidationZone from raw POI zone data.
func (s *Service) buildLiquidationZone(
	raw rawPOIZone,
	direction string,
	candleCount int,
	lastPrice float64,
) *LiquidationZone {
	zoneLow := raw.zoneLow
	zoneHigh := raw.zoneHigh
	zoneType := raw.zoneType

	if zoneType == "" {
		if direction == "bullish" {
			zoneType = "support"
		} else {
			zoneType = "resistance"
		}
	}

	// Apply tolerance
	tolerance := s.config.ZoneTolerance
	zoneLowTolerated := zoneLow * (1 - tolerance)
	zoneHighTolerated := zoneHigh * (1 + tolerance)

	if zoneHighTolerated <= zoneLowTolerated {
		return nil
	}

	// Calculate zone size
	zoneSize := ((zoneHighTolerated - zoneLowTolerated) / ((zoneHighTolerated + zoneLowTolerated) / 2)) * 100
	// Match Python: round(zone_size, 4)
	zoneSize = math.Round(zoneSize*10000) / 10000

	// Build origin candle if available
	var originCandle *repository.CandleData
	if raw.poiCandle != nil {
		originCandle = &repository.CandleData{
			Timestamp: raw.poiCandle.Timestamp.Format(time.RFC3339),
			Open:      raw.poiCandle.Open,
			High:      raw.poiCandle.High,
			Low:       raw.poiCandle.Low,
			Close:     raw.poiCandle.Close,
			Volume:    raw.poiCandle.Volume,
		}
	}

	return &LiquidationZone{
		Low:             zoneLowTolerated,
		High:            zoneHighTolerated,
		RawLow:          zoneLow,
		RawHigh:         zoneHigh,
		ZoneType:        zoneType,
		Direction:       direction,
		Confidence:      0.8,
		CandlesAnalyzed: candleCount,
		LastPrice:       lastPrice,
		SizePercent:     zoneSize,
		OriginCandle:    originCandle,
	}
}

// publishLiquidationData publishes liquidation zone data to Redis.
func (s *Service) publishLiquidationData(
	ctx context.Context,
	symbol string,
	directionData *repository.DirectionData,
	zones []LiquidationZone,
) error {
	// Convert zones to format expected by Redis
	zonesData := make([]map[string]interface{}, len(zones))
	for i, z := range zones {
		zoneMap := map[string]interface{}{
			"low":              z.Low,
			"high":             z.High,
			"raw_low":          z.RawLow,
			"raw_high":         z.RawHigh,
			"type":             z.ZoneType,
			"size_percent":     z.SizePercent,
			"direction":        z.Direction,
			"confidence":       z.Confidence,
			"candles_analyzed": z.CandlesAnalyzed,
			"last_price":       z.LastPrice,
		}
		if z.OriginCandle != nil {
			zoneMap["origin_candle"] = z.OriginCandle
		}
		zonesData[i] = zoneMap
	}

	// Store the full direction data object like Python does
	directionDataMap := map[string]interface{}{
		"symbol":           directionData.Symbol,
		"direction":        directionData.Direction,
		"timestamp":        directionData.Timestamp,
		"timeframe":        directionData.Timeframe,
		"candles_analyzed": directionData.CandlesAnalyzed,
		"filtered_highs":   directionData.FilteredHighs,
		"filtered_lows":    directionData.FilteredLows,
	}
	if directionData.LastCandle != nil {
		directionDataMap["last_candle"] = directionData.LastCandle
	}

	liquidationData := &repository.LiquidationData{
		Symbol:    symbol,
		Direction: directionDataMap,
		// Match Python's datetime.now().isoformat() (no timezone, microsecond-ish)
		Timestamp:      time.Now().Format("2006-01-02T15:04:05.999999"),
		Timeframe:      s.config.Timeframe,
		POIZones:       zonesData,
		ServiceVersion: "B_v1.0",
	}

	if err := s.redis.SetLiquidation(ctx, symbol, liquidationData, s.config.LiquidationTTL); err != nil {
		return err
	}

	s.logger.Info().
		Str("symbol", symbol).
		Str("direction", directionData.Direction).
		Int("zones", len(zones)).
		Msg("📤 Published liquidation zones")
	s.logger.WithSymbol(symbol).Info().Msgf("📤 [%s] Published zones: %d (direction=%s, TTL: %ds)",
		symbol,
		len(zones),
		strings.ToUpper(directionData.Direction),
		s.config.LiquidationTTL,
	)
	for i, z := range zones {
		// This is intentionally human-readable (Python-like) for quick inspection.
		originTS := ""
		if z.OriginCandle != nil {
			originTS = z.OriginCandle.Timestamp
		}
		s.logger.WithSymbol(symbol).Info().Msgf(
			"   └─ ZONE #%d type=%s low=%.8f high=%.8f raw_low=%.8f raw_high=%.8f size_pct=%.4f origin_ts=%s",
			i+1,
			z.ZoneType,
			z.Low,
			z.High,
			z.RawLow,
			z.RawHigh,
			z.SizePercent,
			originTS,
		)
	}

	return nil
}

// RunAnalysisCycle runs one complete analysis cycle for all symbols.
func (s *Service) RunAnalysisCycle(ctx context.Context) error {
	s.logger.Info().
		Int("symbols", len(s.symbols)).
		Msg("🔄 Starting liquidation analysis cycle")

	startTime := time.Now()
	results := s.analyzeAllSymbols(ctx)
	cycleTime := time.Since(startTime)

	zonesPublished := 0
	for _, r := range results {
		if r.Success {
			zonesPublished++
		}
	}

	s.logger.Info().
		Str("duration", cycleTime.String()).
		Int("published", zonesPublished).
		Int("total", len(s.symbols)).
		Msg("✅ Cycle completed")

	return nil
}

// analyzeAllSymbols analyzes all symbols concurrently.
func (s *Service) analyzeAllSymbols(ctx context.Context) []LiquidationResult {
	maxWorkers := s.config.MaxWorkers
	jobs := make(chan string, len(s.symbols))
	resultsChan := make(chan LiquidationResult, len(s.symbols))

	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for symbol := range jobs {
				result := s.AnalyzeSymbol(ctx, symbol)
				resultsChan <- result
			}
		}()
	}

	for _, symbol := range s.symbols {
		jobs <- symbol
	}
	close(jobs)

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	var results []LiquidationResult
	for result := range resultsChan {
		results = append(results, result)
	}

	return results
}

// Run runs the liquidation service continuously.
func (s *Service) Run(ctx context.Context, intervalSeconds int) error {
	if intervalSeconds == 0 {
		intervalSeconds = s.config.AnalysisIntervalSeconds
	}

	s.logger.Info().Msg("🎯 Starting Liquidation Service (Service B)")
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
