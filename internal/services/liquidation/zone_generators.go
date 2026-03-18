// Package liquidation implements zone generators for the Liquidation Zone Service.
package liquidation

import (
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/interfaces"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// Compile-time interface verification
var (
	_ interfaces.OTEZoneGenerator        = (*OTEZoneGeneratorImpl)(nil)
	_ interfaces.OrderBlockZoneGenerator = (*OrderBlockZoneGeneratorImpl)(nil)
	_ interfaces.FVGZoneGenerator        = (*FVGZoneGeneratorImpl)(nil)
	_ interfaces.CompositeZoneGenerator  = (*CompositeZoneGeneratorImpl)(nil)
)

// =============================================================================
// OTE Zone Generator Implementation
// =============================================================================

// OTEZoneGeneratorImpl generates OTE (Optimal Trade Entry) zones using Fib retracement.
type OTEZoneGeneratorImpl struct {
	fibLow  float64
	fibHigh float64
	logger  *logger.Logger
}

// NewOTEZoneGenerator creates a new OTE zone generator.
func NewOTEZoneGenerator(fibLow, fibHigh float64, log *logger.Logger) *OTEZoneGeneratorImpl {
	return &OTEZoneGeneratorImpl{
		fibLow:  fibLow,
		fibHigh: fibHigh,
		logger:  log,
	}
}

// GenerateZones generates OTE zones using Fib retracement (0.618-0.786).
func (g *OTEZoneGeneratorImpl) GenerateZones(candles models.CandleSlice, direction string, currentPrice float64) []models.LiquidationZone {
	swingCfg := models.SwingConfig{
		Lookback:                  5,
		FilterManipulation:        true,
		ManipulationWickThreshold: 0.65,
		ManipulationATRMultiplier: 3.0,
	}
	swingHighs, swingLows := core.FindSwingPoints(candles, swingCfg)

	if g.logger != nil {
		g.logger.Debug().
			Int("swing_highs", len(swingHighs)).
			Int("swing_lows", len(swingLows)).
			Str("direction", direction).
			Msg("📊 OTE Generator: Found swing points")
	}

	var zones []models.LiquidationZone

	switch direction {
	case models.DirectionBullish:
		zones = g.generateBullishOTEZones(swingHighs, swingLows, currentPrice)
	case models.DirectionBearish:
		zones = g.generateBearishOTEZones(swingHighs, swingLows, currentPrice)
	}

	return zones
}

func (g *OTEZoneGeneratorImpl) generateBullishOTEZones(swingHighs, swingLows []models.SwingPoint, currentPrice float64) []models.LiquidationZone {
	var zones []models.LiquidationZone

	for _, swingLow := range swingLows {
		var prevSwingHigh *models.SwingPoint
		for i := len(swingHighs) - 1; i >= 0; i-- {
			if swingHighs[i].Index < swingLow.Index {
				prevSwingHigh = &swingHighs[i]
				break
			}
		}

		if prevSwingHigh == nil {
			continue
		}

		priceRange := prevSwingHigh.Price - swingLow.Price
		if priceRange <= 0 {
			continue
		}

		zoneHigh := prevSwingHigh.Price - (priceRange * g.fibLow)
		zoneLow := prevSwingHigh.Price - (priceRange * g.fibHigh)

		if zoneLow > zoneHigh {
			zoneLow, zoneHigh = zoneHigh, zoneLow
		}

		zoneSizePercent := ((zoneHigh - zoneLow) / currentPrice) * 100

		if g.logger != nil {
			g.logger.Info().
				Float64("swing_high", prevSwingHigh.Price).
				Float64("swing_low", swingLow.Price).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Msg("📍 OTE SUPPORT zone")
		}

		zones = append(zones, models.LiquidationZone{
			Low:         zoneLow,
			High:        zoneHigh,
			ZoneType:    models.ZoneTypeSupport,
			SizePercent: zoneSizePercent,
			Origin:      models.ZoneOriginOTEFib,
			CreatedAt:   time.Now(),
		})
	}

	return zones
}

func (g *OTEZoneGeneratorImpl) generateBearishOTEZones(swingHighs, swingLows []models.SwingPoint, currentPrice float64) []models.LiquidationZone {
	var zones []models.LiquidationZone

	for _, swingHigh := range swingHighs {
		var prevSwingLow *models.SwingPoint
		for i := len(swingLows) - 1; i >= 0; i-- {
			if swingLows[i].Index < swingHigh.Index {
				prevSwingLow = &swingLows[i]
				break
			}
		}

		if prevSwingLow == nil {
			continue
		}

		priceRange := swingHigh.Price - prevSwingLow.Price
		if priceRange <= 0 {
			continue
		}

		zoneLow := prevSwingLow.Price + (priceRange * g.fibLow)
		zoneHigh := prevSwingLow.Price + (priceRange * g.fibHigh)

		if zoneLow > zoneHigh {
			zoneLow, zoneHigh = zoneHigh, zoneLow
		}

		zoneSizePercent := ((zoneHigh - zoneLow) / currentPrice) * 100

		if g.logger != nil {
			g.logger.Info().
				Float64("swing_low", prevSwingLow.Price).
				Float64("swing_high", swingHigh.Price).
				Float64("zone_low", zoneLow).
				Float64("zone_high", zoneHigh).
				Msg("📍 OTE RESISTANCE zone")
		}

		zones = append(zones, models.LiquidationZone{
			Low:         zoneLow,
			High:        zoneHigh,
			ZoneType:    models.ZoneTypeResistance,
			SizePercent: zoneSizePercent,
			Origin:      models.ZoneOriginOTEFib,
			CreatedAt:   time.Now(),
		})
	}

	return zones
}

// =============================================================================
// Order Block Zone Generator Implementation
// =============================================================================

// OrderBlockZoneGeneratorImpl generates Order Block zones on the HTF.
type OrderBlockZoneGeneratorImpl struct {
	minImpulsive      int
	maxLookback       int
	displacementMult  float64
	maxOppositeInMove int
	atrPeriod         int
	atrMultiplier     float64
	logger            *logger.Logger
}

// NewOrderBlockZoneGenerator creates a new Order Block zone generator.
func NewOrderBlockZoneGenerator(minImpulsive, maxLookback int, displacementMult float64, maxOppositeInMove, atrPeriod int, atrMultiplier float64, log *logger.Logger) *OrderBlockZoneGeneratorImpl {
	return &OrderBlockZoneGeneratorImpl{
		minImpulsive:      minImpulsive,
		maxLookback:       maxLookback,
		displacementMult:  displacementMult,
		maxOppositeInMove: maxOppositeInMove,
		atrPeriod:         atrPeriod,
		atrMultiplier:     atrMultiplier,
		logger:            log,
	}
}

// GenerateZones generates Order Block zones on the HTF.
func (g *OrderBlockZoneGeneratorImpl) GenerateZones(candles models.CandleSlice, direction string, currentPrice float64) []models.LiquidationZone {
	patternCfg := models.PatternConfig{
		OrderBlockEnabled:           true,
		OrderBlockMinImpulsive:      g.minImpulsive,
		OrderBlockMaxLookback:       g.maxLookback,
		OrderBlockDisplacementMult:  g.displacementMult,
		OrderBlockMaxOppositeInMove: g.maxOppositeInMove,
		OrderBlockATRPeriod:         g.atrPeriod,
		OrderBlockATRMultiplier:     g.atrMultiplier,
	}

	orderBlocks := core.DetectOrderBlocks(candles, direction, patternCfg)

	var zones []models.LiquidationZone

	for _, ob := range orderBlocks {
		zoneType := models.ZoneTypeSupport
		if direction == models.DirectionBearish {
			zoneType = models.ZoneTypeResistance
		}

		zoneSizePercent := ((ob.High - ob.Low) / currentPrice) * 100

		if g.logger != nil {
			g.logger.Info().
				Float64("ob_low", ob.Low).
				Float64("ob_high", ob.High).
				Float64("strength", ob.Strength).
				Int("age", ob.Age).
				Msg("📦 HTF ORDER BLOCK zone")
		}

		zones = append(zones, models.LiquidationZone{
			Low:         ob.Low,
			High:        ob.High,
			ZoneType:    zoneType,
			SizePercent: zoneSizePercent,
			Origin:      models.ZoneOriginHTFOrderBlock,
			CreatedAt:   time.Now(),
		})
	}

	return zones
}

// =============================================================================
// FVG Zone Generator Implementation
// =============================================================================

// FVGZoneGeneratorImpl generates Fair Value Gap zones on the HTF.
type FVGZoneGeneratorImpl struct {
	minGapATRPct float64
	logger       *logger.Logger
}

// NewFVGZoneGenerator creates a new FVG zone generator.
func NewFVGZoneGenerator(minGapATRPct float64, log *logger.Logger) *FVGZoneGeneratorImpl {
	return &FVGZoneGeneratorImpl{
		minGapATRPct: minGapATRPct,
		logger:       log,
	}
}

// GenerateZones generates Fair Value Gap zones on the HTF.
// Returns only the MOST RECENT valid FVG zone that leads to BOS.
func (g *FVGZoneGeneratorImpl) GenerateZones(candles models.CandleSlice, direction string, currentPrice float64) []models.LiquidationZone {
	fvgConfig := models.FVGConfig{
		MinGapATRPct:  g.minGapATRPct,
		ATRPeriod:     20,
		SwingLookback: 10,
	}

	fvgZones := core.FindFairValueGaps(candles, direction, fvgConfig)

	var zones []models.LiquidationZone

	// Find the MOST RECENT valid FVG (highest index) that leads to BOS
	var mostRecentFVG *models.FVGZone
	for i := len(fvgZones) - 1; i >= 0; i-- {
		fvg := &fvgZones[i]
		if direction == models.DirectionBullish && fvg.FVGType != models.DirectionBullish {
			continue
		}
		if direction == models.DirectionBearish && fvg.FVGType != models.DirectionBearish {
			continue
		}

		// BOS validation: FVG must lead to a Break of Structure
		if !core.ValidateBOSAfterZone(direction, fvg.SwingLow, fvg.SwingHigh, candles, fvg.FVGCandleIdx+1) {
			if g.logger != nil {
				g.logger.Debug().
					Int("fvg_candle_idx", fvg.FVGCandleIdx).
					Float64("fvg_high", fvg.GapTop).
					Float64("fvg_low", fvg.GapBottom).
					Float64("swing_low", fvg.SwingLow).
					Float64("swing_high", fvg.SwingHigh).
					Str("direction", direction).
					Msg("❌ FVG discarded: no BOS after FVG")
			}
			continue
		}

		mostRecentFVG = fvg
		break
	}

	if mostRecentFVG == nil {
		return zones
	}

	zoneType := models.ZoneTypeSupport
	if direction == models.DirectionBearish {
		zoneType = models.ZoneTypeResistance
	}

	zoneSizePercent := ((mostRecentFVG.GapTop - mostRecentFVG.GapBottom) / currentPrice) * 100

	if g.logger != nil {
		g.logger.Info().
			Float64("fvg_low", mostRecentFVG.GapBottom).
			Float64("fvg_high", mostRecentFVG.GapTop).
			Float64("gap_size", mostRecentFVG.GapSize).
			Str("fvg_type", mostRecentFVG.FVGType).
			Int("fvg_candle_idx", mostRecentFVG.FVGCandleIdx).
			Msg("🔥 MOST RECENT HTF FVG zone")
	}

	zones = append(zones, models.LiquidationZone{
		Low:         mostRecentFVG.GapBottom,
		High:        mostRecentFVG.GapTop,
		ZoneType:    zoneType,
		SizePercent: zoneSizePercent,
		Origin:      models.ZoneOriginHTFFVG,
		CreatedAt:   time.Now(),
	})

	return zones
}

// =============================================================================
// Composite Zone Generator Implementation
// =============================================================================

// CompositeZoneGeneratorImpl combines multiple zone generators.
type CompositeZoneGeneratorImpl struct {
	generators map[string]interfaces.ZoneGenerator
	logger     *logger.Logger
}

// NewCompositeZoneGenerator creates a new composite zone generator.
func NewCompositeZoneGenerator(log *logger.Logger) *CompositeZoneGeneratorImpl {
	return &CompositeZoneGeneratorImpl{
		generators: make(map[string]interfaces.ZoneGenerator),
		logger:     log,
	}
}

// AddGenerator adds a zone generator to the composite.
func (g *CompositeZoneGeneratorImpl) AddGenerator(name string, generator interfaces.ZoneGenerator) {
	g.generators[name] = generator
}

// GenerateAllZones generates zones from all enabled generators.
func (g *CompositeZoneGeneratorImpl) GenerateAllZones(candles models.CandleSlice, direction string, currentPrice float64) []models.LiquidationZone {
	var allZones []models.LiquidationZone

	for name, generator := range g.generators {
		zones := generator.GenerateZones(candles, direction, currentPrice)
		if g.logger != nil {
			g.logger.Debug().
				Str("generator", name).
				Int("zones_generated", len(zones)).
				Msg("Zone generator completed")
		}
		allZones = append(allZones, zones...)
	}

	return allZones
}
