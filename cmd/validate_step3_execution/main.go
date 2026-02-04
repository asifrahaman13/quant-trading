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
	"github.com/asifr/go-scalping/internal/repository"
	"github.com/asifr/go-scalping/pkg/logger"
)

// This is a SAFE validator: it does NOT place orders.
func main() {
	var symbols multiFlag
	maxSymbols := flag.Int("max", 5, "Max symbols to validate if none specified")
	timeframe := flag.String("timeframe", "5m", "Candle timeframe to scan for patterns")
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	flag.Var(&symbols, "symbol", "Symbol to validate (repeatable)")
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

	log := logger.New(logger.Config{
		Name:    "validate_step3_execution",
		Level:   cfg.Logging.Level,
		Console: true,
	})

	redisCfg := repository.RedisConfig{
		Host:      cfg.Redis.Host,
		Port:      cfg.Redis.Port,
		DB:        cfg.Redis.DB,
		KeyPrefix: cfg.Redis.KeyPrefix,
	}
	if cfg.Redis.Password != nil {
		redisCfg.Password = *cfg.Redis.Password
	}
	redisRepo, err := repository.NewRedisRepository(redisCfg, log)
	if err != nil {
		fmt.Println("❌ Failed to connect redis:", err)
		os.Exit(1)
	}
	defer redisRepo.Close()

	api := exchange.NewCoinDCXAPI(creds.APIKey, creds.APISecret, cfg.Exchange.BaseURL, log, true)

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	toValidate := []string(symbols)
	if len(toValidate) == 0 {
		actives, _ := redisRepo.GetActiveLiquidationSymbols(ctx)
		if len(actives) > *maxSymbols {
			actives = actives[:*maxSymbols]
		}
		toValidate = actives
	}
	if len(toValidate) == 0 {
		fmt.Println("❌ No symbols with liquidation zones found in Redis")
		os.Exit(0)
	}

	// Pattern config from config.yaml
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

	for _, sym := range toValidate {
		symbol := strings.ToUpper(sym)
		fmt.Println("============================================================")
		fmt.Println("🔍 Validating execution patterns for", symbol)
		fmt.Println("============================================================")

		zoneData, err := redisRepo.GetLiquidationFull(ctx, symbol)
		if err != nil || zoneData == nil || len(zoneData.LiquidationZones) == 0 {
			fmt.Println("❌ No zones")
			continue
		}
		marketStructure := zoneData.GetDirection()
		fmt.Println("Market:", marketStructure)

		candles, err := api.GetKlines(ctx, symbol, *timeframe, 25)
		if err != nil || len(candles) < 10 {
			fmt.Println("❌ Not enough candles:", err)
			continue
		}

		found := false
		for zi, z := range zoneData.LiquidationZones {
			poiLow := z.Low
			poiHigh := z.High
			zoneType := z.Type
			patternBias := marketStructure
			if marketStructure == "ranged" {
				if zoneType == "support" || zoneType == "demand" {
					patternBias = "bullish"
				} else if zoneType == "resistance" || zoneType == "supply" {
					patternBias = "bearish"
				} else {
					continue
				}
			}

			var p *core.PatternResult
			if pcfg.BreakoutCandleEnabled && p == nil {
				p = core.DetectBreakoutCandlePattern(candles, patternBias, poiLow, poiHigh, pcfg)
			}
			if pcfg.SwingPointEnabled && p == nil {
				p = core.DetectSwingPointPattern(candles, patternBias, poiLow, poiHigh, pcfg)
			}
			if pcfg.DisplacementEntryEnabled && p == nil {
				p = core.DetectDisplacementEntry(candles, patternBias, poiLow, poiHigh, pcfg)
			}

			if p != nil {
				fmt.Printf("✅ Pattern in zone #%d: %s %s\n", zi+1, p.PatternType, p.Direction)
				found = true
				break
			}
		}

		if !found {
			fmt.Println("❌ No pattern detected")
		}
	}
}

type multiFlag []string

func (m *multiFlag) String() string { return fmt.Sprint([]string(*m)) }
func (m *multiFlag) Set(v string) error {
	*m = append(*m, v)
	return nil
}
