package execution

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/asifr/quant-trading/internal/core"
	"github.com/asifr/quant-trading/internal/logger"
	"github.com/asifr/quant-trading/internal/models"
)

// VPSLInput holds the input parameters for VP-based SL calculation.
type VPSLInput struct {
	Symbol        string
	Direction     string // "long" or "short"
	EntryPrice    float64
	EntryZoneHigh float64 // The zone price to match against HVNs (e.g., FVG top, OB edge)
	EntryZoneLow  float64
	PatternType   string  // "fvg", "order_block", "choch", "volume_rejection"
	BOSHigh       float64 // BOS high for VP range start
	BOSLow        float64 // BOS low for reference
	BOSTimestamp  int64   // Unix timestamp of the last BOS (for finding correct start candle)
}

// VPSLOutput holds the output of VP-based SL calculation.
type VPSLOutput struct {
	SL      float64                            // The calculated VP-based SL
	VPData  *models.ExecutionVolumeProfileData // VP data for Redis/frontend
	Valid   bool                               // Whether a valid VP SL was found
	Message string                             // Error/info message if not valid
}

// calculateVolumeProfileSL calculates SL based on Volume Profile HVN boundaries.
// Returns Valid=false if no suitable VP-based SL could be determined.
func (s *Service) calculateVolumeProfileSL(ctx context.Context, input VPSLInput, log *logger.Logger) VPSLOutput {
	result := VPSLOutput{Valid: false}

	// If VP SL is disabled, reject
	if !s.config.VPSLEnabled {
		result.Message = "VP SL disabled"
		log.Debug().Msg(result.Message)
		return result
	}

	// Calculate how many candles we need based on BOS timestamp
	candlesToFetch := 500
	if input.BOSTimestamp > 0 {
		timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
		timeSinceBOS := time.Since(time.Unix(input.BOSTimestamp, 0))
		candlesNeeded := int(timeSinceBOS/timeframeDuration) + 20
		if candlesNeeded > candlesToFetch {
			candlesToFetch = candlesNeeded
		}
		if candlesToFetch > 1500 {
			candlesToFetch = 1500
		}
	}

	// Fetch LTF candles for VP calculation
	candles, err := s.api.GetKlines(ctx, input.Symbol, s.config.LTFTimeframe, candlesToFetch, true)
	if err != nil {
		result.Message = "Failed to fetch candles for VP SL"
		log.Warn().Err(err).Msg(result.Message)
		return result
	}

	if len(candles) < 20 {
		result.Message = fmt.Sprintf("Insufficient candles for VP SL: %d", len(candles))
		log.Debug().Int("candles", len(candles)).Msg(result.Message)
		return result
	}

	// Find the candle range for VP calculation
	isLong := input.Direction == models.TradeSideLong || input.Direction == models.DirectionBullish

	startIdx := -1

	// First, try to find by BOS timestamp (most accurate)
	if input.BOSTimestamp > 0 {
		for i := range candles {
			if candles[i].Timestamp.Unix() == input.BOSTimestamp {
				startIdx = i
				log.Debug().Int("found_at_idx", i).Int64("bos_timestamp", input.BOSTimestamp).Msg("VP SL: found start by exact timestamp")
				break
			}
		}
		// If exact match not found, find the candle that contains the BOS timestamp
		if startIdx == -1 {
			timeframeDuration := s.parseTimeframeDuration(s.config.LTFTimeframe)
			for i := range candles {
				candleTime := candles[i].Timestamp.Unix()
				candleEndTime := candleTime + int64(timeframeDuration.Seconds())
				if input.BOSTimestamp >= candleTime && input.BOSTimestamp < candleEndTime {
					startIdx = i
					log.Debug().Int("found_at_idx", i).Int64("bos_timestamp", input.BOSTimestamp).Msg("VP SL: found start by time range")
					break
				}
			}
		}
	}

	// Fallback: find by BOS price if timestamp didn't work
	if startIdx == -1 {
		bosPrice := input.BOSHigh
		if isLong {
			bosPrice = input.BOSLow
		}
		for i := 0; i < len(candles); i++ {
			if candles[i].High >= bosPrice && candles[i].Low <= bosPrice {
				startIdx = i
				log.Debug().Int("found_at_idx", i).Float64("bos_price", bosPrice).Msg("VP SL: found start by price (fallback)")
				break
			}
			if !isLong && candles[i].High >= bosPrice {
				startIdx = i
				break
			}
			if isLong && candles[i].Low <= bosPrice {
				startIdx = i
				break
			}
		}
	}

	if startIdx == -1 {
		result.Message = "Could not find BOS candle for VP calculation"
		log.Warn().Int64("bos_timestamp", input.BOSTimestamp).Float64("bos_high", input.BOSHigh).Float64("bos_low", input.BOSLow).Msg(result.Message)
		return result
	}

	endIdx := len(candles) - 1
	if endIdx <= startIdx {
		result.Message = fmt.Sprintf("Invalid candle range for VP: start=%d, end=%d", startIdx, endIdx)
		log.Debug().Int("start", startIdx).Int("end", endIdx).Msg(result.Message)
		return result
	}

	log.Debug().
		Int("start_idx", startIdx).
		Int("end_idx", endIdx).
		Int("vp_candles", endIdx-startIdx+1).
		Int64("start_time", candles[startIdx].Timestamp.Unix()).
		Int64("end_time", candles[endIdx].Timestamp.Unix()).
		Msg("VP SL: candle range determined")

	// Calculate Volume Profile
	vpCandles := candles[startIdx : endIdx+1]
	vpConfig := core.VolumeProfileConfig{
		NumLevels:       s.config.VPSLNumLevels,
		HVNMinVolumePct: s.config.VPSLHVNMinVolumePct,
		MinNodeLevels:   s.config.VPSLMinNodeLevels,
	}

	vp := core.CalculateVolumeProfile(vpCandles, vpConfig)
	if vp == nil {
		result.Message = "Failed to calculate Volume Profile"
		log.Debug().Msg(result.Message)
		return result
	}

	// Build VP data for Redis storage (always, even if SL is invalid)
	// This ensures visualization shows the correct VP range
	vpData := &models.ExecutionVolumeProfileData{
		Symbol:        input.Symbol,
		Timeframe:     s.config.LTFTimeframe,
		StartIdx:      startIdx,
		EndIdx:        endIdx,
		StartTime:     candles[startIdx].Timestamp.Format(time.RFC3339),
		EndTime:       candles[endIdx].Timestamp.Format(time.RFC3339),
		BOSHigh:       input.BOSHigh,
		BOSLow:        input.BOSLow,
		POC:           vp.POC,
		VAH:           vp.VAH,
		VAL:           vp.VAL,
		TotalVolume:   vp.TotalVolume,
		EntryPrice:    input.EntryPrice,
		EntryZoneHigh: input.EntryZoneHigh,
		EntryZoneLow:  input.EntryZoneLow,
		Direction:     input.Direction,
		PatternType:   input.PatternType,
		Timestamp:     time.Now().Format(time.RFC3339),
	}

	// Convert HVNs to watchlist format
	vpData.HVNs = make([]models.WatchlistHVNData, len(vp.HVNs))
	for i, hvn := range vp.HVNs {
		vpData.HVNs[i] = models.WatchlistHVNData{
			Price:      hvn.Price,
			Low:        hvn.Low,
			High:       hvn.High,
			Volume:     hvn.Volume,
			VolumePct:  hvn.VolumePct,
			LevelCount: hvn.LevelCount,
		}
	}

	// Convert price levels for histogram display
	vpData.PriceLevels = make([]models.WatchlistVPPriceLevel, len(vp.PriceLevels))
	for i, level := range vp.PriceLevels {
		vpData.PriceLevels[i] = models.WatchlistVPPriceLevel{
			Price:     level.Price,
			Volume:    level.Volume,
			VolumePct: level.Volume / vp.TotalVolume,
			IsPOC:     level.Price == vp.POC,
			InVA:      level.Price >= vp.VAL && level.Price <= vp.VAH,
		}
	}

	// Always include VP data in result for visualization (even if SL is invalid)
	result.VPData = vpData

	// Save VP data to Redis for visualization (even if SL calculation fails)
	s.saveExecutionVPToRedis(context.Background(), input.Symbol, vpData, log)

	if len(vp.HVNs) == 0 {
		result.Message = "No HVNs found in Volume Profile"
		log.Debug().Msg(result.Message)
		return result
	}

	// Use the actual entry price to find the nearest HVN for SL placement
	// This ensures SL is placed just beyond the closest HVN to the entry
	entryZonePrice := input.EntryPrice

	// Calculate VP-based SL
	vpSLResult := core.CalculateVPBasedSL(entryZonePrice, input.Direction, s.config.VPSLBufferPct, vp)

	if !vpSLResult.Valid {
		result.Message = "No valid VP-based SL found (no HVN or VAH/VAL)"
		log.Warn().Msg(result.Message)
		return result
	}

	// Update VP data with SL calculation results
	vpData.EntryHVNIdx = vpSLResult.EntryHVNIdx
	vpData.SLHVNIdx = vpSLResult.SLHVNIdx
	vpData.CalculatedSL = vpSLResult.CalculatedSL
	vpData.SLSource = vpSLResult.SLSource

	// Save updated VP data with SL info
	s.saveExecutionVPToRedis(context.Background(), input.Symbol, vpData, log)

	log.Info().
		Float64("entry_price", input.EntryPrice).
		Float64("vp_sl", vpSLResult.CalculatedSL).
		Str("sl_source", vpSLResult.SLSource).
		Int("entry_hvn_idx", vpSLResult.EntryHVNIdx).
		Int("sl_hvn_idx", vpSLResult.SLHVNIdx).
		Int("total_hvns", len(vp.HVNs)).
		Float64("poc", vp.POC).
		Float64("vah", vp.VAH).
		Float64("val", vp.VAL).
		Msg("📊 VP-based SL calculated")

	result.SL = vpSLResult.CalculatedSL
	result.Valid = true
	return result
}

func (s *Service) selectTakeProfit(entry float64, slDistance float64, direction string, watchlist *models.WatchlistCacheData) (tp float64, source string) {
	if !s.config.UseWatchlistTP || watchlist == nil || watchlist.LiquidityTargets == nil {
		return 0, ""
	}

	minRR := s.config.MinRiskRewardRatio
	if slDistance <= 0 {
		return 0, ""
	}

	// Calculate max TP distance based on config:
	// Max TP = max(MaxTPMultiplier × SL distance, MaxTPRawPct % of entry)
	maxTPFromMultiplier := s.config.MaxTPMultiplier * slDistance
	maxTPFromRawPct := entry * (s.config.MaxTPRawPct / 100.0)
	maxTPDistance := math.Max(maxTPFromMultiplier, maxTPFromRawPct)

	if direction == models.TradeSideShort || direction == models.DirectionBearish {
		for _, target := range watchlist.LiquidityTargets.BuySideLiquidity {
			if target.Price >= entry {
				continue
			}
			tpDistance := entry - target.Price
			rr := tpDistance / slDistance
			if rr >= minRR {
				// Cap TP distance if it exceeds max
				if tpDistance > maxTPDistance {
					cappedTP := entry - maxTPDistance
					return cappedTP, fmt.Sprintf("liquidity_%s_capped", target.Type)
				}
				return target.Price, fmt.Sprintf("liquidity_%s", target.Type)
			}
		}
		return 0, ""
	}

	for _, target := range watchlist.LiquidityTargets.SellSideLiquidity {
		if target.Price <= entry {
			continue
		}
		tpDistance := target.Price - entry
		rr := tpDistance / slDistance
		if rr >= minRR {
			// Cap TP distance if it exceeds max
			if tpDistance > maxTPDistance {
				cappedTP := entry + maxTPDistance
				return cappedTP, fmt.Sprintf("liquidity_%s_capped", target.Type)
			}
			return target.Price, fmt.Sprintf("liquidity_%s", target.Type)
		}
	}
	return 0, ""
}

func computeRiskMetrics(entry, sl, tp float64) (slDistance, tpDistance, slDistancePct, tpDistancePct, riskReward float64) {
	slDistance = math.Abs(entry - sl)
	tpDistance = math.Abs(tp - entry)
	if entry > 0 {
		slDistancePct = (slDistance / entry) * 100
		tpDistancePct = (tpDistance / entry) * 100
	}
	if slDistance > 0 {
		riskReward = tpDistance / slDistance
	}
	return
}

// calculatePositionSize calculates position size based on account equity and risk management.
// This implements professional risk management: position size is determined by max risk per trade.
//
// Formula:
//   - Risk Amount = Account Equity × Max Risk Per Trade %
//   - Position Size (in base currency) = Risk Amount / (SL Distance % × Entry Price)
//   - Position Size (in USDT) = Position Size × Entry Price
//
// Example with 1% max risk:
//   - Account Equity: $10,000
//   - Max Risk: 1% = $100
//   - Entry: $50,000, SL: $49,000 (2% SL distance)
//   - Position Size = $100 / (0.02 × $50,000) = $100 / $1,000 = 0.1 BTC
//   - Position Value = 0.1 × $50,000 = $5,000 USDT
func (s *Service) calculatePositionSize(ctx context.Context, entry, slDistance float64, log *logger.Logger) (float64, error) {
	// Get account equity from cross margin details
	accountDetails, err := s.api.GetCrossMarginDetails(ctx)
	if err != nil {
		return 0, fmt.Errorf("failed to get account details: %w", err)
	}

	// Extract base account equity from the struct
	baseEquity := 0.0
	if accountDetails != nil {
		baseEquity = accountDetails.TotalAccountEquity
	}

	if baseEquity <= 0 {
		return 0, fmt.Errorf("invalid account equity: %.2f", baseEquity)
	}

	// Calculate unrealized PnL from open positions using live ticker prices
	// This matches how the frontend calculates total equity
	unrealizedPnL := 0.0
	positions, err := s.api.GetOpenPositions(ctx)
	if err != nil {
		log.Warn().Err(err).Msg("Failed to fetch open positions for PnL calculation, using base equity only")
	} else if len(positions) > 0 {
		// Fetch live ticker prices for accurate PnL calculation
		tickerPrices, tickerErr := s.api.GetAllTickers(ctx)
		if tickerErr != nil {
			log.Warn().Err(tickerErr).Msg("Failed to fetch ticker prices, using mark_price from positions")
		}

		for _, pos := range positions {
			if pos.ActivePos == 0 {
				continue
			}

			// Get symbol from pair (e.g., "B-ETHFI_USDT" -> "ETHFIUSDT")
			symbol := s.api.ConvertPairToSymbol(pos.Pair)

			// Get current price: prefer ticker price, fallback to mark_price
			currentPrice := 0.0
			if tickerPrices != nil {
				if price, ok := tickerPrices[symbol]; ok && price > 0 {
					currentPrice = price
				}
			}
			if currentPrice == 0 {
				currentPrice = pos.MarkPrice
			}

			if pos.AvgPrice > 0 && currentPrice > 0 {
				size := math.Abs(pos.ActivePos)
				var pnl float64
				if pos.ActivePos > 0 {
					pnl = (currentPrice - pos.AvgPrice) * size
				} else {
					pnl = (pos.AvgPrice - currentPrice) * size
				}
				unrealizedPnL += pnl

				log.Debug().
					Str("symbol", symbol).
					Float64("active_pos", pos.ActivePos).
					Float64("entry_price", pos.AvgPrice).
					Float64("current_price", currentPrice).
					Float64("pnl", pnl).
					Msg("Position PnL calculated")
			}
		}
	}

	// Total account equity = base equity + unrealized PnL
	accountEquity := baseEquity + unrealizedPnL

	log.Info().
		Float64("base_equity", baseEquity).
		Float64("unrealized_pnl", unrealizedPnL).
		Float64("total_equity", accountEquity).
		Msg("📊 Account equity calculated with unrealized PnL")

	// Get max risk percentage (default 1%)
	maxRiskPct := s.config.MaxRiskPerTradePct
	if maxRiskPct <= 0 {
		maxRiskPct = 1.0
	}

	// Calculate SL distance as percentage of entry price
	slDistancePct := (slDistance / entry) * 100.0

	// Position sizing formula:
	// - If SL distance <= maxRiskPct: Use full account equity
	// - If SL distance > maxRiskPct: Scale down proportionally
	//
	// Formula: Position Size (USDT) = Account Equity × min(1, maxRiskPct / slDistancePct)
	//
	// Examples (with maxRiskPct = 1%):
	// - SL 0.5% → scaleFactor = min(1, 1/0.5) = min(1, 2) = 1 → 100% of equity
	// - SL 1.0% → scaleFactor = min(1, 1/1.0) = min(1, 1) = 1 → 100% of equity
	// - SL 2.0% → scaleFactor = min(1, 1/2.0) = min(1, 0.5) = 0.5 → 50% of equity
	// - SL 5.0% → scaleFactor = min(1, 1/5.0) = min(1, 0.2) = 0.2 → 20% of equity

	scaleFactor := 1.0
	if slDistancePct > maxRiskPct {
		scaleFactor = maxRiskPct / slDistancePct
	}

	// Position size in USDT (before margin cap)
	positionSizeUSDT := accountEquity * scaleFactor

	// Cap position size to configured percentage of equity to leave room for fees and margin
	// This prevents "Insufficient funds" errors
	maxPositionPct := s.config.MaxPositionPct
	if maxPositionPct <= 0 {
		maxPositionPct = 0.95 // Default to 95%
	}
	maxPositionUSDT := accountEquity * maxPositionPct
	if positionSizeUSDT > maxPositionUSDT {
		log.Debug().
			Float64("original_position_usdt", positionSizeUSDT).
			Float64("max_position_usdt", maxPositionUSDT).
			Float64("max_position_pct", maxPositionPct*100).
			Msg("Position size capped to max position %")
		positionSizeUSDT = maxPositionUSDT
	}

	// Convert to base currency (e.g., BTC, ETH)
	positionSizeBase := positionSizeUSDT / entry

	log.Info().
		Float64("account_equity", accountEquity).
		Float64("max_risk_pct", maxRiskPct).
		Float64("sl_distance_pct", slDistancePct).
		Float64("scale_factor", scaleFactor).
		Float64("position_size_usdt", positionSizeUSDT).
		Float64("position_size_base", positionSizeBase).
		Float64("entry_price", entry).
		Msg("💰 Position size calculated (risk-based)")

	return positionSizeBase, nil
}
