// Package main provides a full end-to-end backtesting tool.
// It simulates the complete trading pipeline: Direction → Liquidation → Execution
// using the EXACT same logic as the live trading system.
//
// ALGORITHM OVERVIEW:
// ==================
//
// The backtest uses a SLIDING WINDOW approach to prevent look-ahead bias:
//
//  1. FETCH: Download N days of historical candles
//
//  2. ITERATE: For each candle i from minCandles to end:
//     - windowCandles = candles[0:i+1]  (only past data!)
//
//  3. SERVICE A - DIRECTION:
//     - Run cascade detection (120/5, 80/4, 50/3 configs)
//     - Find swing points with manipulation filtering
//     - Analyze market structure (HH/HL = bullish, LH/LL = bearish)
//     - Return: direction + filtered swing points
//
//  4. SERVICE B - LIQUIDATION ZONES:
//     - Use Fibonacci retracement (0.618-0.786) on swing range
//     - For bullish: zone is support (retracement from high)
//     - For bearish: zone is resistance (retracement from low)
//     - Check if current price is near zone
//
//  5. SERVICE C - PATTERN DETECTION:
//     - CHOCH: Detect Change of Character pattern
//     * Find swing points in recent candles
//     * Check for break of previous swing
//     * Validate age (max 5 candles old)
//     * Validate zone touch (if required)
//     - Order Block: Detect institutional order blocks
//     * Find strong momentum candles
//     * Validate strength and age
//
//  6. TRADE EXECUTION:
//     - Entry: Current close price
//     - SL: Protected swing from pattern (with buffer)
//     - TP: Entry + (SL distance × TP multiplier)
//
//  7. EXIT CHECK (each candle while trade active):
//     - Long: SL hit if Low ≤ SL, TP hit if High ≥ TP
//     - Short: SL hit if High ≥ SL, TP hit if Low ≤ TP
//     - SL checked FIRST (worst-case assumption)
//
// Usage:
//
//	go run ./cmd/backtest --symbol BTCUSDT --days 3
//	go run ./cmd/backtest --symbol ETHUSDT --days 7 --verbose
//	go run ./cmd/backtest --symbol BTCUSDT --days 14 --tp 2.5
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/asifr/go-scalping/internal/config"
	"github.com/asifr/go-scalping/internal/core"
	"github.com/asifr/go-scalping/internal/exchange"
	"github.com/asifr/go-scalping/internal/models"
	"github.com/asifr/go-scalping/pkg/logger"
)

// ============================================================================
// CONFIGURATION
// ============================================================================

// BacktestConfig mirrors the live system configuration
type BacktestConfig struct {
	// Data settings
	Symbol             string
	ExecutionTimeframe string // 5m - for CHOCH/pattern detection
	AnalysisTimeframe  string // 4h - for direction + liquidation zones
	Days               int

	// Direction Service (Service A) settings
	DirectionCascade            [][]int
	MinSwingsRequired           int
	SubsequenceThresholdPct     float64
	TiebreakerDeltaThresholdPct float64
	ManipulationFilterEnabled   bool
	ManipulationWickThreshold   float64
	ManipulationATRMultiplier   float64

	// Liquidation Service (Service B) settings
	MaxLiquidationZones int
	FibRetracementLow   float64
	FibRetracementHigh  float64

	// Execution Service (Service C) settings
	PatternConfig core.PatternConfig

	// Risk settings
	TPMultiplierBullish float64
	TPMultiplierBearish float64
	TPMultiplierRanged  float64
	SLBufferPercent     float64
	MaxSLPercent        float64 // Skip trades with SL > this %

	// Capital settings
	InitialCapital float64
	RiskPerTrade   float64 // % of capital to risk per trade
}

// LoadBacktestConfigFromFile loads configuration from the YAML config files
func LoadBacktestConfigFromFile() (BacktestConfig, []string, error) {
	// Use execution service config as base (it has all the pattern settings)
	cfg, err := config.Load("configs/service_execution.yaml")
	if err != nil {
		return BacktestConfig{}, nil, fmt.Errorf("failed to load config: %w", err)
	}

	// Build PatternConfig from execution settings
	execCfg := cfg.Strategy.SmartMoneyExecution
	patternCfg := core.PatternConfig{
		CHOCHEnabled:                     execCfg.CHOCHEnabled,
		CHOCHTimeframe:                   execCfg.CHOCHTimeframe,
		CHOCHCandles:                     execCfg.CHOCHCandles,
		CHOCHAnalysisCandles:             execCfg.CHOCHAnalysisCandles,
		CHOCHSwingLookback:               execCfg.CHOCHSwingLookback,
		CHOCHRequireLiquidationZoneTouch: execCfg.CHOCHRequireLiquidationZoneTouch,
		CHOCHMaxAgeCandles:               execCfg.CHOCHMaxAgeCandles,
		CHOCHConfirmationEnabled:         execCfg.CHOCHConfirmationEnabled,
		CHOCHConfirmationLookback:        execCfg.CHOCHConfirmationLookback,
		CHOCHConfirmationRequiredCount:   execCfg.CHOCHConfirmationRequiredCount,
		OrderBlockEnabled:                execCfg.OrderBlockEnabled,
		OrderBlockEntryLevelPct:          execCfg.OrderBlockEntryLevelPct,
		OrderBlockMinStrength:            execCfg.OrderBlockMinStrength,
		OrderBlockMinCandles:             execCfg.OrderBlockMinCandles,
		OrderBlockMaxAgeCandles:          execCfg.OrderBlockMaxAgeCandles,
		FVGEnabled:                       execCfg.FVGEnabled,
		FVGEntryLevelPct:                 execCfg.FVGEntryLevelPct,
		FVGSelectionStrategy:             execCfg.FVGSelectionStrategy,
		TouchAndGoEnabled:                execCfg.TouchAndGoEnabled,
		TouchAndGoLookback:               execCfg.TouchAndGoLookback,
		TouchAndGoMinWickPct:             execCfg.TouchAndGoMinWickPct,
		TouchAndGoRespectLookback:        execCfg.TouchAndGoRespectLookback,
		SLBufferPercent:                  execCfg.SLBufferPercent,
	}

	// Build liquidation invalidation config
	patternCfg.LiquidityInvalidation = core.LiquidityInvalidationConfig{
		Enabled:                 execCfg.LiquidityInvalidationEnabled,
		CloseBeyondEnabled:      execCfg.LiquidityCloseBeyondEnabled,
		SwingRetracementEnabled: execCfg.LiquiditySwingRetracementEnabled,
		SwingRetracementPct:     execCfg.LiquiditySwingRetracementPct,
	}

	backtestCfg := BacktestConfig{
		ExecutionTimeframe: execCfg.ExecutionTimeframe,  // 5m for patterns
		AnalysisTimeframe:  cfg.Redis.AnalysisTimeframe, // 4h for direction + zones
		Days:               3,                           // Default, can be overridden by CLI

		// Direction settings from Redis config
		DirectionCascade:            cfg.Redis.DirectionDetectionCascade,
		MinSwingsRequired:           cfg.Redis.MinSwingsRequired,
		SubsequenceThresholdPct:     cfg.Redis.SubsequenceThresholdPct,
		TiebreakerDeltaThresholdPct: cfg.Redis.TiebreakerDeltaThresholdPct,
		ManipulationFilterEnabled:   cfg.Redis.ManipulationFilterEnabled,
		ManipulationWickThreshold:   cfg.Redis.ManipulationWickThreshold,
		ManipulationATRMultiplier:   cfg.Redis.ManipulationATRMultiplier,

		// Liquidation settings
		FibRetracementLow:  cfg.Strategy.SmartMoneyLiquidation.FibRetracementLow,
		FibRetracementHigh: cfg.Strategy.SmartMoneyLiquidation.FibRetracementHigh,

		// Pattern config
		PatternConfig: patternCfg,

		// Risk settings from RiskManagement
		TPMultiplierBullish: cfg.RiskManagement.TPMultiplierBullish,
		TPMultiplierBearish: cfg.RiskManagement.TPMultiplierBearish,
		TPMultiplierRanged:  cfg.RiskManagement.TPMultiplierRanged,
		SLBufferPercent:     execCfg.SLBufferPercent,
		MaxSLPercent:        cfg.RiskManagement.AdaptiveTPMultiplier.MaxSLDistancePctCap,

		// Capital (defaults)
		InitialCapital: 10000,
		RiskPerTrade:   1.0,
	}

	// Apply defaults for any zero values
	if backtestCfg.ExecutionTimeframe == "" {
		backtestCfg.ExecutionTimeframe = "5m"
	}
	if backtestCfg.AnalysisTimeframe == "" {
		backtestCfg.AnalysisTimeframe = "4h"
	}
	if len(backtestCfg.DirectionCascade) == 0 {
		backtestCfg.DirectionCascade = [][]int{{120, 5}, {70, 5}, {50, 5}, {30, 5}}
	}
	if backtestCfg.TPMultiplierBullish == 0 {
		backtestCfg.TPMultiplierBullish = 4.0
	}
	if backtestCfg.TPMultiplierBearish == 0 {
		backtestCfg.TPMultiplierBearish = 4.0
	}
	if backtestCfg.TPMultiplierRanged == 0 {
		backtestCfg.TPMultiplierRanged = 4.0
	}
	if backtestCfg.MaxSLPercent == 0 {
		backtestCfg.MaxSLPercent = 7.0
	}
	if backtestCfg.FibRetracementLow == 0 {
		backtestCfg.FibRetracementLow = 0.618
	}
	if backtestCfg.FibRetracementHigh == 0 {
		backtestCfg.FibRetracementHigh = 0.786
	}

	return backtestCfg, cfg.Market.Symbols, nil
}

// DefaultBacktestConfig returns fallback configuration (used if config file fails)
func DefaultBacktestConfig() BacktestConfig {
	return BacktestConfig{
		ExecutionTimeframe: "5m",
		AnalysisTimeframe:  "4h",
		Days:               3,

		// Direction cascade
		DirectionCascade: [][]int{
			{120, 5},
			{70, 5},
			{50, 5},
			{30, 5},
		},
		MinSwingsRequired:           3,
		SubsequenceThresholdPct:     50.0,
		TiebreakerDeltaThresholdPct: 3.0,
		ManipulationFilterEnabled:   true,
		ManipulationWickThreshold:   0.65,
		ManipulationATRMultiplier:   3.0,

		// Liquidation settings
		MaxLiquidationZones: 3,
		FibRetracementLow:   0.618,
		FibRetracementHigh:  0.786,

		// Pattern config
		PatternConfig: core.DefaultPatternConfig(),

		// Risk settings - use 4.0 as per live config
		TPMultiplierBullish: 4.0,
		TPMultiplierBearish: 4.0,
		TPMultiplierRanged:  4.0,
		SLBufferPercent:     0.002,
		MaxSLPercent:        7.0,

		// Capital
		InitialCapital: 10000,
		RiskPerTrade:   1.0,
	}
}

// ============================================================================
// TRADE TRACKING
// ============================================================================

// Trade represents a simulated trade
type Trade struct {
	// Entry info
	EntryTime   time.Time
	EntryPrice  float64
	EntryCandle int
	Direction   string // "long" or "short"
	PatternType string

	// Risk levels
	StopLoss   float64
	TakeProfit float64

	// Zone info
	ZoneLow  float64
	ZoneHigh float64

	// Exit info
	ExitTime   time.Time
	ExitPrice  float64
	ExitCandle int
	ExitReason string // "stop_loss", "take_profit", "end_of_data"

	// Results
	Result     string // "win", "loss", "open"
	PnLPercent float64
	RMultiple  float64
}

// BacktestResult holds all results
type BacktestResult struct {
	Symbol        string
	Timeframe     string
	Period        string
	TotalCandles  int
	TotalTrades   int
	WinningTrades int
	LosingTrades  int
	WinRate       float64
	TotalPnL      float64
	ProfitFactor  float64
	MaxDrawdown   float64
	AverageWin    float64
	AverageLoss   float64
	AverageRR     float64
	Trades        []Trade
}

// ============================================================================
// DEFAULT SYMBOLS (fallback if config fails)
// ============================================================================

var defaultSymbols = []string{
	"BTCUSDT", "ETHUSDT", "BNBUSDT", "SOLUSDT", "XRPUSDT",
	"DOGEUSDT", "ADAUSDT", "AVAXUSDT", "DOTUSDT", "LINKUSDT",
}

// ============================================================================
// COMBINED RESULT (for multi-symbol)
// ============================================================================

// CombinedResult aggregates results across all symbols
type CombinedResult struct {
	Symbols       []string
	Period        string
	Timeframe     string
	TotalTrades   int
	WinningTrades int
	LosingTrades  int
	WinRate       float64
	TotalPnL      float64
	ProfitFactor  float64
	MaxDrawdown   float64
	AverageWin    float64
	AverageLoss   float64
	AverageRR     float64
	BySymbol      map[string]*BacktestResult
	AllTrades     []Trade
	Errors        int
	Duration      time.Duration
}

// SymbolResult holds result for a single symbol (used in parallel processing)
type SymbolResult struct {
	Symbol string
	Result *BacktestResult
	Error  error
}

// ============================================================================
// MAIN
// ============================================================================

func main() {
	// Parse flags
	symbol := flag.String("symbol", "BTCUSDT", "Trading symbol (ignored if --all)")
	symbols := flag.String("symbols", "", "Comma-separated list of symbols")
	all := flag.Bool("all", false, "Run backtest on all symbols from config")
	days := flag.Int("days", 3, "Number of days to backtest")
	analysisTimeframe := flag.String("analysis-tf", "", "Analysis timeframe for direction/zones (default: 4h from config)")
	execTimeframe := flag.String("exec-tf", "", "Execution timeframe for patterns/trades (default: 5m from config)")
	verbose := flag.Bool("verbose", false, "Show detailed output")
	workers := flag.Int("workers", 20, "Number of parallel workers for --all mode")
	flag.Parse()

	// Load configuration from YAML files
	cfg, configSymbols, err := LoadBacktestConfigFromFile()
	if err != nil {
		fmt.Printf("⚠️  Could not load config file, using defaults: %v\n", err)
		cfg = DefaultBacktestConfig()
		configSymbols = defaultSymbols
	} else {
		fmt.Println("✅ Loaded configuration from configs/")
	}

	// Override with CLI flags
	cfg.Days = *days
	if *analysisTimeframe != "" {
		cfg.AnalysisTimeframe = *analysisTimeframe
	}
	if *execTimeframe != "" {
		cfg.ExecutionTimeframe = *execTimeframe
	}

	// Determine which symbols to test
	var symbolList []string
	if *all {
		symbolList = configSymbols
		fmt.Printf("📋 Using %d symbols from config\n", len(symbolList))
	} else if *symbols != "" {
		symbolList = strings.Split(*symbols, ",")
		for i := range symbolList {
			symbolList[i] = strings.TrimSpace(symbolList[i])
		}
	} else {
		symbolList = []string{*symbol}
	}

	// Single symbol mode
	if len(symbolList) == 1 {
		cfg.Symbol = symbolList[0]
		printHeader(cfg)

		result, err := runBacktest(cfg, *verbose)
		if err != nil {
			fmt.Printf("❌ Backtest failed: %v\n", err)
			os.Exit(1)
		}

		printResults(result, *verbose)
		return
	}

	// Multi-symbol mode (parallel)
	runMultiSymbolBacktest(symbolList, cfg, *verbose, *workers)
}

func runMultiSymbolBacktest(symbols []string, baseCfg BacktestConfig, verbose bool, maxWorkers int) {
	printMultiHeader(symbols, baseCfg, maxWorkers)

	startTime := time.Now()

	combined := &CombinedResult{
		Symbols:   symbols,
		Period:    fmt.Sprintf("Last %d days", baseCfg.Days),
		Timeframe: fmt.Sprintf("%s (analysis) / %s (execution)", baseCfg.AnalysisTimeframe, baseCfg.ExecutionTimeframe),
		BySymbol:  make(map[string]*BacktestResult),
		AllTrades: []Trade{},
	}

	// Create channels for work distribution
	jobs := make(chan string, len(symbols))
	results := make(chan SymbolResult, len(symbols))

	// Start worker pool
	var wg sync.WaitGroup
	for w := 0; w < maxWorkers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for sym := range jobs {
				cfg := baseCfg
				cfg.Symbol = sym

				result, err := runBacktestQuiet(cfg, false, true)
				results <- SymbolResult{
					Symbol: sym,
					Result: result,
					Error:  err,
				}
			}
		}()
	}

	// Send all jobs
	for _, sym := range symbols {
		jobs <- sym
	}
	close(jobs)

	// Collect results in a separate goroutine
	go func() {
		wg.Wait()
		close(results)
	}()

	// Process results as they come in
	completed := 0
	var totalWins, totalLosses float64
	var mu sync.Mutex

	for res := range results {
		completed++

		mu.Lock()
		if res.Error != nil {
			combined.Errors++
			fmt.Printf("[%3d/%d] %-20s ❌ Error: %v\n", completed, len(symbols), res.Symbol, res.Error)
		} else {
			combined.BySymbol[res.Symbol] = res.Result
			combined.TotalTrades += res.Result.TotalTrades
			combined.WinningTrades += res.Result.WinningTrades
			combined.LosingTrades += res.Result.LosingTrades

			// Collect all trades
			for _, t := range res.Result.Trades {
				combined.AllTrades = append(combined.AllTrades, t)
				if t.PnLPercent > 0 {
					totalWins += t.PnLPercent
				} else {
					totalLosses += math.Abs(t.PnLPercent)
				}
			}

			// Print quick summary
			icon := "⬜"
			if res.Result.TotalTrades > 0 {
				if res.Result.WinRate >= 50 {
					icon = "✅"
				} else {
					icon = "❌"
				}
			}
			fmt.Printf("[%3d/%d] %-20s %s %2d trades, %5.1f%% win, %+7.2f%% P&L\n",
				completed, len(symbols), res.Symbol,
				icon, res.Result.TotalTrades, res.Result.WinRate, res.Result.TotalPnL)
		}
		mu.Unlock()
	}

	combined.Duration = time.Since(startTime)

	// Calculate combined stats
	if combined.TotalTrades > 0 {
		combined.WinRate = float64(combined.WinningTrades) / float64(combined.TotalTrades) * 100
		for _, t := range combined.AllTrades {
			combined.TotalPnL += t.PnLPercent
			combined.AverageRR += t.RMultiple
		}
		combined.AverageRR /= float64(combined.TotalTrades)

		if combined.WinningTrades > 0 {
			combined.AverageWin = totalWins / float64(combined.WinningTrades)
		}
		if combined.LosingTrades > 0 {
			combined.AverageLoss = totalLosses / float64(combined.LosingTrades)
		}
		if totalLosses > 0 {
			combined.ProfitFactor = totalWins / totalLosses
		}
	}

	printCombinedResults(combined, verbose)
}

func printMultiHeader(symbols []string, cfg BacktestConfig, workers int) {
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Println("           📊 MULTI-SYMBOL BACKTEST ENGINE (PARALLEL)              ")
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Printf("  Symbols:    %d total\n", len(symbols))
	fmt.Printf("  Workers:    %d parallel\n", workers)
	fmt.Printf("  Analysis:   %s (direction + zones)\n", cfg.AnalysisTimeframe)
	fmt.Printf("  Execution:  %s (patterns + trades)\n", cfg.ExecutionTimeframe)
	fmt.Printf("  Period:     Last %d days\n", cfg.Days)
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Println("  Pipeline:   Direction → Liquidation → Execution")
	fmt.Println("  Patterns:   CHOCH + Order Block")
	fmt.Printf("  TP:         %.1fx (bull) / %.1fx (bear) / %.1fx (range)\n", cfg.TPMultiplierBullish, cfg.TPMultiplierBearish, cfg.TPMultiplierRanged)
	fmt.Printf("  Max SL:     %.1f%%\n", cfg.MaxSLPercent)
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Println()
}

func printCombinedResults(result *CombinedResult, verbose bool) {
	fmt.Println()
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Println("                  📊 COMBINED BACKTEST RESULTS                     ")
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Printf("  Symbols:         %d tested (%d errors)\n", len(result.Symbols)-result.Errors, result.Errors)
	fmt.Printf("  Timeframe:       %s\n", result.Timeframe)
	fmt.Printf("  Period:          %s\n", result.Period)
	fmt.Printf("  Duration:        %s\n", result.Duration.Round(time.Millisecond))
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Printf("  Total Trades:    %d\n", result.TotalTrades)
	fmt.Printf("  ✅ Winning:      %d\n", result.WinningTrades)
	fmt.Printf("  ❌ Losing:       %d\n", result.LosingTrades)
	fmt.Printf("  Win Rate:        %.1f%%\n", result.WinRate)
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Printf("  Total P&L:       %+.2f%%\n", result.TotalPnL)
	fmt.Printf("  Profit Factor:   %.2f\n", result.ProfitFactor)
	fmt.Printf("  Avg Win:         %.2f%%\n", result.AverageWin)
	fmt.Printf("  Avg Loss:        %.2f%%\n", result.AverageLoss)
	fmt.Printf("  Avg R:R:         %.2f\n", result.AverageRR)
	fmt.Println("═══════════════════════════════════════════════════════════════════")

	// Per-symbol breakdown (top performers)
	if verbose && len(result.BySymbol) > 0 {
		fmt.Println()
		fmt.Println("───────────────────────────────────────────────────────────────────")
		fmt.Println("                      PER-SYMBOL BREAKDOWN                         ")
		fmt.Println("───────────────────────────────────────────────────────────────────")
		fmt.Printf("  %-20s %6s %6s %8s %10s\n", "SYMBOL", "TRADES", "WINS", "WIN%", "P&L%")
		fmt.Println("───────────────────────────────────────────────────────────────────")

		// Sort by P&L
		type symbolPnL struct {
			symbol string
			pnl    float64
		}
		var sorted []symbolPnL
		for sym, r := range result.BySymbol {
			sorted = append(sorted, symbolPnL{sym, r.TotalPnL})
		}
		// Sort descending by P&L
		for i := 0; i < len(sorted); i++ {
			for j := i + 1; j < len(sorted); j++ {
				if sorted[j].pnl > sorted[i].pnl {
					sorted[i], sorted[j] = sorted[j], sorted[i]
				}
			}
		}

		for _, sp := range sorted {
			r := result.BySymbol[sp.symbol]
			if r.TotalTrades == 0 {
				continue // Skip symbols with no trades
			}
			icon := "⬜"
			if r.TotalTrades > 0 {
				if r.WinRate >= 50 {
					icon = "✅"
				} else {
					icon = "❌"
				}
			}
			fmt.Printf("%s %-20s %6d %6d %7.1f%% %+9.2f%%\n",
				icon, sp.symbol, r.TotalTrades, r.WinningTrades, r.WinRate, r.TotalPnL)
		}
		fmt.Println("═══════════════════════════════════════════════════════════════════")
	}

	if result.TotalTrades == 0 {
		fmt.Println("\n⚠️  No trades were generated during this period.")
		fmt.Println("   Try: --days 7 or --days 14 for more data")
	}
}

// ============================================================================
// BACKTEST ENGINE
// ============================================================================

func runBacktest(cfg BacktestConfig, verbose bool) (*BacktestResult, error) {
	return runBacktestQuiet(cfg, verbose, false)
}

func runBacktestQuiet(cfg BacktestConfig, verbose bool, quiet bool) (*BacktestResult, error) {
	ctx := context.Background()

	// Create silent logger
	log := logger.New(logger.Config{
		Name:    "backtest",
		Level:   "error",
		Console: false,
	})

	// Create exchange API
	api := exchange.NewCoinDCXAPI("", "", "https://api.coindcx.com", log, true)

	// ========================================================================
	// FETCH MULTI-TIMEFRAME DATA (same as live system)
	// ========================================================================

	// Calculate candles needed for each timeframe
	execCandlesPerDay := getCandlesPerDay(cfg.ExecutionTimeframe)
	analysisCandlesPerDay := getCandlesPerDay(cfg.AnalysisTimeframe)

	execTotalCandles := execCandlesPerDay * cfg.Days
	analysisTotalCandles := analysisCandlesPerDay * cfg.Days

	// Ensure minimum candles for analysis
	if analysisTotalCandles < 120 {
		analysisTotalCandles = 120
	}

	if !quiet {
		fmt.Printf("📥 Fetching data for %s...\n", cfg.Symbol)
		fmt.Printf("   Analysis (%s): %d candles\n", cfg.AnalysisTimeframe, analysisTotalCandles)
		fmt.Printf("   Execution (%s): %d candles\n", cfg.ExecutionTimeframe, execTotalCandles)
	}

	// Fetch analysis timeframe (4h) for direction + liquidation zones
	analysisCandles, err := api.GetKlines(ctx, cfg.Symbol, cfg.AnalysisTimeframe, analysisTotalCandles)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch analysis candles (%s): %w", cfg.AnalysisTimeframe, err)
	}

	// Fetch execution timeframe (5m) for pattern detection + trade execution
	execCandles, err := api.GetKlines(ctx, cfg.Symbol, cfg.ExecutionTimeframe, execTotalCandles)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch execution candles (%s): %w", cfg.ExecutionTimeframe, err)
	}

	if !quiet {
		fmt.Printf("✅ Fetched %d analysis + %d execution candles\n", len(analysisCandles), len(execCandles))
		fmt.Printf("   Period: %s → %s\n\n",
			execCandles[0].Timestamp.Format("2006-01-02 15:04"),
			execCandles[len(execCandles)-1].Timestamp.Format("2006-01-02 15:04"),
		)
	}

	// Initialize result
	result := &BacktestResult{
		Symbol:       cfg.Symbol,
		Timeframe:    fmt.Sprintf("%s/%s", cfg.AnalysisTimeframe, cfg.ExecutionTimeframe),
		Period:       fmt.Sprintf("Last %d days", cfg.Days),
		TotalCandles: len(execCandles),
		Trades:       []Trade{},
	}

	// Minimum candles for analysis
	minAnalysisCandles := 30 // Need enough for direction cascade on HTF
	minExecCandles := 50     // Need enough for pattern detection

	if len(analysisCandles) < minAnalysisCandles {
		return nil, fmt.Errorf("insufficient analysis candles: got %d, need %d", len(analysisCandles), minAnalysisCandles)
	}

	var activeTrade *Trade
	var equity float64 = cfg.InitialCapital
	var peakEquity float64 = cfg.InitialCapital
	var maxDrawdown float64 = 0

	// Track current direction and zones (updated when HTF candle closes)
	var currentDirection string
	var currentSwingHighs, currentSwingLows []core.SwingPoint
	var currentZoneLow, currentZoneHigh float64
	var hasValidZone bool
	var lastAnalysisIdx int = -1

	if !quiet {
		fmt.Println("🔄 Running multi-timeframe simulation...")
		if verbose {
			fmt.Println()
		}
	}

	// ========================================================================
	// SLIDING WINDOW SIMULATION (Multi-Timeframe)
	// ========================================================================
	for i := minExecCandles; i < len(execCandles); i++ {
		currentExecCandle := execCandles[i]
		execWindowCandles := models.CandleSlice(execCandles[:i+1])

		// --------------------------------------------------------------------
		// FIND CORRESPONDING ANALYSIS CANDLE (HTF)
		// Update direction + zones when a new HTF candle is available
		// --------------------------------------------------------------------
		analysisIdx := findAnalysisCandleIndex(analysisCandles, currentExecCandle.Timestamp)

		if analysisIdx > lastAnalysisIdx && analysisIdx >= minAnalysisCandles {
			lastAnalysisIdx = analysisIdx
			analysisWindowCandles := models.CandleSlice(analysisCandles[:analysisIdx+1])

			// SERVICE A: DIRECTION ANALYSIS (on HTF)
			currentDirection, currentSwingHighs, currentSwingLows = analyzeDirection(analysisWindowCandles, cfg)

			// SERVICE B: LIQUIDATION ZONE DETECTION (on HTF)
			if currentDirection != models.DirectionRanged && currentDirection != "transitioning" {
				currentZoneLow, currentZoneHigh, hasValidZone = findLiquidationZone(
					analysisWindowCandles, currentDirection, currentSwingHighs, currentSwingLows, cfg,
				)
			} else {
				hasValidZone = false
			}
		}

		// --------------------------------------------------------------------
		// CHECK ACTIVE TRADE FOR EXIT (on execution timeframe)
		// --------------------------------------------------------------------
		if activeTrade != nil {
			exitPrice, exitReason, exited := checkTradeExit(activeTrade, currentExecCandle)
			if exited {
				completeTrade(activeTrade, currentExecCandle, exitPrice, exitReason, i)
				updateEquity(activeTrade, &equity, &peakEquity, &maxDrawdown, cfg.RiskPerTrade)

				result.Trades = append(result.Trades, *activeTrade)
				result.TotalTrades++
				if activeTrade.Result == "win" {
					result.WinningTrades++
				} else {
					result.LosingTrades++
				}

				if verbose {
					printTrade(activeTrade)
				}

				activeTrade = nil
			}
			continue // Don't look for new trades while one is active
		}

		// Skip if no valid direction or zone
		if currentDirection == models.DirectionRanged || currentDirection == "transitioning" || currentDirection == "" {
			continue
		}
		if !hasValidZone {
			continue
		}

		// --------------------------------------------------------------------
		// CHECK PRICE PROXIMITY TO ZONE (on execution timeframe)
		// --------------------------------------------------------------------
		currentPrice := currentExecCandle.Close
		if !isPriceNearZone(currentPrice, currentZoneLow, currentZoneHigh, currentDirection) {
			continue
		}

		// --------------------------------------------------------------------
		// SERVICE C: PATTERN DETECTION (on execution timeframe)
		// --------------------------------------------------------------------
		trade := detectTradeSignal(
			execWindowCandles, currentDirection, currentZoneLow, currentZoneHigh, cfg, i,
		)

		if trade != nil {
			trade.EntryTime = currentExecCandle.Timestamp
			trade.EntryCandle = i
			activeTrade = trade

			if verbose {
				fmt.Printf("▶️  [%s] %s %s: Entry=%.2f, SL=%.2f, TP=%.2f, Zone=[%.2f-%.2f]\n",
					currentExecCandle.Timestamp.Format("01-02 15:04"),
					strings.ToUpper(trade.Direction),
					trade.PatternType,
					trade.EntryPrice,
					trade.StopLoss,
					trade.TakeProfit,
					trade.ZoneLow,
					trade.ZoneHigh,
				)
			}
		}
	}

	// Close any remaining open trade
	if activeTrade != nil {
		lastCandle := execCandles[len(execCandles)-1]
		completeTrade(activeTrade, lastCandle, lastCandle.Close, "end_of_data", len(execCandles)-1)
		result.Trades = append(result.Trades, *activeTrade)
	}

	result.MaxDrawdown = maxDrawdown
	calculateStatistics(result)

	return result, nil
}

// findAnalysisCandleIndex finds the index of the analysis candle that corresponds to the given execution time
func findAnalysisCandleIndex(analysisCandles models.CandleSlice, execTime time.Time) int {
	// Find the most recent analysis candle that closed before or at execTime
	for i := len(analysisCandles) - 1; i >= 0; i-- {
		if !analysisCandles[i].Timestamp.After(execTime) {
			return i
		}
	}
	return 0
}

// ============================================================================
// SERVICE A: DIRECTION ANALYSIS (same logic as live)
// ============================================================================

func analyzeDirection(candles models.CandleSlice, cfg BacktestConfig) (string, []core.SwingPoint, []core.SwingPoint) {
	// Run cascade detection (same as live Direction Service)
	for _, cascadeConfig := range cfg.DirectionCascade {
		if len(cascadeConfig) < 2 {
			continue
		}

		candlesRequired := cascadeConfig[0]
		lookback := cascadeConfig[1]

		if len(candles) < candlesRequired {
			continue
		}

		// Get subset for this cascade level
		cascadeCandles := candles.Tail(candlesRequired)

		// Find swing points
		swingCfg := core.SwingConfig{
			Lookback:                  lookback,
			FilterManipulation:        cfg.ManipulationFilterEnabled,
			ManipulationWickThreshold: cfg.ManipulationWickThreshold,
			ManipulationATRMultiplier: cfg.ManipulationATRMultiplier,
		}
		swingHighs, swingLows := core.FindSwingPoints(cascadeCandles, swingCfg)

		if len(swingHighs) < 2 || len(swingLows) < 2 {
			continue
		}

		// Analyze market structure
		msCfg := core.MarketStructureConfig{
			Lookback:                    lookback,
			SubsequenceThresholdPct:     cfg.SubsequenceThresholdPct,
			MinSwingsRequired:           cfg.MinSwingsRequired,
			TiebreakerDeltaThresholdPct: cfg.TiebreakerDeltaThresholdPct,
			FilterManipulation:          cfg.ManipulationFilterEnabled,
			ManipulationWickThreshold:   cfg.ManipulationWickThreshold,
			ManipulationATRMultiplier:   cfg.ManipulationATRMultiplier,
		}
		result := core.AnalyzeMarketStructure(cascadeCandles, msCfg)

		if result.TiebreakerInconclusive {
			continue
		}

		// Filter swings by direction
		filteredHighs, filteredLows := core.FilterSwingsByDirection(
			cascadeCandles, result.SwingHighs, result.SwingLows, result.Direction,
		)

		if result.Direction == models.DirectionBullish || result.Direction == models.DirectionBearish {
			return result.Direction, filteredHighs, filteredLows
		}
	}

	return models.DirectionRanged, nil, nil
}

// ============================================================================
// SERVICE B: LIQUIDATION ZONE DETECTION (same logic as live)
// ============================================================================

func findLiquidationZone(
	candles models.CandleSlice,
	direction string,
	swingHighs, swingLows []core.SwingPoint,
	cfg BacktestConfig,
) (float64, float64, bool) {

	// Use Fibonacci retracement zones (same as live Liquidation Service)
	if direction == models.DirectionBullish && len(swingLows) > 0 && len(swingHighs) > 0 {
		// Find recent swing high and low for Fib calculation
		recentHigh := swingHighs[len(swingHighs)-1]
		recentLow := swingLows[len(swingLows)-1]

		// Ensure swing low is before swing high (valid bullish structure)
		if recentLow.Index < recentHigh.Index {
			swingRange := recentHigh.Price - recentLow.Price
			// Fib retracement zone (0.618 - 0.786)
			zoneLow := recentHigh.Price - (swingRange * cfg.FibRetracementHigh)
			zoneHigh := recentHigh.Price - (swingRange * cfg.FibRetracementLow)
			return zoneLow, zoneHigh, true
		}

		// Fallback: use swing low candle as zone
		if recentLow.Index < len(candles) {
			lowCandle := candles[recentLow.Index]
			return lowCandle.Low, lowCandle.High, true
		}
	}

	if direction == models.DirectionBearish && len(swingHighs) > 0 && len(swingLows) > 0 {
		// Find recent swing high and low for Fib calculation
		recentHigh := swingHighs[len(swingHighs)-1]
		recentLow := swingLows[len(swingLows)-1]

		// Ensure swing high is before swing low (valid bearish structure)
		if recentHigh.Index < recentLow.Index {
			swingRange := recentHigh.Price - recentLow.Price
			// Fib retracement zone
			zoneLow := recentLow.Price + (swingRange * cfg.FibRetracementLow)
			zoneHigh := recentLow.Price + (swingRange * cfg.FibRetracementHigh)
			return zoneLow, zoneHigh, true
		}

		// Fallback: use swing high candle as zone
		if recentHigh.Index < len(candles) {
			highCandle := candles[recentHigh.Index]
			return highCandle.Low, highCandle.High, true
		}
	}

	return 0, 0, false
}

func isPriceNearZone(price, zoneLow, zoneHigh float64, direction string) bool {
	zoneRange := zoneHigh - zoneLow

	// Price should be within or approaching the zone
	if direction == models.DirectionBullish {
		// For bullish, we want price to come DOWN to support zone
		// Price should be within zone or slightly above (max 1 zone-width above)
		return price <= zoneHigh+(zoneRange*1.5) && price >= zoneLow-zoneRange
	}
	// For bearish, we want price to come UP to resistance zone
	// Price should be within zone or slightly below
	return price >= zoneLow-(zoneRange*1.5) && price <= zoneHigh+zoneRange
}

// ============================================================================
// SERVICE C: PATTERN DETECTION (same logic as live)
// ============================================================================

func detectTradeSignal(
	candles models.CandleSlice,
	direction string,
	zoneLow, zoneHigh float64,
	cfg BacktestConfig,
	currentIdx int,
) *Trade {

	if len(candles) < cfg.PatternConfig.CHOCHAnalysisCandles {
		return nil
	}

	currentPrice := candles[len(candles)-1].Close
	pcfg := cfg.PatternConfig

	// ========================================================================
	// CHOCH DETECTION (same as live Execution Service)
	// ========================================================================
	if pcfg.CHOCHEnabled {
		// Use closed candles for analysis (exclude developing candle)
		closedCandles := candles[:len(candles)-1]
		if len(closedCandles) < pcfg.CHOCHAnalysisCandles {
			return nil
		}

		chochResult := core.DetectCHOCHRaw(closedCandles, direction, pcfg, "")

		if chochResult.HasCHOCH {
			// Validate CHOCH age
			candlesAgo := len(closedCandles) - 1 - chochResult.BreakCandleIdx
			if candlesAgo > pcfg.CHOCHMaxAgeCandles {
				return nil // CHOCH too old
			}

			// Validate extreme swing touches zone (if required)
			if pcfg.CHOCHRequireLiquidationZoneTouch {
				extremeSwingCandle := closedCandles[chochResult.SwingIndex]
				overlaps := extremeSwingCandle.Low <= zoneHigh && extremeSwingCandle.High >= zoneLow
				if !overlaps {
					return nil
				}
			}

			// Create trade
			return createTradeFromCHOCH(
				direction, currentPrice, chochResult, zoneLow, zoneHigh, cfg,
			)
		}
	}

	// ========================================================================
	// ORDER BLOCK DETECTION (same as live)
	// ========================================================================
	if pcfg.OrderBlockEnabled {
		obResult := core.DetectOrderBlockPattern(candles, direction, zoneLow, zoneHigh, pcfg, nil)
		if obResult != nil {
			return createTradeFromOrderBlock(
				direction, currentPrice, obResult, zoneLow, zoneHigh, cfg,
			)
		}
	}

	return nil
}

func createTradeFromCHOCH(
	direction string,
	currentPrice float64,
	choch core.CHOCHResult,
	zoneLow, zoneHigh float64,
	cfg BacktestConfig,
) *Trade {

	trade := &Trade{
		PatternType: "CHOCH",
		ZoneLow:     zoneLow,
		ZoneHigh:    zoneHigh,
	}

	// Get direction-specific TP multiplier
	tpMultiplier := cfg.TPMultiplierRanged
	if direction == models.DirectionBullish {
		tpMultiplier = cfg.TPMultiplierBullish
	} else if direction == models.DirectionBearish {
		tpMultiplier = cfg.TPMultiplierBearish
	}

	if direction == models.DirectionBullish {
		trade.Direction = "long"
		trade.EntryPrice = currentPrice
		trade.StopLoss = choch.ProtectedSwing * (1 - cfg.SLBufferPercent)
		slDistance := trade.EntryPrice - trade.StopLoss
		trade.TakeProfit = trade.EntryPrice + (slDistance * tpMultiplier)
	} else {
		trade.Direction = "short"
		trade.EntryPrice = currentPrice
		trade.StopLoss = choch.ProtectedSwing * (1 + cfg.SLBufferPercent)
		slDistance := trade.StopLoss - trade.EntryPrice
		trade.TakeProfit = trade.EntryPrice - (slDistance * tpMultiplier)
	}

	// Validate SL distance
	slDistPct := math.Abs(trade.EntryPrice-trade.StopLoss) / trade.EntryPrice * 100
	if slDistPct > cfg.MaxSLPercent {
		return nil // SL too large, skip trade
	}

	return trade
}

func createTradeFromOrderBlock(
	direction string,
	currentPrice float64,
	pattern *core.PatternResult,
	zoneLow, zoneHigh float64,
	cfg BacktestConfig,
) *Trade {

	trade := &Trade{
		PatternType: "OrderBlock",
		ZoneLow:     zoneLow,
		ZoneHigh:    zoneHigh,
		EntryPrice:  pattern.EntryPrice,
	}

	if pattern.EntryPrice == 0 {
		trade.EntryPrice = currentPrice
	}

	// Get direction-specific TP multiplier
	tpMultiplier := cfg.TPMultiplierRanged
	if direction == models.DirectionBullish {
		tpMultiplier = cfg.TPMultiplierBullish
	} else if direction == models.DirectionBearish {
		tpMultiplier = cfg.TPMultiplierBearish
	}

	if direction == models.DirectionBullish {
		trade.Direction = "long"
		trade.StopLoss = pattern.PatternSLPrice
		if trade.StopLoss == 0 {
			trade.StopLoss = zoneLow * (1 - cfg.SLBufferPercent)
		}
		slDistance := trade.EntryPrice - trade.StopLoss
		trade.TakeProfit = trade.EntryPrice + (slDistance * tpMultiplier)
	} else {
		trade.Direction = "short"
		trade.StopLoss = pattern.PatternSLPrice
		if trade.StopLoss == 0 {
			trade.StopLoss = zoneHigh * (1 + cfg.SLBufferPercent)
		}
		slDistance := trade.StopLoss - trade.EntryPrice
		trade.TakeProfit = trade.EntryPrice - (slDistance * tpMultiplier)
	}

	// Validate SL distance
	slDistPct := math.Abs(trade.EntryPrice-trade.StopLoss) / trade.EntryPrice * 100
	if slDistPct > cfg.MaxSLPercent {
		return nil
	}

	return trade
}

// ============================================================================
// TRADE EXIT LOGIC
// ============================================================================

func checkTradeExit(trade *Trade, candle models.Candle) (float64, string, bool) {
	if trade.Direction == "long" {
		// Check SL first (worst case assumption)
		if candle.Low <= trade.StopLoss {
			return trade.StopLoss, "stop_loss", true
		}
		// Check TP
		if candle.High >= trade.TakeProfit {
			return trade.TakeProfit, "take_profit", true
		}
	} else { // short
		// Check SL first
		if candle.High >= trade.StopLoss {
			return trade.StopLoss, "stop_loss", true
		}
		// Check TP
		if candle.Low <= trade.TakeProfit {
			return trade.TakeProfit, "take_profit", true
		}
	}
	return 0, "", false
}

func completeTrade(trade *Trade, exitCandle models.Candle, exitPrice float64, reason string, candleIdx int) {
	trade.ExitTime = exitCandle.Timestamp
	trade.ExitPrice = exitPrice
	trade.ExitCandle = candleIdx
	trade.ExitReason = reason

	// Calculate P&L
	if trade.Direction == "long" {
		trade.PnLPercent = (exitPrice - trade.EntryPrice) / trade.EntryPrice * 100
	} else {
		trade.PnLPercent = (trade.EntryPrice - exitPrice) / trade.EntryPrice * 100
	}

	// Calculate R-multiple
	slDistance := math.Abs(trade.EntryPrice - trade.StopLoss)
	if slDistance > 0 {
		pnlDistance := math.Abs(exitPrice - trade.EntryPrice)
		trade.RMultiple = pnlDistance / slDistance
		if trade.PnLPercent < 0 {
			trade.RMultiple = -trade.RMultiple
		}
	}

	// Determine result
	if trade.PnLPercent > 0 {
		trade.Result = "win"
	} else if trade.PnLPercent < 0 {
		trade.Result = "loss"
	} else {
		trade.Result = "breakeven"
	}
}

func updateEquity(trade *Trade, equity, peakEquity, maxDrawdown *float64, riskPerTrade float64) {
	*equity += *equity * (trade.PnLPercent / 100) * (riskPerTrade / 100)

	if *equity > *peakEquity {
		*peakEquity = *equity
	}

	drawdown := (*peakEquity - *equity) / *peakEquity * 100
	if drawdown > *maxDrawdown {
		*maxDrawdown = drawdown
	}
}

// ============================================================================
// STATISTICS
// ============================================================================

func calculateStatistics(result *BacktestResult) {
	if result.TotalTrades == 0 {
		return
	}

	result.WinRate = float64(result.WinningTrades) / float64(result.TotalTrades) * 100

	var totalWins, totalLosses float64
	var winCount, lossCount int

	for _, trade := range result.Trades {
		if trade.PnLPercent > 0 {
			totalWins += trade.PnLPercent
			winCount++
		} else {
			totalLosses += math.Abs(trade.PnLPercent)
			lossCount++
		}
		result.TotalPnL += trade.PnLPercent
		result.AverageRR += trade.RMultiple
	}

	if winCount > 0 {
		result.AverageWin = totalWins / float64(winCount)
	}
	if lossCount > 0 {
		result.AverageLoss = totalLosses / float64(lossCount)
	}
	if totalLosses > 0 {
		result.ProfitFactor = totalWins / totalLosses
	}
	result.AverageRR = result.AverageRR / float64(result.TotalTrades)
}

// ============================================================================
// OUTPUT
// ============================================================================

func printHeader(cfg BacktestConfig) {
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Println("              📊 END-TO-END BACKTEST ENGINE                        ")
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Printf("  Symbol:     %s\n", cfg.Symbol)
	fmt.Printf("  Analysis:   %s (direction + zones)\n", cfg.AnalysisTimeframe)
	fmt.Printf("  Execution:  %s (patterns + trades)\n", cfg.ExecutionTimeframe)
	fmt.Printf("  Period:     Last %d days\n", cfg.Days)
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Println("  Pipeline:   Direction → Liquidation → Execution")
	fmt.Println("  Patterns:   CHOCH + Order Block")
	fmt.Printf("  TP:         %.1fx (bull) / %.1fx (bear) / %.1fx (range)\n",
		cfg.TPMultiplierBullish, cfg.TPMultiplierBearish, cfg.TPMultiplierRanged)
	fmt.Printf("  Max SL:     %.1f%%\n", cfg.MaxSLPercent)
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Println()
}

func printTrade(trade *Trade) {
	icon := "⬜"
	if trade.Result == "win" {
		icon = "✅"
	} else if trade.Result == "loss" {
		icon = "❌"
	}

	fmt.Printf("%s [%s] %s %s: %.2f → %.2f (%.2f%%, %.2fR) - %s\n",
		icon,
		trade.ExitTime.Format("01-02 15:04"),
		strings.ToUpper(trade.Direction),
		trade.PatternType,
		trade.EntryPrice,
		trade.ExitPrice,
		trade.PnLPercent,
		trade.RMultiple,
		trade.ExitReason,
	)
}

func printResults(result *BacktestResult, verbose bool) {
	fmt.Println()
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Println("                       📊 BACKTEST RESULTS                         ")
	fmt.Println("═══════════════════════════════════════════════════════════════════")
	fmt.Printf("  Symbol:          %s\n", result.Symbol)
	fmt.Printf("  Timeframe:       %s\n", result.Timeframe)
	fmt.Printf("  Period:          %s\n", result.Period)
	fmt.Printf("  Total Candles:   %d\n", result.TotalCandles)
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Printf("  Total Trades:    %d\n", result.TotalTrades)
	fmt.Printf("  ✅ Winning:      %d\n", result.WinningTrades)
	fmt.Printf("  ❌ Losing:       %d\n", result.LosingTrades)
	fmt.Printf("  Win Rate:        %.1f%%\n", result.WinRate)
	fmt.Println("───────────────────────────────────────────────────────────────────")
	fmt.Printf("  Total P&L:       %.2f%%\n", result.TotalPnL)
	fmt.Printf("  Profit Factor:   %.2f\n", result.ProfitFactor)
	fmt.Printf("  Max Drawdown:    %.2f%%\n", result.MaxDrawdown)
	fmt.Printf("  Avg Win:         %.2f%%\n", result.AverageWin)
	fmt.Printf("  Avg Loss:        %.2f%%\n", result.AverageLoss)
	fmt.Printf("  Avg R:R:         %.2f\n", result.AverageRR)
	fmt.Println("═══════════════════════════════════════════════════════════════════")

	if result.TotalTrades == 0 {
		fmt.Println("\n⚠️  No trades were generated during this period.")
		fmt.Println("   This is normal if market conditions didn't match entry criteria.")
		fmt.Println("   Try: --days 7 or --days 14 for more data")
	}
}

func getCandlesPerDay(timeframe string) int {
	switch timeframe {
	case "1m":
		return 1440
	case "5m":
		return 288
	case "15m":
		return 96
	case "30m":
		return 48
	case "1h":
		return 24
	case "4h":
		return 6
	default:
		return 288
	}
}
