package main

import (
	"context"
	"flag"
	"fmt"
	"os"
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

type ChangeOfStructure struct {
	Symbol        string
	PrevDirection string
	CurrDirection string
	HTFDirection  string
	Changed       bool
	Timestamp     string
}

func main() {
	configPath := flag.String("config", "./configs/service_c.yaml", "Path to config file")
	envPath := flag.String("env", "", "Path to .env file")
	debug := flag.Bool("debug", false, "Enable debug output")
	workers := flag.Int("workers", 20, "Number of concurrent workers (default: 20)")
	timeframe := flag.String("timeframe", "5m", "Timeframe for analysis (default: 5m)")
	candles := flag.Int("candles", 50, "Number of candles to fetch (default: 50)")
	analysisCandles := flag.Int("analysis-candles", 30, "Number of candles to use for analysis (default: 30)")
	flag.Parse()

	// Load config
	cfg, err := config.Load(*configPath)
	if err != nil {
		fmt.Printf("❌ Failed to load config: %v\n", err)
		os.Exit(1)
	}

	// Load API credentials
	creds, err := config.LoadAPICredentials(*envPath)
	if err != nil {
		fmt.Printf("❌ Failed to load API credentials: %v\n", err)
		os.Exit(1)
	}

	// Setup logger
	log := logger.New(logger.Config{
		Name:    "test_change_of_structure",
		Level:   "INFO",
		Console: false, // Silent
	})

	// Setup Redis to get higher timeframe direction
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
		fmt.Printf("❌ Failed to connect to Redis: %v\n", err)
		os.Exit(1)
	}
	defer redis.Close()

	// Setup API
	api := exchange.NewCoinDCXAPI(
		creds.APIKey,
		creds.APISecret,
		cfg.Exchange.BaseURL,
		log,
		true,
	)

	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Second)
	defer cancel()

	fmt.Println("🔍 Testing Change of Structure Detection")
	fmt.Println("========================================")
	
	testSymbols := cfg.Market.Symbols
	
	fmt.Printf("📊 Analyzing %d symbols with %s timeframe (%d candles) using %d workers\n", len(testSymbols), *timeframe, *candles, *workers)
	fmt.Println("========================================")

	var results []ChangeOfStructure
	var debugResults []ChangeOfStructure
	var mu sync.Mutex
	var processed int

	// Worker function
	processSymbol := func(symbols <-chan string, wg *sync.WaitGroup) {
		defer wg.Done()
		for symbol := range symbols {
			result := analyzeSymbolChangeOfStructure(ctx, symbol, redis, api, *debug, *timeframe, *candles, *analysisCandles)
			
			mu.Lock()
			processed++
			if !*debug {
				fmt.Printf("\rProcessed %d/%d symbols", processed, len(testSymbols))
			} else {
				fmt.Printf("✅ %d/%d: %s\n", processed, len(testSymbols), symbol)
			}
			
			if result.Changed {
				results = append(results, result)
			}
			if *debug && (result.PrevDirection != "" || result.CurrDirection != "") {
				debugResults = append(debugResults, result)
			}
			mu.Unlock()
		}
	}

	// Create channels and start workers
	symbolChan := make(chan string, len(testSymbols))
	var wg sync.WaitGroup

	// Start worker goroutines
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go processSymbol(symbolChan, &wg)
	}

	// Send symbols to workers
	for _, symbol := range testSymbols {
		symbolChan <- symbol
	}
	close(symbolChan)

	// Wait for all workers to complete
	wg.Wait()
	
	if !*debug {
		fmt.Print("\n") // Clear the progress line
	}

	// Sort by symbol for consistent output
	sort.Slice(results, func(i, j int) bool {
		return results[i].Symbol < results[j].Symbol
	})

	fmt.Printf("\n📈 Found %d symbols with Change of Structure:\n", len(results))
	fmt.Println("==========================================")

	if len(results) == 0 {
		fmt.Println("No change of structure detected in any symbols.")
		
		if *debug && len(debugResults) > 0 {
			fmt.Println("\n🔍 Debug Information (All Structure Changes):")
			fmt.Println("============================================")
			
			// Show any structure changes (even without HTF alignment)
			potentialChanges := 0
			for _, result := range debugResults {
				if result.PrevDirection != "" && result.CurrDirection != "" && 
				   result.PrevDirection != result.CurrDirection {
					fmt.Printf("📊 %s: %s -> %s (HTF: %s) %s\n", 
						result.Symbol, 
						strings.ToUpper(result.PrevDirection),
						strings.ToUpper(result.CurrDirection),
						strings.ToUpper(result.HTFDirection),
						func() string {
							if result.CurrDirection == result.HTFDirection {
								return "✅ ALIGNED"
							}
							return "❌ NOT ALIGNED"
						}())
					potentialChanges++
				}
			}
			if potentialChanges == 0 {
				fmt.Println("No significant structure changes detected in any symbols.")
			}
		}
	} else {
		for _, result := range results {
			fmt.Printf("✅ %s: %s -> %s\n", 
				result.Symbol, 
				strings.ToUpper(result.PrevDirection), 
				strings.ToUpper(result.CurrDirection))
		}
	}
}

func analyzeSymbolChangeOfStructure(
	ctx context.Context, 
	symbol string, 
	redis *repository.RedisRepository, 
	api *exchange.CoinDCXAPI,
	debug bool,
	timeframe string,
	candleCount int,
	analysisCandles int,
) ChangeOfStructure {
	result := ChangeOfStructure{
		Symbol:  symbol,
		Changed: false,
	}

	// Get higher timeframe direction from Service A
	htfDirection, err := redis.GetDirection(ctx, symbol)
	if err != nil || htfDirection == nil {
		if debug {
			fmt.Printf("  %s: No HTF direction data\n", symbol)
		}
		return result
	}

	currentHTFDirection := htfDirection.Direction
	result.HTFDirection = currentHTFDirection

	// Fetch candles with configurable timeframe and count
	candles, err := api.GetKlines(ctx, symbol, timeframe, candleCount)
	if err != nil || len(candles) < analysisCandles {
		if debug {
			fmt.Printf("  %s: Insufficient candles (%d, need %d)\n", symbol, len(candles), analysisCandles)
		}
		return result
	}

	// Use configurable analysis candles (exclude developing candle)
	closedCandles := candles[:len(candles)-1]
	if len(closedCandles) < analysisCandles {
		return result
	}

	// Use the core CHOCH pattern detection which handles both CHOCH and normal alignment
	patternCfg := core.PatternConfig{
		CHOCHEnabled:                     true,
		CHOCHSwingLookback:               2,
		CHOCHAnalysisCandles:             analysisCandles,
		CHOCHRequireLiquidationZoneTouch: false, // Disable for test
		DebugLog: func(msg string, fields map[string]any) {
			if debug {
				fmt.Printf("    🔧 %s: %v\n", msg, fields)
			}
		},
	}

	// Run the unified CHOCH detection (handles both CHOCH and normal alignment)
	patternResult := core.DetectCHOCHPattern(
		closedCandles,           // main candles
		currentHTFDirection,     // direction (not used in CHOCH)
		0, 100000,              // poi range (dummy for test)
		currentHTFDirection,    // HTF direction
		closedCandles,          // CHOCH candles
		patternCfg,             // pattern config
	)
	
	// Determine result based on pattern detection
	if patternResult != nil {
		result.Changed = true
		result.PrevDirection = "unknown" // We'd need to store this from structure analysis
		result.CurrDirection = string(patternResult.Direction)
		if len(closedCandles) > 0 {
			result.Timestamp = closedCandles[len(closedCandles)-1].Timestamp.Format(time.RFC3339)
		}
		
		if debug {
			fmt.Printf("  🎯 %s: PATTERN DETECTED! Type=CHOCH/Alignment, Direction=%s (HTF=%s, SL=%.6f)\n", 
				symbol, patternResult.Direction, currentHTFDirection, patternResult.PatternSLPrice)
		}
	} else {
		// No pattern detected, but still show structure analysis in debug
		if debug {
			// Run structure analysis separately for debug info
			structure := core.DetermineCurrentStructureDetailed(closedCandles, 2)
			fmt.Printf("  %s: HTF=%s, Structure=%s, Protected=%.6f\n", 
				symbol, currentHTFDirection, structure.Direction, structure.ProtectedSwing)
		}
	}

	return result
}

// CHOCHResult represents the result of CHOCH detection
type CHOCHResult struct {
	HasCHOCH        bool
	PrevStructure   string
	NewStructure    string
	ProtectedSwing  float64
	BreakPrice      float64
	BreakCandleIdx  int
}

// detectCHOCH implements the precise CHOCH detection algorithm
func detectCHOCH(candles core.CandleSlice, htfDirection string, debug bool, symbol string) CHOCHResult {
	result := CHOCHResult{
		HasCHOCH:      false,
		PrevStructure: "ranged",
		NewStructure:  "ranged",
	}
	
	if len(candles) < 15 {
		return result
	}

	// Step 1: Determine current market structure and protected swing
	structure := determineCurrentStructureDetailed(candles)
	result.PrevStructure = structure.Direction
	result.ProtectedSwing = structure.ProtectedSwing
	
	if structure.Direction == "ranged" {
		return result
	}

	// Step 2: Look for CHOCH in recent candles (check last 5 candles for break)
	startIdx := len(candles) - 5
	if startIdx < structure.SwingIndex + 1 {
		startIdx = structure.SwingIndex + 1
	}
	
	var chochCandles []int
	
	// Step 3: Check for CLOSE-based break of protected swing
	for i := startIdx; i < len(candles); i++ {
		candle := candles[i]
		
		if structure.Direction == "bullish" {
			// Bearish CHOCH: CLOSE below last Higher Low
			if candle.Close < structure.ProtectedSwing {
				chochCandles = append(chochCandles, i)
				if debug {
					fmt.Printf("    %s: Potential bearish CHOCH at candle %d: close=%.6f < HL=%.6f\n",
						symbol, i, candle.Close, structure.ProtectedSwing)
				}
			}
		} else if structure.Direction == "bearish" {
			// Bullish CHOCH: CLOSE above last Lower High  
			if candle.Close > structure.ProtectedSwing {
				chochCandles = append(chochCandles, i)
				if debug {
					fmt.Printf("    %s: Potential bullish CHOCH at candle %d: close=%.6f > LH=%.6f\n",
						symbol, i, candle.Close, structure.ProtectedSwing)
				}
			}
		}
	}
	
	// Step 4: Validate CHOCH timing (1-2 candle rule)
	if len(chochCandles) == 0 {
		return result
	}
	
	// Find the first valid CHOCH (within 1-2 candles)
	var validCHOCHIdx int = -1
	
	for _, chochIdx := range chochCandles {
		// Check if this is a valid 1-2 candle break
		candlesSinceSwing := chochIdx - structure.SwingIndex
		
		if candlesSinceSwing <= 2 {
			validCHOCHIdx = chochIdx
			break
		}
		
		// Also check if it's a clean single-candle break
		candle := candles[chochIdx]
		if structure.Direction == "bullish" {
			// Single candle: open above HL, close below HL
			if candle.Open >= structure.ProtectedSwing && candle.Close < structure.ProtectedSwing {
				validCHOCHIdx = chochIdx
				break
			}
		} else {
			// Single candle: open below LH, close above LH  
			if candle.Open <= structure.ProtectedSwing && candle.Close > structure.ProtectedSwing {
				validCHOCHIdx = chochIdx
				break
			}
		}
	}
	
	if validCHOCHIdx == -1 {
		return result
	}
	
	// Step 5: Check for invalidation (reclaim of protected swing)
	invalidated := false
	for i := validCHOCHIdx + 1; i < len(candles); i++ {
		candle := candles[i]
		
		if structure.Direction == "bullish" {
			// Invalidation: price closes back above HL after bearish CHOCH
			if candle.Close >= structure.ProtectedSwing {
				invalidated = true
				if debug {
					fmt.Printf("    %s: CHOCH invalidated at candle %d: close=%.6f >= HL=%.6f\n",
						symbol, i, candle.Close, structure.ProtectedSwing)
				}
				break
			}
		} else {
			// Invalidation: price closes back below LH after bullish CHOCH
			if candle.Close <= structure.ProtectedSwing {
				invalidated = true
				if debug {
					fmt.Printf("    %s: CHOCH invalidated at candle %d: close=%.6f <= LH=%.6f\n",
						symbol, i, candle.Close, structure.ProtectedSwing)
				}
				break
			}
		}
	}
	
	if invalidated {
		return result
	}
	
	// Step 6: Check alignment with HTF direction
	var newDirection string
	if structure.Direction == "bullish" {
		newDirection = "bearish"
	} else {
		newDirection = "bullish"
	}
	
	// Only signal if CHOCH aligns with HTF direction
	if newDirection == htfDirection {
		result.HasCHOCH = true
		result.NewStructure = newDirection
		result.BreakPrice = candles[validCHOCHIdx].Close
		result.BreakCandleIdx = validCHOCHIdx
	}
	
	return result
}

// determineCurrentStructureDetailed provides detailed structure analysis
func determineCurrentStructureDetailed(candles core.CandleSlice) MarketStructure {
	// Find swing highs and lows using a tighter algorithm for 5m
	swingHighs := findSwingPoints(candles, true, 2)   
	swingLows := findSwingPoints(candles, false, 2)   

	if len(swingHighs) < 3 || len(swingLows) < 3 {
		return MarketStructure{Direction: "ranged"}
	}

	// Get the most recent swings (focus on last 6-8 swings)
	recentHighs := swingHighs
	recentLows := swingLows
	
	if len(swingHighs) > 4 {
		recentHighs = swingHighs[len(swingHighs)-4:]
	}
	if len(swingLows) > 4 {
		recentLows = swingLows[len(swingLows)-4:]
	}
	
	// Check for bullish structure: HH → HL → HH pattern  
	if len(recentHighs) >= 2 && len(recentLows) >= 2 {
		lastTwoHighs := recentHighs[len(recentHighs)-2:]
		lastTwoLows := recentLows[len(recentLows)-2:]
		
		// Ensure we have proper sequence timing
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			higherHighs := lastTwoHighs[1].Price > lastTwoHighs[0].Price
			higherLows := lastTwoLows[1].Price > lastTwoLows[0].Price
			
			// Additional validation: make sure the swing timing makes sense
			lastHL := lastTwoLows[len(lastTwoLows)-1]
			
			if higherHighs && higherLows && lastHL.Index < len(candles)-1 {
				return MarketStructure{
					Direction:      "bullish",
					ProtectedSwing: lastHL.Price,
					SwingIndex:     lastHL.Index,
				}
			}
		}
		
		// Check for bearish structure: LL → LH → LL pattern
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			lowerHighs := lastTwoHighs[1].Price < lastTwoHighs[0].Price
			lowerLows := lastTwoLows[1].Price < lastTwoLows[0].Price
			
			lastLH := lastTwoHighs[len(lastTwoHighs)-1]
			
			if lowerHighs && lowerLows && lastLH.Index < len(candles)-1 {
				return MarketStructure{
					Direction:      "bearish",
					ProtectedSwing: lastLH.Price,
					SwingIndex:     lastLH.Index,
				}
			}
		}
	}
	
	return MarketStructure{Direction: "ranged"}
}

// MarketStructure represents current market structure state
type MarketStructure struct {
	Direction      string  // "bullish", "bearish", "ranged"
	ProtectedSwing float64 // The swing that needs to be broken for CHOCH
	SwingIndex     int     // Index of the protected swing candle
}

func analyzeMarketStructure(candles core.CandleSlice) string {
	if len(candles) < 15 {
		return "ranged"
	}

	// Find swing highs and lows using a simple algorithm
	swingHighs := findSwingPoints(candles, true, 2)   // swing highs (reduced lookback for 5m)
	swingLows := findSwingPoints(candles, false, 2)   // swing lows

	if len(swingHighs) < 3 || len(swingLows) < 3 {
		return "ranged"
	}

	// Determine current structure based on swing sequence
	structure := determineCurrentStructure(swingHighs, swingLows)
	return structure.Direction
}

func determineCurrentStructure(highs []core.SwingPoint, lows []core.SwingPoint) MarketStructure {
	// Combine and sort all swings by index to get chronological order
	var allSwings []struct {
		Point core.SwingPoint
		Type  string // "high" or "low"
	}
	
	for _, high := range highs {
		allSwings = append(allSwings, struct {
			Point core.SwingPoint
			Type  string
		}{high, "high"})
	}
	
	for _, low := range lows {
		allSwings = append(allSwings, struct {
			Point core.SwingPoint
			Type  string
		}{low, "low"})
	}
	
	// Sort by index (chronological order)
	sort.Slice(allSwings, func(i, j int) bool {
		return allSwings[i].Point.Index < allSwings[j].Point.Index
	})
	
	if len(allSwings) < 6 {
		return MarketStructure{Direction: "ranged"}
	}
	
	// Look for valid structure patterns in recent swings
	// We need at least 3 swings of each type to determine structure
	recentSwings := allSwings
	if len(allSwings) > 10 {
		recentSwings = allSwings[len(allSwings)-10:] // Focus on last 10 swings
	}
	
	// Extract recent highs and lows separately
	var recentHighs, recentLows []core.SwingPoint
	for _, swing := range recentSwings {
		if swing.Type == "high" {
			recentHighs = append(recentHighs, swing.Point)
		} else {
			recentLows = append(recentLows, swing.Point)
		}
	}
	
	if len(recentHighs) < 2 || len(recentLows) < 2 {
		return MarketStructure{Direction: "ranged"}
	}
	
	// Check for bullish structure: HH → HL → HH pattern
	// Need at least 2 highs and 2 lows, with the pattern being higher highs and higher lows
	if len(recentHighs) >= 2 && len(recentLows) >= 2 {
		lastTwoHighs := recentHighs[len(recentHighs)-2:]
		lastTwoLows := recentLows[len(recentLows)-2:]
		
		// Check if we have higher highs and higher lows
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			higherHighs := lastTwoHighs[1].Price > lastTwoHighs[0].Price
			higherLows := lastTwoLows[1].Price > lastTwoLows[0].Price
			
			if higherHighs && higherLows {
				// Bullish structure: protected swing is the last Higher Low
				return MarketStructure{
					Direction:      "bullish",
					ProtectedSwing: lastTwoLows[1].Price,
					SwingIndex:     lastTwoLows[1].Index,
				}
			}
		}
		
		// Check for bearish structure: LL → LH → LL pattern
		if len(lastTwoHighs) >= 2 && len(lastTwoLows) >= 2 {
			lowerHighs := lastTwoHighs[1].Price < lastTwoHighs[0].Price
			lowerLows := lastTwoLows[1].Price < lastTwoLows[0].Price
			
			if lowerHighs && lowerLows {
				// Bearish structure: protected swing is the last Lower High
				return MarketStructure{
					Direction:      "bearish", 
					ProtectedSwing: lastTwoHighs[1].Price,
					SwingIndex:     lastTwoHighs[1].Index,
				}
			}
		}
	}
	
	return MarketStructure{Direction: "ranged"}
}

func findSwingPoints(candles core.CandleSlice, isHigh bool, lookback int) []core.SwingPoint {
	var swings []core.SwingPoint
	
	// Use smaller lookback for 5m timeframe to catch more granular swings
	if lookback > len(candles)/8 {
		lookback = max(1, len(candles)/8)
	}
	
	for i := lookback; i < len(candles)-lookback; i++ {
		current := candles[i]
		isSwing := true
		
		// Check if current candle is higher/lower than surrounding candles
		for j := i - lookback; j <= i + lookback; j++ {
			if j == i {
				continue
			}
			
			if isHigh {
				// For swing high: current should be highest
				if current.High <= candles[j].High {
					isSwing = false
					break
				}
			} else {
				// For swing low: current should be lowest
				if current.Low >= candles[j].Low {
					isSwing = false
					break
				}
			}
		}
		
		if isSwing {
			price := current.High
			if !isHigh {
				price = current.Low
			}
			
			swings = append(swings, core.SwingPoint{
				Index: i,
				Price: price,
			})
		}
	}
	
	return swings
}

// Helper function for max
func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}