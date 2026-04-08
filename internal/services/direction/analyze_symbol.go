package direction

import (
	"context"
	"fmt"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/models"
)

func (s *Service) AnalyzeSymbol(ctx context.Context, symbol string) (string, string, bool, string, float64, float64, float64, *models.DirectionCacheData, error) {
	log := s.logger.WithSymbol(symbol)

	tracer := otel.Tracer("direction-service")
	ctx, span := tracer.Start(ctx, "analyze.symbol",
		trace.WithAttributes(
			attribute.String("symbol", symbol),
			attribute.String("exchange", s.exchangeName),
			attribute.String("timeframe", s.config.Timeframe),
		),
	)
	defer span.End()

	candles, err := s.fetchCandlesWithTracing(ctx, tracer, symbol)
	if err != nil {
		log.Error().Err(err).Msg("Failed to fetch candles")
		span.RecordError(err)
		span.SetAttributes(attribute.String("error", "fetch_failed"))
		return symbol, "error", false, "", 0, 0, 0, nil, err
	}

	span.SetAttributes(attribute.Int("candles.fetched", len(candles)))
	if err := validateMinCandles(candles, 30); err != nil {
		log.Warn().Int("got", len(candles)).Int("need", 30).Msg("Insufficient data")
		span.SetAttributes(attribute.String("error", "insufficient_data"))
		return symbol, "error", false, "", 0, 0, 0, nil, err
	}

	structureResult := s.analyzeStructure(candles)
	hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing := extractCHOCHInfo(structureResult)

	span.SetAttributes(
		attribute.String("direction", structureResult.Direction),
		attribute.Bool("has_choch", hasCHOCH),
		attribute.String("choch_from", chochFrom),
		attribute.Int("bos_count", len(structureResult.BOSLevels)),
		attribute.Int("structure_events", len(structureResult.StructureEvents)),
	)

	log.Info().
		Str("direction", structureResult.Direction).
		Bool("has_choch", hasCHOCH).
		Str("choch_from", chochFrom).
		Int("bos_count", len(structureResult.BOSLevels)).
		Int("swing_highs", len(structureResult.SwingHighs)).
		Int("swing_lows", len(structureResult.SwingLows)).
		Msg("Market structure direction analysis complete")

	directionData := s.buildDirectionCacheData(symbol, candles, structureResult)
	return symbol, structureResult.Direction, hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing, directionData, nil
}

func (s *Service) fetchCandlesWithTracing(ctx context.Context, tracer trace.Tracer, symbol string) (models.CandleSlice, error) {
	_, apiSpan := tracer.Start(ctx, "api.get_klines",
		trace.WithAttributes(
			attribute.String("symbol", symbol),
			attribute.Int("max_candles", s.config.MaxCandles),
		),
	)
	candles, err := s.api.GetKlines(ctx, symbol, s.config.Timeframe, s.config.MaxCandles, true)
	apiSpan.End()
	return candles, err
}

func validateMinCandles(candles models.CandleSlice, min int) error {
	if len(candles) < min {
		return fmt.Errorf("insufficient data: got %d, need %d", len(candles), min)
	}
	return nil
}

func (s *Service) analyzeStructure(candles models.CandleSlice) models.MarketStructureResult {
	structureCfg := models.MarketStructureConfig{
		SwingLookback: s.config.SwingLookback,
		MinSwings:     2,
		MaxAgeCandles: 0,
	}
	return core.AnalyzeMarketStructure(candles, structureCfg)
}

func extractCHOCHInfo(structureResult models.MarketStructureResult) (hasCHOCH bool, chochFrom string, chochBrokenLevel, chochExtreme, chochPrevSwing float64) {
	hasCHOCH = structureResult.HasCHOCH
	chochFrom = structureResult.CHOCHFrom
	if hasCHOCH && structureResult.LatestEvent != nil {
		chochBrokenLevel = structureResult.LatestEvent.SwingPrice
		chochExtreme = structureResult.LatestEvent.BreakPrice
		if structureResult.LatestEvent.SwingType == models.SwingTypeHigh && len(structureResult.SwingHighs) > 1 {
			chochPrevSwing = structureResult.SwingHighs[len(structureResult.SwingHighs)-2].Price
		} else if structureResult.LatestEvent.SwingType == models.SwingTypeLow && len(structureResult.SwingLows) > 1 {
			chochPrevSwing = structureResult.SwingLows[len(structureResult.SwingLows)-2].Price
		}
	}
	return hasCHOCH, chochFrom, chochBrokenLevel, chochExtreme, chochPrevSwing
}
