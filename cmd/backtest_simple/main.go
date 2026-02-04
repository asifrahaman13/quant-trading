package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/services/direction"
	"github.com/asifr/go-scalping/internal/services/liquidation"
	"github.com/asifr/go-scalping/pkg/logger"
)

// NOTE: This is a lightweight “backtest-style” tool.
// It reuses the same Service A/B logic and checks whether patterns are detectable on recent candles.
// It does NOT simulate PnL candle-by-candle and does NOT place orders.
func main() {
	var symbols multiFlag
	candles4h := flag.Int("candles4h", 120, "Number of 4h candles for direction/zones")
	timeframeExec := flag.String("exec-tf", "15m", "Execution timeframe candles for pattern detection")
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	flag.Var(&symbols, "symbols", "Symbols to test (repeatable)")
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		candidate := filepath.Join(cwd, "configs", "service_c.yaml")
		if _, err := os.Stat(candidate); err == nil {
			cfgPath = candidate
		} else {
			cfgPath = config.FindConfigPath(cwd)
		}
	}
	cfg, err := config.Load(cfgPath)
	if err != nil {
		fmt.Println("❌ Failed to load config:", err)
		os.Exit(1)
	}

	creds, err := config.LoadAPICredentials(*envPath)
	if err != nil {
		fmt.Println("❌ Failed to load API credentials:", err)
		os.Exit(1)
	}

	// This tool is intended to run Service A/B analysis on 4h.
	cfg.Redis.AnalysisTimeframe = "4h"
	if *candles4h > 0 {
		// Make sure Service B uses the same max candles (it derives from cascade[0][0]).
		if len(cfg.Redis.DirectionDetectionCascade) > 0 && len(cfg.Redis.DirectionDetectionCascade[0]) > 0 {
			cfg.Redis.DirectionDetectionCascade[0][0] = *candles4h
		} else {
			// Fallback: a single cascade entry
			cfg.Redis.DirectionDetectionCascade = [][]int{{*candles4h, 5}}
		}
	}

	log := logger.New(logger.Config{
		Name:    "backtest_simple",
		Level:   cfg.Logging.Level,
		Console: true,
	})

	api := exchange.NewCoinDCXAPI(creds.APIKey, creds.APISecret, cfg.Exchange.BaseURL, log, true)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	toTest := []string(symbols)
	if len(toTest) == 0 {
		toTest = cfg.Market.Symbols
	}
	if len(toTest) == 0 {
		fmt.Println("⚠️ No symbols provided and config.market.symbols is empty")
		return
	}

	// Build pattern config from execution config
	smc := cfg.Strategy.SmartMoneyExecution
	pcfg := core.PatternConfig{
		SwingPointEnabled:               smc.SwingPointEnabled,
		StrongWickRatio:                 smc.StrongWickRatio,
		WickRespectCandles:              smc.WickRespectCandles,
		WickRespectRatio:                smc.WickRespectRatio,
		WickRespectRatioAfter:           smc.WickRespectRatioAfter,
		WickRespectTolerance:            smc.WickRespectTolerance,
		ZoneBreakoutConfirmationEnabled: smc.ZoneBreakoutConfirmationEnabled,
		PatternDetectionLookback:        smc.PatternDetectionLookback,
		SwingPointConfirmationCandles:   smc.SwingPointConfirmationCandles,
		BreakoutCandleEnabled:           smc.BreakoutCandleEnabled,
		BreakoutCandleScanCandles:       smc.BreakoutCandleScanCandles,
		BreakoutCandleATRPeriod:         smc.BreakoutCandleATRPeriod,
		BreakoutCandleATRMultiplier:     smc.BreakoutCandleATRMultiplier,
		BreakoutCandleMinBodyRatio:      smc.BreakoutCandleMinBodyRatio,
		BreakoutCandleRespectCandles:    smc.BreakoutCandleRespectCandles,
		BreakoutBodyInvalidationPct:     smc.BreakoutBodyInvalidationPct,
		DisplacementEntryEnabled:        smc.DisplacementEntryEnabled,
		DisplacementLookbackCandles:     smc.DisplacementLookbackCandles,
		DisplacementMaxWickPct:          smc.DisplacementMaxWickPct,
		DisplacementATRPeriod:           smc.DisplacementATRPeriod,
		DisplacementATRMultiplier:       smc.DisplacementATRMultiplier,
		DisplacementRejectionPct:        smc.DisplacementRejectionPct,
		DisplacementSignalMinWickPct:    smc.DisplacementSignalMinWickPct,
		DisplacementZonePenetrationPct:  smc.DisplacementZonePenetrationPct,
	}

	// Minimal “reuse” of Service A/B by instantiating them (they will publish to redis too).
	dirSvc, _ := direction.NewService(cfg, creds, log)
	liqSvc, _ := liquidation.NewService(cfg, creds, log)
	if dirSvc != nil {
		defer dirSvc.Close()
	}
	if liqSvc != nil {
		defer liqSvc.Close()
	}

	fmt.Println("============================================================")
	fmt.Println("🚀 SIMPLE SMC BACKTEST TOOL (Go)")
	fmt.Println("============================================================")

	for _, s := range toTest {
		sym := strings.ToUpper(strings.TrimSpace(s))
		fmt.Println("------------------------------------------------------------")
		fmt.Println("📊", sym)

		// Step 1: direction (4h)
		dir := "unknown"
		if dirSvc != nil {
			_, d, err := dirSvc.AnalyzeSymbol(ctx, sym)
			if err == nil {
				dir = d
			}
		}

		// Step 2: zones (4h)
		zones := []liquidation.LiquidationZone{}
		if liqSvc != nil {
			res := liqSvc.AnalyzeSymbol(ctx, sym)
			if res.Success {
				dir = res.Direction
				zones = res.Zones
			}
		}

		fmt.Println("Direction:", strings.ToUpper(dir))
		fmt.Println("Zones:", len(zones))

		// Step 3: pattern detection on recent execution candles
		execCandles, err := api.GetKlines(ctx, sym, *timeframeExec, max(50, smc.CandlesRequired))
		if err != nil || len(execCandles) < 10 {
			fmt.Println("❌ Could not fetch exec candles:", err)
			continue
		}

		found := false
		for i, z := range zones {
			patternBias := dir
			if dir == "ranged" {
				if z.ZoneType == "support" || z.ZoneType == "demand" {
					patternBias = "bullish"
				} else if z.ZoneType == "resistance" || z.ZoneType == "supply" {
					patternBias = "bearish"
				} else {
					continue
				}
			}

			var p *core.PatternResult
			if pcfg.BreakoutCandleEnabled && p == nil {
				p = core.DetectBreakoutCandlePattern(execCandles, patternBias, z.Low, z.High, pcfg)
			}
			if pcfg.SwingPointEnabled && p == nil {
				p = core.DetectSwingPointPattern(execCandles, patternBias, z.Low, z.High, pcfg)
			}
			if pcfg.DisplacementEntryEnabled && p == nil {
				p = core.DetectDisplacementEntry(execCandles, patternBias, z.Low, z.High, pcfg)
			}

			if p != nil {
				fmt.Printf("✅ Pattern in zone #%d (%s): %s %s\n", i+1, z.ZoneType, p.PatternType, p.Direction)
				found = true
				break
			}
		}

		if !found {
			fmt.Println("No pattern detected now.")
		}
	}
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint([]string(*m)) }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}
