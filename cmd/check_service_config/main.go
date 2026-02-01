package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/asifr/go-scalping/internal/config"
)

func main() {
	configPath := flag.String("config", "", "Path to service config YAML (merged with configs/shared.yaml if present)")
	flag.Parse()

	cfgPath := *configPath
	if cfgPath == "" {
		cwd, _ := os.Getwd()
		candidate := filepath.Join(cwd, "configs", "shared.yaml")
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

	fmt.Println("🎯 Smart Money Concept Services - Configuration")
	fmt.Println("================================================")
	fmt.Println("🔴 Redis:")
	fmt.Printf("  Host: %s\n", cfg.Redis.Host)
	fmt.Printf("  Port: %d\n", cfg.Redis.Port)
	fmt.Printf("  DB: %d\n", cfg.Redis.DB)
	fmt.Printf("  Key Prefix: %s\n", cfg.Redis.KeyPrefix)
	fmt.Printf("  Direction TTL: %ds\n", cfg.Redis.DirectionTTL)
	fmt.Printf("  Liquidation TTL: %ds\n", cfg.Redis.LiquidationTTL)
	fmt.Printf("  Analysis Interval (A/B): %ds\n", cfg.Redis.AnalysisIntervalSeconds)
	fmt.Printf("  Execution Interval (C): %ds\n", cfg.Redis.ExecutionIntervalSeconds)
	fmt.Printf("  Analysis Timeframe: %s\n", cfg.Redis.AnalysisTimeframe)
	fmt.Println()
	fmt.Println("📊 Market:")
	fmt.Printf("  Timeframe: %s\n", cfg.Market.Timeframe)
	fmt.Printf("  Leverage: %d\n", cfg.Market.Leverage)
	fmt.Printf("  Symbols: %d\n", len(cfg.Market.Symbols))
	if len(cfg.Market.Symbols) > 0 {
		sample := cfg.Market.Symbols
		if len(sample) > 5 {
			sample = sample[:5]
		}
		fmt.Printf("  Sample: %v\n", sample)
	}
	fmt.Println()
	fmt.Println("🧠 Execution (Service C):")
	smc := cfg.Strategy.SmartMoneyExecution
	fmt.Printf("  Enabled: %v\n", smc.Enabled)
	fmt.Printf("  Timeframe: %s\n", smc.ExecutionTimeframe)
	fmt.Printf("  Candles Required: %d\n", smc.CandlesRequired)
	fmt.Printf("  Swing: %v\n", smc.SwingPointEnabled)
	fmt.Printf("  Breakout: %v\n", smc.BreakoutCandleEnabled)
	fmt.Printf("  Displacement: %v\n", smc.DisplacementEntryEnabled)
	fmt.Println()
	fmt.Println("✅ Config loaded successfully:", cfgPath)
}

