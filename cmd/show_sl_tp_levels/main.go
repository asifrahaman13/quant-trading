package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/pkg/logger"
)

func main() {
	symbol := flag.String("symbol", "", "Symbol (e.g. BTCUSDT)")
	direction := flag.String("direction", "short", "long or short")
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	envPath := flag.String("env", "", "Path to .env file")
	entry := flag.Float64("entry", 0, "Entry price (0 = use ticker)")
	patternSL := flag.Float64("pattern-sl", 0, "Pattern SL level (0 = use last closed candle high/low)")
	exchangeName := flag.String("exchange", "coindcx", "Exchange to use (default: coindcx)")
	flag.Parse()

	if *symbol == "" {
		fmt.Println("❌ --symbol is required")
		os.Exit(1)
	}

	sym := strings.ToUpper(strings.TrimSpace(*symbol))
	dir := strings.ToLower(strings.TrimSpace(*direction))
	if dir != "long" && dir != "short" {
		fmt.Println("❌ --direction must be long or short")
		os.Exit(1)
	}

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

	// Load credentials for the specified exchange
	creds, err := config.LoadMultiExchangeCredentials(*envPath, []string{*exchangeName})
	if err != nil {
		fmt.Println("❌ Failed to load API credentials:", err)
		os.Exit(1)
	}

	log := logger.New(logger.Config{
		Name:    "show_sl_tp_levels",
		Level:   cfg.Logging.Level,
		Console: true,
	})

	// Create exchange registry and get the specified exchange
	registry, err := exchange.CreateExchangeRegistry(cfg, creds, log)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create exchange registry")
	}

	ex, ok := registry.Get(*exchangeName)
	if !ok {
		log.Fatal().Str("exchange", *exchangeName).Msg("Exchange not found in registry")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	api := ex.API

	// Fetch candles for ATR display (use adaptive ATR period if set; else 14)
	atrPeriod := cfg.RiskManagement.AdaptiveTPMultiplier.ATRPeriod
	if atrPeriod <= 0 {
		atrPeriod = 14
	}
	limit := atrPeriod + 5
	candles, err := api.GetKlines(ctx, sym, cfg.Strategy.SmartMoneyExecution.ExecutionTimeframe, limit)
	if err != nil || len(candles) < atrPeriod {
		fmt.Println("❌ Not enough candles:", err)
		os.Exit(1)
	}

	closed := candles[:len(candles)-1] // exclude forming
	if len(closed) < 1 {
		fmt.Println("❌ Not enough closed candles")
		os.Exit(1)
	}
	lastClosed := closed[len(closed)-1]

	entryPrice := *entry
	if entryPrice <= 0 {
		t, err := api.GetTicker(ctx, sym)
		if err == nil && t != nil && t.GetLastPrice() > 0 {
			entryPrice = t.GetLastPrice()
		} else {
			entryPrice = candles[len(candles)-1].Close
		}
	}

	patternSLPrice := *patternSL
	if patternSLPrice <= 0 {
		if dir == "long" {
			patternSLPrice = lastClosed.Low
		} else {
			patternSLPrice = lastClosed.High
		}
	}

	slBuffer := cfg.Strategy.SmartMoneyExecution.SLBufferPercent
	slPrice := 0.0
	slDistance := 0.0
	if dir == "long" {
		slPrice = patternSLPrice * (1.0 - slBuffer)
		slDistance = math.Abs(entryPrice - slPrice)
	} else {
		slPrice = patternSLPrice * (1.0 + slBuffer)
		slDistance = math.Abs(entryPrice - slPrice)
	}

	// Apply cap (matches service behavior: clamp vs skip depends on config)
	capPct := cfg.RiskManagement.AdaptiveTPMultiplier.MaxSLDistancePctCap
	if capPct > 0 && entryPrice > 0 {
		rawPct := (slDistance / entryPrice) * 100
		if rawPct > capPct {
			if cfg.RiskManagement.AdaptiveTPMultiplier.SkipIfSLExceedsCap {
				fmt.Println("⏭️ SKIPPING: SL distance exceeds cap (skip_if_sl_exceeds_cap=true)")
				os.Exit(0)
			}
			slDistance = entryPrice * (capPct / 100.0)
			if dir == "long" {
				slPrice = entryPrice - slDistance
			} else {
				slPrice = entryPrice + slDistance
			}
		}
	}

	// TP multiplier (adaptive table first; else fixed market multipliers)
	tpMult := cfg.RiskManagement.TPMultiplierBearish
	if dir == "long" {
		tpMult = cfg.RiskManagement.TPMultiplierBullish
	}
	tpSource := "fixed"

	if cfg.RiskManagement.AdaptiveTPMultiplier.Enabled && entryPrice > 0 {
		distPct := (slDistance / entryPrice) * 100
		tpMult = cfg.RiskManagement.AdaptiveTPMultiplier.DefaultMultiplier
		for _, b := range cfg.RiskManagement.AdaptiveTPMultiplier.Brackets {
			if distPct < b.MaxSLDistancePct {
				tpMult = b.TPMultiplier
				break
			}
		}
		tpSource = "adaptive"
	}

	tpPrice := 0.0
	if dir == "long" {
		tpPrice = entryPrice + (slDistance * tpMult)
	} else {
		tpPrice = entryPrice - (slDistance * tpMult)
	}

	atr := core.CalculateATRSingle(candles, atrPeriod)
	fmt.Println("============================================================")
	fmt.Printf("SL/TP levels — %s %s\n", sym, strings.ToUpper(dir))
	fmt.Println("============================================================")
	fmt.Printf("Timeframe: %s | ATR period: %d\n", cfg.Strategy.SmartMoneyExecution.ExecutionTimeframe, atrPeriod)
	fmt.Printf("Entry: %.6f\n", entryPrice)
	fmt.Printf("Pattern SL level: %.6f\n", patternSLPrice)
	fmt.Printf("SL buffer: %.4f%%\n", slBuffer*100)
	fmt.Printf("SL: %.6f | SL distance: %.6f | SL%%: %.4f%%\n", slPrice, slDistance, (slDistance/entryPrice)*100)
	fmt.Printf("ATR(range): %.6f | SL/ATR: %.4f\n", atr, func() float64 {
		if atr <= 0 {
			return 0
		}
		return slDistance / atr
	}())
	fmt.Printf("TP mult: %.4f (%s)\n", tpMult, tpSource)
	fmt.Printf("TP: %.6f\n", tpPrice)
}
